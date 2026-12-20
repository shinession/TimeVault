package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"timevault/internal/access"
	"timevault/internal/auth"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/host"
	"timevault/internal/service"
)

// Who besides its owner may see a folder of a person's computer (docs/client-plan.md, 3.3). Being an administrator gives
// nothing there, so the owner gives it, folder by folder, on the pages of the host: Browse shows the files and their history,
// Back up also starts and verifies backups and restores onto the computer. Full control is the owner's alone, and nobody sees
// a folder of a computer without signing in.

type shareData struct {
	// Server is the computer as the pages name it, Computer its name as the person knows it.
	Server, Computer string
	Source           catalog.Source
	Who              []accessRow
	Picker           accessPicker
	Error            string
}

var (
	errShareFull  = &access.SpecError{Key: "clients.share_full", Msg: "full control of a folder of a computer is its owner's alone"}
	errShareGuest = &access.SpecError{Key: "clients.share_guest", Msg: "a folder of a computer is not shown to people who are not signed in"}
)

// sharePicker is the editor of who may see a folder of a computer.
func sharePicker(spec access.Spec, accounts []auth.Account, listed bool, rev string) accessPicker {
	all := buildPicker(spec, accounts, listed)
	p := accessPicker{Listed: all.Listed, Rev: rev, Hint: "clients.share_hint"}
	for _, col := range all.Columns {
		switch col.Level {
		case access.Browse:
			col.Hint = "clients.share_browse"
		case access.Backup:
			col.Hint = "clients.share_backup"
		default:
			continue
		}
		col.AllowGuest, col.Guest = false, false
		p.Columns = append(p.Columns, col)
	}
	return p
}

// shareOf is the folder of a computer that the visitor owns, on the host of the computer; everything else is not found.
func (s *Server) shareOf(ctx context.Context, sess auth.Session, name string, id int64) (cluster.PC, reach, catalog.Source, error) {
	if s.opts.Host == nil || s.isThisServer(name) {
		return cluster.PC{}, reach{}, catalog.Source{}, service.ErrNotFound
	}
	rc, err := s.reachOf(ctx, name)
	if err != nil {
		return cluster.PC{}, reach{}, catalog.Source{}, err
	}
	if pc := rc.client(); pc == nil || !ownerOf(sess, pc) || !s.hostsClient(rc) {
		return cluster.PC{}, reach{}, catalog.Source{}, service.ErrNotFound
	}
	src, err := s.loadSourceAt(ctx, sess, rc, id, access.Full)
	if err != nil {
		return cluster.PC{}, reach{}, catalog.Source{}, err
	}
	return *rc.client(), rc, src, nil
}

func (s *Server) handleShare(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	name, id := folderRef(r)
	pc, _, src, err := s.shareOf(r.Context(), sess, name, id)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.showShare(w, r, sess, pc, src, src.Access.Spec(), src.Access.Digest(), "", http.StatusOK)
}

func (s *Server) showShare(w http.ResponseWriter, r *http.Request, sess auth.Session, pc cluster.PC, src catalog.Source, spec access.Spec, rev, problem string, status int) {
	accounts, listed := s.directoryAccounts(r.Context())
	// The owner needs no line of their own.
	others := make([]auth.Account, 0, len(accounts))
	for _, a := range accounts {
		if a.ID != pc.Owner {
			others = append(others, a)
		}
	}
	p := s.newPage(r, sess, "clients.share_title", "backups")
	p.Data = &shareData{Server: pc.Name, Computer: pc.Computer, Source: src, Who: summarize(src.Access, accounts),
		Picker: sharePicker(spec, others, listed, rev), Error: problem}
	s.render(w, r, "share", status, p)
}

// share replaces who may see a folder of a computer. rev names the state that the list was made from, as authorizeChange
// takes it.
func (s *Server) share(r *http.Request, sess auth.Session, pc cluster.PC, src catalog.Source, spec access.Spec, rev string) error {
	list, err := s.grantsOf(r.Context(), spec, src.Access)
	if err != nil {
		return err
	}
	for _, e := range list {
		switch {
		case e.Level >= access.Full:
			return errShareFull
		case e.Kind == access.Guest:
			return errShareGuest
		}
	}
	err = s.opts.Host.SetAccess(r.Context(), pc, sess.User, src.ID, list, func(current access.List) error {
		if rev != "" && current.Digest() != rev {
			return &accessChangedError{Current: current}
		}
		return nil
	})
	if errors.Is(err, host.ErrNoSuchSource) {
		return service.ErrNotFound
	}
	return err
}

func (s *Server) handleShareSave(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	name, id := folderRef(r)
	pc, _, src, err := s.shareOf(r.Context(), sess, name, id)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	spec, set := accessSpecOf(r)
	if !set {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	rev := r.PostFormValue("access_rev")
	err = s.share(r, sess, pc, src, spec, rev)
	if err == nil {
		s.setFlash(w, "ok", "flash.share_saved")
		http.Redirect(w, r, buildURL("/clients/share", "server", pc.Name, "source", id), http.StatusSeeOther)
		return
	}
	p := s.newPage(r, sess, "clients.share_title", "backups")
	var changed *accessChangedError
	var bad *access.SpecError
	switch {
	case errors.As(err, &changed):
		src.Access = changed.Current
		s.showShare(w, r, sess, pc, src, changed.Current.Spec(), changed.Current.Digest(), p.T("errors.access_changed"), http.StatusConflict)
	case errors.As(err, &bad):
		msg := bad.Msg
		if messageExists(bad.Key) {
			msg = p.T(bad.Key, p.specArgs(bad.Args)...)
		}
		s.showShare(w, r, sess, pc, src, spec, rev, msg, http.StatusBadRequest)
	default:
		s.handleErr(w, r, err)
	}
}

// apiShare is the same for the API: PUT /api/v1/client-sources/{id}/access?server=<computer> with the lists browse and backup.
func (s *Server) apiShare(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.handleErr(w, r, service.ErrNotFound)
		return
	}
	var body struct {
		Access    access.Spec `json:"access"`
		AccessRev string      `json:"access_rev"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	pc, rc, src, err := s.shareOf(r.Context(), sess, serverParam(r), id)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	if err := s.share(r, sess, pc, src, body.Access, body.AccessRev); err != nil {
		s.handleErr(w, r, err)
		return
	}
	if src, err = s.loadSourceAt(r.Context(), sess, rc, id, access.Full); err != nil {
		s.handleErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISourceAt(src, sess, rc))
}
