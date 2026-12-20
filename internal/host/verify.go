package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/audit"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/jobs"
)

// The verifications of the clients, and the jobs on a computer's own shared folder (1.5.1). A recovery point whose content is
// on this server is verified by this server, in the background and one at a time; one whose content is in the computer's own
// shared folder is verified by the computer, which alone reaches it. The computer also deletes there the content that no
// version needs any more, when the host deleted versions (a job of the kind prune, queued by the maintenance).

// ErrNotCommitted: only a recovery point that was committed can be verified.
var ErrNotCommitted = errors.New("host: only committed recovery points can be verified")

// verifyParams are the parameters of a verification, as the service writes them, so that the pages read both the same way.
type verifyParams struct {
	PointID int64 `json:"point_id"`
	Deep    bool  `json:"deep"`
}

// pruneParams are the parameters of a cleanup; Sweep says that the computer deletes content only: the host deleted the
// versions already.
type pruneParams struct {
	SourceID int64 `json:"source_id"`
	Sweep    bool  `json:"sweep"`
}

// VerifyRequest is the recovery point that a job of the kind verify checks, and whether it reads every object again.
func VerifyRequest(j jobs.Job) (pointID int64, deep, ok bool) {
	if j.Kind != jobs.KindVerify {
		return 0, false, false
	}
	var p verifyParams
	if err := json.Unmarshal(j.Params, &p); err != nil {
		return 0, false, false
	}
	return p.PointID, p.Deep, true
}

// verifyKey names a verification that this host runs.
type verifyKey struct {
	client string
	job    int64
}

// StartVerifyAs queues a verification of a recovery point of a folder of a client for actor, a person on the pages who may
// back the folder up. A point that has one queued or running gets that one back.
func (h *Host) StartVerifyAs(ctx context.Context, pc cluster.PC, actor string, sourceID, pointID int64, deep bool) (jobs.Job, bool, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return jobs.Job{}, false, err
	}
	p, err := catalog.NewStore(pool).GetPoint(ctx, pointID)
	switch {
	case err != nil:
		return jobs.Job{}, false, err
	case p.SourceID != sourceID:
		return jobs.Job{}, false, catalog.ErrNotFound
	case p.State != catalog.StateCommitted:
		return jobs.Job{}, false, ErrNotCommitted
	}
	job, created, err := jobs.Enqueue(ctx, pool, jobs.NewJob{Kind: jobs.KindVerify, SourceID: &sourceID, PointID: &pointID,
		Params: verifyParams{PointID: pointID, Deep: deep}, RequestedBy: actor})
	if err != nil || !created {
		return job, false, err
	}
	h.recordClient(ctx, pc, audit.Event{Actor: actor, Action: audit.ActionVerifyRequest, TargetType: "point", TargetID: fmt.Sprint(pointID),
		SourceID: &sourceID, Detail: map[string]any{"job": job.ID, "deep": deep, "seq": p.Seq, "client": pc.Name}})
	if pc.Storage == cluster.StorageFolder {
		h.Wake(pc.Name)
		return job, true, nil
	}
	h.background(func(ctx context.Context) { h.runVerify(ctx, pc, pool, job.ID) })
	return job, true, nil
}

// resumeVerifies runs the verifications that were queued when an earlier process of this host ended. It is called by ready,
// so it asks for nothing that needs ready.
func (h *Host) resumeVerifies(pc cluster.PC, pool *pgxpool.Pool) {
	if pc.Storage != cluster.StorageServer {
		return
	}
	h.background(func(ctx context.Context) {
		list, err := jobs.Queued(ctx, pool, []string{jobs.KindVerify}, 100)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Warn("the queued verifications of a client could not be listed", "client", pc.Name, "error", err)
			}
			return
		}
		for _, j := range list {
			h.runVerify(ctx, pc, pool, j.ID)
		}
	})
}

// cancelVerify stops a verification that this host runs, and says whether it does.
func (h *Host) cancelVerify(client string, job int64) bool {
	h.verifyMu.Lock()
	defer h.verifyMu.Unlock()
	cancel, ok := h.verifying[verifyKey{client, job}]
	if ok {
		cancel()
	}
	return ok
}

// runVerify runs a queued verification of a client whose content is on this server.
func (h *Host) runVerify(ctx context.Context, pc cluster.PC, pool *pgxpool.Pool, jobID int64) {
	select {
	case h.verifyOne <- struct{}{}:
		defer func() { <-h.verifyOne }()
	case <-ctx.Done():
		return
	}
	job, err := jobs.Get(ctx, pool, jobID)
	if err != nil {
		h.log.Warn("a verification of a client could not be read", "client", pc.Name, "job", jobID, "error", err)
		return
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	key := verifyKey{pc.Name, jobID}
	h.verifyMu.Lock()
	h.verifying[key] = cancel
	h.verifyMu.Unlock()
	defer func() {
		h.verifyMu.Lock()
		delete(h.verifying, key)
		h.verifyMu.Unlock()
	}()
	tag, err := pool.Exec(ctx, `UPDATE jobs SET state = 'running', started_at = now(), phase = '' WHERE id = $1 AND state = 'queued'`, jobID)
	if err != nil || tag.RowsAffected() == 0 {
		return // canceled while it waited, or run by somebody else
	}
	started := h.now()
	rep := &dbReporter{h: h, pool: pool, job: jobID}
	var res backup.VerifyResult
	pointID, deep, _ := VerifyRequest(job)
	repo, err := h.repoOf(pc)
	if err == nil {
		res, err = backup.New(backup.Config{Catalog: catalog.NewStore(pool), Repository: repo, Logger: h.log}).Verify(run, pointID, deep, rep)
	}
	out := Outcome{State: OutcomeSucceeded, Verify: &res}
	switch {
	case err != nil && ctx.Err() != nil:
		out = Outcome{State: OutcomeFailed, Error: "the server stopped while the verification ran"}
	case err != nil && run.Err() != nil:
		out = Outcome{State: OutcomeCanceled}
	case err != nil:
		out = Outcome{State: OutcomeFailed, Error: truncateReason(err.Error())}
	default:
		for _, problem := range res.Problems {
			rep.Event("error", problem)
		}
		rep.Event("info", res.Summary())
		if err := res.Err(); err != nil {
			out.State, out.Error = OutcomeFailed, err.Error()
		}
	}
	end, done := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer done()
	if err := h.recordFolderJob(end, pc, pool, job, out, max(h.now().Sub(started), time.Nanosecond)); err != nil {
		h.log.Error("the end of a verification of a client could not be recorded", "client", pc.Name, "job", jobID, "error", err)
	}
}

// endFolderJob ends a verification or a cleanup that a computer ran on its own shared folder, with r.mu held: its result is
// recorded, and the lock is given back.
func (h *Host) endFolderJob(ctx context.Context, r *running, out Outcome) error {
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
	return h.recordFolderJob(ctx, r.pc, r.pool, r.job, out, max(h.now().Sub(r.started), time.Nanosecond))
}

// recordFolderJob records how a verification or a cleanup ended, on its job and in the audit trail of the client.
func (h *Host) recordFolderJob(ctx context.Context, pc cluster.PC, pool *pgxpool.Pool, job jobs.Job, out Outcome, took time.Duration) error {
	var errText any
	if out.State != OutcomeSucceeded {
		errText = out.Error
		if out.State == OutcomeCanceled && out.Error == "" {
			errText = "canceled"
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET state = $2, error = $3, finished_at = now() WHERE id = $1 AND state = 'running'`,
		job.ID, out.State, errText); err != nil {
		return fmt.Errorf("host: record the end of job %d of the client %s: %w", job.ID, pc.Name, err)
	}
	e := audit.Event{Actor: job.RequestedBy, SourceID: job.SourceID, Result: audit.ResultOK, Duration: took}
	detail := map[string]any{"job": job.ID, "client": pc.Name}
	if out.State != OutcomeSucceeded {
		e.Result, detail["error"] = audit.ResultFailed, fmt.Sprint(errText)
	}
	if job.Kind == jobs.KindVerify {
		pointID, deep, _ := VerifyRequest(job)
		e.Action, e.TargetType, e.TargetID = audit.ActionVerifyFinish, "point", fmt.Sprint(pointID)
		detail["deep"] = deep
		if v := out.Verify; v != nil {
			detail["objects"], detail["missing"], detail["corrupt"], detail["manifest_ok"] = v.Objects, v.Missing, v.Corrupt, v.ManifestOK
		}
	} else {
		e.Action, e.TargetType = audit.ActionRetentionPrune, "repository"
		if s := out.Sweep; s != nil {
			detail["objects_freed"], detail["bytes_freed"] = s.Objects, s.Bytes
		}
	}
	e.Detail = detail
	_ = audit.New(pool, h.log).Record(ctx, e)
	h.log.Info("a job of a client ended", "client", pc.Name, "job", job.ID, "kind", job.Kind, "state", out.State)
	return nil
}

// dbReporter writes the progress of a job that this host runs for a client.
type dbReporter struct {
	h    *Host
	pool *pgxpool.Pool
	job  int64
}

func (r *dbReporter) exec(sql string, args ...any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := r.pool.Exec(ctx, sql, args...); err != nil {
		r.h.log.Warn("the progress of a job of a client could not be recorded", "job", r.job, "error", err)
	}
}

func (r *dbReporter) Phase(name string) {
	r.exec(`UPDATE jobs SET phase = $2 WHERE id = $1 AND state = 'running'`, r.job, name)
}

func (r *dbReporter) Progress(p backup.Progress) {
	if raw, err := json.Marshal(p); err == nil {
		r.exec(`UPDATE jobs SET progress = $2::jsonb WHERE id = $1 AND state = 'running'`, r.job, raw)
	}
}

func (r *dbReporter) Event(level, message string) {
	message = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\t' {
			return ' '
		}
		return c
	}, message)
	if len(message) > maxEventMessage {
		message = strings.ToValidUTF8(message[:maxEventMessage], "")
	}
	r.exec(`INSERT INTO job_events (job_id, level, message) VALUES ($1, $2, $3)`, r.job, level, message)
}

// queueSweep asks the computer to delete from its own shared folder the content that no version needs any more; the host
// cannot reach that folder. Nothing is queued while such a job waits already.
func (h *Host) queueSweep(ctx context.Context, pc cluster.PC, pool *pgxpool.Pool, sourceID int64) error {
	_, created, err := jobs.Enqueue(ctx, pool, jobs.NewJob{Kind: jobs.KindPrune, SourceID: &sourceID,
		Params: pruneParams{SourceID: sourceID, Sweep: true}, RequestedBy: maintainActor})
	if err != nil {
		return fmt.Errorf("host: queue the cleanup of the shared folder of the client %s: %w", pc.Name, err)
	}
	if created {
		h.Wake(pc.Name)
	}
	return nil
}

// keepInterrupted is how long content that no version refers to stays after a backup that did not finish, so that the next
// one goes on with what it stored instead of sending it again.
const keepInterrupted = 7 * 24 * time.Hour

// interrupted says whether the newest backup of a folder of the client did not finish and is recent.
func interrupted(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var yes bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM sources s JOIN LATERAL (
			SELECT p.state, p.captured_at FROM recovery_points p WHERE p.source_id = s.id ORDER BY p.seq DESC LIMIT 1) l ON true
		WHERE l.state <> 'committed' AND l.captured_at > now() - make_interval(secs => $1))`, keepInterrupted.Seconds()).Scan(&yes)
	return yes, err
}

// sweepCatalog is the catalog of a client for a sweep: while a backup of the client was interrupted, the content that was
// stored in the last days is left out of what no version needs.
type sweepCatalog struct {
	*catalog.Store
	keep bool
}

func (c sweepCatalog) UnreferencedObjects(ctx context.Context, after []byte, limit int) ([]catalog.ObjectRef, error) {
	if !c.keep {
		return c.Store.UnreferencedObjects(ctx, after, limit)
	}
	if after == nil {
		after = []byte{}
	}
	rows, err := c.Pool().Query(ctx, `SELECT o.sha256, o.size FROM objects o
		WHERE o.sha256 > $1 AND o.created_at <= now() - make_interval(secs => $3)
		  AND NOT EXISTS (SELECT 1 FROM node_versions v WHERE v.sha256 = o.sha256)
		ORDER BY o.sha256 LIMIT $2`, after, limit, keepInterrupted.Seconds())
	if err != nil {
		return nil, fmt.Errorf("host: list the content that no version needs: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.ObjectRef, error) {
		var o catalog.ObjectRef
		err := r.Scan(&o.SHA256, &o.Size)
		return o, err
	})
}

// sweepView is the catalog for a sweep of the content of a client; all leaves nothing out.
func (h *Host) sweepView(ctx context.Context, pool *pgxpool.Pool, all bool) (sweepCatalog, error) {
	v := sweepCatalog{Store: catalog.NewStore(pool)}
	if all {
		return v, nil
	}
	var err error
	v.keep, err = interrupted(ctx, pool)
	return v, err
}
