package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/repository"
	"timevault/internal/restore"
	"timevault/internal/search"
	"timevault/internal/update"
)

// The runner is the program on the computer at work (docs/client-plan.md, 3.5 and 3.7): it tells the host that the
// computer is there (sync), runs the jobs that wait for it one at a time (the ones asked for on the pages and its own),
// starts the backups of its folders when their schedule says so, and replaces the program with the version of its host.

// ErrSignedOut: the host does not know the sign-in of the computer any more (it signed out, an administrator took the
// account away, or another computer took it over). The person has to sign in again.
var ErrSignedOut = errors.New("client: the sign-in of this computer has ended; sign in again")

// ErrUpdated: RunnerConfig.Update put the program of the host in place; the runner ends so that the program starts again.
var ErrUpdated = errors.New("client: the program was replaced with the one of the host; start it again")

// Schedule keeps when each folder was backed up last by this computer, so that a restart neither forgets the schedule nor
// starts every backup at once.
type Schedule interface {
	LastBackup(source int64) (time.Time, bool)
	// SetLastBackup records that a folder was backed up (or that its schedule ran), and forgets its Retry.
	SetLastBackup(source int64, at time.Time)
	// LastRetry is when a folder whose backup failed is tried again, and SetRetry changes it.
	LastRetry(source int64) (Retry, bool)
	SetRetry(source int64, r Retry)
}

// Retry is the next try of a scheduled backup that failed: how often it failed in a row, and when it is due.
type Retry struct {
	Failures int       `json:"failures"`
	Next     time.Time `json:"next"`
}

// retryAfter is how long a scheduled backup waits after it failed for the nth time in a row: soon at first, because the
// network or the host may only have been away for a while, and never longer than the interval of its schedule. Without room on
// the host (full) a soon try would only send the same files again for nothing: a day, or the interval when that is longer.
func retryAfter(n int, interval time.Duration, full bool) time.Duration {
	if full {
		return max(interval, 24*time.Hour)
	}
	steps := []time.Duration{5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour}
	return min(steps[min(max(n, 1), len(steps))-1], interval)
}

// Walk is the last complete scan of a folder by this computer, for the probe of the index: when it began, how many items
// the index held below the folder right before it, whether it captured every file, and the settings of the folder it ran
// with (Key).
type Walk struct {
	At    time.Time `json:"at"`
	Items int64     `json:"items"`
	Clean bool      `json:"clean"`
	Key   string    `json:"key"`
}

// Walks keeps the last complete scan of each folder between the runs of the program.
type Walks interface {
	LastWalk(source int64) (Walk, bool)
	SetLastWalk(source int64, w Walk)
	ForgetWalk(source int64)
}

const (
	// DefaultFullScanEvery is the longest a folder goes without a complete scan while the index says that it did not
	// change; probeMargin covers what the index learns late from the journal, and probeTimeout how long it is asked.
	DefaultFullScanEvery = 24 * time.Hour
	probeMargin          = 5 * time.Minute
	probeTimeout         = 10 * time.Second
)

// walkKey is what of the settings of a folder a scan depends on: another folder or other excludes need a scan.
func walkKey(src clientapi.Source) string {
	return src.RootPath + "\x00" + strings.Join(src.Excludes, "\x00")
}

// RunnerConfig is what a Runner needs.
type RunnerConfig struct {
	Conn     *Conn
	Version  string
	Computer string
	// RestoreRoot is the folder below which restores are written; it is told to the host with every sync.
	RestoreRoot func() string
	// Snapshot makes a snapshot of the volume of a folder for a backup (VSS); nil reads the files as they are.
	Snapshot func(ctx context.Context, root string) (backup.Snapshot, error)
	Schedule Schedule
	// Update replaces the program with the one the host offers (ProgramSource); it is called between jobs when the
	// version of the host is not this one, and returns ErrUpdated when it put it in place. Nil: no update.
	Update func(ctx context.Context, src update.Source, version string) error
	// OpenFolder opens the repository in the computer's own shared folder; nil opens it as a chunked repository.
	OpenFolder func(path string) (*repository.Store, error)
	// Probe is the index of the computer (1.5.0): before a scheduled backup the runner asks it whether anything below the
	// folder changed since the last complete scan, as the scheduler of a server does with scheduler_probe, and skips the
	// scan when nothing did. Nil: every scheduled backup scans. Walks keeps the last scans; FullScanEvery is the longest a
	// folder goes without one (0 means DefaultFullScanEvery).
	Probe         search.ChangeProber
	Walks         Walks
	FullScanEvery time.Duration
	// OnChange is called when the status changed, for the window; it must return at once.
	OnChange func()
	Log      *slog.Logger
	// Now is the clock of the schedule; nil means time.Now.
	Now func() time.Time
	// Retry is how long the runner waits after the host could not be reached; 0 means a minute.
	Retry time.Duration
	// CloudOnly says that the files that a cloud service keeps elsewhere are backed up too, which downloads them all; normally
	// they are left out (backup.Config.SkipCloudOnly).
	CloudOnly bool
}

// JobStatus is the job that runs now.
type JobStatus struct {
	ID       int64     `json:"id"`
	Kind     string    `json:"kind"`
	SourceID int64     `json:"source_id"`
	Started  time.Time `json:"started"`
	Phase    string    `json:"phase"`
	Progress any       `json:"progress,omitempty"`
}

// JobResult is how the last job of a folder ended.
type JobResult struct {
	ID     int64     `json:"id"`
	Kind   string    `json:"kind"`
	State  string    `json:"state"`
	Error  string    `json:"error,omitempty"`
	Ended  time.Time `json:"ended"`
	Point  int64     `json:"point,omitempty"`
	Counts any       `json:"counts,omitempty"`
	// Probed: the schedule asked for a backup and the index saw no change, so the folder was not scanned (no job).
	Probed bool `json:"probed,omitempty"`
	// clean: the backup captured every file.
	clean bool
	// Retry is when a scheduled backup that failed is tried again.
	Retry *time.Time `json:"retry,omitempty"`
}

// Status is what the runner knows, for the window.
type Status struct {
	// Online: the last sync reached the host. Error is why the last sync or job failed, for a person.
	Online    bool      `json:"online"`
	LastSync  time.Time `json:"last_sync"`
	Error     string    `json:"error,omitempty"`
	SignedOut bool      `json:"signed_out"`

	QuotaBytes  int64  `json:"quota_bytes"`
	UsedBytes   int64  `json:"used_bytes"`
	Storage     string `json:"storage"`
	StoragePath string `json:"storage_path,omitempty"`
	HostVersion string `json:"host_version"`
	// HostSigned: the host offers its program as a signed release, which this one may take.
	HostSigned bool               `json:"host_signed"`
	Sources    []clientapi.Source `json:"sources"`
	Job        *JobStatus         `json:"job,omitempty"`
	// Last is the last job of each folder that this program ran.
	Last map[int64]JobResult `json:"last"`
}

// Runner runs the work of the computer. Run it once; Status, Wake and Cancel may be called at any time.
type Runner struct {
	cfg RunnerConfig
	log *slog.Logger
	now func() time.Time

	wake chan struct{}

	mu     sync.Mutex
	status Status
	rep    *JobReporter // of the job that runs
	cancel context.CancelFunc
	// checked are the folders whose schedule ran without a scan since the last sync; the next one tells the host.
	checked []int64
	// stopAsked: the person stopped the job that runs on this computer.
	stopAsked bool
}

// NewRunner makes the runner of a computer.
func NewRunner(cfg RunnerConfig) *Runner {
	r := &Runner{cfg: cfg, log: cfg.Log, now: cfg.Now, wake: make(chan struct{}, 1)}
	if r.log == nil {
		r.log = slog.New(slog.DiscardHandler)
	}
	if r.now == nil {
		r.now = time.Now
	}
	if r.cfg.Retry <= 0 {
		r.cfg.Retry = time.Minute
	}
	if r.cfg.FullScanEvery <= 0 {
		r.cfg.FullScanEvery = DefaultFullScanEvery
	}
	r.status.Last = map[int64]JobResult{}
	return r
}

// UseIndex gives the runner the index of the computer for the probe before a scheduled backup. Call it before Run.
func (r *Runner) UseIndex(p search.ChangeProber) { r.cfg.Probe = p }

// Status is a copy of what the runner knows.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Sources = append([]clientapi.Source(nil), r.status.Sources...)
	s.Last = make(map[int64]JobResult, len(r.status.Last))
	for k, v := range r.status.Last {
		s.Last[k] = v
	}
	if r.status.Job != nil {
		j := *r.status.Job
		if r.rep != nil {
			j.Phase, j.Progress = r.rep.Shown()
		}
		s.Job = &j
	}
	return s
}

// Wake makes the runner sync now instead of at the next time the host asked for.
func (r *Runner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Cancel stops the job that runs, as the person asked on the computer; it ends as canceled. It says whether a job ran.
func (r *Runner) Cancel() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel == nil {
		return false
	}
	r.stopAsked = true
	r.cancel()
	return true
}

func (r *Runner) changed(f func(s *Status)) {
	r.mu.Lock()
	f(&r.status)
	r.mu.Unlock()
	if r.cfg.OnChange != nil {
		r.cfg.OnChange()
	}
}

// Run works until ctx ends (nil) or the sign-in of the computer ended (ErrSignedOut).
func (r *Runner) Run(ctx context.Context) error {
	for {
		wait, err := r.cycle(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrSignedOut) {
			r.changed(func(s *Status) { s.SignedOut, s.Online, s.Error = true, false, "" })
			return err
		}
		if errors.Is(err, ErrUpdated) {
			return err
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-r.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// signedOut makes an answer unauthenticated ErrSignedOut.
func signedOut(err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Key == clientapi.ErrUnauthenticated {
		return fmt.Errorf("%w (%s)", ErrSignedOut, api.Message)
	}
	return err
}

// cycle is one round: sync, the program of the host, the folders, the waiting jobs, the schedule. It returns how long to
// wait for the next one.
func (r *Runner) cycle(ctx context.Context) (time.Duration, error) {
	root := ""
	if r.cfg.RestoreRoot != nil {
		root = r.cfg.RestoreRoot()
	}
	var sync clientapi.SyncAnswer
	// No job runs while the runner syncs: a job that the host still holds was lost with an earlier process of this program.
	checked := r.checked
	if err := r.cfg.Conn.Call(ctx, clientapi.OpSync, clientapi.SyncRequest{Version: r.cfg.Version, Computer: r.cfg.Computer, RestoreRoot: root,
		Idle: true, Checked: checked}, &sync); err != nil {
		if err = signedOut(err); errors.Is(err, ErrSignedOut) {
			return 0, err
		}
		r.log.Warn("the host could not be reached", "err", err)
		r.changed(func(s *Status) { s.Online, s.Error = false, err.Error() })
		return r.cfg.Retry, err
	}
	r.checked = nil
	var sources clientapi.SourcesAnswer
	if err := r.cfg.Conn.Call(ctx, clientapi.OpSources, struct{}{}, &sources); err != nil {
		if err = signedOut(err); errors.Is(err, ErrSignedOut) {
			return 0, err
		}
		r.changed(func(s *Status) { s.Online, s.Error = false, err.Error() })
		return r.cfg.Retry, err
	}
	r.changed(func(s *Status) {
		s.Online, s.LastSync, s.Error, s.SignedOut = true, r.now(), "", false
		s.QuotaBytes, s.UsedBytes, s.Storage, s.StoragePath, s.HostVersion, s.HostSigned = sync.QuotaBytes, sync.UsedBytes, sync.Storage, sync.StoragePath,
			sync.Version, sync.Program && sync.Signed
		s.Sources = sources.Sources
	})
	every := time.Duration(sync.Every) * time.Second
	if every <= 0 {
		every = time.Minute
	}

	if r.cfg.Update != nil && sync.Program && sync.Signed && update.Newer(sync.Version, r.cfg.Version) {
		// A program that does not update stays usable; the next sync tries again.
		switch err := r.cfg.Update(ctx, ProgramSource{Conn: r.cfg.Conn}, sync.Version); {
		case errors.Is(err, ErrUpdated):
			r.log.Info("the program of the host is in place", "version", sync.Version)
			return 0, err
		case err != nil && ctx.Err() == nil:
			r.log.Warn("the program of the host could not be put in place", "version", sync.Version, "err", err)
		}
	}

	for _, j := range sync.Jobs {
		if ctx.Err() != nil {
			return 0, nil
		}
		if err := r.run(ctx, j.ID, sync); errors.Is(err, ErrSignedOut) {
			return 0, err
		}
	}
	for _, src := range sources.Sources {
		if ctx.Err() != nil {
			return 0, nil
		}
		if !r.due(src) {
			continue
		}
		if r.unchanged(ctx, src) {
			continue
		}
		var started clientapi.JobStartAnswer
		err := r.cfg.Conn.Call(ctx, clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: src.ID, Scheduled: true}, &started)
		var api *APIError
		switch {
		case errors.As(err, &api) && (api.Key == clientapi.ErrBusy || api.Key == clientapi.ErrSourceOff):
			continue // the next round
		case err != nil:
			if err = signedOut(err); errors.Is(err, ErrSignedOut) {
				return 0, err
			}
			r.log.Warn("a scheduled backup could not be started", "source", src.ID, "err", err)
			continue
		}
		if err := r.run(ctx, started.Job.ID, sync); errors.Is(err, ErrSignedOut) {
			return 0, err
		}
	}
	return every, nil
}

// due says whether the schedule of a folder asks for a backup now.
func (r *Runner) due(src clientapi.Source) bool {
	if !src.Enabled || src.ScheduleMinutes == nil || *src.ScheduleMinutes <= 0 {
		return false
	}
	if r.cfg.Schedule == nil {
		return false
	}
	if t, ok := r.cfg.Schedule.LastRetry(src.ID); ok {
		return !r.now().Before(t.Next)
	}
	last, ok := r.cfg.Schedule.LastBackup(src.ID)
	return !ok || r.now().Sub(last) >= time.Duration(*src.ScheduleMinutes)*time.Minute
}

// unchanged asks the index whether a folder that its schedule asks to back up can be skipped, and when it can, restarts
// its interval without a scan. It is conservative, as the scheduler of a server is: only when the last complete scan of the
// folder is recent, ran with its present settings and captured every file, and the index answers in time and sees nothing
// created, modified, renamed or moved since then, and as many items as before it (a deletion shows only in the number).
func (r *Runner) unchanged(ctx context.Context, src clientapi.Source) bool {
	if r.cfg.Probe == nil || r.cfg.Walks == nil {
		return false
	}
	w, ok := r.cfg.Walks.LastWalk(src.ID)
	if !ok || !w.Clean || w.Key != walkKey(src) || r.now().Sub(w.At) >= r.cfg.FullScanEvery {
		return false
	}
	askCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	res, err := r.cfg.Probe.Probe(askCtx, src.RootPath, w.At.Add(-probeMargin))
	if err != nil || res.Changed || res.Items != w.Items {
		return false
	}
	if r.cfg.Schedule != nil {
		r.cfg.Schedule.SetLastBackup(src.ID, r.now())
	}
	r.checked = append(r.checked, src.ID)
	r.log.Info("a scheduled backup was skipped: the index sees no change", "source", src.ID, "items", res.Items)
	r.changed(func(s *Status) {
		s.Last[src.ID] = JobResult{Kind: clientapi.KindBackup, State: clientapi.JobUnchanged, Ended: r.now(), Probed: true}
	})
	return true
}

// countItems is how many items the index holds below a folder, taken right before its scan so that a later probe can
// tell a deletion; nil when there is no index or it cannot say.
func (r *Runner) countItems(ctx context.Context, root string) *int64 {
	if r.cfg.Probe == nil || r.cfg.Walks == nil {
		return nil
	}
	askCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	res, err := r.cfg.Probe.Probe(askCtx, root, time.Time{})
	if err != nil {
		return nil
	}
	return &res.Items
}

// StartBackup asks the host for a backup of a folder now ("Back up now" in the window) and wakes the runner, which runs it
// with its next round.
func (r *Runner) StartBackup(ctx context.Context, source int64) error {
	err := r.cfg.Conn.Call(ctx, clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: source}, nil)
	if err != nil {
		return signedOut(err)
	}
	r.Wake()
	return nil
}

// recordWalk keeps a scan that went to its end for the probe of the index, and forgets the last one after a scan that did
// not. finish and result are read when the job ended.
func (r *Runner) recordWalk(src clientapi.Source, at time.Time, items *int64, finish clientapi.JobFinishRequest, result JobResult) {
	if r.cfg.Walks == nil {
		return
	}
	switch finish.State {
	case clientapi.JobSucceeded:
		if items != nil {
			r.cfg.Walks.SetLastWalk(src.ID, Walk{At: at, Items: *items, Clean: result.clean, Key: walkKey(src)})
			return
		}
	case clientapi.JobUnchanged:
		// Nothing changed since the last recovery point, so whether every file is in it is what the last scan said.
		prev, ok := r.cfg.Walks.LastWalk(src.ID)
		if items != nil && ok {
			r.cfg.Walks.SetLastWalk(src.ID, Walk{At: at, Items: *items, Clean: prev.Clean, Key: walkKey(src)})
			return
		}
	}
	r.cfg.Walks.ForgetWalk(src.ID)
}

// content is where the content of the computer is: the repository of the host, or the one in its own shared folder.
type content struct {
	host   *Repository
	folder *repository.Store
}

func (c content) backup() backup.Repository {
	if c.folder != nil {
		return c.folder
	}
	return c.host
}

func (c content) restore() restore.Repository {
	if c.folder != nil {
		return c.folder
	}
	return c.host
}

// content opens where the content of the computer is.
func (r *Runner) content(ctx context.Context, conn *Conn, sync clientapi.SyncAnswer, job int64) (content, error) {
	if sync.Storage != clientapi.StorageFolder {
		return content{host: NewRepository(ctx, conn, job)}, nil
	}
	open := r.cfg.OpenFolder
	if open == nil {
		open = func(path string) (*repository.Store, error) {
			return repository.OpenWith(path, repository.Options{Chunked: true})
		}
	}
	store, err := open(sync.StoragePath)
	if err != nil {
		return content{}, fmt.Errorf("the shared folder %s cannot be used: %w", sync.StoragePath, err)
	}
	return content{folder: store}, nil
}

// jobConn is the connection for a job that the host waits for within: its calls are made again while the host cannot be
// reached, for most of that time, and the window says so.
func (r *Runner) jobConn(within time.Duration) *Conn {
	c := *r.cfg.Conn
	c.RetryFor = within * 2 / 3
	c.OnWait = func(err error) {
		r.changed(func(s *Status) {
			s.Online, s.Error = err == nil, ""
			if err != nil {
				s.Error = err.Error()
			}
		})
	}
	return &c
}

// folderJob runs a job on the computer's own shared folder: the verification of a recovery point, or the deletion of the
// content that no version needs any more.
func (r *Runner) folderJob(ctx context.Context, cat *Catalog, store *repository.Store, job clientapi.Job, rep *JobReporter, finish *clientapi.JobFinishRequest) error {
	if store == nil {
		return fmt.Errorf("a job of the kind %q is for a computer with its own shared folder", job.Kind)
	}
	eng := backup.New(backup.Config{Catalog: cat, Repository: store, Logger: r.log})
	if job.Kind == clientapi.KindVerify {
		res, err := eng.Verify(ctx, job.PointID, job.Deep, rep)
		if err != nil {
			return err
		}
		finish.Verify = &res
		for _, problem := range res.Problems {
			rep.Event("error", problem)
		}
		rep.Event("info", res.Summary())
		return res.Err()
	}
	var total backup.SweepStats
	finish.Sweep = &total
	for round := 0; round < sweepRounds; round++ {
		st, err := eng.SweepObjects(ctx, rep)
		total.Objects, total.Bytes, total.Failed, total.More = total.Objects+st.Objects, total.Bytes+st.Bytes, st.Failed, st.More
		if err != nil || !st.More {
			return err
		}
	}
	return nil
}

// sweepRounds bounds one cleanup of the computer's own shared folder; a round stops after about two minutes, and the host asks
// for another cleanup when there is more.
const sweepRounds = 30

// claimRetry is how long a claim is made again while the host cannot be reached.
const claimRetry = 30 * time.Second

// tryAgain sets when the backup of a folder that failed is tried again, and returns that time; nil for a folder without a
// schedule, which is backed up when somebody asks.
func (r *Runner) tryAgain(src clientapi.Source, full bool) *time.Time {
	if src.ScheduleMinutes == nil || *src.ScheduleMinutes <= 0 {
		r.cfg.Schedule.SetLastBackup(src.ID, r.now())
		return nil
	}
	last, _ := r.cfg.Schedule.LastRetry(src.ID)
	next := Retry{Failures: last.Failures + 1}
	next.Next = r.now().Add(retryAfter(next.Failures, time.Duration(*src.ScheduleMinutes)*time.Minute, full))
	r.cfg.Schedule.SetRetry(src.ID, next)
	return &next.Next
}

// run claims a job and runs it to its end. A job that another round took already, or that is not there any more, is left.
func (r *Runner) run(ctx context.Context, id int64, sync clientapi.SyncAnswer) error {
	var claim clientapi.JobClaimAnswer
	// The claim is made again for a short time only: a job that was not claimed waits for the next round.
	claiming := *r.cfg.Conn
	claiming.RetryFor = claimRetry
	if err := claiming.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: id, Call: newCall()}, &claim); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Key == clientapi.ErrNotQueued || api.Key == clientapi.ErrBusy || api.Key == clientapi.ErrNotFound) {
			return nil
		}
		return signedOut(err)
	}
	job := claim.Job
	every, within := DefaultReportEvery, time.Duration(claim.ReportWithin)*time.Second
	if within > 0 && within/4 < every {
		every = within / 4
	}
	conn := r.jobConn(within)
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	rep := NewJobReporter(jobCtx, conn, job.ID, every)
	r.mu.Lock()
	r.rep, r.cancel, r.stopAsked = rep, cancel, false
	r.mu.Unlock()
	r.changed(func(s *Status) {
		s.Job = &JobStatus{ID: job.ID, Kind: job.Kind, SourceID: claim.Source.ID, Started: r.now()}
	})
	r.log.Info("a job started", "job", job.ID, "kind", job.Kind, "source", claim.Source.ID)

	// The reports go on while the engine is quiet (a large file), and bring the cancel of the pages.
	watching := make(chan struct{})
	var dropped atomic.Bool // the host does not run the job any more
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-watching:
				return
			case <-t.C:
				err := rep.Flush(jobCtx)
				var api *APIError
				if errors.As(err, &api) && api.Key == clientapi.ErrJobNotRunning {
					dropped.Store(true)
				}
				if rep.Canceled() || dropped.Load() {
					cancel()
				}
			}
		}
	}()

	finish := clientapi.JobFinishRequest{ID: job.ID, State: clientapi.JobSucceeded}
	result := JobResult{ID: job.ID, Kind: job.Kind}
	repo, err := r.content(jobCtx, conn, sync, job.ID)
	if err == nil {
		switch job.Kind {
		case clientapi.KindBackup:
			walkStart, items := r.now(), r.countItems(jobCtx, claim.Source.RootPath)
			defer func() { r.recordWalk(claim.Source, walkStart, items, finish, result) }()
			var protected []string
			if repo.folder != nil {
				protected = []string{repo.folder.Root()}
			}
			eng := backup.New(backup.Config{Catalog: NewCatalog(conn, job.ID, claim.Source.ID), Repository: repo.backup(),
				Protected: protected, Snapshot: r.cfg.Snapshot, SkipCloudOnly: !r.cfg.CloudOnly, CommitTimeout: conn.RetryFor + time.Minute, Logger: r.log})
			var p catalog.Point
			p, err = eng.Run(jobCtx, claim.Source.ID, backup.RunOptions{SkipUnchanged: job.Scheduled, Rehash: job.Rehash}, rep)
			switch {
			case errors.Is(err, backup.ErrUnchanged):
				err, finish.State = nil, clientapi.JobUnchanged
			case err == nil:
				finish.PointID, result.Point, result.clean = p.ID, p.ID, p.SkippedCount == 0
				result.Counts = map[string]int64{"files": p.FileCount, "added": p.AddedCount, "modified": p.ModifiedCount,
					"deleted": p.DeletedCount, "skipped": p.SkippedCount, "new_bytes": p.NewObjectBytes}
			case repo.folder != nil:
				// Pieces of a large file may be there without their list: the next cleanup looks for them.
				_ = repo.folder.MarkChunks()
			}
		case clientapi.KindRestore:
			if job.Restore == nil {
				err = errors.New("the restore job has no request")
				break
			}
			root := ""
			if r.cfg.RestoreRoot != nil {
				root = r.cfg.RestoreRoot()
			}
			var m *restore.Manager
			if m, err = NewRestorer(conn, job.ID, claim.Source.ID, repo.restore(), root, r.log); err == nil {
				var res restore.Result
				if res, err = m.Execute(jobCtx, job.ID, *job.Restore, rep.Restore()); err == nil {
					finish.Restore, result.Counts = &res, res
				}
			}
		case clientapi.KindVerify, clientapi.KindPrune:
			err = r.folderJob(jobCtx, NewCatalog(conn, job.ID, claim.Source.ID), repo.folder, job, rep, &finish)
		default:
			err = fmt.Errorf("this program does not run jobs of the kind %q", job.Kind)
		}
	}
	close(watching)

	r.mu.Lock()
	stopped := r.stopAsked
	r.rep, r.cancel = nil, nil
	r.mu.Unlock()
	switch {
	case err != nil && (stopped || rep.Canceled()) && jobCtx.Err() != nil:
		finish = clientapi.JobFinishRequest{ID: job.ID, State: clientapi.JobCanceled}
	case err != nil && ctx.Err() != nil:
		// The program ends: the job ends as canceled, if the host can still be told in a moment; otherwise the host ends
		// it when it hears nothing more.
		end, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		finish = clientapi.JobFinishRequest{ID: job.ID, State: clientapi.JobCanceled, Error: "the program on the computer ended"}
		_ = r.cfg.Conn.Call(end, clientapi.OpJobFinish, finish, nil)
		r.changed(func(s *Status) { s.Job = nil })
		return nil
	case err != nil:
		text := err.Error()
		if dropped.Load() {
			text = "the server ended the job: it restarted, or it heard nothing of this computer for too long"
		}
		finish.State, finish.Error, finish.PointID = clientapi.JobFailed, text, 0
	}
	_ = rep.Flush(ctx)
	finishErr := conn.Call(ctx, clientapi.OpJobFinish, finish, nil)
	result.State, result.Error, result.Ended = finish.State, finish.Error, r.now()
	if finish.State == clientapi.JobFailed {
		r.log.Warn("a job failed", "job", job.ID, "kind", job.Kind, "err", finish.Error)
	} else {
		r.log.Info("a job ended", "job", job.ID, "kind", job.Kind, "state", finish.State)
	}
	if job.Kind == clientapi.KindBackup && r.cfg.Schedule != nil {
		if finish.State == clientapi.JobFailed {
			result.Retry = r.tryAgain(claim.Source, repo.host != nil && repo.host.Full())
		} else {
			r.cfg.Schedule.SetLastBackup(claim.Source.ID, r.now())
		}
	}
	r.changed(func(s *Status) {
		s.Job = nil
		s.Last[claim.Source.ID] = result
	})
	if finishErr != nil {
		return signedOut(finishErr)
	}
	return nil
}
