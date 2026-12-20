package backup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"timevault/internal/catalog"
	"timevault/internal/repository"
)

type fakeSnapshot struct {
	path   string
	closed int
}

func (f *fakeSnapshot) Path() string { return f.path }
func (f *fakeSnapshot) Close()       { f.closed++ }

func (e *testEnv) put(dir, rel, content string) {
	e.t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func TestABackupReadsTheSnapshot(t *testing.T) {
	e := newEnv(t)
	frozen := t.TempDir()
	e.put(e.srcDir, "a.txt", "live")
	e.put(e.srcDir, "new.txt", "made after the snapshot")
	e.put(frozen, "a.txt", "frozen")
	e.put(frozen, "sub/b.txt", "deleted after the snapshot")
	snap := &fakeSnapshot{path: frozen}
	e.eng.snapshot = func(_ context.Context, root string) (Snapshot, error) {
		if root != e.src.RootPath {
			t.Errorf("snapshot of %q", root)
		}
		return snap, nil
	}
	p := e.backup()
	if p.Consistency != catalog.ConsistencyVSS || snap.closed != 1 {
		t.Errorf("consistency %q, closed %d times", p.Consistency, snap.closed)
	}
	if got := e.names(p.Seq, ""); strings.Join(got, " ") != "a.txt sub/" {
		t.Errorf("names = %v", got)
	}
	if got := e.content(e.entry(p.Seq, "a.txt")); got != "frozen" {
		t.Errorf("content = %q", got)
	}

	// Without a snapshot the backup is made from the live files, and says so.
	e.eng.snapshot = func(context.Context, string) (Snapshot, error) { return nil, errors.New("no space for it") }
	rec := &recorder{}
	p, err := e.eng.Run(context.Background(), e.src.ID, RunOptions{}, rec)
	if err != nil || p.Consistency != catalog.ConsistencyLiveScan || !rec.has("no snapshot of the volume could be made (no space for it)") {
		t.Fatalf("point %+v, %v, events %v", p, err, rec.events)
	}
	if got := e.content(e.entry(p.Seq, "a.txt")); got != "live" {
		t.Errorf("content = %q", got)
	}

	// A snapshot that cannot be opened is given up, and the live files are read.
	lost := &fakeSnapshot{path: filepath.Join(frozen, "not there")}
	e.eng.snapshot = func(context.Context, string) (Snapshot, error) { return lost, nil }
	if p := e.backup(); p.Consistency != catalog.ConsistencyLiveScan || lost.closed != 1 {
		t.Errorf("consistency %q, closed %d times", p.Consistency, lost.closed)
	}
	// A canceled run is not taken for a missing snapshot.
	ctx, cancel := context.WithCancel(context.Background())
	e.eng.snapshot = func(context.Context, string) (Snapshot, error) { cancel(); return nil, context.Canceled }
	if _, err := e.eng.Run(ctx, e.src.ID, RunOptions{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled = %v", err)
	}
}

// What a cloud service keeps is a reparse point in a snapshot and an ordinary file or folder in the live file system. A
// junction stands for it here: it is a reparse point too.
func TestWhatTheSnapshotCannotShowIsReadLive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions need Windows")
	}
	e := newEnv(t)
	frozen, elsewhere := t.TempDir(), t.TempDir()
	junction := func(path string) {
		t.Helper()
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, elsewhere).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}
	e.put(e.srcDir, "OneDrive/doc.txt", "document")
	e.put(e.srcDir, "OneDrive/deep/more.txt", "more")
	e.put(e.srcDir, "plain.txt", "live")
	e.put(frozen, "plain.txt", "frozen")
	junction(filepath.Join(frozen, "OneDrive"))
	junction(filepath.Join(frozen, "link"))
	junction(filepath.Join(e.srcDir, "link"))
	junction(filepath.Join(frozen, "gone"))
	e.eng.snapshot = func(context.Context, string) (Snapshot, error) { return &fakeSnapshot{path: frozen}, nil }

	p := e.backup()
	if got := e.content(e.entry(p.Seq, "OneDrive/deep/more.txt")) + e.content(e.entry(p.Seq, "OneDrive/doc.txt")) + e.content(e.entry(p.Seq, "plain.txt")); got != "moredocumentfrozen" {
		t.Errorf("contents = %q", got)
	}
	for _, name := range []string{"link", "gone"} {
		if en := e.entry(p.Seq, name); en.State != catalog.VersionSkipped || en.IsDir {
			t.Errorf("%s = %+v, want a link that is not followed", name, en)
		}
	}
}

// With a repository that stores pieces, a new version of a large file counts only the pieces that were new.
func TestABackupIntoPieces(t *testing.T) {
	e := newEnv(t)
	repo, err := repository.OpenWith(filepath.Join(t.TempDir(), "pieces"), repository.Options{Chunked: true})
	if err != nil {
		t.Fatal(err)
	}
	e.repo, e.eng.repo = repo, repo
	big := strings.Repeat("a line of a large file that is not the same as the next one 0123456789\n", 400_000)
	var b strings.Builder
	for i, part := range strings.SplitAfter(big, "\n") {
		b.WriteString(part)
		if i%3 == 0 {
			b.WriteString(strings.Repeat(string(rune('a'+i%26)), i%97))
		}
	}
	content := b.String()
	e.write("big.log", content)
	first := e.backup()
	if first.NewObjectBytes < int64(len(content)/2) || first.TotalBytes != int64(len(content)) {
		t.Fatalf("first point = %+v for %d bytes", first, len(content))
	}
	e.write("big.log", content+"one more line\n")
	second := e.backup()
	if second.NewObjectCount != 1 || second.NewObjectBytes == 0 || second.NewObjectBytes > 5<<20 {
		t.Errorf("a line more stored %d bytes of %d", second.NewObjectBytes, second.TotalBytes)
	}
	for _, p := range []catalog.Point{first, second} {
		if res, err := e.eng.Verify(context.Background(), p.ID, true, nil); err != nil || !res.OK() {
			t.Errorf("point #%d: %+v, %v", p.Seq, res, err)
		}
	}
	if got := e.content(e.entry(first.Seq, "big.log")); got != content {
		t.Error("the first version is not what it was")
	}

	// Pruning the first version frees its list; the sweep leaves young pieces for later.
	if _, err := e.eng.Prune(context.Background(), e.src.ID, catalog.PruneOptions{Max: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if st, err := e.eng.SweepObjects(context.Background(), nil); err != nil || st.Objects != 1 {
		t.Fatalf("sweep = %+v, %v", st, err)
	}
	if res, err := e.eng.Verify(context.Background(), second.ID, true, nil); err != nil || !res.OK() {
		t.Errorf("after the sweep: %+v, %v", res, err)
	}
}
