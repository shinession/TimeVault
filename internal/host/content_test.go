package host_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"testing"

	"timevault/internal/chunk"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/host"
	"timevault/internal/repository"
)

func TestTheProtocolHasTheLimitsOfTheRepository(t *testing.T) {
	if clientapi.ChunkThreshold != repository.ChunkThreshold || clientapi.MaxPiece != chunk.Max || clientapi.MaxListBody != repository.MaxListBytes {
		t.Fatal("the limits of the content in internal/clientapi must be those of internal/repository and internal/chunk")
	}
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// claimed is a client of E100 that runs a backup job on host k.
func (e *env) claimed(k *host.Host) (client, int64) {
	e.t.Helper()
	c := e.client(k, "PC", "A")
	job, _, err := k.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := k.Claim(ctx, c.s.Token, job.ID); err != nil {
		e.t.Fatal(err)
	}
	return c, job.ID
}

func (e *env) used(name string) int64 {
	e.t.Helper()
	pc, err := e.reg.PC(ctx, name)
	if err != nil {
		e.t.Fatal(err)
	}
	return pc.UsedBytes
}

func TestTheHostStoresTheContentOfAClient(t *testing.T) {
	e := newEnv(t)
	c, job := e.claimed(e.host)
	tok := c.s.Token

	small := []byte("the content of a small file")
	sh := repository.Hash(sha256.Sum256(small))
	if mo, _, err := e.host.Missing(ctx, tok, job, []repository.Hash{sh}, nil); err != nil || len(mo) != 1 {
		t.Fatalf("Missing = %v, %v; want the object", mo, err)
	}
	if _, err := e.host.PutObject(ctx, tok, job, repository.Hash(sha256.Sum256([]byte("other"))), bytes.NewReader(small)); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("content that does not have its hash = %v, want ErrInvalid", err)
	}
	if created, err := e.host.PutObject(ctx, tok, job, sh, bytes.NewReader(small)); err != nil || !created {
		t.Fatalf("PutObject = %v, %v", created, err)
	}
	if created, err := e.host.PutObject(ctx, tok, job, sh, bytes.NewReader(small)); err != nil || created {
		t.Fatalf("the same object again = %v, %v; want it there already", created, err)
	}
	if got := e.used(c.s.PC.Name); got != int64(len(small)) {
		t.Fatalf("the space of the client = %d, want %d", got, len(small))
	}

	// A large file: its pieces, then its list.
	pieces := [][]byte{randomBytes(t, chunk.Max), randomBytes(t, chunk.Max), randomBytes(t, 1<<20)}
	whole := bytes.Join(pieces, nil)
	wh := repository.Hash(sha256.Sum256(whole))
	var list repository.List
	var refs []host.Piece
	for _, p := range pieces {
		h := repository.Hash(sha256.Sum256(p))
		list = append(list, repository.Piece{Hash: h, Size: uint32(len(p))})
		refs = append(refs, host.Piece{Hash: h, Size: int64(len(p))})
	}
	if _, err := e.host.PutList(ctx, tok, job, wh, bytes.NewReader(list.Encode())); !errors.Is(err, host.ErrMissing) {
		t.Fatalf("a list before its pieces = %v, want ErrMissing", err)
	}
	if _, mp, err := e.host.Missing(ctx, tok, job, nil, refs); err != nil || len(mp) != 3 {
		t.Fatalf("Missing pieces = %v, %v", mp, err)
	}
	for i, p := range pieces {
		if created, err := e.host.PutPiece(ctx, tok, job, refs[i].Hash, bytes.NewReader(p)); err != nil || !created {
			t.Fatalf("PutPiece %d = %v, %v", i, created, err)
		}
	}
	if created, err := e.host.PutList(ctx, tok, job, wh, bytes.NewReader(list.Encode())); err != nil || !created {
		t.Fatalf("PutList = %v, %v", created, err)
	}
	if sizes, err := e.host.Stat(ctx, tok, job, []repository.Hash{wh, sh, repository.Hash{1}}); err != nil || len(sizes) != 2 || sizes[wh] != int64(len(whole)) {
		t.Fatalf("Stat = %v, %v", sizes, err)
	}
	if err := e.host.Barrier(ctx, tok, job); err != nil {
		t.Fatal(err)
	}
	if health, _, err := e.host.ContentHealth(ctx, tok, job); err != nil || !health.OK || health.Path != "" {
		t.Fatalf("ContentHealth = %+v, %v", health, err)
	}

	// The computer reads its content back, also from the middle of a large file.
	f, size, err := e.host.Open(ctx, tok, wh)
	if err != nil || size != int64(len(whole)) {
		t.Fatalf("Open = %d, %v", size, err)
	}
	defer f.Close()
	if _, err := f.Seek(int64(chunk.Max)+5, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, whole[chunk.Max+5:]) {
		t.Fatalf("reading from the middle: %d bytes, %v", len(got), err)
	}
	if _, _, err := e.host.Open(ctx, tok, repository.Hash{2}); !errors.Is(err, host.ErrMissing) {
		t.Fatalf("Open of content that is not there = %v, want ErrMissing", err)
	}

	// The content is stored only for a job that runs.
	if err := e.host.Finish(ctx, tok, job, host.Outcome{State: host.OutcomeCanceled}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.PutObject(ctx, tok, job, sh, bytes.NewReader(small)); !errors.Is(err, host.ErrJobNotRunning) {
		t.Fatalf("an upload after the job ended = %v, want ErrJobNotRunning", err)
	}
}

func TestTheHostRefusesContentBeyondTheSpace(t *testing.T) {
	e := newEnv(t)
	c, job := e.claimed(e.host)
	tok := c.s.Token
	first := randomBytes(t, 1000)
	if _, err := e.host.PutObject(ctx, tok, job, repository.Hash(sha256.Sum256(first)), bytes.NewReader(first)); err != nil {
		t.Fatal(err)
	}
	// The limit of the account, for all of its computers together.
	if _, err := e.reg.AllowAccount(ctx, "E100", "", 1500, "admin"); err != nil {
		t.Fatal(err)
	}
	second := randomBytes(t, 1000)
	if _, err := e.host.PutObject(ctx, tok, job, repository.Hash(sha256.Sum256(second)), bytes.NewReader(second)); !errors.Is(err, host.ErrQuota) {
		t.Fatalf("content beyond the limit = %v, want ErrQuota", err)
	}
	// What is there already costs nothing.
	if created, err := e.host.PutObject(ctx, tok, job, repository.Hash(sha256.Sum256(first)), bytes.NewReader(first)); err != nil || created {
		t.Fatalf("content that is there already = %v, %v", created, err)
	}
	if health, _, err := e.host.ContentHealth(ctx, tok, job); err != nil || !health.OK {
		t.Fatalf("ContentHealth with 500 bytes left = %+v, %v; want OK", health, err)
	}
	if _, err := e.reg.AllowAccount(ctx, "E100", "", 1000, "admin"); err != nil {
		t.Fatal(err)
	}
	if health, _, err := e.host.ContentHealth(ctx, tok, job); err != nil || health.OK || health.Detail == "" {
		t.Fatalf("ContentHealth of a full account = %+v, %v; want not OK, with why", health, err)
	}
	if err := e.host.Finish(ctx, tok, job, host.Outcome{State: host.OutcomeCanceled}); err != nil {
		t.Fatal(err)
	}

	// A disk that would keep less than its free space.
	if _, err := e.reg.AllowAccount(ctx, "E100", "", cluster.DefaultQuota, "admin"); err != nil {
		t.Fatal(err)
	}
	full, err := host.New(host.Options{Registry: e.reg, Name: "alpha", URL: e.url, Root: e.host.Root(), MinFree: 1 << 62})
	if err != nil {
		t.Fatal(err)
	}
	defer full.Close()
	job2, _, err := full.StartBackup(ctx, tok, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := full.Claim(ctx, tok, job2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := full.PutObject(ctx, tok, job2.ID, repository.Hash(sha256.Sum256(second)), bytes.NewReader(second)); !errors.Is(err, host.ErrNoSpace) {
		t.Fatalf("content on a full disk = %v, want ErrNoSpace", err)
	}
}

func TestTheContentOfAClientWithItsOwnFolderIsNotTakenByTheHost(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	if _, err := e.host.Setup(ctx, c.s.Token, cluster.StorageFolder, `\\nas\ann`); err != nil {
		t.Fatal(err)
	}
	job, _, err := e.host.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.host.Claim(ctx, c.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	data := []byte("x")
	if _, err := e.host.PutObject(ctx, c.s.Token, job.ID, repository.Hash(sha256.Sum256(data)), bytes.NewReader(data)); !errors.Is(err, host.ErrNotOnHost) {
		t.Fatalf("an upload of a client with its own folder = %v, want ErrNotOnHost", err)
	}
}
