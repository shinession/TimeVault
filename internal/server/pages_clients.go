package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"timevault/internal/audit"
	"timevault/internal/auth"
	"timevault/internal/cluster"
	"timevault/internal/service"
)

// The computers of people for administrators (docs/client-plan.md, 3.3): the list of the clients of the group with their
// computer, owner, host, state, version and space, never their folders; and the accounts that may back up their computers,
// one by one, each with its limit of space. The accounts are in the register of the group, so an administrator of any of its
// servers manages them.

type clientRow struct {
	cluster.Entry
}

type clientsData struct {
	Clients  []clientRow
	Accounts []cluster.Account
	// DefaultGiB is the limit of space proposed for a new account.
	DefaultGiB int64
}

// errNoClients: this server is not in a group whose register has the clients.
var errNoClients = fmt.Errorf("%w: there are no computers of people in this group", service.ErrNotFound)

// clientsRegistry is the register of the clients, or errNoClients.
func (s *Server) clientsRegistry() (*cluster.Registry, error) {
	if s.opts.Group == nil || !s.opts.Group.Registry().ClientColumns() {
		return nil, errNoClients
	}
	return s.opts.Group.Registry(), nil
}

func (s *Server) clientsData(ctx context.Context) (*clientsData, error) {
	reg, err := s.clientsRegistry()
	if err != nil {
		return nil, err
	}
	entries, err := s.opts.Group.Clients(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := reg.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	d := &clientsData{Accounts: accounts, DefaultGiB: cluster.DefaultQuota >> 30}
	for _, e := range entries {
		d.Clients = append(d.Clients, clientRow{Entry: e})
	}
	return d, nil
}

func (s *Server) handleClients(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	d, err := s.clientsData(r.Context())
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	p := s.newPage(r, sess, "clients.title", "clients")
	p.Data = d
	s.render(w, r, "clients", http.StatusOK, p)
}

// errBadAccount: the account or the limit that an administrator gave is not usable; errNotAnAccount says why for an
// employee ID that the user directory does not know.
var (
	errBadAccount   = errors.New("the account cannot be allowed")
	errNotAnAccount = errors.New("that employee ID is not an active account of the user directory")
)

// allowAccount allows an account, or changes its limit (GiB; 0 keeps the limit of an account that is allowed, and gives a new
// one the default), and records it.
func (s *Server) allowAccount(ctx context.Context, r *http.Request, sess auth.Session, id string, gib int64) (cluster.Account, error) {
	reg, err := s.clientsRegistry()
	if err != nil {
		return cluster.Account{}, err
	}
	if gib < 0 || gib > 1<<20 {
		return cluster.Account{}, fmt.Errorf("%w: the limit of space is 1 GiB to 1 PiB", errBadAccount)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return cluster.Account{}, fmt.Errorf("%w: the employee ID is missing", errBadAccount)
	}
	found, err := s.auth.FindAccount(ctx, id)
	switch {
	case errors.Is(err, auth.ErrUnavailable):
		return cluster.Account{}, err
	case err != nil:
		return cluster.Account{}, fmt.Errorf("%w: %v", errBadAccount, errNotAnAccount)
	}
	acct, err := reg.AllowAccount(ctx, found.ID, found.Name, gib<<30, sess.User)
	if err != nil {
		return acct, err
	}
	s.svc.Audit(ctx, audit.Event{Actor: sess.User, Action: audit.ActionClientAccount, TargetType: "account", TargetID: acct.Owner,
		RemoteAddr: s.clientIP(r), Detail: map[string]any{"allowed": true, "quota_bytes": acct.QuotaBytes, "name": acct.OwnerName}})
	return acct, nil
}

// disallowAccount takes an account away, and records it. Its sign-ins end; its computers and their history stay.
func (s *Server) disallowAccount(ctx context.Context, r *http.Request, sess auth.Session, id string) (bool, error) {
	reg, err := s.clientsRegistry()
	if err != nil {
		return false, err
	}
	ok, err := reg.DisallowAccount(ctx, id)
	if err != nil || !ok {
		return ok, err
	}
	s.svc.Audit(ctx, audit.Event{Actor: sess.User, Action: audit.ActionClientAccount, TargetType: "account", TargetID: strings.TrimSpace(id),
		RemoteAddr: s.clientIP(r), Detail: map[string]any{"allowed": false}})
	return true, nil
}

func (s *Server) handleClientAccountSave(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	gib, _ := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("quota_gib")), 10, 64)
	if _, err := s.allowAccount(r.Context(), r, sess, r.PostFormValue("employee_id"), gib); err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.setFlash(w, "ok", "flash.client_account_saved")
	http.Redirect(w, r, "/clients", http.StatusSeeOther)
}

func (s *Server) handleClientAccountRemove(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	ok, err := s.disallowAccount(r.Context(), r, sess, r.PostFormValue("employee_id"))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	if !ok {
		s.handleErr(w, r, service.ErrNotFound)
		return
	}
	s.setFlash(w, "ok", "flash.client_account_removed")
	http.Redirect(w, r, "/clients", http.StatusSeeOther)
}

// apiClient is a computer of a person in the API of the administrators: never its folders or its paths.
type apiClient struct {
	Name      string     `json:"name"`
	Computer  string     `json:"computer"`
	Owner     string     `json:"owner"`
	OwnerName string     `json:"owner_name"`
	Host      string     `json:"host"`
	State     string     `json:"state"`
	Version   string     `json:"version,omitempty"`
	Storage   string     `json:"storage"`
	UsedBytes int64      `json:"used_bytes"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
}

type apiAccount struct {
	EmployeeID string    `json:"employee_id"`
	Name       string    `json:"name"`
	QuotaBytes int64     `json:"quota_bytes"`
	UsedBytes  int64     `json:"used_bytes"`
	Computers  int       `json:"computers"`
	AllowedAt  time.Time `json:"allowed_at"`
	AllowedBy  string    `json:"allowed_by"`
}

func toAPIAccount(a cluster.Account) apiAccount {
	return apiAccount{EmployeeID: a.Owner, Name: a.OwnerName, QuotaBytes: a.QuotaBytes, UsedBytes: a.UsedBytes, Computers: a.Clients,
		AllowedAt: a.AllowedAt, AllowedBy: a.AllowedBy}
}

func (s *Server) apiClients(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	d, err := s.clientsData(r.Context())
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	out := struct {
		Clients  []apiClient  `json:"clients"`
		Accounts []apiAccount `json:"accounts"`
	}{Clients: []apiClient{}, Accounts: []apiAccount{}}
	for _, c := range d.Clients {
		pc := c.Client
		out.Clients = append(out.Clients, apiClient{Name: pc.Name, Computer: pc.Computer, Owner: pc.Owner, OwnerName: pc.OwnerName, Host: pc.Host,
			State: string(c.State), Version: pc.Version, Storage: pc.Storage, UsedBytes: pc.UsedBytes, LastSeen: pc.LastSeen})
	}
	for _, a := range d.Accounts {
		out.Accounts = append(out.Accounts, toAPIAccount(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiClientAccountSave(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		EmployeeID string `json:"employee_id"`
		QuotaGiB   int64  `json:"quota_gib"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	acct, err := s.allowAccount(r.Context(), r, sess, body.EmployeeID, body.QuotaGiB)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIAccount(acct))
}

func (s *Server) apiClientAccountRemove(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	ok, err := s.disallowAccount(r.Context(), r, sess, r.PathValue("id"))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	if !ok {
		s.handleErr(w, r, service.ErrNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
