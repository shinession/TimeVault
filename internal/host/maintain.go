package host

import (
	"context"
	"errors"
	"fmt"
	"time"

	"timevault/internal/audit"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/repository"
)

// The maintenance of the clients (docs/client-plan.md, 3.5): retention runs on the host, as on a server. After a backup of a
// client the version limit of its folder is applied to the files that the backup changed, under the lock the job holds (end
// in jobs.go). Every MaintainEvery, and for a folder whose limit was lowered at once, the host deletes for each folder what
// its limits no longer keep (the files deleted longer ago than it keeps them, the versions beyond its limit), under the
// source lock, and, when the content is on this server, sweeps what no version refers to any more and counts the space of
// the client again, with the gate of its sweep held alone. A folder whose backup runs, and a client that backs up, is left
// for the next time.

const (
	// MaintainEvery is how often the host looks after the clients; the first time is maintainFirst after the start.
	MaintainEvery = 6 * time.Hour
	maintainFirst = time.Minute
	// maintainActor is who the audit trail of a client names for the maintenance, as the scheduler of a server.
	maintainActor = "scheduler"
	// sweepRounds bounds the calls of a sweep in one go; a sweep stops after about two minutes and the next call goes on.
	sweepRounds = 10
)

// MaintainStats says what one pass of the maintenance did.
type MaintainStats struct {
	Clients, Folders  int
	Versions          int64
	Objects, Bytes    int64
	Skipped, Failures int
}

// background runs fn in the background until the host closes.
func (h *Host) background(fn func(ctx context.Context)) {
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		fn(h.bgCtx)
	}()
}

// Maintain looks after every client of this server once.
func (h *Host) Maintain(ctx context.Context) MaintainStats {
	var st MaintainStats
	pcs, err := h.reg.PCs(ctx, "")
	if err != nil {
		h.log.Warn("the clients could not be listed for their maintenance", "error", err)
		st.Failures++
		return st
	}
	for _, pc := range pcs {
		if pc.Host != h.name || ctx.Err() != nil {
			continue
		}
		st.Clients++
		h.maintainPC(ctx, pc, 0, false, &st)
	}
	if st.Versions+st.Objects > 0 || st.Failures > 0 {
		h.log.Info("the clients were looked after", "clients", st.Clients, "folders", st.Folders, "versions", st.Versions,
			"objects", st.Objects, "bytes", st.Bytes, "skipped", st.Skipped, "failures", st.Failures)
	}
	return st
}

// maintainPC applies the limits of the folders of a client (only of the folder only, when it is not 0) and sweeps its
// repository, or asks the computer to sweep its own shared folder. all also sweeps what a backup that did not finish left a
// short time ago, which otherwise stays for the next backup to go on with.
func (h *Host) maintainPC(ctx context.Context, pc cluster.PC, only int64, all bool, st *MaintainStats) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		h.log.Warn("a client could not be looked after", "client", pc.Name, "error", err)
		st.Failures++
		return
	}
	cat := catalog.NewStore(pool)
	sources, err := cat.Sources(ctx)
	if err != nil {
		h.log.Warn("the folders of a client could not be listed for their maintenance", "client", pc.Name, "error", err)
		st.Failures++
		return
	}
	for _, src := range sources {
		if only != 0 && src.ID != only {
			continue
		}
		versions, err := h.applyLimits(ctx, pc, cat, src)
		switch {
		case errors.Is(err, catalog.ErrBusy):
			st.Skipped++
		case err != nil:
			h.log.Warn("the limits of a folder of a client could not be applied", "client", pc.Name, "source", src.ID, "error", err)
			st.Failures++
		default:
			st.Folders++
			st.Versions += versions
		}
	}
	view, err := h.sweepView(ctx, pool, all)
	if err != nil {
		h.log.Warn("the backups of a client could not be looked at for its sweep", "client", pc.Name, "error", err)
		st.Failures++
		return
	}
	if pc.Storage != cluster.StorageServer {
		if len(sources) == 0 {
			return
		}
		gone, err := view.UnreferencedObjects(ctx, nil, 1)
		if err == nil && len(gone) > 0 {
			// One cleanup serves the whole shared folder, so it always belongs to the first folder of the computer.
			first := sources[0].ID
			for _, src := range sources {
				first = min(first, src.ID)
			}
			err = h.queueSweep(ctx, pc, pool, first)
		}
		if err != nil {
			h.log.Warn("the cleanup of the shared folder of a client could not be queued", "client", pc.Name, "error", err)
			st.Failures++
		}
		return
	}
	objects, bytes, err := h.sweep(ctx, pc, view, all)
	switch {
	case errors.Is(err, backup.ErrSweepBusy):
		st.Skipped++
	case err != nil:
		h.log.Warn("the repository of a client could not be swept", "client", pc.Name, "error", err)
		st.Failures++
	default:
		st.Objects += objects
		st.Bytes += bytes
	}
}

// applyLimits deletes what the limits of a folder no longer keep, under its source lock (catalog.ErrBusy while its backup
// runs), and returns how many versions went. It looks first, without the lock, and does nothing when nothing is to go.
func (h *Host) applyLimits(ctx context.Context, pc cluster.PC, cat *catalog.Store, src catalog.Source) (int64, error) {
	expire, prune := false, false
	if src.KeepDeletedDays != nil {
		p, err := cat.PreviewExpired(ctx, src.ID, *src.KeepDeletedDays)
		if err != nil {
			return 0, err
		}
		expire = p.Any()
	}
	if src.MaxVersions != nil {
		p, err := cat.PreviewPrune(ctx, src.ID, *src.MaxVersions)
		if err != nil {
			return 0, err
		}
		prune = p.Versions > 0
	}
	if !expire && !prune {
		return 0, nil
	}
	lock, err := cat.LockSource(ctx, src.ID)
	if err != nil {
		return 0, err
	}
	defer lock.Unlock()
	started := h.now()
	detail := map[string]any{"client": pc.Name}
	var versions, files int64
	var points int
	if expire {
		gone, err := cat.ExpireDeleted(ctx, lock, catalog.ExpireOptions{Days: *src.KeepDeletedDays})
		versions, files, points = gone.Versions, gone.Files, gone.PointsMarked
		detail["keep_deleted_days"] = *src.KeepDeletedDays
		detail["expired_files"], detail["expired_versions"], detail["expired_folders"] = gone.Files, gone.Versions, gone.Folders
		if err != nil {
			return versions, h.recordPrune(ctx, cat, src.ID, detail, versions, files, points, started, err)
		}
	}
	if prune {
		res, err := cat.PruneVersions(ctx, lock, catalog.PruneOptions{Max: *src.MaxVersions})
		versions, files, points = versions+res.Versions, files+res.Files, points+res.PointsMarked
		detail["limit"] = *src.MaxVersions
		if err != nil {
			return versions, h.recordPrune(ctx, cat, src.ID, detail, versions, files, points, started, err)
		}
	}
	return versions, h.recordPrune(ctx, cat, src.ID, detail, versions, files, points, started, nil)
}

// recordPrune writes what a deletion of old versions did to the audit trail of the client, as a server writes it, and
// returns err.
func (h *Host) recordPrune(ctx context.Context, cat *catalog.Store, sourceID int64, detail map[string]any, versions, files int64, points int,
	started time.Time, err error) error {
	detail["files"], detail["versions"], detail["points_partial"] = files, versions, points
	result := audit.ResultOK
	if err != nil {
		result, detail["error"] = audit.ResultFailed, truncateReason(err.Error())
	}
	id := sourceID
	_ = audit.New(cat.Pool(), h.log).Record(context.WithoutCancel(ctx), audit.Event{Actor: maintainActor, Action: audit.ActionRetentionPrune,
		TargetType: "source", TargetID: fmt.Sprint(id), SourceID: &id, Result: result, Detail: detail, Duration: max(h.now().Sub(started), time.Nanosecond)})
	return err
}

// sweep removes from the repository of a client what no version refers to any more, with the gate of its sweep held alone
// (backup.ErrSweepBusy while the computer backs up), and then counts the space of the client again: nothing can be stored
// meanwhile, so the count is exact, and it takes back what was deleted since. The count is all it writes to the register: it
// says nothing about whether the computer is there.
func (h *Host) sweep(ctx context.Context, pc cluster.PC, cat sweepCatalog, all bool) (objects, bytes int64, err error) {
	repo, err := h.repoOf(pc)
	if err != nil {
		return 0, 0, err
	}
	eng := backup.New(backup.Config{Catalog: cat, Repository: repo, Logger: h.log})
	started := h.now()
	for round := 0; round < sweepRounds; round++ {
		gate := h.gateOf(pc)
		if !gate.TryExclusive() {
			return objects, bytes, backup.ErrSweepBusy
		}
		st, err := eng.SweepObjects(ctx, nil)
		objects, bytes = objects+st.Objects, bytes+st.Bytes
		if err == nil && !st.More && all {
			// The pieces that a backup without room left behind are of no use either.
			var pieces repository.ChunkSweep
			if err = repo.MarkChunks(); err == nil {
				pieces, err = repo.SweepChunks(ctx, 0)
				bytes += pieces.Bytes
			}
		}
		if err != nil || st.More {
			gate.Release()
			if err != nil {
				return objects, bytes, err
			}
			continue // a backup that waits gets its turn between the rounds
		}
		used, uerr := repo.Usage(ctx)
		if uerr == nil {
			uerr = h.reg.SetPCUsage(ctx, pc.Name, used)
		}
		gate.Release()
		if uerr != nil {
			return objects, bytes, fmt.Errorf("host: count the space of the client %s: %w", pc.Name, uerr)
		}
		break
	}
	if objects > 0 {
		_ = audit.New(cat.Pool(), h.log).Record(context.WithoutCancel(ctx), audit.Event{Actor: maintainActor, Action: audit.ActionRetentionPrune,
			TargetType: "repository", Result: audit.ResultOK, Duration: max(h.now().Sub(started), time.Nanosecond),
			Detail: map[string]any{"objects_freed": objects, "bytes_freed": bytes, "client": pc.Name}})
	}
	return objects, bytes, nil
}

// maintainSoon looks after one folder of a client (or all of them, when only is 0) in the background: after a backup
// whose limit deleted versions, and after a limit was lowered.
func (h *Host) maintainSoon(pc cluster.PC, only int64) {
	h.background(func(ctx context.Context) {
		var st MaintainStats
		h.maintainPC(ctx, pc, only, false, &st)
	})
}
