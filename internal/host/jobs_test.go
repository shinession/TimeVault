package host_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/host"
	"timevault/internal/jobs"
)

// clock is a time that a test moves on.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// client is a computer of E100 that signed in, with a folder, on host k.
type client struct {
	s    host.Session
	pool *pgxpool.Pool
	docs catalog.Source
}

func (e *env) client(k *host.Host, computer, machine string) client {
	e.t.Helper()
	s, err := k.SignIn(ctx, host.SignIn{Owner: "E100", OwnerName: "Person E100", Computer: e.computer(computer),
		Machine: cluster.MachineHash(machine + e.tag), Version: "1.4.0"})
	if err != nil {
		e.t.Fatal(err)
	}
	docs, err := k.AddSource(ctx, s.Token, host.SourceRequest{Name: "Documents", RootPath: `C:\Users\ann\Documents`})
	if err != nil {
		e.t.Fatal(err)
	}
	return client{s: s, pool: e.catalogOf(s.PC), docs: docs}
}

func (c client) job(t *testing.T, id int64) jobs.Job {
	t.Helper()
	j, err := jobs.Get(ctx, c.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// building inserts the recovery point that a backup builds; making it through the host comes with the catalog of the
// clients.
func (c client) building(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := c.pool.QueryRow(ctx, `INSERT INTO recovery_points (source_id, seq, kind, state) VALUES ($1,
		(SELECT coalesce(max(seq), 0) + 1 FROM recovery_points WHERE source_id = $1), 'full', 'building') RETURNING id`, c.docs.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (c client) pointState(t *testing.T, id int64) string {
	t.Helper()
	var state string
	if err := c.pool.QueryRow(ctx, `SELECT state FROM recovery_points WHERE id = $1`, id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

// lockFree says whether the source lock of the folder can be taken from another connection.
func (c client) lockFree(t *testing.T) bool {
	t.Helper()
	lock, err := catalog.NewStore(c.pool).LockSource(ctx, c.docs.ID)
	if errors.Is(err, catalog.ErrBusy) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	lock.Unlock()
	return true
}

func TestTheComputerRunsABackupJobThatTheHostWatches(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	tok := c.s.Token

	job, created, err := e.host.StartBackup(ctx, tok, c.docs.ID, true, false)
	if err != nil || !created || job.State != jobs.StateQueued || job.Kind != jobs.KindBackup || *job.SourceID != c.docs.ID || job.RequestedBy != "E100" {
		t.Fatalf("StartBackup = %+v, %v, %v", job, created, err)
	}
	if again, created, err := e.host.StartBackup(ctx, tok, c.docs.ID, false, true); err != nil || created || again.ID != job.ID {
		t.Fatalf("a second StartBackup = %+v, %v, %v; want the queued one", again, created, err)
	}
	if _, _, err := e.host.StartBackup(ctx, tok, 9999, false, false); !errors.Is(err, host.ErrNoSuchSource) {
		t.Fatalf("StartBackup of a folder that does not exist = %v", err)
	}
	pics, err := e.host.AddSource(ctx, tok, host.SourceRequest{Name: "Pictures", RootPath: `C:\Users\ann\Pictures`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.UpdateSource(ctx, tok, pics.ID, host.SourceRequest{Name: "Pictures"}, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.host.StartBackup(ctx, tok, pics.ID, false, false); !errors.Is(err, host.ErrSourceOff) {
		t.Fatalf("StartBackup of a folder that is off = %v, want ErrSourceOff", err)
	}
	if queued, err := e.host.Queued(ctx, c.s.PC); err != nil || len(queued) != 1 || queued[0].ID != job.ID {
		t.Fatalf("Queued = %+v, %v", queued, err)
	}

	claimed, src, err := e.host.Claim(ctx, tok, job.ID)
	if err != nil || claimed.State != jobs.StateRunning || src.ID != c.docs.ID || src.RootPath != c.docs.RootPath {
		t.Fatalf("Claim = %+v, %+v, %v", claimed, src, err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateRunning || got.StartedAt == nil {
		t.Fatalf("the claimed job = %+v", got)
	}
	if c.lockFree(t) {
		t.Fatal("the host must hold the source lock of the folder while the computer backs it up")
	}
	if e.host.SweepGate(c.s.PC).TryExclusive() {
		t.Fatal("the repository of the client must not be swept while the computer backs up")
	}
	if _, _, err := e.host.Claim(ctx, tok, job.ID); !errors.Is(err, host.ErrBusy) {
		t.Fatalf("a second claim while a job runs = %v, want ErrBusy", err)
	}
	if queued, _ := e.host.Queued(ctx, c.s.PC); len(queued) != 0 {
		t.Fatalf("a running job is still offered: %+v", queued)
	}

	progress, _ := json.Marshal(backup.Progress{Phase: backup.PhaseScanning, Files: 12, Dirs: 3})
	if _, err := e.host.Report(ctx, tok, job.ID, host.Report{Phase: backup.PhaseScanning, Progress: progress,
		Events: []host.Event{{Level: "info", Message: "started"}, {Level: "warn", Message: `C:\Users\ann\Documents\locked.pst is in use`}}}); err != nil {
		t.Fatal(err)
	}
	got := c.job(t, job.ID)
	if got.Phase != backup.PhaseScanning || !strings.Contains(string(got.Progress), `"files": 12`) && !strings.Contains(string(got.Progress), `"files":12`) {
		t.Fatalf("after a report: phase %q, progress %s", got.Phase, got.Progress)
	}
	if events, err := jobs.Events(ctx, c.pool, job.ID, 0, 10); err != nil || len(events) != 2 || events[1].Level != "warn" {
		t.Fatalf("the log of the job = %+v, %v", events, err)
	}
	for what, rep := range map[string]host.Report{
		"a progress that is not one of a backup": {Progress: json.RawMessage(`{"percent": 5}`)},
		"a level that does not exist":            {Events: []host.Event{{Level: "debug", Message: "x"}}},
		"a line break in a line of the log":      {Events: []host.Event{{Level: "info", Message: "a\nb"}}},
	} {
		if _, err := e.host.Report(ctx, tok, job.ID, rep); !errors.Is(err, host.ErrInvalid) {
			t.Errorf("a report with %s = %v, want ErrInvalid", what, err)
		}
	}
	if _, err := e.host.Report(ctx, tok, job.ID+1, host.Report{Phase: "x"}); !errors.Is(err, host.ErrJobNotRunning) {
		t.Fatalf("a report of another job = %v, want ErrJobNotRunning", err)
	}

	// The computer fails: the job says why, the unfinished point is removed, and the folder is free again.
	point := c.building(t)
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeFailed}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a failure without its reason = %v, want ErrInvalid", err)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeSucceeded, PointID: point}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a success that names a point that is not committed = %v, want ErrInvalid", err)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeFailed, Error: "the disk is full"}); err != nil {
		t.Fatal(err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateFailed || got.Error != "the disk is full" || got.FinishedAt == nil {
		t.Fatalf("the failed job = %+v", got)
	}
	if state := c.pointState(t, point); state != catalog.StateFailed {
		t.Fatalf("the unfinished point is %s, want failed", state)
	}
	if !c.lockFree(t) {
		t.Fatal("the source lock must be given back when the job ends")
	}
	gate := e.host.SweepGate(c.s.PC)
	if !gate.TryExclusive() {
		t.Fatal("the gate of the sweep must be given back when the job ends")
	}
	gate.Release()
	// The same finish again was sent because its answer was lost; another end of the job is refused.
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeFailed, Error: "again"}); err != nil {
		t.Fatalf("finishing a job again in the same way = %v", err)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeCanceled}); !errors.Is(err, host.ErrJobNotRunning) {
		t.Fatalf("finishing a job twice = %v, want ErrJobNotRunning", err)
	}
	var finished int
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'backup.finish' AND result = 'failed' AND duration_ms IS NOT NULL`).Scan(&finished); err != nil || finished != 1 {
		t.Fatalf("audit events of the failed backup = %d, %v", finished, err)
	}
}

func TestABackupOfAClientEndsAsTheComputerSays(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	tok := c.s.Token
	run := func(scheduled bool) jobs.Job {
		t.Helper()
		job, _, err := e.host.StartBackup(ctx, tok, c.docs.ID, false, scheduled)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.host.Claim(ctx, tok, job.ID); err != nil {
			t.Fatal(err)
		}
		return job
	}

	// Succeeded: the job names the point it committed through the catalog of the host.
	job := run(false)
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeSucceeded, PointID: 1}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a success before a commit = %v, want ErrInvalid", err)
	}
	began, err := e.host.Catalog(ctx, tok, clientapi.OpCatalogBegin, clientapi.CatalogRequest{Job: job.ID})
	if err != nil {
		t.Fatal(err)
	}
	committed := began.(clientapi.CatalogBeginAnswer).Point.ID
	if _, err := e.host.Catalog(ctx, tok, clientapi.OpCatalogCommit, clientapi.CatalogRequest{Job: job.ID, PointID: committed,
		Stats: &catalog.Stats{FileCount: 3, TotalBytes: 100}, Manifest: make([]byte, 32)}); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeSucceeded, PointID: committed}); err != nil {
		t.Fatal(err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateSucceeded || got.PointID == nil || *got.PointID != committed || got.Error != "" {
		t.Fatalf("the job that succeeded = %+v", got)
	}
	var files any
	if err := c.pool.QueryRow(ctx, `SELECT detail->'files' FROM audit_events WHERE action = 'backup.finish' AND result = 'ok'`).Scan(&files); err != nil || files != float64(3) {
		t.Fatalf("the audit event of the backup = %v, %v", files, err)
	}
	src, err := catalog.NewStore(c.pool).GetSource(ctx, c.docs.ID)
	if err != nil || src.LastRunAt == nil {
		t.Fatalf("the folder after the backup = %+v, %v; want the time of the run", src, err)
	}

	// The next backup cannot name that point again: it is not newer than what was there when the job was claimed.
	job = run(true)
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeSucceeded, PointID: committed}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a success that names an older point = %v, want ErrInvalid", err)
	}
	// Unchanged: the job is forgotten, as a scheduled backup that finds nothing new on a server.
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeUnchanged}); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Get(ctx, c.pool, job.ID); !errors.Is(err, jobs.ErrNotFound) {
		t.Fatalf("an unchanged backup = %v; want the job forgotten", err)
	}

	// Canceled: the unfinished point is aborted.
	job = run(false)
	point := c.building(t)
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: host.OutcomeCanceled}); err != nil {
		t.Fatal(err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateCanceled || got.Error != "canceled" {
		t.Fatalf("the canceled job = %+v", got)
	}
	if state := c.pointState(t, point); state != catalog.StateAborted {
		t.Fatalf("the point of a canceled job is %s, want aborted", state)
	}
	if err := e.host.Finish(ctx, tok, job.ID, host.Outcome{State: "done"}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("an end that does not exist = %v, want ErrInvalid", err)
	}
}

func TestAJobThatIsNotReportedIsEnded(t *testing.T) {
	e := newEnv(t)
	clk := &clock{now: time.Now()}
	k, err := host.New(host.Options{Registry: e.reg, Name: "alpha", URL: e.url, Root: e.host.Root(), Now: clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	c := e.client(k, "PC", "A")
	job, _, err := k.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.Claim(ctx, c.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	point := c.building(t)

	clk.add(host.ReportWithin - time.Second)
	if _, err := k.Report(ctx, c.s.Token, job.ID, host.Report{Phase: "scanning"}); err != nil {
		t.Fatal(err)
	}
	clk.add(host.ReportWithin - time.Second)
	if n := k.CheckReports(ctx); n != 0 {
		t.Fatalf("a job reported %v ago was ended", host.ReportWithin-time.Second)
	}
	clk.add(2 * time.Second)
	if n := k.CheckReports(ctx); n != 1 {
		t.Fatalf("CheckReports = %d, want the job that was not reported ended", n)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateFailed || !strings.Contains(got.Error, "did not report") {
		t.Fatalf("the job that was not reported = %+v", got)
	}
	if state := c.pointState(t, point); state != catalog.StateFailed {
		t.Fatalf("its unfinished point is %s, want failed", state)
	}
	if !c.lockFree(t) {
		t.Fatal("the source lock must be given back")
	}
	if _, err := k.Report(ctx, c.s.Token, job.ID, host.Report{Phase: "scanning"}); !errors.Is(err, host.ErrJobNotRunning) {
		t.Fatalf("a report after the job was ended = %v, want ErrJobNotRunning", err)
	}
}

// A job that was running when the host ended belongs to nobody: the next process of the host marks it failed the first time
// it uses the schema of the client, and aborts its unfinished point. A host that stops properly ends its jobs itself.
func TestTheJobsOfAClientAfterTheHostStops(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "PC", "A")
	job, _, err := e.host.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	// What a host that ended without a word leaves behind.
	if _, err := c.pool.Exec(ctx, `UPDATE jobs SET state = 'running', started_at = now() WHERE id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}
	point := c.building(t)
	next, err := host.New(host.Options{Registry: e.reg, Name: "alpha", URL: e.url, Root: e.host.Root()})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := next.Sources(ctx, c.s.Token); err != nil {
		t.Fatal(err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateFailed || !strings.Contains(got.Error, "restarted") {
		t.Fatalf("the job of the host that ended = %+v", got)
	}
	if state := c.pointState(t, point); state != catalog.StateAborted {
		t.Fatalf("its unfinished point is %s, want aborted", state)
	}

	// A host that stops ends the jobs it runs.
	job, _, err = next.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := next.Claim(ctx, c.s.Token, job.ID); err != nil {
		t.Fatal(err)
	}
	next.Close()
	if got := c.job(t, job.ID); got.State != jobs.StateFailed || !strings.Contains(got.Error, "stopped") {
		t.Fatalf("the job when the host stopped = %+v", got)
	}
	if !c.lockFree(t) {
		t.Fatal("the source lock must be given back when the host stops")
	}
}

// A take-over switches the folders off: a job that was queued for one of them does not run.
func TestAJobOfAFolderThatWasSwitchedOffDoesNotRun(t *testing.T) {
	e := newEnv(t)
	c := e.client(e.host, "OLD", "A")
	job, _, err := e.host.StartBackup(ctx, c.s.Token, c.docs.ID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := e.signIn("E100", "NEW", "B", c.s.PC.Name)
	if err != nil || !moved.TookOver {
		t.Fatalf("take-over = %+v, %v", moved, err)
	}
	if _, _, err := e.host.Claim(ctx, moved.Token, job.ID); !errors.Is(err, host.ErrSourceOff) {
		t.Fatalf("claiming a job of a folder that is off = %v, want ErrSourceOff", err)
	}
	if got := c.job(t, job.ID); got.State != jobs.StateCanceled {
		t.Fatalf("the job of the folder that is off = %+v, want canceled", got)
	}
	if _, _, err := e.host.Claim(ctx, moved.Token, job.ID); !errors.Is(err, host.ErrNotQueued) {
		t.Fatalf("claiming it again = %v, want ErrNotQueued", err)
	}
	if _, _, err := e.host.Claim(ctx, moved.Token, 9999); !errors.Is(err, host.ErrNoSuchJob) {
		t.Fatalf("claiming a job that does not exist = %v, want ErrNoSuchJob", err)
	}
}
