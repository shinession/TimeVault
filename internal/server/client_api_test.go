package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"timevault/internal/audit"
	"timevault/internal/auth"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/config"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/host"
	"timevault/internal/server"
	"timevault/internal/service"
)

// hostHarness is the server under test as the host of the clients: it is "alpha" in a register of a schema of its own, it
// keeps its clients below a folder of the test, and the account userID may use a client.
type hostHarness struct {
	*harness
	reg  *cluster.Registry
	tag  string
	host *host.Host
}

func newHostHarness(t *testing.T, tunes ...func(*server.Options)) *hostHarness {
	t.Helper()
	dbURL := os.Getenv(dbtest.EnvURL)
	if dbURL == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration test", dbtest.EnvURL)
	}
	ctx := context.Background()
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	regSchema := "tvtest_reg_" + hex.EncodeToString(b)
	if _, err := cluster.Install(ctx, dbURL, regSchema); err != nil {
		t.Fatal(err)
	}
	admin, err := db.Connect(ctx, dbURL, db.Options{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	hh := &hostHarness{reg: cluster.NewRegistry(admin, regSchema), tag: hex.EncodeToString(b[:4])}
	t.Cleanup(func() {
		// The schemas of the clients are in the one database: drop the ones this test made.
		if pcs, err := hh.reg.PCs(context.Background(), ""); err == nil {
			for _, pc := range pcs {
				_, _ = admin.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+pgx.Identifier{pc.Schema}.Sanitize()+` CASCADE`)
			}
		}
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+regSchema+` CASCADE`)
		admin.Close()
	})

	var members *cluster.Group
	var keeper *host.Host
	tune := func(cfg *service.Config, _ *config.Deployment) {
		schema, err := db.CurrentSchema(ctx, cfg.Pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := hh.reg.Register(ctx, "alpha", schema, "test"); err != nil {
			t.Fatal(err)
		}
		if members, err = cluster.Open(ctx, cluster.Options{Pool: cfg.Pool, URL: dbURL, Registry: regSchema}); err != nil || members == nil {
			t.Fatalf("Open = %v, %v", members, err)
		}
		t.Cleanup(members.Close)
		if keeper, err = host.New(host.Options{Registry: members.Registry(), Name: members.Name(), URL: dbURL, Root: filepath.Join(t.TempDir(), "clients")}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(keeper.Close)
	}
	hh.harness = newHarnessOpts(t, tune, func(o *server.Options) {
		o.Group, o.Host = members, keeper
		for _, f := range tunes {
			f(o)
		}
	})
	hh.host = keeper
	if err := hh.reg.Detect(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := hh.reg.AllowAccount(ctx, userID, "Alice Wong", 0, "test"); err != nil {
		t.Fatal(err)
	}
	return hh
}

// call makes a call of the protocol of the clients as the client program makes it, and decodes the answer into out.
func (h *harness) call(op string, body any, token string, out any) int {
	h.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		h.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+clientapi.Path+op, bytes.NewReader(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			h.t.Fatalf("%s: the answer is not JSON: %v", op, err)
		}
	}
	return resp.StatusCode
}

func TestAClientSignsInReportsAndSignsOut(t *testing.T) {
	h := newHostHarness(t)
	var hello clientapi.HelloAnswer
	if status := h.call(clientapi.OpHello, struct{}{}, "", &hello); status != http.StatusOK || hello.API != clientapi.Version || hello.Host != "alpha" || !hello.Accepts {
		t.Fatalf("hello = %d %+v", status, hello)
	}

	signIn := clientapi.SignInRequest{Login: userID, Password: "alice-secret", Computer: "DESKTOP-" + h.tag,
		Machine: cluster.MachineHash("machine-" + h.tag), Version: "1.4.0"}
	refused := []struct {
		what   string
		change func(*clientapi.SignInRequest)
		status int
		key    string
	}{
		{"a wrong password", func(r *clientapi.SignInRequest) { r.Password = "wrong" }, http.StatusUnauthorized, clientapi.ErrInvalidCredentials},
		{"an account that is not allowed", func(r *clientapi.SignInRequest) { r.Login, r.Password = otherID, "carol-secret" }, http.StatusForbidden, clientapi.ErrNotAllowed},
		{"the local administrator", func(r *clientapi.SignInRequest) { r.Login, r.Password = "admin", password }, http.StatusForbidden, clientapi.ErrNotAllowed},
		{"an id of the computer that is not a hash", func(r *clientapi.SignInRequest) { r.Machine = "{1}" }, http.StatusBadRequest, clientapi.ErrInvalidRequest},
	}
	for _, c := range refused {
		req := signIn
		c.change(&req)
		var e clientapi.Error
		if status := h.call(clientapi.OpSignIn, req, "", &e); status != c.status || e.Key != c.key {
			t.Errorf("a sign-in with %s = %d %+v, want %d %s", c.what, status, e, c.status, c.key)
		}
	}
	var e clientapi.Error
	if status := h.call(clientapi.OpSignIn, map[string]any{"login": userID, "unknown": 1}, "", &e); status != http.StatusBadRequest || e.Key != clientapi.ErrInvalidRequest {
		t.Fatalf("a sign-in with a field this version does not know = %d %+v", status, e)
	}

	var in clientapi.SignInAnswer
	if status := h.call(clientapi.OpSignIn, signIn, "", &in); status != http.StatusOK || in.Token == "" || in.Client != "desktop-"+h.tag ||
		in.Host != "alpha" || in.Owner != userID || in.OwnerName != "Alice Wong" || in.TookOver {
		t.Fatalf("sign-in = %d %+v", status, in)
	}

	var sync clientapi.SyncAnswer
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0", RestoreRoot: `C:\Restores`}, in.Token, &sync); status != http.StatusOK ||
		sync.Every != clientapi.SyncEvery || sync.QuotaBytes != cluster.DefaultQuota {
		t.Fatalf("sync = %d %+v", status, sync)
	}
	pc, err := h.reg.PC(context.Background(), in.Client)
	if err != nil || pc.RestoreRoot != `C:\Restores` || pc.State() != cluster.StateOnline {
		t.Fatalf("the client after a sync = %+v, %v", pc, err)
	}
	for what, token := range map[string]string{"no sign-in": "", "a wrong sign-in": in.Token + "x"} {
		e = clientapi.Error{}
		if status := h.call(clientapi.OpSync, clientapi.SyncRequest{}, token, &e); status != http.StatusUnauthorized || e.Key != clientapi.ErrUnauthenticated {
			t.Errorf("a sync with %s = %d %+v", what, status, e)
		}
	}

	if status := h.call(clientapi.OpRevoke, struct{}{}, in.Token, nil); status != http.StatusOK {
		t.Fatalf("revoke = %d", status)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{}, in.Token, &e); status != http.StatusUnauthorized || e.Key != clientapi.ErrUnauthenticated {
		t.Fatalf("a sync after signing out = %d %+v", status, e)
	}

	// The audit trail of the host has the sign-in, the sign-out and the refused sign-ins of clients.
	counts := map[string]int{}
	rows, err := h.env.Pool.Query(context.Background(), `SELECT action, count(*) FROM audit_events WHERE detail->>'method' = 'client' GROUP BY action`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var action string
		var n int
		if err := rows.Scan(&action, &n); err != nil {
			t.Fatal(err)
		}
		counts[action] = n
	}
	if counts[audit.ActionLogin] != 1 || counts[audit.ActionLogout] != 1 || counts[audit.ActionLoginFailed] != 3 {
		t.Fatalf("audit events of clients = %v; want one sign-in, one sign-out and three refusals", counts)
	}
}

func TestTheCallsOfClientsAreJSONOnly(t *testing.T) {
	h := newHostHarness(t)
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+clientapi.Path+clientapi.OpSignIn,
		bytes.NewReader([]byte(`{"login":"`+userID+`","password":"alice-secret"}`)))
	if err != nil {
		t.Fatal(err)
	}
	// What a web page can send without asking the browser first.
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("a call sent as text/plain = %d, want 415", resp.StatusCode)
	}
}

func TestAServerThatKeepsNoClientsSaysSo(t *testing.T) {
	h := newHarness(t)
	var hello clientapi.HelloAnswer
	if status := h.call(clientapi.OpHello, struct{}{}, "", &hello); status != http.StatusOK || hello.Accepts || hello.Host != "" {
		t.Fatalf("hello = %d %+v", status, hello)
	}
	var e clientapi.Error
	if status := h.call(clientapi.OpSignIn, clientapi.SignInRequest{Login: userID, Password: "alice-secret"}, "", &e); status != http.StatusNotFound || e.Key != clientapi.ErrNotAHost {
		t.Fatalf("a sign-in = %d %+v, want 404 not_a_host", status, e)
	}
}

// signInClient signs a computer of userID in and returns its sign-in.
func (hh *hostHarness) signInClient(computer string) clientapi.SignInAnswer {
	hh.t.Helper()
	var in clientapi.SignInAnswer
	req := clientapi.SignInRequest{Login: userID, Password: "alice-secret", Computer: computer + "-" + hh.tag,
		Machine: cluster.MachineHash(computer + hh.tag), Version: "1.4.0"}
	if status := hh.call(clientapi.OpSignIn, req, "", &in); status != http.StatusOK || in.Token == "" {
		hh.t.Fatalf("sign-in = %d %+v", status, in)
	}
	return in
}

func TestAClientSetsUpWhereItsContentIsAndItsFolders(t *testing.T) {
	h := newHostHarness(t)
	in := h.signInClient("PC")

	var setup clientapi.SetupAnswer
	if status := h.call(clientapi.OpSetup, clientapi.SetupRequest{Storage: clientapi.StorageFolder, StoragePath: `\\nas\backup\alice`}, in.Token, &setup); status != http.StatusOK ||
		setup.Storage != clientapi.StorageFolder || setup.StoragePath != `\\nas\backup\alice` {
		t.Fatalf("setup = %d %+v", status, setup)
	}
	var e clientapi.Error
	if status := h.call(clientapi.OpSetup, clientapi.SetupRequest{Storage: clientapi.StorageFolder, StoragePath: `C:\x`}, in.Token, &e); status != http.StatusBadRequest || e.Key != clientapi.ErrInvalidRequest {
		t.Fatalf("setup with a folder that is no share = %d %+v", status, e)
	}

	var docs clientapi.Source
	if status := h.call(clientapi.OpSourceAdd, clientapi.SourceRequest{Name: "Documents", RootPath: `C:\Users\alice\Documents`, Excludes: []string{"*.tmp"}}, in.Token, &docs); status != http.StatusOK ||
		docs.ID == 0 || docs.Name != "Documents" || !docs.Enabled || len(docs.Excludes) != 1 {
		t.Fatalf("sources/add = %d %+v", status, docs)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpSourceAdd, clientapi.SourceRequest{Name: "Work", RootPath: `C:\Users\alice\Documents\Work`}, in.Token, &e); status != http.StatusBadRequest ||
		e.Key != clientapi.ErrInvalidRequest || !strings.Contains(e.Message, "overlaps") {
		t.Fatalf("sources/add of a folder inside another = %d %+v", status, e)
	}

	var upd clientapi.Source
	req := clientapi.SourceUpdateRequest{ID: docs.ID, SourceRequest: clientapi.SourceRequest{Name: "My documents", RootPath: docs.RootPath}, Enabled: false}
	if status := h.call(clientapi.OpSourceUpdate, req, in.Token, &upd); status != http.StatusOK || upd.Name != "My documents" || upd.Enabled || len(upd.Excludes) != 0 {
		t.Fatalf("sources/update = %d %+v", status, upd)
	}
	ten := 10
	for what, c := range map[string]struct {
		req    clientapi.SourceUpdateRequest
		status int
		key    string
	}{
		"a folder that does not exist":      {clientapi.SourceUpdateRequest{ID: 9999, SourceRequest: clientapi.SourceRequest{Name: "X"}}, http.StatusNotFound, clientapi.ErrNotFound},
		"a limit on a folder that had none": {clientapi.SourceUpdateRequest{ID: docs.ID, SourceRequest: clientapi.SourceRequest{Name: "X", MaxVersions: &ten}}, http.StatusConflict, clientapi.ErrLimitLowered},
	} {
		e = clientapi.Error{}
		if status := h.call(clientapi.OpSourceUpdate, c.req, in.Token, &e); status != c.status || e.Key != c.key {
			t.Errorf("sources/update with %s = %d %+v, want %d %s", what, status, e, c.status, c.key)
		}
	}

	var list clientapi.SourcesAnswer
	if status := h.call(clientapi.OpSources, struct{}{}, in.Token, &list); status != http.StatusOK || len(list.Sources) != 1 || list.Sources[0].Name != "My documents" {
		t.Fatalf("sources = %d %+v", status, list)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpSources, struct{}{}, "", &e); status != http.StatusUnauthorized || e.Key != clientapi.ErrUnauthenticated {
		t.Fatalf("sources without a sign-in = %d %+v", status, e)
	}
	e = clientapi.Error{}
	if status := h.call("sources/remove", struct{}{}, in.Token, &e); status != http.StatusNotFound || e.Key != clientapi.ErrInvalidRequest {
		t.Fatalf("an operation that does not exist = %d %+v", status, e)
	}
	// The folders of the client are not folders of the host.
	if n, err := countRows(h.env.Pool, "sources"); err != nil || n != 1 {
		t.Fatalf("folders of the host = %d, %v; want only its own", n, err)
	}
}

func TestAClientRunsABackupJobOverTheProtocol(t *testing.T) {
	h := newHostHarness(t)
	in := h.signInClient("PC")
	var docs clientapi.Source
	if status := h.call(clientapi.OpSourceAdd, clientapi.SourceRequest{Name: "Documents", RootPath: `C:\Users\alice\Documents`}, in.Token, &docs); status != http.StatusOK {
		t.Fatalf("sources/add = %d", status)
	}

	var started clientapi.JobStartAnswer
	if status := h.call(clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: docs.ID, Rehash: true}, in.Token, &started); status != http.StatusOK ||
		!started.Created || started.Job.Kind != clientapi.KindBackup || started.Job.SourceID != docs.ID || !started.Job.Rehash || started.Job.RequestedBy != userID {
		t.Fatalf("jobs/start = %d %+v", status, started)
	}
	var sync clientapi.SyncAnswer
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0"}, in.Token, &sync); status != http.StatusOK || len(sync.Jobs) != 1 || sync.Jobs[0].ID != started.Job.ID {
		t.Fatalf("sync = %d %+v; want the queued job", status, sync)
	}

	var claim clientapi.JobClaimAnswer
	if status := h.call(clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, in.Token, &claim); status != http.StatusOK ||
		claim.Job.ID != started.Job.ID || claim.Source.RootPath != docs.RootPath || claim.ReportWithin != 1800 {
		t.Fatalf("jobs/claim = %d %+v", status, claim)
	}
	var e clientapi.Error
	if status := h.call(clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, in.Token, &e); status != http.StatusConflict || e.Key != clientapi.ErrBusy {
		t.Fatalf("a second jobs/claim = %d %+v", status, e)
	}
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0"}, in.Token, &sync); status != http.StatusOK || len(sync.Jobs) != 0 {
		t.Fatalf("sync while the job runs = %d %+v; want nothing offered", status, sync)
	}

	report := clientapi.JobReportRequest{ID: started.Job.ID, Phase: "scanning", Progress: json.RawMessage(`{"phase":"scanning","files":7}`),
		Events: []clientapi.JobEvent{{Level: "info", Message: "started"}}}
	if status := h.call(clientapi.OpJobReport, report, in.Token, nil); status != http.StatusOK {
		t.Fatalf("jobs/report = %d", status)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpJobReport, clientapi.JobReportRequest{ID: started.Job.ID, Progress: json.RawMessage(`[1]`)}, in.Token, &e); status != http.StatusBadRequest || e.Key != clientapi.ErrInvalidRequest {
		t.Fatalf("jobs/report with a progress that is not one = %d %+v", status, e)
	}
	if status := h.call(clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: started.Job.ID, State: clientapi.JobFailed, Error: "the disk is full"}, in.Token, nil); status != http.StatusOK {
		t.Fatalf("jobs/finish = %d", status)
	}
	for what, c := range map[string]struct {
		op   string
		body any
		key  string
	}{
		"a report of the ended job": {clientapi.OpJobReport, clientapi.JobReportRequest{ID: started.Job.ID, Phase: "x"}, clientapi.ErrJobNotRunning},
		"a claim of the ended job":  {clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, clientapi.ErrNotQueued},
		"a claim of no job":         {clientapi.OpJobClaim, clientapi.JobRequest{ID: 9999}, clientapi.ErrNotFound},
		"a backup of no folder":     {clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: 9999}, clientapi.ErrNotFound},
		"an end that is not one":    {clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: started.Job.ID, State: "done"}, clientapi.ErrInvalidRequest},
	} {
		e = clientapi.Error{}
		if status := h.call(c.op, c.body, in.Token, &e); status < 400 || e.Key != c.key {
			t.Errorf("%s = %d %+v, want %s", what, status, e, c.key)
		}
	}
	var state, reason string
	if err := h.env.Pool.QueryRow(context.Background(), `SELECT state, error FROM `+pgx.Identifier{"tv_pc_pc_" + h.tag}.Sanitize()+`.jobs WHERE id = $1`, started.Job.ID).Scan(&state, &reason); err != nil ||
		state != "failed" || reason != "the disk is full" {
		t.Fatalf("the job in the schema of the client = %s %q, %v", state, reason, err)
	}

	// A folder that is switched off is not backed up.
	off := clientapi.SourceUpdateRequest{ID: docs.ID, SourceRequest: clientapi.SourceRequest{Name: docs.Name, RootPath: docs.RootPath}, Enabled: false}
	if status := h.call(clientapi.OpSourceUpdate, off, in.Token, nil); status != http.StatusOK {
		t.Fatalf("sources/update = %d", status)
	}
	e = clientapi.Error{}
	if status := h.call(clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: docs.ID}, in.Token, &e); status != http.StatusConflict || e.Key != clientapi.ErrSourceOff {
		t.Fatalf("jobs/start of a folder that is off = %d %+v", status, e)
	}
}

func TestAClientSignsInWithItsWindowsAccount(t *testing.T) {
	h := newHostHarness(t, func(o *server.Options) { o.SSOHost, o.SSORequireSameIP = ssoHost, true })
	var start clientapi.SSOStartAnswer
	if status := h.call(clientapi.OpSSOStart, struct{}{}, "", &start); status != http.StatusOK || start.Token == "" ||
		!strings.HasPrefix(start.URL, ssoHost+"/sso/api/login?token=") || start.ExpiresIn <= 0 {
		t.Fatalf("sso/start = %d %+v", status, start)
	}
	req := clientapi.SSOPollRequest{Token: start.Token, Computer: "LAPTOP-" + h.tag, Machine: cluster.MachineHash("laptop" + h.tag), Version: "1.4.0"}
	poll := func() clientapi.SSOPollAnswer {
		t.Helper()
		h.clock.Advance(2 * time.Second)
		var a clientapi.SSOPollAnswer
		if status := h.call(clientapi.OpSSOPoll, req, "", &a); status != http.StatusOK {
			t.Fatalf("sso/poll = %d", status)
		}
		return a
	}
	if a := poll(); a.Status != "pending" || a.SignIn != nil {
		t.Fatalf("a poll before the sign-on service answered = %+v", a)
	}
	h.dir.setSSO(start.Token, auth.SSOResult{Status: "ok", ECode: userID, WindowsUser: `CO\e1001`, IP: "127.0.0.1", At: time.Now()})
	a := poll()
	if a.Status != "ok" || a.SignIn == nil || a.SignIn.Token == "" || a.SignIn.Owner != userID || a.SignIn.Client != "laptop-"+h.tag {
		t.Fatalf("the poll after the sign-on = %+v", a)
	}
	var sync clientapi.SyncAnswer
	if status := h.call(clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0"}, a.SignIn.Token, &sync); status != http.StatusOK {
		t.Fatalf("a sync with the sign-in of the single sign-on = %d", status)
	}
	// The result is used up.
	if again := poll(); again.Status != "expired" {
		t.Fatalf("a second poll = %+v, want expired", again)
	}
	var logins int
	if err := h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'auth.login' AND detail->>'method' = 'client_sso'`).Scan(&logins); err != nil || logins != 1 {
		t.Fatalf("audit events of the single sign-on of a computer = %d, %v", logins, err)
	}

	// An account that may not use a client is refused like with a password.
	if status := h.call(clientapi.OpSSOStart, struct{}{}, "", &start); status != http.StatusOK {
		t.Fatal(status)
	}
	h.dir.setSSO(start.Token, auth.SSOResult{Status: "ok", ECode: otherID, WindowsUser: `CO\e5005`, IP: "127.0.0.1", At: time.Now()})
	req.Token = start.Token
	h.clock.Advance(2 * time.Second)
	var e clientapi.Error
	if status := h.call(clientapi.OpSSOPoll, req, "", &e); status != http.StatusForbidden || e.Key != clientapi.ErrNotAllowed {
		t.Fatalf("a single sign-on of an account that is not allowed = %d %+v", status, e)
	}
}

func TestAHostWithoutSingleSignOnSaysSo(t *testing.T) {
	h := newHostHarness(t)
	var e clientapi.Error
	if status := h.call(clientapi.OpSSOStart, struct{}{}, "", &e); status != http.StatusNotFound || e.Key != clientapi.ErrSSOOff {
		t.Fatalf("sso/start without single sign-on = %d %+v", status, e)
	}
}
