package server

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"timevault/internal/access"
	"timevault/internal/auth"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/listing"
	"timevault/internal/pathutil"
	"timevault/internal/search"
	"timevault/internal/service"
)

// The live part of another server's folders (step 2 of docs/adr/0019-several-servers-one-database-one-schema-each.md). The
// Explorer, the search and the content of the versions of a folder of another server of the group are asked of that server,
// its owner, through the server-to-server API (internal/cluster), for the person who looks at the page: the owner checks the
// signature of this server, looks the person up in the user directory itself and applies the level that person has on the
// folder there. This file has both sides: what this server asks of the owner, and what it answers when it is the owner.

const (
	// peerConcurrency is how many calls of other servers this server serves at the same time; peerWait is how long a call
	// waits for its turn before it is told that this server is busy.
	peerConcurrency = 4
	peerWait        = 2 * time.Second
	// The time limits of the calls this server makes. The listing of a large folder reads the disk of the owner.
	peerLiveTimeout    = 30 * time.Second
	peerSearchTimeout  = 20 * time.Second
	peerPresentTimeout = 10 * time.Second
	// maxPeerHashes bounds the hashes of one content check: the versions of one file.
	maxPeerHashes = 1000
)

// The message keys of the answers of the owner that are not errors of the pages (see classify for the others).
const (
	peerKeySearchUnavailable = "search.unavailable"
	peerKeyBadQuery          = "search.invalid"
	peerKeyUnauthenticated   = "errors.peer_refused"
)

// Errors of the live part of another server's folders, shown on the pages (classify gives their status and message).
var (
	// errLocalAdminElsewhere: the local administrator of this server is not known on another server, so it is never
	// forwarded there (ADR 0019): it sees only the history of the other servers' folders.
	errLocalAdminElsewhere = errors.New("the local administrator is not forwarded to other servers")
	// errPeerRefused: the owner did not accept the call of this server (its key, its clock or the register).
	errPeerRefused = errors.New("the other server did not accept the call of this server")
)

// The bodies of the calls. Both servers run this program, so the answers are the structures of the service as they are.
type peerLiveRequest struct {
	SourceID int64
	Path     string
	Options  listing.Options
}

type peerSearchRequest struct {
	SourceID      int64
	Query         string
	Offset, Limit int
}

type peerPresentRequest struct {
	SourceID int64
	Hashes   []string
}

type peerPresentAnswer struct {
	Present map[string]bool
}

// --- What this server asks of the owner ------------------------------------------------------------------------------

// peerPerson is the person a call to another server is made for: the employee ID of a company account, "" for a visitor who
// is not signed in (and when sign-in is switched off). The local administrator is never forwarded.
func peerPerson(sess auth.Session) (string, error) {
	switch {
	case !sess.SignedIn() || sess.AuthDisabled:
		return "", nil
	case sess.Ref == "":
		return "", errLocalAdminElsewhere
	}
	return sess.User, nil
}

// callPeer calls an operation of the server of a reach for the visitor and gives the answer of the owner as the errors of
// this server's pages.
func (s *Server) callPeer(ctx context.Context, sess auth.Session, rc reach, op string, timeout time.Duration, in, out any) error {
	return s.callPeerAt(ctx, sess, rc.name, op, timeout, in, out)
}

// callPeerAt calls the server of the group that is named target (callPeer).
func (s *Server) callPeerAt(ctx context.Context, sess auth.Session, target, op string, timeout time.Duration, in, out any) error {
	if s.opts.Group == nil {
		return service.ErrNotFound
	}
	person, err := peerPerson(sess)
	if err != nil {
		return err
	}
	return peerError(s.opts.Group.Call(ctx, target, op, person, timeout, in, out))
}

// peerError turns an answer of the owner into the error the pages of this server know, so that a folder of another server
// shows the same messages as a folder of this one.
func peerError(err error) error {
	var pe *cluster.PeerError
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Key {
	case "errors.not_found":
		return service.ErrNotFound
	case "errors.forbidden":
		return service.ErrForbidden
	case "errors.source_unavailable":
		return service.ErrSourceUnavailable
	case "errors.source_disabled":
		return service.ErrSourceDisabled
	case "errors.bad_path":
		return pathutil.ErrUnsafePath
	case peerKeySearchUnavailable:
		return service.ErrSearchUnavailable
	case peerKeyBadQuery:
		return search.ErrBadQuery
	case peerKeyUnauthenticated:
		return errPeerRefused
	}
	return fmt.Errorf("%w: %v", cluster.ErrPeerUnreachable, err)
}

// liveAt lists a folder of the server of a reach as it is on the disk now.
func (s *Server) liveAt(ctx context.Context, sess auth.Session, rc reach, src catalog.Source, rel string, o listing.Options) (service.LiveListing, error) {
	if rc.local() {
		return s.svc.ListLive(ctx, src, rel, o)
	}
	if rc.client() != nil {
		if s.hostsClient(rc) {
			return s.clientLive(ctx, rc, src, rel, o)
		}
		// Through its host, which asks the computer.
		var out service.LiveListing
		err := s.callPeerAt(ctx, sess, rc.client().Host, cluster.OpClientLive, clientLiveWait+5*time.Second,
			peerClientLiveRequest{Client: rc.name, SourceID: src.ID, Path: rel, Options: o}, &out)
		return out, err
	}
	var out service.LiveListing
	err := s.callPeer(ctx, sess, rc, cluster.OpLive, peerLiveTimeout, peerLiveRequest{SourceID: src.ID, Path: rel, Options: o}, &out)
	return out, err
}

// searchAt searches the current files of a folder of the server of a reach.
func (s *Server) searchAt(ctx context.Context, sess auth.Session, rc reach, src catalog.Source, q string, offset, limit int) (service.SearchPage, error) {
	if rc.local() {
		return s.svc.Search(ctx, src, q, offset, limit)
	}
	if rc.client() != nil {
		if s.hostsClient(rc) {
			return s.clientSearch(ctx, rc, src, q, offset, limit)
		}
		var out service.SearchPage
		err := s.callPeerAt(ctx, sess, rc.client().Host, cluster.OpClientSearch, clientSearchWait+5*time.Second,
			peerClientSearchRequest{Client: rc.name, SourceID: src.ID, Query: q, Offset: offset, Limit: limit}, &out)
		return out, err
	}
	var out service.SearchPage
	err := s.callPeer(ctx, sess, rc, cluster.OpSearch, peerSearchTimeout, peerSearchRequest{SourceID: src.ID, Query: q, Offset: offset, Limit: limit}, &out)
	return out, err
}

// checkContent asks the owner of a folder of another server whether its repository holds the content of the versions of a
// file, which the catalog alone only records. When the owner cannot answer, the history keeps saying "recorded".
func (s *Server) checkContent(ctx context.Context, sess auth.Session, rc reach, src catalog.Source, h *service.FileHistory) {
	if rc.local() || rc.client() != nil || h.Checked {
		return
	}
	var hashes []string
	seen := map[string]bool{}
	for _, v := range h.Versions {
		if len(v.SHA256) == 0 {
			continue
		}
		key := hex.EncodeToString(v.SHA256)
		if !seen[key] && len(hashes) < maxPeerHashes {
			seen[key] = true
			hashes = append(hashes, key)
		}
	}
	if len(hashes) == 0 {
		return
	}
	var out peerPresentAnswer
	if err := s.callPeer(ctx, sess, rc, cluster.OpPresent, peerPresentTimeout, peerPresentRequest{SourceID: src.ID, Hashes: hashes}, &out); err != nil {
		s.log.Debug("the content of the versions of another server's folder could not be checked", "server", rc.name, "error", err)
		return
	}
	for _, key := range hashes {
		h.Present[key] = out.Present[key]
	}
	h.Checked = true
}

// --- What this server answers as the owner ---------------------------------------------------------------------------

// handlePeer answers a call of another server of the group. Nothing is answered before the call is verified, and every
// refusal looks the same to the caller.
func (s *Server) handlePeer(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	known := op == cluster.OpLive || op == cluster.OpSearch || op == cluster.OpPresent ||
		(s.opts.Host != nil && (op == cluster.OpClientLive || op == cluster.OpClientSearch))
	if s.opts.Group == nil || !s.opts.Group.CanCall() || !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"error_key": "errors.not_found"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, cluster.MaxPeerBody+1))
	if err != nil || len(body) > cluster.MaxPeerBody {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error_key": "errors.bad_request"})
		return
	}
	ctx := r.Context()
	call, err := s.opts.Group.Verify(ctx, r, body)
	if err != nil {
		s.log.Warn("a call of another server was refused", "error", err, "caller", r.Header.Get(cluster.HeaderCaller), "remote", r.RemoteAddr)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error_key": peerKeyUnauthenticated})
		return
	}
	select {
	case s.peerSlots <- struct{}{}:
		defer func() { <-s.peerSlots }()
	case <-time.After(peerWait):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error_key": cluster.BusyKey})
		return
	case <-ctx.Done():
		return
	}
	sess, err := s.peerSession(ctx, call.Person)
	if err != nil {
		s.log.Info("a call of another server was refused for its person", "caller", call.Caller, "person", call.Person, "error", err)
		s.peerFail(w, err)
		return
	}
	switch op {
	case cluster.OpLive:
		s.peerLive(w, r, sess, body)
	case cluster.OpSearch:
		s.peerSearch(w, r, sess, body)
	case cluster.OpPresent:
		s.peerPresent(w, r, sess, body)
	case cluster.OpClientLive:
		s.peerClientLive(w, r, sess, body)
	case cluster.OpClientSearch:
		s.peerClientSearch(w, r, sess, body)
	}
}

// peerSession is the session of the person a call is for, as this server knows that person: a visitor who is not signed in
// for "", else the active account of the employee ID in the user directory, with the role the directory gives. A person this
// server does not know is refused, never taken for a visitor.
func (s *Server) peerSession(ctx context.Context, person string) (auth.Session, error) {
	if person == "" {
		return auth.Session{}, nil
	}
	sso := s.auth.SSO()
	if sso == nil {
		return auth.Session{}, service.ErrForbidden
	}
	id, err := sso.Identify(ctx, person)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return auth.Session{}, service.ErrForbidden
	case err != nil:
		return auth.Session{}, err
	}
	return auth.Session{User: id.ID, Name: id.Name, Role: id.Role, Ref: id.Ref}, nil
}

// peerFail answers a call with the status and the message key of an error, as classify gives them for the pages.
func (s *Server) peerFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrSearchUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error_key": peerKeySearchUnavailable})
		return
	case errors.Is(err, search.ErrBadQuery):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error_key": peerKeyBadQuery})
		return
	}
	status, key := classify(err)
	if status == http.StatusInternalServerError {
		s.log.Error("a call of another server failed", "error", err)
	}
	if key == "" {
		key = "errors.bad_request"
	}
	writeJSON(w, status, map[string]string{"error_key": key})
}

// peerSource is the folder of a call: one of this server that the person may browse.
func (s *Server) peerSource(ctx context.Context, sess auth.Session, id int64) (catalog.Source, error) {
	return s.loadSource(ctx, sess, id, access.Browse)
}

func decodePeer(body []byte, dst any) error {
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%w: %v", pathutil.ErrUnsafePath, err)
	}
	return nil
}

func (s *Server) peerLive(w http.ResponseWriter, r *http.Request, sess auth.Session, body []byte) {
	var req peerLiveRequest
	if err := decodePeer(body, &req); err != nil {
		s.peerFail(w, err)
		return
	}
	src, err := s.peerSource(r.Context(), sess, req.SourceID)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	out, err := s.svc.ListLive(r.Context(), src, req.Path, req.Options)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) peerSearch(w http.ResponseWriter, r *http.Request, sess auth.Session, body []byte) {
	var req peerSearchRequest
	if err := decodePeer(body, &req); err != nil {
		s.peerFail(w, err)
		return
	}
	src, err := s.peerSource(r.Context(), sess, req.SourceID)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	out, err := s.svc.Search(r.Context(), src, req.Query, req.Offset, req.Limit)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) peerPresent(w http.ResponseWriter, r *http.Request, sess auth.Session, body []byte) {
	var req peerPresentRequest
	if err := decodePeer(body, &req); err != nil {
		s.peerFail(w, err)
		return
	}
	if len(req.Hashes) > maxPeerHashes {
		s.peerFail(w, pathutil.ErrUnsafePath)
		return
	}
	if _, err := s.peerSource(r.Context(), sess, req.SourceID); err != nil {
		s.peerFail(w, err)
		return
	}
	out := peerPresentAnswer{Present: make(map[string]bool, len(req.Hashes))}
	for _, key := range req.Hashes {
		sha, err := hex.DecodeString(key)
		if err != nil || len(sha) != 32 {
			s.peerFail(w, pathutil.ErrUnsafePath)
			return
		}
		present, checked := s.svc.Reader.HasContent(sha)
		if !checked {
			s.peerFail(w, errors.New("the repository of this server cannot be asked"))
			return
		}
		out.Present[key] = present
	}
	writeJSON(w, http.StatusOK, out)
}
