package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/client"
	"timevault/internal/clientapi"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/repository"
)

// computer is a client of userID as the program on the computer will be: its connection to the host, a folder of the
// computer that it backs up, and the content of its backups in its own shared folder (here a folder of the test), so that
// the host keeps its catalog only.
type computer struct {
	h      *hostHarness
	conn   *client.Conn
	dir    string
	source int64
	repo   *repository.Store
	pool   *pgxpool.Pool
}

func newComputer(t *testing.T, h *hostHarness) *computer {
	t.Helper()
	in := h.signInClient("PC")
	c := &computer{h: h, conn: &client.Conn{Base: h.srv.URL, Token: in.Token}, dir: filepath.Join(t.TempDir(), "Documents")}
	ctx := context.Background()
	if err := c.conn.Call(ctx, clientapi.OpSetup, clientapi.SetupRequest{Storage: clientapi.StorageFolder, StoragePath: `\\nas\backup\alice`}, nil); err != nil {
		t.Fatal(err)
	}
	var err error
	if c.repo, err = repository.OpenWith(filepath.Join(t.TempDir(), "nas"), repository.Options{Chunked: true}); err != nil {
		t.Fatal(err)
	}
	c.write(t, "a.txt", "alpha")
	c.write(t, "docs/b.txt", "bravo")
	c.write(t, "docs/deep/c.txt", "charlie")
	var src clientapi.Source
	if err := c.conn.Call(ctx, clientapi.OpSourceAdd, clientapi.SourceRequest{Name: "Documents", RootPath: c.dir}, &src); err != nil {
		t.Fatal(err)
	}
	c.source = src.ID
	if c.pool, err = db.Connect(ctx, os.Getenv(dbtest.EnvURL), db.Options{MaxConns: 2, SearchPath: "tv_pc_pc_" + h.tag}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.pool.Close)
	return c
}

func (c *computer) write(t *testing.T, rel, text string) {
	t.Helper()
	p := filepath.Join(c.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// backup runs a backup as the program on the computer will: start, claim, the engine against the catalog of the host,
// and finish with what the engine said.
func (c *computer) backup(t *testing.T, scheduled bool) (catalog.Point, error) {
	t.Helper()
	ctx := context.Background()
	var started clientapi.JobStartAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: c.source, Scheduled: scheduled}, &started); err != nil {
		t.Fatal(err)
	}
	var claim clientapi.JobClaimAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, &claim); err != nil {
		t.Fatal(err)
	}
	eng := backup.New(backup.Config{Catalog: client.NewCatalog(c.conn, claim.Job.ID, claim.Source.ID), Repository: c.repo, Protected: []string{c.repo.Root()}})
	rep := client.NewJobReporter(c.conn, claim.Job.ID, 0)
	p, runErr := eng.Run(ctx, claim.Source.ID, backup.RunOptions{SkipUnchanged: claim.Job.Scheduled}, rep)
	if err := rep.Flush(ctx); err != nil {
		t.Fatalf("the last report: %v", err)
	}
	finish := clientapi.JobFinishRequest{ID: claim.Job.ID, State: clientapi.JobSucceeded, PointID: p.ID}
	switch {
	case errors.Is(runErr, backup.ErrUnchanged):
		finish = clientapi.JobFinishRequest{ID: claim.Job.ID, State: clientapi.JobUnchanged}
	case runErr != nil:
		finish = clientapi.JobFinishRequest{ID: claim.Job.ID, State: clientapi.JobFailed, Error: runErr.Error()}
	}
	if err := c.conn.Call(ctx, clientapi.OpJobFinish, finish, nil); err != nil {
		t.Fatalf("jobs/finish: %v", err)
	}
	return p, runErr
}

func (c *computer) resolve(t *testing.T, seq int, rel string) (catalog.Entry, error) {
	t.Helper()
	return catalog.NewStore(c.pool).ResolveAt(context.Background(), c.source, seq, rel)
}

func TestTheEngineOfAComputerBacksUpThroughTheCatalogOfItsHost(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h)
	ctx := context.Background()

	first, err := c.backup(t, false)
	if err != nil {
		t.Fatalf("the first backup: %v", err)
	}
	if first.State != catalog.StateCommitted || first.Seq != 1 || first.FileCount != 3 || first.DirCount != 2 || first.AddedCount != 5 || first.TotalBytes != int64(len("alpha")+len("bravo")+len("charlie")) {
		t.Fatalf("the first recovery point = %+v", first)
	}
	b, err := c.resolve(t, 1, "docs/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	h1, _ := repository.HashFromBytes(b.SHA256)
	if _, err := c.repo.Stat(h1); err != nil {
		t.Fatalf("the content of docs/b.txt is not in the shared folder of the computer: %v", err)
	}

	// The second backup records what changed: a file modified, one deleted, one added.
	c.write(t, "a.txt", "alpha, second")
	if err := os.RemoveAll(filepath.Join(c.dir, "docs", "deep")); err != nil {
		t.Fatal(err)
	}
	c.write(t, "new.txt", "november")
	second, err := c.backup(t, false)
	if err != nil {
		t.Fatalf("the second backup: %v", err)
	}
	// Added counts files and folders; the folder docs may count as modified too.
	if second.Seq != 2 || second.ModifiedCount < 1 || second.AddedCount != 1 || second.DeletedCount != 2 || second.FileCount != 3 || second.DirCount != 1 {
		t.Fatalf("the second recovery point = %+v", second)
	}
	if _, err := c.resolve(t, 2, "docs/deep/c.txt"); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("the deleted file at the second point: %v, want it gone", err)
	}
	if _, err := c.resolve(t, 1, "docs/deep/c.txt"); err != nil {
		t.Fatalf("the deleted file at the first point: %v, want it kept", err)
	}

	// A scheduled backup that finds nothing new records nothing, and its job is forgotten.
	if _, err := c.backup(t, true); !errors.Is(err, backup.ErrUnchanged) {
		t.Fatalf("a scheduled backup without changes = %v, want ErrUnchanged", err)
	}
	var points, jobsLeft int
	if err := c.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM recovery_points), (SELECT count(*) FROM jobs)`).Scan(&points, &jobsLeft); err != nil || points != 2 || jobsLeft != 2 {
		t.Fatalf("recovery points %d and jobs %d, %v; want 2 and 2", points, jobsLeft, err)
	}
	// What the computer reported is in the log of its jobs, and the backups are in its audit trail.
	var events, finished int
	if err := c.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM job_events), (SELECT count(*) FROM audit_events WHERE action = 'backup.finish' AND result = 'ok')`).Scan(&events, &finished); err != nil ||
		events == 0 || finished != 2 {
		t.Fatalf("job events %d and finished backups %d, %v", events, finished, err)
	}
}

func TestTheCatalogOfAComputerOnlyAnswersForTheJobItRuns(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h)
	ctx := context.Background()
	if _, err := c.backup(t, false); err != nil {
		t.Fatal(err)
	}

	// Without a running job the catalog does not answer.
	var e clientapi.Error
	if status := h.call(clientapi.OpCatalogSource, clientapi.CatalogRequest{Job: 1}, c.conn.Token, &e); status != http.StatusConflict || e.Key != clientapi.ErrJobNotRunning {
		t.Fatalf("catalog/source without a job = %d %+v", status, e)
	}

	var started clientapi.JobStartAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: c.source}, &started); err != nil {
		t.Fatal(err)
	}
	if err := c.conn.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, nil); err != nil {
		t.Fatal(err)
	}
	job := started.Job.ID
	var begin clientapi.CatalogBeginAnswer
	if err := c.conn.Call(ctx, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job}, &begin); err != nil {
		t.Fatal(err)
	}
	var root clientapi.CatalogRootAnswer
	if err := c.conn.Call(ctx, clientapi.OpCatalogRoot, clientapi.CatalogRequest{Job: job}, &root); err != nil {
		t.Fatal(err)
	}
	var children map[string]catalog.Entry
	if err := c.conn.Call(ctx, clientapi.OpCatalogChildren, clientapi.CatalogRequest{Job: job, Parent: root.Node, Seq: begin.PrevSeq}, &children); err != nil || len(children) != 2 {
		t.Fatalf("catalog/children = %v, %v; want a.txt and docs", children, err)
	}
	a := children["a.txt"]
	sha := make([]byte, 32)
	refused := map[string]clientapi.CatalogRequest{
		"a second begin":                   {Job: job},
		"another point":                    {Job: job, PointID: begin.Point.ID + 1, PrevSeq: begin.PrevSeq, Parent: root.Node},
		"another previous point":           {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq + 1, Parent: root.Node},
		"a node that is not of the folder": {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq, Parent: root.Node + 100000},
		"a version that is not below the folder": {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq, Parent: children["docs"].NodeID,
			Changes: []catalog.Change{{Kind: catalog.ChangeDelete, Name: "a.txt", NodeID: a.NodeID, VersionID: a.VersionID}}},
		"an added name that is there": {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq, Parent: root.Node,
			Changes: []catalog.Change{{Kind: catalog.ChangeAdd, Name: "a.txt", State: catalog.VersionOK, SHA256: sha}}},
		"a file without its SHA-256": {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq, Parent: root.Node,
			Changes: []catalog.Change{{Kind: catalog.ChangeAdd, Name: "x.txt", State: catalog.VersionOK}}},
		"a name that is not one": {Job: job, PointID: begin.Point.ID, PrevSeq: begin.PrevSeq, Parent: root.Node,
			Changes: []catalog.Change{{Kind: catalog.ChangeAdd, Name: "..", IsDir: true, State: catalog.VersionOK}}},
	}
	for what, req := range refused {
		op := clientapi.OpCatalogApply
		if what == "a second begin" {
			op = clientapi.OpCatalogBegin
		}
		e = clientapi.Error{}
		if status := h.call(op, req, c.conn.Token, &e); status != http.StatusBadRequest || e.Key != clientapi.ErrInvalidRequest {
			t.Errorf("%s = %d %+v, want 400 invalid_request", what, status, e)
		}
	}
	if status := h.call(clientapi.OpCatalogPoint, clientapi.CatalogRequest{Job: job, PointID: begin.Point.ID + 100000}, c.conn.Token, &e); status != http.StatusNotFound || e.Key != clientapi.ErrNotFound {
		t.Fatalf("catalog/point of no point = %d %+v", status, e)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpCatalogCommit, clientapi.CatalogRequest{Job: job, PointID: begin.Point.ID, Stats: &catalog.Stats{}, Manifest: []byte("short")}, c.conn.Token, &e); status != http.StatusBadRequest {
		t.Fatalf("a commit with a manifest that is no SHA-256 = %d %+v", status, e)
	}
	// A backup that did not commit cannot say it succeeded; failing it removes its point.
	e = clientapi.Error{}
	if status := h.call(clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: job, State: clientapi.JobSucceeded, PointID: begin.Point.ID}, c.conn.Token, &e); status != http.StatusBadRequest {
		t.Fatalf("a success without a commit = %d %+v", status, e)
	}
	if err := c.conn.Call(ctx, clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: job, State: clientapi.JobFailed, Error: "stopped by the test"}, nil); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := c.pool.QueryRow(ctx, `SELECT state FROM recovery_points WHERE id = $1`, begin.Point.ID).Scan(&state); err != nil || state != catalog.StateFailed {
		t.Fatalf("the point of the failed job is %q, %v", state, err)
	}

	// The calls of the catalog carry a folder at a time, beyond the 1 MiB of the other calls: this one is read (and then
	// refused because the job ended), while a call of another kind of that size is not read at all.
	big := clientapi.CatalogRequest{Job: job, PointID: begin.Point.ID, Parent: root.Node, Changes: make([]catalog.Change, clientapi.MaxApplyChanges)}
	for i := range big.Changes {
		big.Changes[i] = catalog.Change{Kind: catalog.ChangeAdd, Name: fmt.Sprintf("a-file-with-a-long-name-%05d.txt", i), State: catalog.VersionOK, SHA256: sha, Size: 1}
	}
	if raw, _ := json.Marshal(big); len(raw) < 1<<20 {
		t.Fatalf("the big call has %d bytes, want more than 1 MiB", len(raw))
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpCatalogApply, big, c.conn.Token, &e); status != http.StatusConflict || e.Key != clientapi.ErrJobNotRunning {
		t.Fatalf("a call of the catalog above 1 MiB = %d %+v, want it read", status, e)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{Version: strings.Repeat("x", 2<<20)}, c.conn.Token, &e); status != http.StatusBadRequest || e.Key != clientapi.ErrInvalidRequest {
		t.Fatalf("a sync above 1 MiB = %d %+v, want it refused unread", status, e)
	}
}
