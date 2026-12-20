package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"timevault/internal/audit"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/jobs"
	"timevault/internal/restore"
)

// The restores of the clients (docs/client-plan.md, 3.6). A restore runs on the computer of the person, into a new folder
// below its restore folder. The pages plan it from the catalog alone (restore.Config.Remote: what is at the destination is
// not known here) and queue it; the computer claims it like a backup, runs restore.Manager.Execute with the catalog and the
// content over HTTP, sends the outcome of every item (jobs/items) and finishes it. While it runs the host holds the source
// lock of the folder, so that the maintenance deletes no version that the restore reads.

// ErrNoRestoreFolder: the computer has not said where its restores go (SyncRequest.RestoreRoot).
var ErrNoRestoreFolder = errors.New("host: the computer has not said yet where its restores go")

// restoreParams are the parameters of a restore job, as the service writes them, so that the pages read both the same way.
type restoreParams struct {
	Request restore.Request `json:"request"`
	Actor   string          `json:"actor"`
	Remote  string          `json:"remote"`
	Digest  string          `json:"plan_digest"`
	Totals  restore.Totals  `json:"plan_totals"`
}

// RestoreRequest is the restore that a job of kind restore asks the computer to run.
func RestoreRequest(j jobs.Job) (restore.Request, bool) {
	if j.Kind != jobs.KindRestore {
		return restore.Request{}, false
	}
	var p restoreParams
	if err := json.Unmarshal(j.Params, &p); err != nil {
		return restore.Request{}, false
	}
	return p.Request, true
}

// newRestoreKey is the key of the confirmations of the restores that the pages of this process plan. It lives as long as
// the process: a confirmation is used within minutes of its plan.
func newRestoreKey() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err) // crypto/rand does not fail on the systems this runs on
	}
	return k
}

// restoreOf is the restore.Manager that plans the restores of a client onto its computer.
func (h *Host) restoreOf(ctx context.Context, pc cluster.PC) (*restore.Manager, error) {
	if pc.RestoreRoot == "" {
		return nil, ErrNoRestoreFolder
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return nil, err
	}
	return restore.New(restore.Config{Catalog: catalog.NewStore(pool), Pool: pool, Root: pc.RestoreRoot, Remote: true,
		TokenKey: h.restoreKey, Logger: h.log, Now: h.now})
}

// PreviewRestore plans a restore of a folder of a client onto its computer, for actor, and gives the confirmation that
// StartRestore takes. The plan knows nothing of the destination: the computer applies the policy when it restores.
func (h *Host) PreviewRestore(ctx context.Context, pc cluster.PC, actor string, req restore.Request) (restore.Plan, string, error) {
	m, err := h.restoreOf(ctx, pc)
	if err != nil {
		return restore.Plan{}, "", err
	}
	plan, err := m.Preview(ctx, req)
	if err != nil {
		return plan, "", err
	}
	h.recordClient(ctx, pc, audit.Event{Actor: actor, Action: audit.ActionRestorePreview, TargetType: "point", TargetID: fmt.Sprint(req.PointID),
		SourceID: &req.SourceID, Detail: map[string]any{"paths": plan.Request.Paths, "dest": plan.Request.DestName, "items": plan.Totals.Items, "client": pc.Name}})
	return plan, m.IssueToken(plan, actor), nil
}

// StartRestore queues a restore that PreviewRestore planned for actor, with its confirmation. The plan cannot see what is at
// the destination, so a restore that replaces files has to be confirmed whatever the plan says (confirmOverwrite).
func (h *Host) StartRestore(ctx context.Context, pc cluster.PC, actor string, req restore.Request, token string, confirmOverwrite bool) (jobs.Job, error) {
	m, err := h.restoreOf(ctx, pc)
	if err != nil {
		return jobs.Job{}, err
	}
	plan, err := m.Confirm(ctx, req, token, actor)
	if err != nil {
		return jobs.Job{}, err
	}
	if plan.Request.Policy == restore.PolicyOverwrite && !confirmOverwrite {
		return jobs.Job{}, fmt.Errorf("%w: replacing the files that are at the destination must be confirmed explicitly", restore.ErrNotConfirmed)
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return jobs.Job{}, err
	}
	sourceID, pointID := plan.Request.SourceID, plan.Request.PointID
	if err := audit.New(pool, h.log).Record(ctx, audit.Event{Actor: actor, Action: audit.ActionRestoreRequest, TargetType: "point",
		TargetID: fmt.Sprint(pointID), SourceID: &sourceID, Detail: map[string]any{"paths": plan.Request.Paths, "dest": plan.DestDir,
			"policy": plan.Request.Policy, "items": plan.Totals.Items, "bytes": plan.Totals.Bytes, "overwrite_confirmed": confirmOverwrite,
			"plan_digest": plan.Digest, "client": pc.Name}}); err != nil {
		return jobs.Job{}, errors.New("the restore was not started because it could not be recorded in the audit log")
	}
	job, _, err := jobs.Enqueue(ctx, pool, jobs.NewJob{Kind: jobs.KindRestore, SourceID: &sourceID, PointID: &pointID, RequestedBy: actor,
		Params: restoreParams{Request: plan.Request, Actor: actor, Digest: plan.Digest, Totals: plan.Totals}})
	if err == nil {
		h.Wake(pc.Name) // a computer that listens starts it at once
	}
	return job, err
}

// recordClient writes an event to the audit trail of a client.
func (h *Host) recordClient(ctx context.Context, pc cluster.PC, e audit.Event) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		h.log.Warn("an event of a client could not be recorded", "client", pc.Name, "action", e.Action, "error", err)
		return
	}
	_ = audit.New(pool, h.log).Record(ctx, e)
}

// maxItems is the most outcomes of items in one jobs/items.
const maxItems = 1000

// RestoreItems records the outcome of items of a restore that the computer runs (restore.Config.StoreItems on the
// computer). Items that are sent again with the same call, because the answer was lost, are recorded once.
func (h *Host) RestoreItems(ctx context.Context, token string, jobID int64, items []restore.StoredItem, call string) error {
	if err := checkField("name of the call", call, false, 64); err != nil {
		return err
	}
	if len(items) > maxItems {
		return fmt.Errorf("%w: at most %d items in one call", ErrInvalid, maxItems)
	}
	for _, it := range items {
		switch {
		case it.Rel == "" || len(it.Rel) > maxRel || strings.IndexFunc(it.Rel, unicode.IsControl) >= 0:
			return fmt.Errorf("%w: the path of an item is not usable", ErrInvalid)
		case it.Status != "ok" && it.Status != "skipped" && it.Status != "failed":
			return fmt.Errorf("%w: %q is not the outcome of an item", ErrInvalid, it.Status)
		case len(it.Action) > 32 || len(it.Message) > maxEventMessage || it.Bytes < 0:
			return fmt.Errorf("%w: an item is not usable", ErrInvalid)
		}
	}
	r, err := h.runningJob(ctx, token, jobID)
	if err != nil {
		return err
	}
	defer r.mu.Unlock()
	if r.job.Kind != jobs.KindRestore {
		return fmt.Errorf("%w: only a restore has items", ErrInvalid)
	}
	r.last = h.now()
	if call != "" && call == r.lastCall {
		return nil
	}
	if err := restore.StoreItems(ctx, r.pool, jobID, items); err != nil {
		return err
	}
	r.lastCall = call
	return nil
}
