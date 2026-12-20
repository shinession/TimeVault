package host_test

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/host"
	"timevault/internal/jobs"
	"timevault/internal/repository"
	"timevault/internal/restore"
)

// clocked is a host of the test with a clock that the test moves on.
func (e *env) clocked() (*host.Host, *clock) {
	e.t.Helper()
	clk := &clock{now: time.Now()}
	k, err := host.New(host.Options{Registry: e.reg, Name: "alpha", URL: e.url, Root: e.host.Root(), Now: clk.Now})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(k.Close)
	return k, clk
}

func (c client) start(t *testing.T, k *host.Host) jobs.Job {
	t.Helper()
	job, _, err := k.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

// A claim whose answer was lost is sent again with the same name and gets the same job; another claim is refused.
func TestAClaimThatIsSentAgainGetsItsJob(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	job := c.start(t, e.host)
	for i := 0; i < 2; i++ {
		got, src, err := e.host.ClaimCall(ctx, c.s.Token, job.ID, "call-1")
		if err != nil || got.ID != job.ID || src.ID != c.docs.ID {
			t.Fatalf("claim %d = %+v, %+v, %v", i+1, got, src, err)
		}
	}
	if _, _, err := e.host.ClaimCall(ctx, c.s.Token, job.ID, "call-2"); !errors.Is(err, host.ErrBusy) {
		t.Fatalf("another claim = %v, want ErrBusy", err)
	}
	if _, _, err := e.host.Claim(ctx, c.s.Token, job.ID); !errors.Is(err, host.ErrBusy) {
		t.Fatalf("a claim without a name = %v, want ErrBusy", err)
	}
}

// A call that writes the catalog is done once, however often it is sent.
func TestAWriteOfTheCatalogThatIsSentAgainIsDoneOnce(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	job := c.start(t, e.host)
	if _, _, err := e.host.Claim(ctx, c.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	call := func(op string, req clientapi.CatalogRequest) any {
		t.Helper()
		req.Job = job.ID
		first, err := e.host.Catalog(ctx, c.s.Token, op, req)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		again, err := e.host.Catalog(ctx, c.s.Token, op, req)
		if err != nil {
			t.Fatalf("%s sent again: %v", op, err)
		}
		_ = again
		return first
	}
	begin := call(clientapi.OpCatalogBegin, clientapi.CatalogRequest{Call: "1"}).(clientapi.CatalogBeginAnswer)
	root := call(clientapi.OpCatalogRoot, clientapi.CatalogRequest{}).(clientapi.CatalogRootAnswer)
	sum := sha256.Sum256([]byte("alpha"))
	call(clientapi.OpCatalogApply, clientapi.CatalogRequest{Call: "2", PointID: begin.Point.ID, Parent: root.Node,
		Changes: []catalog.Change{{Kind: catalog.ChangeAdd, Name: "a.txt", State: catalog.VersionOK, Size: 5, SHA256: sum[:]}},
		Objects: []catalog.ObjectRef{{SHA256: sum[:], Size: 5}}})
	call(clientapi.OpCatalogCommit, clientapi.CatalogRequest{Call: "3", PointID: begin.Point.ID, Stats: &catalog.Stats{FileCount: 1, TotalBytes: 5}, Manifest: sum[:]})
	var versions, points int
	if err := c.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM node_versions WHERE NOT is_dir), (SELECT count(*) FROM recovery_points WHERE state = 'committed')`).
		Scan(&versions, &points); err != nil || versions != 1 || points != 1 {
		t.Fatalf("%d versions and %d recovery points, %v; want one of each", versions, points, err)
	}
	// Without a name, or with another one, it is a second write.
	if _, err := e.host.Catalog(ctx, c.s.Token, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job.ID, Call: "4"}); err != nil {
		t.Fatalf("a new recovery point after the commit: %v", err)
	}
	if _, err := e.host.Catalog(ctx, c.s.Token, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job.ID}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a begin without a name while a point is built = %v, want ErrInvalid", err)
	}
}

// A notebook may sleep for a while; a computer that starts again says that it runs nothing, and its job is ended at once; a
// job canceled on the pages does not wait for a computer that is silent.
func TestAJobOfAComputerThatIsGone(t *testing.T) {
	e := newEnv(t)
	k, clk := e.clocked()
	c := e.client(k, "PC", "A")
	claim := func() (jobs.Job, int64) {
		t.Helper()
		job := c.start(t, k)
		if _, _, err := k.Claim(ctx, c.s.Token, job.ID); err != nil {
			t.Fatal(err)
		}
		return job, c.building(t)
	}
	sync := func(idle bool) {
		t.Helper()
		if _, _, err := k.Sync(ctx, c.s.Token, host.Presence{Version: "1.5.1", Idle: idle}); err != nil {
			t.Fatal(err)
		}
	}
	job, _ := claim()
	clk.add(20 * time.Minute)
	if n := k.CheckReports(ctx); n != 0 {
		t.Fatal("the job of a notebook that slept for 20 minutes was ended")
	}
	sync(false)
	if got := c.job(t, job.ID); got.State != jobs.StateRunning {
		t.Fatalf("the job after a sync that does not say idle = %s", got.State)
	}
	if _, err := k.Report(ctx, c.s.Token, job.ID, host.Report{Phase: "scanning"}); err != nil {
		t.Fatal(err)
	}
	sync(true) // heard of a moment ago
	if got := c.job(t, job.ID); got.State != jobs.StateRunning {
		t.Fatalf("a job that was just reported = %s after a sync", got.State)
	}
	clk.add(2 * time.Minute)
	sync(true)
	if got := c.job(t, job.ID); got.State != jobs.StateFailed || !strings.Contains(got.Error, "ended while the job ran") {
		t.Fatalf("the job that the computer does not run any more = %+v", got)
	}

	job, point := claim()
	clk.add(2 * time.Minute)
	if ok, err := k.CancelJob(ctx, c.s.PC, "E100", job.ID); err != nil || !ok {
		t.Fatalf("CancelJob = %v, %v", ok, err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateCanceled {
		t.Fatalf("the canceled job of a silent computer = %+v", got)
	}
	if state := c.pointState(t, point); state != catalog.StateAborted || !c.lockFree(t) {
		t.Fatalf("its point is %s, the lock is free: %v", state, c.lockFree(t))
	}
}

// A folder that a take-over switched off is not backed up, but its files can be restored: that is what a take-over is for.
func TestARestoreFromAFolderThatIsOff(t *testing.T) {
	e := newEnv(t)
	h := e.history(nil)
	h.write("a.txt", "alpha")
	p := h.backup()
	moved, err := e.signIn("E100", "NEW", "B", h.s.PC.Name)
	if err != nil || !moved.TookOver {
		t.Fatalf("take-over = %+v, %v", moved, err)
	}
	pc, _, err := e.host.Sync(ctx, moved.Token, host.Presence{Version: "1.5.1", RestoreRoot: `C:\Restores`})
	if err != nil {
		t.Fatal(err)
	}
	req := restore.Request{SourceID: h.src.ID, PointID: p.ID, Paths: []string{"a.txt"}, DestName: "old", Policy: restore.PolicySkip}
	_, token, err := e.host.PreviewRestore(ctx, pc, "E100", req)
	if err != nil {
		t.Fatal(err)
	}
	job, err := e.host.StartRestore(ctx, pc, "E100", req, token, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, src, err := e.host.Claim(ctx, moved.Token, job.ID); err != nil || src.Enabled {
		t.Fatalf("claiming the restore = %+v, %v", src, err)
	}

	// The outcomes of its items are recorded once, however often they are sent.
	items := []restore.StoredItem{{Rel: "a.txt", Action: "create", Status: "ok", Bytes: 5}}
	for _, call := range []string{"one", "one", "two"} {
		if err := e.host.RestoreItems(ctx, moved.Token, job.ID, items, call); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM restore_items WHERE job_id = $1`, job.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d outcomes, %v; want 2", n, err)
	}
}

// While a computer runs a long job it does not sync; its reports and its listening show that it is there. The maintenance
// says nothing about that, and leaves what the computer said about itself.
func TestAComputerIsOnlineWhenItIsThere(t *testing.T) {
	e := newEnv(t)
	k, clk := e.clocked()
	c := e.client(k, "PC", "A")
	if _, _, err := k.Sync(ctx, c.s.Token, host.Presence{Version: "1.5.1", RestoreRoot: `C:\Restores`}); err != nil {
		t.Fatal(err)
	}
	age := func() {
		t.Helper()
		if err := e.setSeen(c.s.PC.Name, time.Hour); err != nil {
			t.Fatal(err)
		}
		clk.add(time.Minute)
	}
	state := func() cluster.PC {
		t.Helper()
		pc, err := e.reg.PC(ctx, c.s.PC.Name)
		if err != nil {
			t.Fatal(err)
		}
		return pc
	}
	job := c.start(t, k)
	if _, _, err := k.Claim(ctx, c.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	age()
	if _, err := k.Report(ctx, c.s.Token, job.ID, host.Report{Phase: "scanning"}); err != nil {
		t.Fatal(err)
	}
	if pc := state(); pc.State() != cluster.StateOnline {
		t.Fatalf("a computer that reports its job is %s", pc.State())
	}
	if err := k.Finish(ctx, c.s.Token, job.ID, host.Outcome{State: host.OutcomeCanceled}); err != nil {
		t.Fatal(err)
	}
	age()
	if _, err := k.Listen(ctx, c.s.Token, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if pc := state(); pc.State() != cluster.StateOnline {
		t.Fatalf("a computer that listens is %s", pc.State())
	}

	age()
	if st := k.Maintain(ctx); st.Clients != 1 || st.Failures != 0 {
		t.Fatalf("Maintain = %+v", st)
	}
	pc := state()
	if pc.State() != cluster.StateOffline || pc.RestoreRoot != `C:\Restores` || pc.RepositoryID == "" || pc.Version != "1.5.1" {
		t.Fatalf("after the maintenance the computer is %s with the restore folder %q, repository %q, version %q", pc.State(), pc.RestoreRoot, pc.RepositoryID, pc.Version)
	}
}

// The schedule of a computer that skipped a scan because its index saw no change is recorded as run.
func TestAFolderThatTheIndexCheckedCountsAsRun(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	run := func() bool {
		t.Helper()
		var yes bool
		if err := c.pool.QueryRow(ctx, `SELECT last_run_at IS NOT NULL FROM sources WHERE id = $1`, c.docs.ID).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	if run() {
		t.Fatal("a new folder has run")
	}
	if _, _, err := e.host.Sync(ctx, c.s.Token, host.Presence{Checked: []int64{c.docs.ID, 9999}}); err != nil || !run() {
		t.Fatalf("after a sync that names it: %v, run %v", err, run())
	}
	if _, _, err := e.host.Sync(ctx, c.s.Token, host.Presence{Checked: make([]int64, 1001)}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("too many folders = %v", err)
	}
}

// What a backup that did not finish stored stays for a week, so that the next one goes on with it; then it is swept, and so is
// content that the catalog never heard of because the backup broke off before its folder was recorded.
func TestWhatAnInterruptedBackupStoredStaysForTheNext(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	tok := c.s.Token
	store, err := repository.OpenWith(filepath.Join(e.host.Root(), c.s.PC.Name), repository.Options{Chunked: true})
	if err != nil {
		t.Fatal(err)
	}
	small := repository.Hash(sha256.Sum256([]byte("small")))
	piece := repository.Hash(sha256.Sum256([]byte("a piece")))
	interrupt := func(state string) {
		t.Helper()
		job := c.start(t, e.host)
		if _, _, err := e.host.Claim(ctx, tok, job.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.host.Catalog(ctx, tok, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.host.PutObject(ctx, tok, job.ID, small, strings.NewReader("small")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.host.PutPiece(ctx, tok, job.ID, piece, strings.NewReader("a piece")); err != nil {
			t.Fatal(err)
		}
		if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: state, Error: "the network"}); err != nil {
			t.Fatal(err)
		}
	}
	there := func() (object, chunk bool) {
		_, err := store.Stat(small)
		return err == nil, store.HasChunk(piece, 7)
	}
	interrupt(host.OutcomeFailed)
	e.host.Maintain(ctx)
	if o, p := there(); !o || !p {
		t.Fatalf("after the maintenance the content of an interrupted backup is there: %v, %v", o, p)
	}
	// Eight days later nobody went on with it.
	if _, err := c.pool.Exec(ctx, `UPDATE objects SET created_at = now() - interval '8 days'`); err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-8 * 24 * time.Hour)
	if err := filepath.WalkDir(filepath.Join(store.Root(), "chunks"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		_ = os.Chmod(path, 0o666)
		return os.Chtimes(path, long, long)
	}); err != nil {
		t.Fatal(err)
	}
	e.host.Maintain(ctx)
	if o, p := there(); o || p {
		t.Fatalf("content that nobody needed for eight days is still there: %v, %v", o, p)
	}
}

// An account without room: what the backup stored is of no use, so it is given back at once.
func TestABackupWithoutRoomGivesItsSpaceBack(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reg.AllowAccount(ctx, "E100", "", 12, "admin"); err != nil {
		t.Fatal(err)
	}
	c := e.client(e.host, "PC", "A")
	tok := c.s.Token
	job := c.start(t, e.host)
	if _, _, err := e.host.Claim(ctx, tok, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.Catalog(ctx, tok, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job.ID}); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]error{"0123456": nil} {
		if _, err := e.host.PutPiece(ctx, tok, job.ID, sha256.Sum256([]byte(text)), strings.NewReader(text)); !errors.Is(err, want) {
			t.Fatalf("PutPiece = %v", err)
		}
	}
	if _, err := e.host.PutObject(ctx, tok, job.ID, sha256.Sum256([]byte("too much")), strings.NewReader("too much")); !errors.Is(err, host.ErrQuota) {
		t.Fatalf("content beyond the limit = %v, want ErrQuota", err)
	}
	if h, full, err := e.host.ContentHealth(ctx, tok, job.ID); err != nil || !h.OK || full != nil {
		t.Fatalf("health with some room left = %+v, %v, %v", h, full, err)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeFailed, Error: "quota"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		pc, err := e.reg.PC(ctx, c.s.PC.Name)
		if err != nil {
			t.Fatal(err)
		}
		if pc.UsedBytes == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d bytes are still used", pc.UsedBytes)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitJob waits for a job to end.
func waitJob(t *testing.T, c client, id int64) jobs.Job {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if j := c.job(t, id); !j.Active() {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d does not end: %+v", id, c.job(t, id))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The content on this server is verified here, not on the computer.
func TestTheHostVerifiesTheContentItKeeps(t *testing.T) {
	e := newEnv(t)
	h := e.history(nil)
	h.write("a.txt", "alpha")
	h.write("b.txt", "bravo")
	p := h.backup()
	c := client{s: h.s, pool: h.pool, docs: h.src}
	if _, _, err := e.host.StartVerifyAs(ctx, h.s.PC, "E100", h.src.ID, 9999, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("a point that does not exist = %v", err)
	}
	job, created, err := e.host.StartVerifyAs(ctx, h.s.PC, "E100", h.src.ID, p.ID, true)
	if err != nil || !created {
		t.Fatalf("StartVerifyAs = %+v, %v, %v", job, created, err)
	}
	if queued, err := e.host.Queued(ctx, h.s.PC); err != nil || len(queued) != 0 {
		t.Fatalf("the verification is offered to the computer: %+v, %v", queued, err)
	}
	if got := waitJob(t, c, job.ID); got.State != jobs.StateSucceeded {
		t.Fatalf("the verification = %+v", got)
	}
	verified := func() string {
		t.Helper()
		pt, err := catalog.NewStore(h.pool).GetPoint(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return pt.Verification
	}
	if verified() != catalog.VerificationVerified {
		t.Fatalf("the point is %s", verified())
	}
	if err := h.repo.Delete(sha256.Sum256([]byte("bravo"))); err != nil {
		t.Fatal(err)
	}
	if job, _, err = e.host.StartVerifyAs(ctx, h.s.PC, "E100", h.src.ID, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, c, job.ID); got.State != jobs.StateFailed || !strings.Contains(got.Error, "1 missing") {
		t.Fatalf("the verification with a file gone = %+v", got)
	}
	if verified() != catalog.VerificationFailed {
		t.Fatalf("the point is %s", verified())
	}
	var lines, events int
	if err := h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM job_events WHERE job_id = $1 AND level = 'error'),
		(SELECT count(*) FROM audit_events WHERE action = 'verify.finish')`, job.ID).Scan(&lines, &events); err != nil || lines != 1 || events != 2 {
		t.Fatalf("%d error lines and %d audit events, %v", lines, events, err)
	}
}

// What no version needs any more in a computer's own shared folder is deleted by the computer, which alone reaches it.
func TestTheComputerCleansItsOwnSharedFolder(t *testing.T) {
	e := newEnv(t)
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.Setup(ctx, s.Token, cluster.StorageFolder, `\\nas\me\backup`); err != nil {
		t.Fatal(err)
	}
	docs, err := e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "Documents", RootPath: `C:\Users\ann\Documents`})
	if err != nil {
		t.Fatal(err)
	}
	c := client{s: s, pool: e.catalogOf(s.PC), docs: docs}
	e.host.Maintain(ctx)
	if queued, err := e.host.Queued(ctx, mustPC(t, e, s)); err != nil || len(queued) != 0 {
		t.Fatalf("a cleanup of nothing: %+v, %v", queued, err)
	}
	gone := sha256.Sum256([]byte("gone"))
	if _, err := c.pool.Exec(ctx, `INSERT INTO objects (sha256, size) VALUES ($1, 4)`, gone[:]); err != nil {
		t.Fatal(err)
	}
	e.host.Maintain(ctx)
	e.host.Maintain(ctx)
	queued, err := e.host.Queued(ctx, mustPC(t, e, s))
	if err != nil || len(queued) != 1 || queued[0].Kind != jobs.KindPrune {
		t.Fatalf("the cleanup for the computer = %+v, %v; want one", queued, err)
	}
	job := queued[0]
	if _, _, err := e.host.Claim(ctx, s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	req := clientapi.CatalogRequest{Job: job.ID, Limit: 10}
	out, err := e.host.Catalog(ctx, s.Token, clientapi.OpCatalogUnreferenced, req)
	if list, _ := out.([]catalog.ObjectRef); err != nil || len(list) != 1 || list[0].Size != 4 {
		t.Fatalf("unreferenced = %+v, %v", out, err)
	}
	if _, err := e.host.Catalog(ctx, s.Token, clientapi.OpCatalogBegin, req); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a cleanup that begins a recovery point = %v", err)
	}
	if _, err := e.host.Catalog(ctx, s.Token, clientapi.OpCatalogVerified, clientapi.CatalogRequest{Job: job.ID, State: "verified"}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a cleanup that records a verification = %v", err)
	}
	req.Hash = gone[:]
	if out, err := e.host.Catalog(ctx, s.Token, clientapi.OpCatalogForget, req); err != nil || out != (clientapi.CatalogForgetAnswer{Forgotten: true}) {
		t.Fatalf("forget = %+v, %v", out, err)
	}
	if err := e.host.Finish(ctx, s.Token, job.ID, host.Outcome{State: host.OutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateSucceeded || !c.lockFree(t) {
		t.Fatalf("the cleanup = %+v, lock free %v", got, c.lockFree(t))
	}
}

func mustPC(t *testing.T, e *env, s host.Session) cluster.PC {
	t.Helper()
	pc, err := e.reg.PC(ctx, s.PC.Name)
	if err != nil {
		t.Fatal(err)
	}
	return pc
}
