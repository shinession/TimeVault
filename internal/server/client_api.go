package server

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"timevault/internal/audit"
	"timevault/internal/auth"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/host"
)

// The calls of the clients on people's computers (internal/clientapi, docs/client-plan.md 3.4). The client is a program,
// not a browser: it sends JSON, signs in with a company account and then carries its own sign-in as a bearer token. There is
// no session cookie and no CSRF token; a call must be sent as application/json, which a web page cannot do without asking
// the browser first, and this server never answers that question. The work is done by internal/host.

// handleClientAPI answers one operation of the protocol of the clients.
func (s *Server) handleClientAPI(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		clientError(w, http.StatusUnsupportedMediaType, clientapi.ErrInvalidRequest, "the body must be sent as application/json")
		return
	}
	op := r.PathValue("op")
	if op == clientapi.OpHello {
		s.clientHello(w)
		return
	}
	if s.opts.Host == nil {
		clientError(w, http.StatusNotFound, clientapi.ErrNotAHost, "this server keeps no clients")
		return
	}
	switch op {
	case clientapi.OpSignIn:
		s.clientSignIn(w, r)
	case clientapi.OpSync:
		s.clientSync(w, r)
	case clientapi.OpRevoke:
		s.clientRevoke(w, r)
	default:
		clientError(w, http.StatusNotFound, clientapi.ErrInvalidRequest, "no such operation")
	}
}

func clientError(w http.ResponseWriter, status int, key, message string) {
	writeJSON(w, status, clientapi.Error{Key: key, Message: message})
}

// decodeClient reads the body of a call strictly: a field this version does not know is refused.
func decodeClient(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		clientError(w, http.StatusBadRequest, clientapi.ErrInvalidRequest, "the body is not what this operation takes")
		return false
	}
	return true
}

// bearer is the sign-in of the client that a call carries.
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// clientFailed answers a call that the host refused, or that failed.
func (s *Server) clientFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, host.ErrInvalid):
		clientError(w, http.StatusBadRequest, clientapi.ErrInvalidRequest, strings.TrimPrefix(err.Error(), "host: "))
	case errors.Is(err, cluster.ErrUnknownToken):
		clientError(w, http.StatusUnauthorized, clientapi.ErrUnauthenticated, "the sign-in of this computer is not known or has ended: sign in again")
	case errors.Is(err, cluster.ErrNotAllowed):
		clientError(w, http.StatusForbidden, clientapi.ErrNotAllowed, "this account may not back up a computer: an administrator allows the accounts one by one")
	case errors.Is(err, cluster.ErrMachineTaken):
		clientError(w, http.StatusConflict, clientapi.ErrMachineTaken, "this computer is backed up for another account, or is a client already")
	case errors.Is(err, cluster.ErrNotOwner):
		clientError(w, http.StatusForbidden, clientapi.ErrNotOwner, "that is not a computer of this account")
	case errors.Is(err, host.ErrOtherHost):
		clientError(w, http.StatusConflict, clientapi.ErrOtherHost, "this computer is kept by another server of the group: sign in there")
	default:
		id := newID()
		noteRef(r.Context(), id)
		s.log.Error("a call of a client failed", append(s.requestAttrs(r), "id", id, "error", err)...)
		clientError(w, http.StatusInternalServerError, clientapi.ErrInternal, "internal error, reference "+id)
	}
}

func (s *Server) clientHello(w http.ResponseWriter) {
	a := clientapi.HelloAnswer{API: clientapi.Version, Version: s.opts.Version, Accepts: s.opts.Host != nil}
	if s.opts.Host != nil {
		a.Host = s.opts.Host.Name()
	}
	writeJSON(w, http.StatusOK, a)
}

// clientSignIn checks the account and its password as the login page does, with the same limits on attempts, and then
// signs the computer in.
func (s *Server) clientSignIn(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SignInRequest
	if !decodeClient(w, r, &in) {
		return
	}
	ip := s.clientIP(r)
	login := strings.TrimSpace(in.Login)
	failed := func(reason string) {
		s.svc.Audit(r.Context(), audit.Event{Actor: truncate(login, 64), Action: audit.ActionLoginFailed, Result: audit.ResultDenied, RemoteAddr: ip,
			Detail: map[string]any{"reason": reason, "method": "client", "computer": truncate(in.Computer, 64)}})
	}
	attempt, throttle := s.auth.Begin(ip, login)
	if throttle != nil {
		failed("throttled")
		w.Header().Set("Retry-After", strconv.Itoa(int(throttle.Wait.Seconds())+1))
		clientError(w, http.StatusTooManyRequests, clientapi.ErrThrottled, "too many sign-in attempts: try again later")
		return
	}
	id, err := s.auth.Login(r.Context(), login, in.Password)
	switch {
	case errors.Is(err, auth.ErrUnavailable):
		attempt.Unavailable()
		s.log.Warn("a client could not sign in: the user directory cannot be reached", "error", err)
		failed("directory_unavailable")
		clientError(w, http.StatusServiceUnavailable, clientapi.ErrDirectoryUnavailable, "the accounts cannot be checked right now: try again later")
		return
	case err != nil:
		failed("invalid")
		clientError(w, http.StatusUnauthorized, clientapi.ErrInvalidCredentials, "the account or the password is wrong")
		return
	}
	attempt.Succeeded()
	if id.Ref == "" {
		// The local administrator is not a company account, so it has no computer to back up.
		failed("local_admin")
		clientError(w, http.StatusForbidden, clientapi.ErrNotAllowed, "the local administrator cannot back up a computer: sign in with a company account")
		return
	}
	sess, err := s.opts.Host.SignIn(r.Context(), host.SignIn{Owner: id.ID, OwnerName: id.Name, Computer: in.Computer, Machine: in.Machine,
		Version: in.Version, TakeOver: in.TakeOver})
	if err != nil {
		if !errors.Is(err, host.ErrInvalid) {
			failed(refusal(err))
		}
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), id.ID)
	s.svc.Audit(r.Context(), audit.Event{Actor: id.ID, Action: audit.ActionLogin, RemoteAddr: ip,
		Detail: map[string]any{"method": "client", "client": sess.PC.Name, "computer": truncate(sess.PC.Computer, 64), "took_over": sess.TookOver}})
	writeJSON(w, http.StatusOK, clientapi.SignInAnswer{Client: sess.PC.Name, Token: sess.Token, Host: sess.PC.Host,
		Owner: sess.PC.Owner, OwnerName: sess.PC.OwnerName, TookOver: sess.TookOver})
}

// refusal is the reason the audit trail gives for a sign-in of a client that the host refused.
func refusal(err error) string {
	switch {
	case errors.Is(err, cluster.ErrNotAllowed):
		return "not_allowed"
	case errors.Is(err, cluster.ErrMachineTaken):
		return "machine_taken"
	case errors.Is(err, cluster.ErrNotOwner):
		return "not_owner"
	case errors.Is(err, host.ErrOtherHost):
		return "other_host"
	}
	return "error"
}

func (s *Server) clientSync(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SyncRequest
	if !decodeClient(w, r, &in) {
		return
	}
	pc, acct, err := s.opts.Host.Sync(r.Context(), bearer(r), host.Presence{Version: in.Version, Computer: in.Computer, RestoreRoot: in.RestoreRoot})
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), pc.Owner)
	writeJSON(w, http.StatusOK, clientapi.SyncAnswer{Every: clientapi.SyncEvery, QuotaBytes: acct.QuotaBytes, UsedBytes: acct.UsedBytes})
}

// clientRevoke ends the sign-in that the call carries: the client signs out.
func (s *Server) clientRevoke(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	token := bearer(r)
	pc, err := s.opts.Host.Client(r.Context(), token)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	if _, err := s.opts.Host.Revoke(r.Context(), token); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), pc.Owner)
	s.svc.Audit(r.Context(), audit.Event{Actor: pc.Owner, Action: audit.ActionLogout, RemoteAddr: s.clientIP(r),
		Detail: map[string]any{"method": "client", "client": pc.Name}})
	writeJSON(w, http.StatusOK, struct{}{})
}
