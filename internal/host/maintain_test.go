package host_test

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/host"
	"timevault/internal/repository"
)

// history is a folder of a client of E100 whose backups are made in this process, into the schema of the client and the
// repository of the client on the host: where the backups of the computer end up.
type history struct {
	e    *env
	s    host.Session
	pool *pgxpool.Pool
	repo *repository.Store
	dir  string
	src  catalog.Source
}

func (e *env) history(keepDeleted *int) *history {
	e.t.Helper()
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		e.t.Fatal(err)
	}
	h := &history{e: e, s: s, pool: e.catalogOf(s.PC), dir: filepath.Join(e.t.TempDir(), "Documents")}
	if h.repo, err = repository.OpenWith(filepath.Join(e.host.Root(), s.PC.Name), repository.Options{Chunked: true}); err != nil {
		e.t.Fatal(err)
	}
	if err := os.MkdirAll(h.dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if h.src, err = e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "Documents", RootPath: h.dir, KeepDeleted: keepDeleted}); err != nil {
		e.t.Fatal(err)
	}
	return h
}

func (h *history) write(name, text string) {
	h.e.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, name), []byte(text), 0o644); err != nil {
		h.e.t.Fatal(err)
	}
}

func (h *history) backup() catalog.Point {
	h.e.t.Helper()
	p, err := backup.New(backup.Config{Catalog: catalog.NewStore(h.pool), Repository: h.repo}).Run(ctx, h.src.ID, backup.RunOptions{}, nil)
	if err != nil {
		h.e.t.Fatal(err)
	}
	return p
}

func (h *history) versions(name string) int {
	h.e.t.Helper()
	var n int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM node_versions v JOIN nodes n ON n.id = v.node_id WHERE n.name = $1`, name).Scan(&n); err != nil {
		h.e.t.Fatal(err)
	}
	return n
}

func (h *history) has(text string) bool {
	_, err := h.repo.Stat(repository.Hash(sha256.Sum256([]byte(text))))
	return err == nil
}

func TestALowerLimitOfAClientDeletesWhatItNoLongerKeeps(t *testing.T) {
	e := newEnv(t)
	h := e.history(nil)
	h.write("keep.txt", "kept")
	for _, text := range []string{"version one", "version two", "version three"} {
		h.write("a.txt", text)
		h.backup()
	}
	if n := h.versions("a.txt"); n != 3 {
		t.Fatalf("a.txt has %d versions, want 3", n)
	}

	two := 2
	if _, err := e.host.UpdateSource(ctx, h.s.Token, h.src.ID, host.SourceRequest{Name: "Documents", MaxVersions: &two}, true); !errors.Is(err, host.ErrLimitLowered) {
		t.Fatalf("a lower limit without its confirmation = %v, want ErrLimitLowered", err)
	}
	if _, err := e.host.UpdateSource(ctx, h.s.Token, h.src.ID, host.SourceRequest{Name: "Documents", MaxVersions: &two, ConfirmPrune: true}, true); err != nil {
		t.Fatal(err)
	}
	// The lower limit is applied in the background, right away; the audit event of the sweep is written last.
	audited := func() int {
		var n int
		if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'retention.prune' AND actor = 'scheduler'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	deadline := time.Now().Add(20 * time.Second)
	for h.versions("a.txt") != 2 || h.has("version one") || audited() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("after the limit of 2: a.txt has %d versions, the content of the oldest is there: %v, %d audit events",
				h.versions("a.txt"), h.has("version one"), audited())
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.host.Close()
	if !h.has("version two") || !h.has("version three") || !h.has("kept") {
		t.Fatal("the content of the version that went must be swept, and only that")
	}
	used, err := h.repo.Usage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.used(h.s.PC.Name); got != used {
		t.Fatalf("the space of the client = %d, want the space of its repository, %d", got, used)
	}
	var pruned int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'retention.prune' AND actor = 'scheduler'`).Scan(&pruned); err != nil || pruned < 2 {
		t.Fatalf("audit events of the maintenance = %d, %v; want the prune and the sweep", pruned, err)
	}
}

func TestTheMaintenanceExpiresDeletedFilesButNotWhileTheFolderBacksUp(t *testing.T) {
	e := newEnv(t)
	one := 1
	h := e.history(&one)
	h.write("gone.txt", "soon gone")
	h.write("stays.txt", "stays")
	h.backup()
	if err := os.Remove(filepath.Join(h.dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	h.backup()
	// The backup that found the file gone was three days ago.
	if _, err := h.pool.Exec(ctx, `UPDATE recovery_points SET captured_at = captured_at - interval '3 days', committed_at = committed_at - interval '3 days'`); err != nil {
		t.Fatal(err)
	}

	// While the computer backs the folder up, the maintenance leaves it alone.
	job, _, err := e.host.StartBackup(ctx, h.s.Token, h.src.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.host.Claim(ctx, h.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	if st := e.host.Maintain(ctx); st.Clients != 1 || st.Skipped != 2 || st.Versions != 0 {
		t.Fatalf("Maintain while the folder backs up = %+v; want the folder and the sweep skipped", st)
	}
	if n := h.versions("gone.txt"); n != 1 {
		t.Fatalf("gone.txt has %d versions; want its history kept while the folder backs up", n)
	}
	if err := e.host.Finish(ctx, h.s.Token, job.ID, host.Outcome{State: host.OutcomeCanceled}); err != nil {
		t.Fatal(err)
	}

	st := e.host.Maintain(ctx)
	if st.Folders != 1 || st.Versions != 1 || st.Objects == 0 || st.Failures != 0 {
		t.Fatalf("Maintain = %+v; want the deleted file expired and its content swept", st)
	}
	if n := h.versions("gone.txt"); n != 0 || h.has("soon gone") || !h.has("stays") {
		t.Fatalf("gone.txt has %d versions, its content there %v; want both gone, and stays.txt kept", n, h.has("soon gone"))
	}
	// A second pass finds nothing to do.
	if st := e.host.Maintain(ctx); st.Versions != 0 || st.Objects != 0 || st.Failures != 0 {
		t.Fatalf("a second Maintain = %+v", st)
	}
}
