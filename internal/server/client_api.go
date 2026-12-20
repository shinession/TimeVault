package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"timevault/internal/audit"
	"timevault/internal/auth"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/host"
	"timevault/internal/jobs"
	"timevault/internal/repository"
)

// The calls of the clients on people's computers (internal/clientapi, docs/client-plan.md 3.4). The client is a program,
// not a browser: it sends JSON, signs in with a company account and then carries its own sign-in as a bearer token. There is
// no session cookie and no CSRF token; a call must be sent as application/json, which a web page cannot do without asking
// the browser first, and this server never answers that question. The work is done by internal/host.

// handleClientAPI answers one operation of the protocol of the clients.
func (s *Server) handleClientAPI(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	// The content itself is sent as bytes; everything else as JSON. Neither is a type that a web page may send to another
	// site without the browser asking first.
	want := "application/json"
	if uploadOps[op] {
		want = "application/octet-stream"
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != want {
		clientError(w, http.StatusUnsupportedMediaType, clientapi.ErrInvalidRequest, "the body must be sent as "+want)
		return
	}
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
	case clientapi.OpSSOStart:
		s.clientSSOStart(w, r)
	case clientapi.OpSSOPoll:
		s.clientSSOPoll(w, r)
	case clientapi.OpSync:
		s.clientSync(w, r)
	case clientapi.OpRevoke:
		s.clientRevoke(w, r)
	case clientapi.OpSetup:
		s.clientSetup(w, r)
	case clientapi.OpSources:
		s.clientSources(w, r)
	case clientapi.OpSourceAdd:
		s.clientSourceAdd(w, r)
	case clientapi.OpSourceUpdate:
		s.clientSourceUpdate(w, r)
	case clientapi.OpJobStart:
		s.clientJobStart(w, r)
	case clientapi.OpJobClaim:
		s.clientJobClaim(w, r)
	case clientapi.OpJobReport:
		s.clientJobReport(w, r)
	case clientapi.OpJobFinish:
		s.clientJobFinish(w, r)
	case clientapi.OpJobItems:
		s.clientJobItems(w, r)
	case clientapi.OpListen:
		s.clientListen(w, r)
	case clientapi.OpAnswer:
		s.clientAnswer(w, r)
	case clientapi.OpProgram:
		s.clientProgram(w, r)
	case clientapi.OpProgramDownload:
		s.clientProgramDownload(w, r)
	case clientapi.OpCatalogWalk:
		s.clientCatalogWalk(w, r)
	case clientapi.OpContentObject, clientapi.OpContentPiece, clientapi.OpContentList:
		s.clientContentPut(w, r, op)
	case clientapi.OpContentMissing:
		s.clientContentMissing(w, r)
	case clientapi.OpContentStat:
		s.clientContentStat(w, r)
	case clientapi.OpContentBarrier, clientapi.OpContentHealth:
		s.clientContentJob(w, r, op)
	case clientapi.OpContentDownload:
		s.clientContentDownload(w, r)
	case clientapi.OpCatalogSource, clientapi.OpCatalogLatest, clientapi.OpCatalogPoint, clientapi.OpCatalogRoot, clientapi.OpCatalogChildren,
		clientapi.OpCatalogBegin, clientapi.OpCatalogApply, clientapi.OpCatalogCommit, clientapi.OpCatalogFail, clientapi.OpCatalogDiscard,
		clientapi.OpCatalogResolve, clientapi.OpCatalogSources, clientapi.OpCatalogManifest, clientapi.OpCatalogVerified,
		clientapi.OpCatalogUnreferenced, clientapi.OpCatalogForget:
		s.clientCatalog(w, r, op)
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

// clientRefusal classifies an error of a call of a client: the status, the key and the message of the answer. ok is false
// for a failure of the host, which is not the computer's to know about.
func clientRefusal(err error) (status int, key, message string, ok bool) {
	switch {
	case errors.Is(err, host.ErrInvalid):
		return http.StatusBadRequest, clientapi.ErrInvalidRequest, strings.TrimPrefix(err.Error(), "host: "), true
	case errors.Is(err, errLocalAdminComputer):
		return http.StatusForbidden, clientapi.ErrNotAllowed, err.Error(), true
	case errors.Is(err, cluster.ErrUnknownToken):
		return http.StatusUnauthorized, clientapi.ErrUnauthenticated, "the sign-in of this computer is not known or has ended: sign in again", true
	case errors.Is(err, cluster.ErrNotAllowed):
		return http.StatusForbidden, clientapi.ErrNotAllowed, "this account may not back up a computer: an administrator allows the accounts one by one", true
	case errors.Is(err, cluster.ErrMachineTaken):
		return http.StatusConflict, clientapi.ErrMachineTaken, "this computer is backed up for another account, or is a client already", true
	case errors.Is(err, cluster.ErrNotOwner):
		return http.StatusForbidden, clientapi.ErrNotOwner, "that is not a computer of this account", true
	case errors.Is(err, host.ErrOtherHost):
		return http.StatusConflict, clientapi.ErrOtherHost, "this computer is kept by another server of the group: sign in there", true
	case errors.Is(err, backup.ErrInvalidSource):
		return http.StatusBadRequest, clientapi.ErrInvalidRequest, strings.TrimPrefix(err.Error(), "invalid source: "), true
	case errors.Is(err, host.ErrNoSuchSource):
		return http.StatusNotFound, clientapi.ErrNotFound, "this computer has no such folder", true
	case errors.Is(err, host.ErrStorageFixed):
		return http.StatusConflict, clientapi.ErrStorageFixed, "the content of this computer is stored already, so its place cannot change", true
	case errors.Is(err, host.ErrLimitLowered):
		return http.StatusConflict, clientapi.ErrLimitLowered, "a lower limit of versions or days deletes the backups beyond it: confirm it (confirm_prune)", true
	case errors.Is(err, catalog.ErrBusy):
		return http.StatusConflict, clientapi.ErrBusy, "a backup of this folder runs: try again when it has ended", true
	case errors.Is(err, host.ErrBusy):
		return http.StatusConflict, clientapi.ErrBusy, "another job of this computer or of the folder runs, or its repository is being cleaned up: try again with the next sync", true
	case errors.Is(err, host.ErrSourceOff):
		return http.StatusConflict, clientapi.ErrSourceOff, "the folder is switched off", true
	case errors.Is(err, host.ErrNoSuchJob):
		return http.StatusNotFound, clientapi.ErrNotFound, "this computer has no such job", true
	case errors.Is(err, host.ErrNotQueued):
		return http.StatusConflict, clientapi.ErrNotQueued, "the job does not wait to be run by this computer", true
	case errors.Is(err, host.ErrJobNotRunning):
		return http.StatusConflict, clientapi.ErrJobNotRunning, "the job does not run for this computer any more: stop it", true
	case errors.Is(err, catalog.ErrNotFound):
		return http.StatusNotFound, clientapi.ErrNotFound, "that is not in the catalog of this computer", true
	case errors.Is(err, host.ErrQuota):
		return http.StatusInsufficientStorage, clientapi.ErrQuota, "this account has used its space: an administrator can give it more", true
	case errors.Is(err, host.ErrNoSpace):
		return http.StatusInsufficientStorage, clientapi.ErrNoSpace, "the disk of the server has too little free space", true
	case errors.Is(err, host.ErrNotOnHost):
		return http.StatusConflict, clientapi.ErrNotOnHost, "the content of this computer is in its own shared folder", true
	case errors.Is(err, host.ErrNoRestoreFolder):
		return http.StatusConflict, clientapi.ErrInvalidRequest, "the computer has not said yet where its restores go", true
	case errors.Is(err, host.ErrMissing):
		return http.StatusNotFound, clientapi.ErrMissing, strings.TrimPrefix(err.Error(), "host: "), true
	}
	return 0, "", "", false
}

// clientFailed answers a call that the host refused, or that failed.
func (s *Server) clientFailed(w http.ResponseWriter, r *http.Request, err error) {
	status, key, message, ok := clientRefusal(err)
	if !ok {
		status, key, message = http.StatusInternalServerError, clientapi.ErrInternal, s.internalRef(r, err)
	}
	clientError(w, status, key, message)
}

// internalRef logs a failure of the host for a call of a client and returns the message with its reference.
func (s *Server) internalRef(r *http.Request, err error) string {
	id := newID()
	noteRef(r.Context(), id)
	s.log.Error("a call of a client failed", append(s.requestAttrs(r), "id", id, "error", err)...)
	return "internal error, reference " + id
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
	answer, err := s.signInComputer(r, id, in, "client")
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// errLocalAdminComputer: the local administrator is not a company account, so it has no computer to back up.
var errLocalAdminComputer = errors.New("the local administrator cannot back up a computer: sign in with a company account")

// signInComputer signs a computer in for an account whose password or single sign-on was checked, writes the audit event
// of the sign-in (method client or client_sso) and gives the answer.
func (s *Server) signInComputer(r *http.Request, id auth.Identity, in clientapi.SignInRequest, method string) (clientapi.SignInAnswer, error) {
	ip := s.clientIP(r)
	failed := func(reason string) {
		s.svc.Audit(r.Context(), audit.Event{Actor: truncate(id.ID, 64), Action: audit.ActionLoginFailed, Result: audit.ResultDenied, RemoteAddr: ip,
			Detail: map[string]any{"reason": reason, "method": method, "computer": truncate(in.Computer, 64)}})
	}
	if id.Ref == "" {
		failed("local_admin")
		return clientapi.SignInAnswer{}, errLocalAdminComputer
	}
	sess, err := s.opts.Host.SignIn(r.Context(), host.SignIn{Owner: id.ID, OwnerName: id.Name, Computer: in.Computer, Machine: in.Machine,
		Version: in.Version, TakeOver: in.TakeOver})
	if err != nil {
		if !errors.Is(err, host.ErrInvalid) {
			failed(refusal(err))
		}
		return clientapi.SignInAnswer{}, err
	}
	noteUser(r.Context(), id.ID)
	s.svc.Audit(r.Context(), audit.Event{Actor: id.ID, Action: audit.ActionLogin, RemoteAddr: ip,
		Detail: map[string]any{"method": method, "client": sess.PC.Name, "computer": truncate(sess.PC.Computer, 64), "took_over": sess.TookOver}})
	return clientapi.SignInAnswer{Client: sess.PC.Name, Token: sess.Token, Host: sess.PC.Host,
		Owner: sess.PC.Owner, OwnerName: sess.PC.OwnerName, TookOver: sess.TookOver}, nil
}

// clientSSOStart starts a single sign-on of a computer: the program opens the address in the browser of the person, who is
// signed in to Windows, and asks sso/poll how it went. It is the flow of the login page, without a cookie.
func (s *Server) clientSSOStart(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	if !s.ssoEnabled() {
		clientError(w, http.StatusNotFound, clientapi.ErrSSOOff, "single sign-on is not set up on this server: sign in with the password")
		return
	}
	token, err := s.sso.start(s.clientIP(r), "", s.now())
	switch {
	case errors.Is(err, errSSOBusy):
		clientError(w, http.StatusTooManyRequests, clientapi.ErrThrottled, "too many single sign-ons are waiting: try again in a few minutes")
		return
	case err != nil:
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.SSOStartAnswer{Token: token, URL: s.opts.SSOHost + "/sso/api/login?token=" + url.QueryEscape(token),
		ExpiresIn: int(ssoFlowTTL / time.Second)})
}

// clientSSOPoll says how a single sign-on of a computer went; when it succeeded, the computer is signed in as with signin.
func (s *Server) clientSSOPoll(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SSOPollRequest
	if !decodeClient(w, r, &in) {
		return
	}
	if !s.ssoEnabled() {
		clientError(w, http.StatusNotFound, clientapi.ErrSSOOff, "single sign-on is not set up on this server: sign in with the password")
		return
	}
	id, _, _, status := s.ssoResolve(r, in.Token, "client_sso")
	if status != "" {
		writeJSON(w, http.StatusOK, clientapi.SSOPollAnswer{Status: status})
		return
	}
	answer, err := s.signInComputer(r, id, clientapi.SignInRequest{Computer: in.Computer, Machine: in.Machine, Version: in.Version, TakeOver: in.TakeOver}, "client_sso")
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.SSOPollAnswer{Status: "ok", SignIn: &answer})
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
	pc, acct, err := s.opts.Host.Sync(r.Context(), bearer(r), host.Presence{Version: in.Version, Computer: in.Computer, RestoreRoot: in.RestoreRoot,
		Idle: in.Idle, Checked: in.Checked})
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), pc.Owner)
	queued, err := s.opts.Host.Queued(r.Context(), pc)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	program, signed := s.offers()
	out := clientapi.SyncAnswer{Every: clientapi.SyncEvery, QuotaBytes: acct.QuotaBytes, UsedBytes: acct.UsedBytes, Jobs: make([]clientapi.Job, 0, len(queued)),
		Storage: pc.Storage, StoragePath: pc.StoragePath, Version: s.opts.Version, Program: program, Signed: signed}
	for _, j := range queued {
		out.Jobs = append(out.Jobs, clientJob(j))
	}
	writeJSON(w, http.StatusOK, out)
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

// clientSetup chooses where the content of the client is.
func (s *Server) clientSetup(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SetupRequest
	if !decodeClient(w, r, &in) {
		return
	}
	pc, err := s.opts.Host.Setup(r.Context(), bearer(r), in.Storage, in.StoragePath)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), pc.Owner)
	writeJSON(w, http.StatusOK, clientapi.SetupAnswer{Storage: pc.Storage, StoragePath: pc.StoragePath})
}

// clientSource is a folder of a client as the protocol shows it.
func clientSource(src catalog.Source) clientapi.Source {
	excludes := src.Excludes
	if excludes == nil {
		excludes = []string{}
	}
	return clientapi.Source{ID: src.ID, Name: src.Name, RootPath: src.RootPath, Excludes: excludes, Enabled: src.Enabled,
		ScheduleMinutes: src.ScheduleMinutes, MaxVersions: src.MaxVersions, KeepDeletedDays: src.KeepDeletedDays}
}

func hostSource(in clientapi.SourceRequest) host.SourceRequest {
	return host.SourceRequest{Name: in.Name, RootPath: in.RootPath, Excludes: in.Excludes, ScheduleMinutes: in.ScheduleMinutes,
		MaxVersions: in.MaxVersions, KeepDeleted: in.KeepDeletedDays}
}

// clientSources lists the folders of the client.
func (s *Server) clientSources(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	pc, list, err := s.opts.Host.Sources(r.Context(), bearer(r))
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	noteUser(r.Context(), pc.Owner)
	out := clientapi.SourcesAnswer{Sources: make([]clientapi.Source, 0, len(list))}
	for _, src := range list {
		out.Sources = append(out.Sources, clientSource(src.Source))
	}
	writeJSON(w, http.StatusOK, out)
}

// clientSourceAdd adds a folder of the computer.
func (s *Server) clientSourceAdd(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SourceRequest
	if !decodeClient(w, r, &in) {
		return
	}
	src, err := s.opts.Host.AddSource(r.Context(), bearer(r), hostSource(in))
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientSource(src))
}

// clientSourceUpdate changes a folder of the computer.
func (s *Server) clientSourceUpdate(w http.ResponseWriter, r *http.Request) {
	var in clientapi.SourceUpdateRequest
	if !decodeClient(w, r, &in) {
		return
	}
	req := hostSource(in.SourceRequest)
	req.ConfirmPrune = in.ConfirmPrune
	src, err := s.opts.Host.UpdateSource(r.Context(), bearer(r), in.ID, req, in.Enabled)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientSource(src))
}

// clientJob is a job of a client as the protocol shows it.
func clientJob(j jobs.Job) clientapi.Job {
	out := clientapi.Job{ID: j.ID, Kind: j.Kind, RequestedBy: j.RequestedBy, CreatedAt: j.CreatedAt}
	if j.SourceID != nil {
		out.SourceID = *j.SourceID
	}
	var p struct {
		Rehash    bool `json:"rehash"`
		Scheduled bool `json:"scheduled"`
	}
	if err := json.Unmarshal(j.Params, &p); err == nil {
		out.Rehash, out.Scheduled = p.Rehash, p.Scheduled
	}
	if req, ok := host.RestoreRequest(j); ok {
		out.Restore = &req
	}
	if point, deep, ok := host.VerifyRequest(j); ok {
		out.PointID, out.Deep = point, deep
	}
	return out
}

// clientJobItems records the outcome of items of a restore that the computer runs.
func (s *Server) clientJobItems(w http.ResponseWriter, r *http.Request) {
	var in clientapi.JobItemsRequest
	if !decodeClient(w, r, &in) {
		return
	}
	if err := s.opts.Host.RestoreItems(r.Context(), bearer(r), in.ID, in.Items, in.Call); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// clientJobStart queues a backup of a folder of the client.
func (s *Server) clientJobStart(w http.ResponseWriter, r *http.Request) {
	var in clientapi.JobStartRequest
	if !decodeClient(w, r, &in) {
		return
	}
	job, created, err := s.opts.Host.StartBackup(r.Context(), bearer(r), in.SourceID, in.Rehash, in.Scheduled)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.JobStartAnswer{Job: clientJob(job), Created: created})
}

// clientJobClaim gives a queued job to the computer to run.
func (s *Server) clientJobClaim(w http.ResponseWriter, r *http.Request) {
	var in clientapi.JobRequest
	if !decodeClient(w, r, &in) {
		return
	}
	job, src, err := s.opts.Host.ClaimCall(r.Context(), bearer(r), in.ID, in.Call)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.JobClaimAnswer{Job: clientJob(job), Source: clientSource(src), ReportWithin: int(host.ReportWithin.Seconds())})
}

// clientJobReport records how a running job goes.
func (s *Server) clientJobReport(w http.ResponseWriter, r *http.Request) {
	var in clientapi.JobReportRequest
	if !decodeClient(w, r, &in) {
		return
	}
	rep := host.Report{Phase: in.Phase, Progress: in.Progress, Events: make([]host.Event, len(in.Events))}
	for i, e := range in.Events {
		rep.Events[i] = host.Event{Level: e.Level, Message: e.Message}
	}
	cancel, err := s.opts.Host.Report(r.Context(), bearer(r), in.ID, rep)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.JobReportAnswer{Cancel: cancel})
}

// clientJobFinish records how a job ended.
func (s *Server) clientJobFinish(w http.ResponseWriter, r *http.Request) {
	var in clientapi.JobFinishRequest
	if !decodeClient(w, r, &in) {
		return
	}
	if err := s.opts.Host.Finish(r.Context(), bearer(r), in.ID, host.Outcome{State: in.State, Error: in.Error, PointID: in.PointID, Restore: in.Restore,
		Verify: in.Verify, Sweep: in.Sweep}); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// clientCatalog runs an operation of the catalog for the job that the computer runs.
func (s *Server) clientCatalog(w http.ResponseWriter, r *http.Request, op string) {
	var in clientapi.CatalogRequest
	if !decodeClient(w, r, &in) {
		return
	}
	out, err := s.opts.Host.Catalog(r.Context(), bearer(r), op, in)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// clientCatalogWalk streams everything below a node of the folder of the job as JSON lines (clientapi.CatalogWalkLine),
// so that a large folder is neither held in memory nor in one answer. A refusal before the first entry is an ordinary
// answer; a failure on the way is the last line, and a walk that ends well ends with End.
func (s *Server) clientCatalogWalk(w http.ResponseWriter, r *http.Request) {
	var in clientapi.CatalogRequest
	if !decodeClient(w, r, &in) {
		return
	}
	buf := bufio.NewWriterSize(w, 64<<10)
	enc := json.NewEncoder(buf)
	started := false
	start := func() {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
		}
	}
	err := s.opts.Host.CatalogWalk(r.Context(), bearer(r), in, func(rel string, e catalog.Entry) error {
		start()
		return enc.Encode(clientapi.CatalogWalkLine{Rel: rel, Entry: &e})
	})
	if err != nil && !started {
		s.clientFailed(w, r, err)
		return
	}
	start()
	last := clientapi.CatalogWalkLine{End: true}
	if err != nil {
		_, key, message, ok := clientRefusal(err)
		if !ok {
			key, message = clientapi.ErrInternal, s.internalRef(r, err)
		}
		last = clientapi.CatalogWalkLine{Error: &clientapi.Error{Key: key, Message: message}}
	}
	_ = enc.Encode(last)
	if err := buf.Flush(); err != nil {
		s.log.Debug("the walk of a catalog could not be sent to the client", "error", err)
	}
}

// uploadOps are the calls whose body is the content itself.
var uploadOps = map[string]bool{clientapi.OpContentObject: true, clientapi.OpContentPiece: true, clientapi.OpContentList: true}

// uploadTime is how long the body of an upload may take: longer than the minute of the other requests, for a list of a
// very large file over a slow line.
const uploadTime = 10 * time.Minute

// hashes parses hashes in hex.
func hashes(in []string) ([]repository.Hash, error) {
	if len(in) > clientapi.MaxContentList {
		return nil, fmt.Errorf("%w: at most %d hashes in one call", host.ErrInvalid, clientapi.MaxContentList)
	}
	out := make([]repository.Hash, len(in))
	for i, h := range in {
		var err error
		if out[i], err = repository.ParseHash(h); err != nil {
			return nil, fmt.Errorf("%w: %v", host.ErrInvalid, err)
		}
	}
	return out, nil
}

func hexes(in []repository.Hash) []string {
	out := make([]string, len(in))
	for i, h := range in {
		out[i] = h.String()
	}
	return out
}

// clientContentPut stores an object, a piece or a list whose bytes are the body; job and hash are in the query string.
func (s *Server) clientContentPut(w http.ResponseWriter, r *http.Request, op string) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTime))
	q := r.URL.Query()
	job, err := strconv.ParseInt(q.Get("job"), 10, 64)
	if err != nil {
		clientError(w, http.StatusBadRequest, clientapi.ErrInvalidRequest, "the query string names the job (job=)")
		return
	}
	hash, err := repository.ParseHash(q.Get("hash"))
	if err != nil {
		clientError(w, http.StatusBadRequest, clientapi.ErrInvalidRequest, "the query string names the hash of the content (hash=)")
		return
	}
	put := s.opts.Host.PutObject
	switch op {
	case clientapi.OpContentPiece:
		put = s.opts.Host.PutPiece
	case clientapi.OpContentList:
		put = s.opts.Host.PutList
	}
	created, err := put(r.Context(), bearer(r), job, hash, r.Body)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.ContentPutAnswer{Created: created})
}

// clientContentMissing says which objects and pieces the host does not have.
func (s *Server) clientContentMissing(w http.ResponseWriter, r *http.Request) {
	var in clientapi.ContentMissingRequest
	if !decodeClient(w, r, &in) {
		return
	}
	objects, err := hashes(in.Objects)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	if len(in.Pieces) > clientapi.MaxContentList {
		s.clientFailed(w, r, fmt.Errorf("%w: at most %d pieces in one call", host.ErrInvalid, clientapi.MaxContentList))
		return
	}
	pieces := make([]host.Piece, len(in.Pieces))
	for i, p := range in.Pieces {
		h, err := repository.ParseHash(p.Hash)
		if err != nil || p.Size <= 0 || p.Size > clientapi.MaxPiece {
			s.clientFailed(w, r, fmt.Errorf("%w: a piece is a hash and a size of 1 to %d bytes", host.ErrInvalid, clientapi.MaxPiece))
			return
		}
		pieces[i] = host.Piece{Hash: h, Size: p.Size}
	}
	mo, mp, err := s.opts.Host.Missing(r.Context(), bearer(r), in.Job, objects, pieces)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, clientapi.ContentMissingAnswer{Objects: hexes(mo), Pieces: hexes(mp)})
}

// clientContentStat says the sizes of the objects that the host has.
func (s *Server) clientContentStat(w http.ResponseWriter, r *http.Request) {
	var in clientapi.ContentStatRequest
	if !decodeClient(w, r, &in) {
		return
	}
	objects, err := hashes(in.Objects)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	sizes, err := s.opts.Host.Stat(r.Context(), bearer(r), in.Job, objects)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	out := clientapi.ContentStatAnswer{Sizes: make(map[string]int64, len(sizes))}
	for h, size := range sizes {
		out.Sizes[h.String()] = size
	}
	writeJSON(w, http.StatusOK, out)
}

// clientContentJob makes the content of the job durable (barrier) or says whether the host can take content (health).
func (s *Server) clientContentJob(w http.ResponseWriter, r *http.Request, op string) {
	var in clientapi.JobContentRequest
	if !decodeClient(w, r, &in) {
		return
	}
	if op == clientapi.OpContentBarrier {
		if err := s.opts.Host.Barrier(r.Context(), bearer(r), in.Job); err != nil {
			s.clientFailed(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, struct{}{})
		return
	}
	health, full, err := s.opts.Host.ContentHealth(r.Context(), bearer(r), in.Job)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	out := clientapi.ContentHealthAnswer{OK: health.OK, Detail: health.Detail}
	if full != nil {
		_, out.Key, out.Detail, _ = clientRefusal(full)
	}
	writeJSON(w, http.StatusOK, out)
}

// clientContentDownload sends the bytes of an object of the computer, with Range. The write deadline of the server is moved
// on with every write, so that a large file is not cut off after the minutes that every answer has, while a computer that
// stops reading still lets the connection go.
func (s *Server) clientContentDownload(w http.ResponseWriter, r *http.Request) {
	var in clientapi.ContentDownloadRequest
	if !decodeClient(w, r, &in) {
		return
	}
	hash, err := repository.ParseHash(in.Hash)
	if err != nil {
		s.clientFailed(w, r, fmt.Errorf("%w: %v", host.ErrInvalid, err))
		return
	}
	f, _, err := s.opts.Host.Open(r.Context(), bearer(r), hash)
	if err != nil {
		s.clientFailed(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(&deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w)}, r, "", time.Time{}, f)
}

// deadlineWriter moves the write deadline on before every write.
type deadlineWriter struct {
	http.ResponseWriter
	rc *http.ResponseController
}

// downloadStall is how long a download may wait for the computer to read on.
const downloadStall = 2 * time.Minute

func (d *deadlineWriter) Write(p []byte) (int, error) {
	_ = d.rc.SetWriteDeadline(time.Now().Add(downloadStall))
	return d.ResponseWriter.Write(p)
}
