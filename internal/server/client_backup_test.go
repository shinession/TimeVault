package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/client"
	"timevault/internal/clientapi"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/host"
	"timevault/internal/repository"
	"timevault/internal/restore"
)

// computer is a client of userID as the program on the computer will be: its connection to the host and a folder of the
// computer that it backs up. With repo the content of its backups is in its own shared folder (here a folder of the test),
// so that the host keeps its catalog only; without, the content goes to the host (client.Repository).
type computer struct {
	h      *hostHarness
	conn   *client.Conn
	name   string
	dir    string
	source int64
	repo   *repository.Store
	pool   *pgxpool.Pool
}

func newComputer(t *testing.T, h *hostHarness, ownFolder bool) *computer {
	t.Helper()
	in := h.signInClient("PC")
	c := &computer{h: h, conn: &client.Conn{Base: h.srv.URL, Token: in.Token}, name: in.Client, dir: filepath.Join(t.TempDir(), "Documents")}
	ctx := context.Background()
	var err error
	if ownFolder {
		if err := c.conn.Call(ctx, clientapi.OpSetup, clientapi.SetupRequest{Storage: clientapi.StorageFolder, StoragePath: `\\nas\backup\alice`}, nil); err != nil {
			t.Fatal(err)
		}
		if c.repo, err = repository.OpenWith(filepath.Join(t.TempDir(), "nas"), repository.Options{Chunked: true}); err != nil {
			t.Fatal(err)
		}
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
	// A claim is busy while the host sweeps the repository, for example after a limit was lowered: the program asks again with
	// its next sync.
	var claim clientapi.JobClaimAnswer
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		err := c.conn.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, &claim)
		if err == nil {
			break
		}
		var api *client.APIError
		if !errors.As(err, &api) || api.Key != clientapi.ErrBusy || time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	var repo backup.Repository = client.NewRepository(ctx, c.conn, claim.Job.ID)
	var protected []string
	if c.repo != nil {
		repo, protected = c.repo, []string{c.repo.Root()}
	}
	eng := backup.New(backup.Config{Catalog: client.NewCatalog(c.conn, claim.Job.ID, claim.Source.ID), Repository: repo, Protected: protected})
	rep := client.NewJobReporter(ctx, c.conn, claim.Job.ID, 0)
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
	c := newComputer(t, h, true)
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
	c := newComputer(t, h, true)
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

func TestTheEngineOfAComputerStoresItsContentOnTheHost(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	ctx := context.Background()
	video := make([]byte, 9<<20)
	if _, err := rand.Read(video); err != nil {
		t.Fatal(err)
	}
	c.write(t, "video.bin", string(video))

	first, err := c.backup(t, false)
	if err != nil {
		t.Fatalf("the first backup: %v", err)
	}
	if first.FileCount != 4 || first.NewObjectCount != 4 {
		t.Fatalf("the first recovery point = %+v", first)
	}
	// The content is in the repository of the client on the host: the large file in pieces.
	stored, err := repository.Open(filepath.Join(h.host.Root(), c.name))
	if err != nil {
		t.Fatal(err)
	}
	v1 := repository.Hash(sha256.Sum256(video))
	if size, err := stored.Check(v1); err != nil || size != int64(len(video)) {
		t.Fatalf("the large file on the host = %d, %v", size, err)
	}
	if _, err := stored.ReadList(v1); err != nil {
		t.Fatalf("the large file is not stored in pieces: %v", err)
	}
	pc, err := h.reg.PC(ctx, c.name)
	if err != nil || pc.UsedBytes < int64(len(video)) {
		t.Fatalf("the space of the client = %d, %v; want at least the large file", pc.UsedBytes, err)
	}

	// A few bytes in the middle of the large file change: only the pieces around them are sent.
	copy(video[5<<20:], "a few new bytes")
	c.write(t, "video.bin", string(video))
	second, err := c.backup(t, false)
	if err != nil {
		t.Fatalf("the second backup: %v", err)
	}
	if second.ModifiedCount != 1 || second.NewObjectBytes == 0 || second.NewObjectBytes > 6<<20 {
		t.Fatalf("the second recovery point = %+v; want only the changed pieces sent", second)
	}

	// The computer reads its content back for a restore, also from the middle (a restore that goes on where it broke).
	v2 := repository.Hash(sha256.Sum256(video))
	rd, err := c.conn.Download(ctx, v2, 5<<20)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rd)
	rd.Close()
	if err != nil || !bytes.Equal(got, video[5<<20:]) {
		t.Fatalf("the download from the middle: %d bytes, %v", len(got), err)
	}
	var e clientapi.Error
	if status := h.call(clientapi.OpContentDownload, clientapi.ContentDownloadRequest{Hash: repository.Hash{9}.String()}, c.conn.Token, &e); status != http.StatusNotFound || e.Key != clientapi.ErrMissing {
		t.Fatalf("the download of content that is not there = %d %+v", status, e)
	}

	// Beyond the limit of the account the backup fails, and says why. The limit is set from the space used now: the second
	// backup added pieces of random sizes.
	if pc, err = h.reg.PC(ctx, c.name); err != nil {
		t.Fatal(err)
	}
	if _, err := h.reg.AllowAccount(ctx, userID, "", pc.UsedBytes+(2<<20), "test"); err != nil {
		t.Fatal(err)
	}
	more := make([]byte, 3<<20)
	if _, err := rand.Read(more); err != nil {
		t.Fatal(err)
	}
	c.write(t, "more.bin", string(more))
	_, err = c.backup(t, false)
	var api *client.APIError
	if !errors.As(err, &api) || api.Status != http.StatusInsufficientStorage || api.Key != clientapi.ErrQuota {
		t.Fatalf("a backup beyond the limit = %v, want 507 quota", err)
	}
	var state, reason string
	if err := c.pool.QueryRow(ctx, `SELECT state, error FROM jobs ORDER BY id DESC LIMIT 1`).Scan(&state, &reason); err != nil || state != "failed" || !strings.Contains(reason, "quota") {
		t.Fatalf("the job of that backup = %s %q, %v", state, reason, err)
	}
}

func TestTheHostDeletesTheOldVersionsAfterABackupOfAComputer(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	ctx := context.Background()
	one := 1
	keepOne := clientapi.SourceUpdateRequest{ID: c.source, SourceRequest: clientapi.SourceRequest{Name: "Documents", RootPath: c.dir, MaxVersions: &one}, Enabled: true}
	var e clientapi.Error
	if status := h.call(clientapi.OpSourceUpdate, keepOne, c.conn.Token, &e); status != http.StatusConflict || e.Key != clientapi.ErrLimitLowered {
		t.Fatalf("a limit on a folder that had none, unconfirmed = %d %+v", status, e)
	}
	keepOne.ConfirmPrune = true
	if err := c.conn.Call(ctx, clientapi.OpSourceUpdate, keepOne, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.backup(t, false); err != nil {
		t.Fatal(err)
	}
	c.write(t, "a.txt", "alpha, second")
	if _, err := c.backup(t, false); err != nil {
		t.Fatal(err)
	}

	var versions int
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM node_versions v JOIN nodes n ON n.id = v.node_id WHERE n.name = 'a.txt'`).Scan(&versions); err != nil || versions != 1 {
		t.Fatalf("a.txt has %d versions after its backup, %v; want the limit of 1", versions, err)
	}
	stored, err := repository.Open(filepath.Join(h.host.Root(), c.name))
	if err != nil {
		t.Fatal(err)
	}
	old := repository.Hash(sha256.Sum256([]byte("alpha")))
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := stored.Stat(old); errors.Is(err, repository.ErrMissing) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the content of the version that went is still on the host")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := stored.Stat(repository.Hash(sha256.Sum256([]byte("alpha, second")))); err != nil {
		t.Fatalf("the content of the version that stays: %v", err)
	}
}

func TestAComputerRestoresFromItsHost(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	ctx := context.Background()
	video := make([]byte, 9<<20)
	if _, err := rand.Read(video); err != nil {
		t.Fatal(err)
	}
	c.write(t, "video.bin", string(video))
	p, err := c.backup(t, false)
	if err != nil {
		t.Fatal(err)
	}

	req := restore.Request{SourceID: c.source, PointID: p.ID, Paths: []string{"a.txt", "video.bin", "docs"}, DestName: "r1", Policy: restore.PolicySkip}
	pc, err := h.reg.PC(ctx, c.name)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.host.PreviewRestore(ctx, pc, userID, req); !errors.Is(err, host.ErrNoRestoreFolder) {
		t.Fatalf("a restore before the computer said where restores go = %v", err)
	}
	restores := filepath.Join(t.TempDir(), "Restores")
	if err := c.conn.Call(ctx, clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0", RestoreRoot: restores}, nil); err != nil {
		t.Fatal(err)
	}
	if pc, err = h.reg.PC(ctx, c.name); err != nil {
		t.Fatal(err)
	}
	// The pages plan the restore from the catalog alone, and queue it.
	plan, token, err := h.host.PreviewRestore(ctx, pc, userID, req)
	if err != nil || plan.Totals.Files != 4 || plan.DestDir != filepath.Join(restores, "r1") {
		t.Fatalf("PreviewRestore = %+v, %v", plan.Totals, err)
	}
	if _, err := h.host.StartRestore(ctx, pc, userID, req, token+"x", false); err == nil {
		t.Fatal("a restore with a wrong confirmation was queued")
	}
	job, err := h.host.StartRestore(ctx, pc, userID, req, token, false)
	if err != nil {
		t.Fatal(err)
	}

	// The computer learns of it, claims it and runs it.
	var sync clientapi.SyncAnswer
	if err := c.conn.Call(ctx, clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0"}, &sync); err != nil || len(sync.Jobs) != 1 ||
		sync.Jobs[0].Kind != clientapi.KindRestore || sync.Jobs[0].Restore == nil || sync.Jobs[0].Restore.DestName != "r1" {
		t.Fatalf("sync = %+v, %v; want the restore", sync, err)
	}
	var claim clientapi.JobClaimAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: job.ID}, &claim); err != nil {
		t.Fatal(err)
	}
	m, err := client.NewRestorer(c.conn, claim.Job.ID, claim.Source.ID, client.NewRepository(ctx, c.conn, claim.Job.ID), restores, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := client.NewJobReporter(ctx, c.conn, claim.Job.ID, 0)
	res, err := m.Execute(ctx, claim.Job.ID, *claim.Job.Restore, rep.Restore())
	if err != nil {
		t.Fatalf("the restore on the computer: %v", err)
	}
	if err := rep.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.conn.Call(ctx, clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: job.ID, State: clientapi.JobSucceeded, Restore: &res}, nil); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"a.txt": "alpha", "docs/b.txt": "bravo", "docs/deep/c.txt": "charlie", "video.bin": string(video)} {
		got, err := os.ReadFile(filepath.Join(restores, "r1", filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("the restored %s: %d bytes, %v", rel, len(got), err)
		}
	}
	var state string
	var items, finished int
	if err := c.pool.QueryRow(ctx, `SELECT (SELECT state FROM jobs WHERE id = $1), (SELECT count(*) FROM restore_items WHERE job_id = $1),
		(SELECT count(*) FROM audit_events WHERE action = 'restore.finish' AND result = 'ok')`, job.ID).Scan(&state, &items, &finished); err != nil ||
		state != "succeeded" || items < 4 || finished != 1 {
		t.Fatalf("the restore job is %s with %d items and %d audit events, %v", state, items, finished, err)
	}

	// A restore that replaces files has to say so.
	over := req
	over.Policy, over.DestName = restore.PolicyOverwrite, "r2"
	if _, token, err = h.host.PreviewRestore(ctx, pc, userID, over); err != nil {
		t.Fatal(err)
	}
	if _, err := h.host.StartRestore(ctx, pc, userID, over, token, false); !errors.Is(err, restore.ErrNotConfirmed) {
		t.Fatalf("an overwriting restore without confirmation = %v", err)
	}
}
