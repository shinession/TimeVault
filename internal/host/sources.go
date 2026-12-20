package host

import (
	"context"
	"errors"
	"fmt"

	"timevault/internal/access"
	"timevault/internal/audit"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/pathutil"
)

// Errors of the settings and the folders of a client.
var (
	// ErrStorageFixed: the client has backups already, so where its content is cannot change any more.
	ErrStorageFixed = errors.New("host: the content of this computer is stored already, so its place cannot change")
	// ErrNoSuchSource: the client has no folder with that number.
	ErrNoSuchSource = errors.New("host: this computer has no such folder")
	// ErrLimitLowered: lowering the versions kept or the days deleted files are kept deletes what is kept beyond the new
	// limit, so the change has to say that it is meant (SourceRequest.ConfirmPrune), as on a server.
	ErrLimitLowered = errors.New("host: a lower limit of versions or days deletes the backups beyond it; confirm it")
)

// recorder writes the audit trail of a client, in its own schema: what happens to the folders of a person's computer is
// in the history of that computer, not in the audit trail of the host.
func (h *Host) recorder(ctx context.Context, pc cluster.PC) (*audit.Logger, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return nil, err
	}
	return audit.New(pool, h.log), nil
}

// Setup changes where the content of the client of a sign-in is: cluster.StorageServer (path empty), or
// cluster.StorageFolder with a shared folder (\\server\share\folder) that the client writes and reads itself. It can
// change only while the client has no backup (ErrStorageFixed).
func (h *Host) Setup(ctx context.Context, token, storage, path string) (cluster.PC, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return cluster.PC{}, err
	}
	switch storage {
	case cluster.StorageServer:
		if path != "" {
			return cluster.PC{}, fmt.Errorf("%w: a computer whose content is on the server has no shared folder", ErrInvalid)
		}
	case cluster.StorageFolder:
		u, err := pathutil.ParseUNC(path)
		if err != nil {
			return cluster.PC{}, fmt.Errorf("%w: the shared folder: %v", ErrInvalid, err)
		}
		path = u.String()
	default:
		return cluster.PC{}, fmt.Errorf("%w: %q is not a kind of storage (server or folder)", ErrInvalid, storage)
	}
	if storage == pc.Storage && path == pc.StoragePath {
		return pc, nil
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return cluster.PC{}, err
	}
	var stored bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recovery_points)`).Scan(&stored); err != nil {
		return cluster.PC{}, fmt.Errorf("host: look for the backups of the client %s: %w", pc.Name, err)
	}
	if stored {
		return cluster.PC{}, ErrStorageFixed
	}
	if err := h.reg.SetPCStorage(ctx, pc.Name, storage, path); err != nil {
		return cluster.PC{}, err
	}
	before := pc.Storage
	if pc, err = h.reg.PC(ctx, pc.Name); err != nil {
		return cluster.PC{}, err
	}
	if err := h.provision(ctx, pc); err != nil {
		return cluster.PC{}, err
	}
	// The register names the new place of the content at once.
	if err := h.report(ctx, pc, pc.Version, "", ""); err != nil {
		return cluster.PC{}, err
	}
	if pc, err = h.reg.PC(ctx, pc.Name); err != nil {
		return cluster.PC{}, err
	}
	rec, err := h.recorder(ctx, pc)
	if err != nil {
		return cluster.PC{}, err
	}
	_ = rec.Record(ctx, audit.Event{Actor: pc.Owner, Action: audit.ActionSiteUpdate, Detail: map[string]any{
		"storage": map[string]any{"old": before, "new": storage}, "storage_path": path, "client": pc.Name,
	}})
	h.log.Info("a client changed where its content is", "client", pc.Name, "storage", storage)
	return pc, nil
}

// protected are the folders of the computer of a client that its folders must not overlap: its restore folder.
func protected(pc cluster.PC) []string {
	if pc.RestoreRoot == "" {
		return nil
	}
	return []string{pc.RestoreRoot}
}

// Sources lists the folders of the client of a sign-in.
func (h *Host) Sources(ctx context.Context, token string) (cluster.PC, []catalog.SourceSummary, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return cluster.PC{}, nil, err
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return cluster.PC{}, nil, err
	}
	list, err := catalog.NewStore(pool).ListSources(ctx)
	if err != nil {
		return cluster.PC{}, nil, err
	}
	return pc, list, nil
}

// SourceRequest is a folder of a client as the computer asks for it. Who may see it is not part of it: the folders of a
// client are its owner's (docs/client-plan.md, 3.3), and the pages decide who else may.
type SourceRequest struct {
	Name, RootPath                            string
	Excludes                                  []string
	ScheduleMinutes, MaxVersions, KeepDeleted *int
	// ConfirmPrune says, on a change, that deleting what a lower limit no longer keeps is meant.
	ConfirmPrune bool
}

func (r SourceRequest) backup() backup.SourceRequest {
	return backup.SourceRequest{Name: r.Name, RootPath: r.RootPath, Excludes: r.Excludes, ScheduleMinutes: r.ScheduleMinutes,
		MaxVersions: r.MaxVersions, KeepDeletedDays: r.KeepDeleted}
}

// AddSource adds a folder of the computer to the client of a sign-in. The host checks the folder as a path only
// (backup.PrepareRemoteSource); the client checks on its disk that it is there before it asks.
func (h *Host) AddSource(ctx context.Context, token string, req SourceRequest) (catalog.Source, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return catalog.Source{}, err
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return catalog.Source{}, err
	}
	cat := catalog.NewStore(pool)
	others, err := cat.ListSources(ctx)
	if err != nil {
		return catalog.Source{}, err
	}
	ns, err := backup.PrepareRemoteSource(req.backup(), pc.Owner, nil, others, protected(pc))
	if err != nil {
		return catalog.Source{}, err
	}
	src, err := cat.CreateSource(ctx, ns)
	if err != nil {
		return catalog.Source{}, err
	}
	id := src.ID
	_ = audit.New(pool, h.log).Record(ctx, audit.Event{Actor: pc.Owner, Action: audit.ActionSourceCreate, TargetType: "source",
		TargetID: fmt.Sprint(id), SourceID: &id, Detail: sourceDetail(src)})
	return src, nil
}

// UpdateSource changes a folder of the client of a sign-in: its name, its folder (only before its first backup), its
// exclude patterns, its schedule, its limits and whether it is on. A lower limit (a lower number, or a limit on a folder
// that had none) needs ConfirmPrune (ErrLimitLowered); what it no longer keeps is deleted right after, in the background.
func (h *Host) UpdateSource(ctx context.Context, token string, id int64, req SourceRequest, enabled bool) (catalog.Source, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return catalog.Source{}, err
	}
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return catalog.Source{}, err
	}
	cat := catalog.NewStore(pool)
	cur, err := cat.GetSource(ctx, id)
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.Source{}, ErrNoSuchSource
	}
	if err != nil {
		return catalog.Source{}, err
	}
	others, err := cat.ListSources(ctx)
	if err != nil {
		return catalog.Source{}, err
	}
	ns, err := backup.PrepareRemoteSource(req.backup(), cur.CreatedBy, &cur, others, protected(pc))
	if err != nil {
		return catalog.Source{}, err
	}
	lower := lowered(cur.MaxVersions, ns.MaxVersions) || lowered(cur.KeepDeletedDays, ns.KeepDeletedDays)
	if lower && !req.ConfirmPrune {
		return catalog.Source{}, ErrLimitLowered
	}
	if catalog.RootKey(ns.RootPath) != catalog.RootKey(cur.RootPath) {
		// The history of a folder describes that folder. The lock keeps a backup from starting while this is decided.
		lock, err := cat.LockSource(ctx, id)
		if err != nil {
			return catalog.Source{}, err
		}
		defer lock.Unlock()
		has, err := cat.HasPoints(ctx, id)
		if err != nil {
			return catalog.Source{}, err
		}
		if has {
			return catalog.Source{}, fmt.Errorf("%w: the folder of a source that already has backups cannot be changed; switch it off and add the new folder", backup.ErrInvalidSource)
		}
	}
	src, err := cat.UpdateSource(ctx, id, catalog.SourceUpdate{Name: ns.Name, RootPath: ns.RootPath, Excludes: ns.Excludes, Enabled: enabled,
		ScheduleMinutes: ns.ScheduleMinutes, MaxVersions: ns.MaxVersions, KeepDeletedDays: ns.KeepDeletedDays})
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.Source{}, ErrNoSuchSource
	}
	if err != nil {
		return catalog.Source{}, err
	}
	detail := sourceDetail(src)
	detail["enabled"] = src.Enabled
	_ = audit.New(pool, h.log).Record(ctx, audit.Event{Actor: pc.Owner, Action: audit.ActionSourceUpdate, TargetType: "source",
		TargetID: fmt.Sprint(id), SourceID: &id, Detail: detail})
	if lower {
		// A lower limit takes effect at once, not only with the next backup; a backup that runs now leaves it to the
		// maintenance.
		h.maintainSoon(pc, id)
	}
	return src, nil
}

// SetAccess replaces who besides its owner may see a folder of a client, for actor: the owner, on the pages of this server.
// authorize is asked with the grants as they are stored when the change is made.
func (h *Host) SetAccess(ctx context.Context, pc cluster.PC, actor string, id int64, list access.List, authorize func(current access.List) error) error {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return err
	}
	before, err := catalog.NewStore(pool).SetAccess(ctx, id, list, authorize)
	if errors.Is(err, catalog.ErrNotFound) {
		return ErrNoSuchSource
	}
	if err != nil {
		return err
	}
	if !before.Equal(list) {
		_ = audit.New(pool, h.log).Record(ctx, audit.Event{Actor: actor, Action: audit.ActionSourceUpdate, TargetType: "source",
			TargetID: fmt.Sprint(id), SourceID: &id, Detail: map[string]any{"access": map[string]any{"old": before.Spec(), "new": list.Spec()}, "client": pc.Name}})
	}
	return nil
}

// lowered says whether a limit (nil: none) is lower than before.
func lowered(before, after *int) bool {
	return after != nil && (before == nil || *after < *before)
}

// sourceDetail is what the audit trail of a client keeps of a folder.
func sourceDetail(src catalog.Source) map[string]any {
	d := map[string]any{"name": src.Name, "root": src.RootPath, "excludes": src.Excludes}
	if src.ScheduleMinutes != nil {
		d["schedule_minutes"] = *src.ScheduleMinutes
	}
	if src.MaxVersions != nil {
		d["max_versions"] = *src.MaxVersions
	}
	if src.KeepDeletedDays != nil {
		d["keep_deleted_days"] = *src.KeepDeletedDays
	}
	return d
}
