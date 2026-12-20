package server

import (
	"context"
	"net/http"

	"timevault/internal/access"
	"timevault/internal/auth"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/jobs"
	"timevault/internal/restore"
	"timevault/internal/service"
)

// actions does what changes something on the folders that a request is about: the folders of this server, through its
// service, or, on the host of the clients, the folders of a person's computer that this server keeps, through
// internal/host (docs/client-plan.md, 3.5). The folders of another server are not changed from here in this version
// (errOtherServer), nor those of a computer that another server keeps.
type actions struct {
	s  *Server
	rc reach
}

// client is the computer that the actions are for, nil for this server.
func (a actions) client() *cluster.PC { return a.rc.client() }

// hostsClient says whether a reach is a computer that this server keeps.
func (s *Server) hostsClient(rc reach) bool {
	pc := rc.client()
	return pc != nil && s.opts.Host != nil && pc.Host == s.opts.Host.Name()
}

// actionsFor resolves the folders that a request is about for what changes something.
func (s *Server) actionsFor(r *http.Request, sess auth.Session) (actions, error) {
	name, _ := folderRef(r)
	if s.isThisServer(name) {
		return actions{s: s, rc: s.localReach()}, nil
	}
	if s.opts.Host == nil {
		return actions{}, errOtherServer
	}
	rc, err := s.reachOf(r.Context(), name)
	if err != nil {
		return actions{}, err
	}
	if rc.client() == nil {
		return actions{}, errOtherServer
	}
	visible, err := s.visibleSourcesAt(r.Context(), sess, rc)
	if err != nil {
		return actions{}, err
	}
	if len(visible) == 0 {
		return actions{}, service.ErrNotFound
	}
	if !s.hostsClient(rc) {
		return actions{}, errOtherServer
	}
	return actions{s: s, rc: rc}, nil
}

// thisServerOrClient is thisServerOnly for the actions that the host of the clients also does on the folders of the
// computers it keeps; the handler resolves the folders with actionsFor, which refuses everything else.
func (s *Server) thisServerOrClient(next sessionHandler) sessionHandler {
	if s.opts.Host == nil {
		return s.thisServerOnly(next)
	}
	return next
}

// source is the folder id of the actions, when the visitor has at least min on it.
func (a actions) source(ctx context.Context, sess auth.Session, id int64, min access.Level) (catalog.Source, error) {
	return a.s.loadSourceAt(ctx, sess, a.rc, id, min)
}

func (a actions) startBackup(ctx context.Context, actor service.Actor, sourceID int64, rehash bool) (jobs.Job, bool, error) {
	if pc := a.client(); pc != nil {
		return a.s.opts.Host.StartBackupAs(ctx, *pc, actor.User, sourceID, rehash, false)
	}
	return a.s.svc.StartBackup(ctx, actor, sourceID, rehash)
}

func (a actions) previewRestore(ctx context.Context, actor service.Actor, req restore.Request) (restore.Plan, string, error) {
	if pc := a.client(); pc != nil {
		return a.s.opts.Host.PreviewRestore(ctx, *pc, actor.User, req)
	}
	return a.s.svc.PreviewRestore(ctx, actor, req)
}

func (a actions) startRestore(ctx context.Context, actor service.Actor, req restore.Request, token, idem string, confirmOverwrite bool) (jobs.Job, error) {
	if pc := a.client(); pc != nil {
		return a.s.opts.Host.StartRestore(ctx, *pc, actor.User, req, token, confirmOverwrite)
	}
	return a.s.svc.StartRestore(ctx, actor, req, token, idem, confirmOverwrite)
}

func (a actions) startVerify(ctx context.Context, actor service.Actor, sourceID, pointID int64, deep bool) (jobs.Job, bool, error) {
	if pc := a.client(); pc != nil {
		return a.s.opts.Host.StartVerifyAs(ctx, *pc, actor.User, sourceID, pointID, deep)
	}
	return a.s.svc.StartVerify(ctx, actor, sourceID, pointID, deep)
}

// restoreLevel is the level that a restore needs: on this server whoever may browse a folder may restore from it, into the
// restore folder of the server. A restore of a computer writes on the disk of its owner, so it is for the owner and for whom
// the owner trusts with the backups of the folder.
func (a actions) restoreLevel() access.Level { return restoreLevel(a.rc) }

func restoreLevel(rc reach) access.Level {
	if rc.client() != nil {
		return access.Backup
	}
	return access.Browse
}

func (a actions) job(ctx context.Context, id int64) (jobs.Job, error) { return a.rc.rd.Job(ctx, id) }

func (a actions) cancelJob(ctx context.Context, actor service.Actor, id int64) (bool, error) {
	if pc := a.client(); pc != nil {
		return a.s.opts.Host.CancelJob(ctx, *pc, actor.User, id)
	}
	return a.s.svc.CancelJob(ctx, actor, id)
}

// restoreEnabledAt says whether the folders of a reach can be restored from here: this server with its restore folder, or a
// computer that this server keeps and that said where its restores go.
func (s *Server) restoreEnabledAt(rc reach) bool {
	if rc.local() {
		return s.svc.RestoreEnabled()
	}
	return s.hostsClient(rc) && rc.client().RestoreRoot != ""
}

// restoreFor says whether the visitor can restore from a folder of a reach here, and the text key of why not.
func (s *Server) restoreFor(sess auth.Session, rc reach, src catalog.Source) (ok bool, why string) {
	switch {
	case rc.client() != nil && levelAt(sess, rc, src) < restoreLevel(rc):
		return false, "clients.restore_owner"
	case !s.restoreEnabledAt(rc):
		return false, "history.restore_disabled"
	}
	return true, ""
}
