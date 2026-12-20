package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/audit"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/jobs"
	"timevault/internal/restore"
)

// The jobs of the clients (docs/client-plan.md, 3.4 and 3.5). A job of a client is a row of the jobs table in the schema of
// the client, like a job of a server, so the pages show it the same way; but the computer runs it, not a worker of the
// host. The computer starts a backup (StartBackup), learns of the queued jobs when it asks with Sync, claims one (Claim),
// reports while it runs (Report) and says how it ended (Finish). While it runs, the host holds the source lock of the folder
// in the schema of the client and, when the content is on this server, the shared side of the gate of the sweep of the
// repository of the client, so that neither another backup of the folder nor the deletion of unreferenced content can come
// in between. A job that is not reported for ReportWithin is ended as failed (CheckReports, Run), and a job of a computer that
// says that it runs none is ended at once (Sync).
//
// The host runs the verification of a client whose content is on this server itself (verify.go); the verification and the
// cleanup of a computer's own shared folder are jobs of the computer, because only it reaches that folder.

const (
	// ReportWithin is how long a running job of a client may go without a report before the host ends it. It is long enough
	// for a notebook that sleeps for a while or changes its network to go on with its backup (client.Conn tries its calls
	// again); a computer that starts again says at once that it runs nothing (Presence.Idle).
	ReportWithin = 30 * time.Minute
	// silentFor is how long a computer may be silent before a job that is canceled on the pages is ended here, and before a
	// job is believed to be lost when the computer says that it runs none.
	silentFor = time.Minute
	// checkEvery is how often Run looks for jobs that are not reported.
	checkEvery = 15 * time.Second
	// The limits of one report.
	maxPhase        = 64
	maxEvents       = 100
	maxEventMessage = 2000
	maxJobError     = 1000
	// finishTimeout bounds the end of a job, which must happen even when the call that asked for it is gone.
	finishTimeout = 30 * time.Second
	// abortTimeout bounds the removal of what an unfinished recovery point wrote, which takes long after a large first backup.
	abortTimeout = 4 * time.Minute
	// maxOffered is how many queued jobs one Sync offers; the others follow.
	maxOffered = 20
)

// Errors of the jobs of the clients.
var (
	// ErrSourceOff: the folder is switched off, so it is not backed up.
	ErrSourceOff = errors.New("host: the folder is switched off")
	// ErrNoSuchJob: the client has no job with that number.
	ErrNoSuchJob = errors.New("host: this computer has no such job")
	// ErrNotQueued: the job is not waiting to be run by the computer (it runs already, it ended, or it is not a job that a
	// computer runs).
	ErrNotQueued = errors.New("host: the job is not waiting to be run by this computer")
	// ErrBusy: the computer runs another job, a backup of the folder holds its lock, or the repository is being swept.
	// The computer tries again with its next Sync.
	ErrBusy = errors.New("host: another job of this computer or of the folder runs, or its repository is being cleaned up")
	// ErrJobNotRunning: the host does not run that job for the computer (it ended, it was not reported for too long, or
	// the host restarted). The computer stops it.
	ErrJobNotRunning = errors.New("host: the job does not run for this computer any more; stop it")
)

// clientKinds are the kinds of job that a computer runs itself: backups and restores, and, when its content is in its own
// shared folder, which the host does not reach, the verifications and cleanups of that folder.
func clientKinds(pc cluster.PC) []string {
	if pc.Storage == cluster.StorageFolder {
		return []string{jobs.KindBackup, jobs.KindRestore, jobs.KindVerify, jobs.KindPrune}
	}
	return []string{jobs.KindBackup, jobs.KindRestore}
}

// backupParams are the parameters of a backup job, as the service writes them, so that the pages read both the same way.
type backupParams struct {
	SourceID  int64 `json:"source_id"`
	Rehash    bool  `json:"rehash"`
	Scheduled bool  `json:"scheduled"`
}

// running is a job that a client runs now.
type running struct {
	mu   sync.Mutex
	pc   cluster.PC
	pool *pgxpool.Pool
	job  jobs.Job
	src  catalog.Source
	lock *catalog.SourceLock
	// gate is held when the content of the client is on this server.
	gate    *backup.Gate
	started time.Time
	// last is when the job was claimed, last reported or last called the catalog.
	last time.Time
	done bool
	// point is the recovery point the job builds (catalog/begin), with the newest committed sequence number before it;
	// committed is the id of the point it committed (catalog/commit), which a backup that succeeds names.
	point     *catalog.Point
	pointPrev int
	committed int64
	// ops counts the reads of the catalog that run without mu (catalog.go); end waits for them.
	ops sync.WaitGroup
	// cancel says that somebody stopped the job on the pages; the next report tells the computer.
	cancel bool
	// claimCall is the call that claimed the job; lastCall and lastAnswer are the last call that wrote the catalog and what
	// it was answered, so that a call that the computer sends again is not done twice.
	claimCall  string
	lastCall   string
	lastAnswer any
	// crowded says that content of the job was refused for lack of space (content.go).
	crowded atomic.Bool
}

// ended is a job that a computer finished: the same finish again, sent because its answer was lost, is accepted.
type ended struct {
	job   int64
	state string
}

// gateOf is the gate of the sweep of the repository of a client.
func (h *Host) gateOf(pc cluster.PC) *backup.Gate {
	h.jobsMu.Lock()
	defer h.jobsMu.Unlock()
	g := h.gates[pc.Name]
	if g == nil {
		g = &backup.Gate{}
		h.gates[pc.Name] = g
	}
	return g
}

// SweepGate is the gate that the sweep of the repository of a client takes alone (TryExclusive) before it deletes
// content, so that it never runs while the computer backs up.
func (h *Host) SweepGate(pc cluster.PC) *backup.Gate { return h.gateOf(pc) }

// StartBackup queues a backup of a folder of the client of a sign-in. A folder that has a backup queued or running gets
// that one back (created is false). The folder must be on. rehash reads every file again instead of trusting its size and
// time; scheduled says that the computer's own schedule asks for it.
func (h *Host) StartBackup(ctx context.Context, token string, sourceID int64, rehash, scheduled bool) (jobs.Job, bool, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return jobs.Job{}, false, err
	}
	return h.StartBackupAs(ctx, pc, pc.Owner, sourceID, rehash, scheduled)
}

// StartBackupAs queues a backup of a folder of a client for actor: the computer itself (its owner), or a person on the
// pages of this server who may back the folder up. A computer that listens is woken up and runs it at once; another one
// when it next asks (within SyncEvery).
func (h *Host) StartBackupAs(ctx context.Context, pc cluster.PC, actor string, sourceID int64, rehash, scheduled bool) (jobs.Job, bool, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return jobs.Job{}, false, err
	}
	src, err := catalog.NewStore(pool).GetSource(ctx, sourceID)
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		return jobs.Job{}, false, ErrNoSuchSource
	case err != nil:
		return jobs.Job{}, false, err
	case !src.Enabled:
		return jobs.Job{}, false, ErrSourceOff
	}
	job, created, err := jobs.Enqueue(ctx, pool, jobs.NewJob{Kind: jobs.KindBackup, SourceID: &src.ID,
		Params: backupParams{SourceID: src.ID, Rehash: rehash, Scheduled: scheduled}, RequestedBy: actor})
	if err != nil {
		return jobs.Job{}, false, err
	}
	if created {
		id := src.ID
		_ = audit.New(pool, h.log).Record(ctx, audit.Event{Actor: actor, Action: audit.ActionBackupRequest, TargetType: "source",
			TargetID: fmt.Sprint(id), SourceID: &id, Detail: map[string]any{"job": job.ID, "rehash": rehash, "scheduled": scheduled, "client": pc.Name}})
		h.Wake(pc.Name)
	}
	return job, created, nil
}

// Queued lists the jobs that wait for the computer of a client to run them, oldest first.
func (h *Host) Queued(ctx context.Context, pc cluster.PC) ([]jobs.Job, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return nil, err
	}
	return jobs.Queued(ctx, pool, clientKinds(pc), maxOffered)
}

// Claim gives a queued job of the client of a sign-in to its computer to run: the host takes the source lock of the folder
// and, with the content on this server, the shared side of the gate of the sweep, and marks the job running. A computer runs
// one job at a time; ErrBusy says to ask again later.
func (h *Host) Claim(ctx context.Context, token string, jobID int64) (jobs.Job, catalog.Source, error) {
	return h.ClaimCall(ctx, token, jobID, "")
}

// ClaimCall is Claim for a call with a name: the same call again, sent because its answer was lost, gets the job that it
// claimed the first time.
func (h *Host) ClaimCall(ctx context.Context, token string, jobID int64, call string) (jobs.Job, catalog.Source, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return jobs.Job{}, catalog.Source{}, err
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return jobs.Job{}, catalog.Source{}, err
	}
	// The place of the client is taken before the database is asked, so that two claims of one computer cannot both win.
	r := &running{pc: pc, pool: pool, claimCall: call}
	r.mu.Lock()
	defer r.mu.Unlock()
	h.jobsMu.Lock()
	if has := h.active[pc.Name]; has != nil {
		h.jobsMu.Unlock()
		has.mu.Lock()
		defer has.mu.Unlock()
		if call != "" && has.claimCall == call && has.job.ID == jobID && !has.done {
			return has.job, has.src, nil
		}
		return jobs.Job{}, catalog.Source{}, ErrBusy
	}
	h.active[pc.Name] = r
	h.jobsMu.Unlock()
	claimed := false
	defer func() {
		if !claimed {
			h.jobsMu.Lock()
			delete(h.active, pc.Name)
			h.jobsMu.Unlock()
		}
	}()

	job, err := jobs.Get(ctx, pool, jobID)
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		return jobs.Job{}, catalog.Source{}, ErrNoSuchJob
	case err != nil:
		return jobs.Job{}, catalog.Source{}, err
	case job.State != jobs.StateQueued || !slices.Contains(clientKinds(pc), job.Kind) || job.SourceID == nil:
		return jobs.Job{}, catalog.Source{}, ErrNotQueued
	}
	cat := catalog.NewStore(pool)
	src, err := cat.GetSource(ctx, *job.SourceID)
	if err != nil {
		return jobs.Job{}, catalog.Source{}, err
	}
	if !src.Enabled && job.Kind == jobs.KindBackup {
		// The folder was switched off after the backup was queued, for example by a take-over: it does not run. A restore from a
		// folder that is off does: it is how the files of the old computer come to the new one.
		if _, err := pool.Exec(ctx, `UPDATE jobs SET state = 'canceled', error = 'the folder was switched off', finished_at = now()
			WHERE id = $1 AND state = 'queued'`, job.ID); err != nil {
			return jobs.Job{}, catalog.Source{}, err
		}
		return jobs.Job{}, catalog.Source{}, ErrSourceOff
	}
	lock, err := cat.LockSource(ctx, src.ID)
	if errors.Is(err, catalog.ErrBusy) {
		return jobs.Job{}, catalog.Source{}, ErrBusy
	}
	if err != nil {
		return jobs.Job{}, catalog.Source{}, err
	}
	// A backup stores content, so the repository must not be swept meanwhile; a restore reads only content that versions
	// refer to, which a sweep never takes.
	var gate *backup.Gate
	if pc.Storage == cluster.StorageServer && job.Kind == jobs.KindBackup {
		gate = h.gateOf(pc)
		if !gate.TryEnter() {
			lock.Unlock()
			return jobs.Job{}, catalog.Source{}, ErrBusy
		}
	}
	release := func() {
		if gate != nil {
			gate.Leave()
		}
		lock.Unlock()
	}
	tag, err := pool.Exec(ctx, `UPDATE jobs SET state = 'running', started_at = now(), phase = '' WHERE id = $1 AND state = 'queued'`, job.ID)
	if err != nil {
		release()
		return jobs.Job{}, catalog.Source{}, err
	}
	if tag.RowsAffected() == 0 {
		release()
		return jobs.Job{}, catalog.Source{}, ErrNotQueued
	}
	job.State = jobs.StateRunning
	now := h.now()
	r.job, r.src, r.lock, r.gate, r.started, r.last = job, src, lock, gate, now, now
	claimed = true
	h.log.Info("a client runs a job", "client", pc.Name, "job", job.ID, "kind", job.Kind, "source", src.ID)
	return job, src, nil
}

// runningJob is the job that the client of a sign-in runs now, locked; the caller unlocks r.mu.
func (h *Host) runningJob(ctx context.Context, token string, jobID int64) (*running, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return nil, err
	}
	h.jobsMu.Lock()
	r := h.active[pc.Name]
	h.jobsMu.Unlock()
	if r == nil {
		return nil, ErrJobNotRunning
	}
	r.mu.Lock()
	if r.done || r.job.ID != jobID {
		r.mu.Unlock()
		return nil, ErrJobNotRunning
	}
	return r, nil
}

// Event is a line of the log of a job.
type Event struct{ Level, Message string }

// Report is what a computer says about a job while it runs. Phase and Progress are left as they are when they are empty;
// Progress is a backup.Progress in JSON.
type Report struct {
	Phase    string
	Progress json.RawMessage
	Events   []Event
}

// checkProgress checks that the progress of a job is the progress that its kind reports.
func checkProgress(kind string, raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var err error
	if kind == jobs.KindRestore {
		var p restore.Progress
		err = dec.Decode(&p)
	} else {
		var p backup.Progress
		err = dec.Decode(&p)
	}
	if err != nil {
		return fmt.Errorf("%w: the progress is not the progress of a %s: %v", ErrInvalid, kind, err)
	}
	return nil
}

func (rep Report) check() error {
	if err := checkField("phase", rep.Phase, false, maxPhase); err != nil {
		return err
	}
	if len(rep.Events) > maxEvents {
		return fmt.Errorf("%w: at most %d lines of the log in one report", ErrInvalid, maxEvents)
	}
	for _, e := range rep.Events {
		switch {
		case e.Level != "info" && e.Level != "warn" && e.Level != "error":
			return fmt.Errorf("%w: %q is not a level of the log (info, warn or error)", ErrInvalid, e.Level)
		case len(e.Message) > maxEventMessage || strings.TrimSpace(e.Message) == "":
			return fmt.Errorf("%w: a line of the log is empty or longer than %d bytes", ErrInvalid, maxEventMessage)
		case strings.IndexFunc(e.Message, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) >= 0:
			return fmt.Errorf("%w: a line of the log holds a control character", ErrInvalid)
		}
	}
	return nil
}

// Report records what the computer says about the job it runs, and that it is still there. cancel says that somebody stopped
// the job on the pages: the computer stops it and finishes it as canceled.
func (h *Host) Report(ctx context.Context, token string, jobID int64, rep Report) (cancel bool, err error) {
	if err := rep.check(); err != nil {
		return false, err
	}
	r, err := h.runningJob(ctx, token, jobID)
	if err != nil {
		return false, err
	}
	defer r.mu.Unlock()
	if err := checkProgress(r.job.Kind, rep.Progress); err != nil {
		return false, err
	}
	var progress any
	if len(rep.Progress) > 0 {
		progress = []byte(rep.Progress)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE jobs SET phase = CASE WHEN $2 = '' THEN phase ELSE $2 END, progress = coalesce($3::jsonb, progress)
		WHERE id = $1 AND state = 'running'`, jobID, rep.Phase, progress); err != nil {
		return false, fmt.Errorf("host: record the report of job %d: %w", jobID, err)
	}
	if len(rep.Events) > 0 {
		rows := make([][]any, len(rep.Events))
		for i, e := range rep.Events {
			rows[i] = []any{jobID, e.Level, e.Message}
		}
		if _, err := r.pool.CopyFrom(ctx, pgx.Identifier{"job_events"}, []string{"job_id", "level", "message"}, pgx.CopyFromRows(rows)); err != nil {
			return false, fmt.Errorf("host: record the log of job %d: %w", jobID, err)
		}
	}
	r.last = h.now()
	h.seen(ctx, r.pc.Name)
	return r.cancel, nil
}

// seen records in the register that a client is there, at most every seenEvery: while a computer runs a long job it does not
// sync, and it would look offline.
func (h *Host) seen(ctx context.Context, name string) {
	now := h.now()
	h.seenMu.Lock()
	if last, ok := h.seenAt[name]; ok && now.Sub(last) < seenEvery {
		h.seenMu.Unlock()
		return
	}
	h.seenAt[name] = now
	h.seenMu.Unlock()
	if err := h.reg.TouchPC(ctx, name); err != nil && ctx.Err() == nil {
		h.log.Warn("that a client is there could not be recorded", "client", name, "error", err)
	}
}

// CancelJob stops a job of a client for actor, a person on the pages who may: a queued job is canceled at once, a running
// one when the computer next reports (Report), or at once when the computer has been silent for silentFor. It says whether
// there was something to stop.
func (h *Host) CancelJob(ctx context.Context, pc cluster.PC, actor string, jobID int64) (bool, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return false, err
	}
	tag, err := pool.Exec(ctx, `UPDATE jobs SET state = 'canceled', error = 'canceled', finished_at = now() WHERE id = $1 AND state = 'queued'`, jobID)
	if err != nil {
		return false, err
	}
	stopped := tag.RowsAffected() > 0
	if !stopped {
		h.jobsMu.Lock()
		r := h.active[pc.Name]
		h.jobsMu.Unlock()
		if r != nil {
			r.mu.Lock()
			if !r.done && r.job.ID == jobID {
				r.cancel, stopped = true, true
				if h.now().Sub(r.last) > silentFor {
					if err := h.end(ctx, r, OutcomeCanceled, "canceled; the computer did not answer", nil); err != nil {
						h.log.Error("a canceled job of a client could not be ended", "client", pc.Name, "job", jobID, "error", err)
					}
				}
			}
			r.mu.Unlock()
		}
		if !stopped {
			stopped = h.cancelVerify(pc.Name, jobID)
		}
	}
	if stopped {
		job, _ := jobs.Get(ctx, pool, jobID)
		_ = audit.New(pool, h.log).Record(ctx, audit.Event{Actor: actor, Action: audit.ActionJobCancel, TargetType: "job",
			TargetID: fmt.Sprint(jobID), SourceID: job.SourceID, Detail: map[string]any{"client": pc.Name}})
	}
	return stopped, nil
}

// How a job of a client ended (Outcome.State).
const (
	// OutcomeSucceeded: the backup committed its recovery point (Outcome.PointID).
	OutcomeSucceeded = "succeeded"
	// OutcomeUnchanged: a scheduled backup found nothing new and recorded nothing; the job is forgotten, as on a server.
	OutcomeUnchanged = "unchanged"
	// OutcomeFailed: the job failed (Outcome.Error says why).
	OutcomeFailed = "failed"
	// OutcomeCanceled: the person stopped the job on the computer.
	OutcomeCanceled = "canceled"
)

// Outcome is how the computer says a job ended. PointID is the point that a backup committed; Restore is what a restore did,
// Verify what a verification found and Sweep what a cleanup of the computer's own shared folder freed.
type Outcome struct {
	State   string
	Error   string
	PointID int64
	Restore *restore.Result
	Verify  *backup.VerifyResult
	Sweep   *backup.SweepStats
}

// Finish ends the job that the computer ran: its result is recorded, an unfinished recovery point of the folder is removed,
// and the lock and the gate are given back.
func (h *Host) Finish(ctx context.Context, token string, jobID int64, out Outcome) error {
	switch out.State {
	case OutcomeSucceeded, OutcomeUnchanged, OutcomeCanceled:
	case OutcomeFailed:
		if strings.TrimSpace(out.Error) == "" {
			return fmt.Errorf("%w: a failed job says why", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: %q is not how a job ends (succeeded, unchanged, failed or canceled)", ErrInvalid, out.State)
	}
	if len(out.Error) > maxJobError {
		out.Error = out.Error[:maxJobError]
	}
	r, err := h.runningJob(ctx, token, jobID)
	if errors.Is(err, ErrJobNotRunning) {
		if pc, perr := h.Client(ctx, token); perr == nil {
			h.jobsMu.Lock()
			last := h.finished[pc.Name]
			h.jobsMu.Unlock()
			if last.job == jobID && last.state == out.State {
				return nil // the same finish again: the answer to the first was lost
			}
		}
		return err
	}
	if err != nil {
		return err
	}
	defer r.mu.Unlock()
	if err := h.finish(ctx, r, out); err != nil {
		return err
	}
	h.jobsMu.Lock()
	h.finished[r.pc.Name] = ended{job: jobID, state: out.State}
	h.jobsMu.Unlock()
	return nil
}

// finish ends a running job as the computer said, with r.mu held.
func (h *Host) finish(ctx context.Context, r *running, out Outcome) error {
	if r.job.Kind != jobs.KindBackup {
		if out.State == OutcomeUnchanged {
			return fmt.Errorf("%w: a %s does not end unchanged", ErrInvalid, r.job.Kind)
		}
		if r.job.Kind == jobs.KindRestore {
			return h.endRestore(ctx, r, out.State, out.Error, out.Restore)
		}
		return h.endFolderJob(ctx, r, out)
	}
	var point *catalog.Point
	if out.State == OutcomeSucceeded {
		if r.committed == 0 || out.PointID != r.committed {
			return fmt.Errorf("%w: a backup that succeeded names the recovery point that it committed (catalog/commit)", ErrInvalid)
		}
		p, err := catalog.NewStore(r.pool).GetPoint(ctx, out.PointID)
		if err != nil {
			return err
		}
		point = &p
	}
	return h.end(ctx, r, out.State, out.Error, point)
}

// end ends a running job, with r.mu held. It is used when the computer finishes the job, when the job was not reported for
// too long, and when the host stops.
func (h *Host) end(ctx context.Context, r *running, state, reason string, point *catalog.Point) error {
	switch r.job.Kind {
	case jobs.KindRestore:
		return h.endRestore(ctx, r, state, reason, nil)
	case jobs.KindVerify, jobs.KindPrune:
		return h.endFolderJob(ctx, r, Outcome{State: state, Error: reason})
	}
	base := context.WithoutCancel(ctx)
	// No read of the catalog starts any more, and the ones that run are waited for before the lock is given back.
	r.done = true
	r.ops.Wait()
	// sweepAfter: the limit of the folder deleted versions, so their content can go, once the gate is given back.
	sweepAfter := false
	defer func() {
		if r.gate != nil {
			r.gate.Leave()
		}
		r.lock.Unlock()
		h.jobsMu.Lock()
		if h.active[r.pc.Name] == r {
			delete(h.active, r.pc.Name)
		}
		h.jobsMu.Unlock()
		switch {
		case r.crowded.Load():
			// There was no room: what interrupted backups left is not worth keeping now.
			h.background(func(ctx context.Context) {
				var st MaintainStats
				h.maintainPC(ctx, r.pc, 0, true, &st)
			})
		case sweepAfter:
			h.maintainSoon(r.pc, r.src.ID)
		}
	}()
	cat := catalog.NewStore(r.pool)
	took := max(h.now().Sub(r.started), time.Nanosecond)

	// A recovery point that the job left unfinished is removed, under the lock the job held.
	if state != OutcomeSucceeded {
		pointState := catalog.StateFailed
		if state == OutcomeCanceled || state == OutcomeUnchanged {
			pointState = catalog.StateAborted
		}
		actx, cancel := context.WithTimeout(base, abortTimeout)
		if err := h.abortBuilding(actx, cat, r, pointState, reason); err != nil {
			h.log.Error("an unfinished recovery point of a client could not be removed", "client", r.pc.Name, "job", r.job.ID, "error", err)
		}
		cancel()
		if state != OutcomeUnchanged && r.pc.Storage == cluster.StorageServer {
			// Pieces of a large file may be there without their list: the next sweep looks for them.
			if repo, err := h.repoOf(r.pc); err == nil {
				if err := repo.MarkChunks(); err != nil {
					h.log.Warn("the pieces of an unfinished backup of a client could not be marked", "client", r.pc.Name, "error", err)
				}
			}
		}
	}
	// Recording the end has its own time, so that a long removal does not leave the job marked running.
	ctx, cancel := context.WithTimeout(base, finishTimeout)
	defer cancel()
	end := catalog.RunEnd{Duration: took}
	if state == OutcomeSucceeded || state == OutcomeUnchanged {
		end.WalkStarted = r.started
	}
	if err := cat.RecordRun(ctx, r.src.ID, end); err != nil {
		h.log.Warn("the end of a backup of a client could not be recorded on its folder", "client", r.pc.Name, "source", r.src.ID, "error", err)
	}

	if state == OutcomeUnchanged {
		if _, err := r.pool.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, r.job.ID); err != nil {
			return fmt.Errorf("host: forget job %d of the client %s: %w", r.job.ID, r.pc.Name, err)
		}
		h.log.Info("a client found nothing new to back up", "client", r.pc.Name, "job", r.job.ID)
		return nil
	}
	jobState, errText := state, any(nil)
	if state != OutcomeSucceeded {
		errText = reason
		if state == OutcomeCanceled && reason == "" {
			errText = "canceled"
		}
	}
	var pointID any
	if point != nil {
		pointID = point.ID
	}
	if _, err := r.pool.Exec(ctx, `UPDATE jobs SET state = $2, error = $3, point_id = coalesce($4, point_id), finished_at = now()
		WHERE id = $1 AND state = 'running'`, r.job.ID, jobState, errText, pointID); err != nil {
		return fmt.Errorf("host: record the end of job %d of the client %s: %w", r.job.ID, r.pc.Name, err)
	}

	sourceID := r.src.ID
	rec := audit.New(r.pool, h.log)
	if point == nil {
		_ = rec.Record(ctx, audit.Event{Actor: r.job.RequestedBy, Action: audit.ActionBackupFinish, TargetType: "source", TargetID: fmt.Sprint(sourceID),
			SourceID: &sourceID, Result: audit.ResultFailed, Duration: took,
			Detail: map[string]any{"job": r.job.ID, "error": fmt.Sprint(errText), "client": r.pc.Name}})
		h.log.Warn("a job of a client ended without a recovery point", "client", r.pc.Name, "job", r.job.ID, "state", state, "reason", errText)
		return nil
	}
	_ = rec.Record(ctx, audit.Event{Actor: r.job.RequestedBy, Action: audit.ActionBackupFinish, TargetType: "point", TargetID: fmt.Sprint(point.ID),
		SourceID: &sourceID, Result: audit.ResultOK, Duration: took,
		Detail: map[string]any{"job": r.job.ID, "seq": point.Seq, "files": point.FileCount, "added": point.AddedCount, "modified": point.ModifiedCount,
			"deleted": point.DeletedCount, "skipped": point.SkippedCount, "bytes": point.TotalBytes, "new_bytes": point.NewObjectBytes,
			"new_objects": point.NewObjectCount, "client": r.pc.Name}})
	h.log.Info("a client finished a backup", "client", r.pc.Name, "job", r.job.ID, "point", point.ID)

	// The version limit of the folder, for the files that the backup changed, under the lock the job still holds, as on a
	// server. What it cannot do now, the maintenance does.
	if src, err := cat.GetSource(ctx, sourceID); err == nil && src.MaxVersions != nil {
		started := h.now()
		res, perr := cat.PruneVersions(ctx, r.lock, catalog.PruneOptions{Max: *src.MaxVersions, SinceSeq: point.Seq})
		if res.Versions > 0 || perr != nil {
			_ = h.recordPrune(ctx, cat, sourceID, map[string]any{"limit": *src.MaxVersions, "since_seq": point.Seq, "client": r.pc.Name},
				res.Versions, res.Files, res.PointsMarked, started, perr)
		}
		if perr != nil {
			h.log.Warn("the old versions of a folder of a client could not be deleted after its backup", "client", r.pc.Name, "source", sourceID, "error", perr)
		}
		sweepAfter = res.Versions > 0
	}
	return nil
}

// abortBuilding marks the recovery points of the folder of a job that are still being built failed or aborted, and
// removes what they wrote.
func (h *Host) abortBuilding(ctx context.Context, cat *catalog.Store, r *running, state, reason string) error {
	rows, err := r.pool.Query(ctx, `SELECT id FROM recovery_points WHERE source_id = $1 AND state = 'building'`, r.src.ID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if reason == "" {
		reason = "the job was stopped on the computer"
	}
	for _, id := range ids {
		if err := cat.FailPoint(ctx, r.lock, catalog.Point{ID: id, SourceID: r.src.ID}, state, truncateReason(reason)); err != nil {
			return err
		}
	}
	return nil
}

func truncateReason(s string) string {
	if len(s) > maxJobError {
		return s[:maxJobError]
	}
	return s
}

// CheckReports ends, as failed, the jobs of the clients that were not reported for ReportWithin, and says how many.
func (h *Host) CheckReports(ctx context.Context) int {
	h.jobsMu.Lock()
	list := make([]*running, 0, len(h.active))
	for _, r := range h.active {
		list = append(list, r)
	}
	h.jobsMu.Unlock()
	ended := 0
	for _, r := range list {
		r.mu.Lock()
		if !r.done && r.lock != nil && h.now().Sub(r.last) > ReportWithin {
			if err := h.end(ctx, r, OutcomeFailed, fmt.Sprintf("the computer did not report for %d minutes, so the job was ended", ReportWithin/time.Minute), nil); err != nil {
				h.log.Error("a job of a client that stopped reporting could not be ended", "client", r.pc.Name, "job", r.job.ID, "error", err)
			}
			ended++
		}
		r.mu.Unlock()
	}
	return ended
}

// endLost ends, as failed, the job that this host holds for a computer that says that it runs none: the program on it ended
// without a word, for example because the computer was switched off. A job that was heard of a moment ago is left alone.
func (h *Host) endLost(ctx context.Context, name string) {
	h.jobsMu.Lock()
	r := h.active[name]
	h.jobsMu.Unlock()
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done || r.lock == nil || h.now().Sub(r.last) <= silentFor {
		return
	}
	if err := h.end(ctx, r, OutcomeFailed, "the program on the computer ended while the job ran", nil); err != nil {
		h.log.Error("a job of a client that runs it no more could not be ended", "client", name, "job", r.job.ID, "error", err)
	}
}

// Run ends the jobs that are not reported, and looks after the clients every MaintainEvery, until ctx ends.
func (h *Host) Run(ctx context.Context) {
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	maintain := time.NewTimer(maintainFirst)
	defer maintain.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n := h.CheckReports(ctx); n > 0 {
				h.log.Warn("jobs of clients that stopped reporting were ended", "count", n)
			}
		case <-maintain.C:
			h.Maintain(ctx)
			maintain.Reset(MaintainEvery)
		}
	}
}

// endAll ends every job that the clients run now, as failed.
func (h *Host) endAll(ctx context.Context, reason string) {
	h.jobsMu.Lock()
	list := make([]*running, 0, len(h.active))
	for _, r := range h.active {
		list = append(list, r)
	}
	h.jobsMu.Unlock()
	for _, r := range list {
		r.mu.Lock()
		if !r.done && r.lock != nil {
			if err := h.end(ctx, r, OutcomeFailed, reason, nil); err != nil {
				h.log.Error("a job of a client could not be ended", "client", r.pc.Name, "job", r.job.ID, "error", err)
			}
		}
		r.mu.Unlock()
	}
}

// endRestore ends a restore that a computer ran, with r.mu held: its result and what it did are recorded, and the lock is
// given back.
func (h *Host) endRestore(ctx context.Context, r *running, state, reason string, res *restore.Result) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	r.done = true
	r.ops.Wait()
	defer func() {
		r.lock.Unlock()
		h.jobsMu.Lock()
		if h.active[r.pc.Name] == r {
			delete(h.active, r.pc.Name)
		}
		h.jobsMu.Unlock()
	}()
	if res == nil {
		res = &restore.Result{}
	}
	var errText any
	if state != OutcomeSucceeded {
		errText = reason
		if state == OutcomeCanceled && reason == "" {
			errText = "canceled"
		}
	}
	if _, err := r.pool.Exec(ctx, `UPDATE jobs SET state = $2, error = $3, finished_at = now() WHERE id = $1 AND state = 'running'`,
		r.job.ID, state, errText); err != nil {
		return fmt.Errorf("host: record the end of job %d of the client %s: %w", r.job.ID, r.pc.Name, err)
	}
	req, _ := RestoreRequest(r.job)
	actor := r.job.RequestedBy
	result := audit.ResultOK
	detail := map[string]any{"job": r.job.ID, "dest": req.DestName, "created": res.Created, "overwritten": res.Overwritten, "renamed": res.Renamed,
		"skipped": res.Skipped, "failed": res.Failed, "bytes": res.Bytes, "client": r.pc.Name}
	if state != OutcomeSucceeded {
		result, detail["error"] = audit.ResultFailed, fmt.Sprint(errText)
	}
	sourceID := r.src.ID
	_ = audit.New(r.pool, h.log).Record(ctx, audit.Event{Actor: actor, Action: audit.ActionRestoreFinish, TargetType: "point",
		TargetID: fmt.Sprint(req.PointID), SourceID: &sourceID, Result: result, Detail: detail, Duration: max(h.now().Sub(r.started), time.Nanosecond)})
	h.log.Info("a client finished a restore", "client", r.pc.Name, "job", r.job.ID, "state", state)
	return nil
}
