package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"timevault/internal/clientapi"
)

// The folders of a person's computer are private: the person sees them with their real folder and has full control, the
// grants of a folder work as everywhere, and being an administrator gives nothing (docs/client-plan.md, 3.3).
func TestTheFoldersOfAComputerArePrivateToItsOwner(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	if _, err := c.backup(t, false); err != nil {
		t.Fatal(err)
	}
	sources := "/api/v1/sources?server=" + c.name
	points := "/api/v1/recovery-points?server=" + c.name + "&source_id=" + itoa(c.source)

	owner := h.visitor()
	owner.loginAs(userID)
	status, out := owner.api(http.MethodGet, sources, nil)
	list, _ := out["sources"].([]any)
	if status != http.StatusOK || len(list) != 1 {
		t.Fatalf("the sources of the computer for its owner = %d %v", status, out)
	}
	src := list[0].(map[string]any)
	if src["level"] != "full" || src["root_path"] != c.dir {
		t.Fatalf("the folder of the computer for its owner = %v; want full control and the real folder", src)
	}
	if status, _ := owner.api(http.MethodGet, points, nil); status != http.StatusOK {
		t.Fatalf("the recovery points for the owner = %d", status)
	}
	if res, body := owner.get("/history?source=" + c.name + ":" + itoa(c.source)); res.StatusCode != http.StatusOK || !strings.Contains(body, "Documents") {
		t.Fatalf("the Time Machine of the computer for its owner = %d", res.StatusCode)
	}

	admin := h.visitor()
	admin.loginAs(adminID)
	other := h.visitor()
	other.loginAs(otherID)
	local := h.visitor()
	if status := local.signIn("admin", password); status != http.StatusSeeOther {
		t.Fatalf("the sign-in of the local administrator = %d", status)
	}
	guest := h.visitor()
	for who, v := range map[string]*harness{"an administrator": admin, "another person": other, "the local administrator": local, "a guest": guest} {
		if status, out := v.api(http.MethodGet, sources, nil); status != http.StatusNotFound {
			t.Errorf("the sources of the computer for %s = %d %v; want it not found", who, status, out)
		}
		if status, _ := v.api(http.MethodGet, points, nil); status != http.StatusNotFound {
			t.Errorf("the recovery points of the computer for %s = %d; want them not found", who, status)
		}
		if res, body := v.get("/history"); strings.Contains(body, c.name) {
			t.Errorf("the Time Machine of this server names the computer for %s (%d)", who, res.StatusCode)
		}
	}
	// The computers are not servers of the group.
	for who, v := range map[string]*harness{"the owner": owner, "an administrator": admin} {
		if _, out := v.api(http.MethodGet, "/api/v1/servers", nil); strings.Contains(stringOf(out), c.name) {
			t.Errorf("the list of the servers names the computer for %s: %v", who, out)
		}
	}

	// The owner gives another person the right to look; an administrator still sees nothing.
	if _, err := c.pool.Exec(context.Background(), `INSERT INTO source_access (source_id, kind, account, level) VALUES ($1, 'user', $2, 'browse')`, c.source, otherID); err != nil {
		t.Fatal(err)
	}
	status, out = other.api(http.MethodGet, sources, nil)
	list, _ = out["sources"].([]any)
	if status != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["level"] != "browse" || list[0].(map[string]any)["root_path"] != nil {
		t.Fatalf("the sources of the computer for a person it was shared with = %d %v; want browse, without the real folder", status, out)
	}
	if status, _ := admin.api(http.MethodGet, sources, nil); status != http.StatusNotFound {
		t.Fatalf("the sources of the computer for an administrator after a grant to another person = %d", status)
	}
}

// stringOf is a decoded JSON answer as text, to look for a name in it.
func stringOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// On the host the owner works on the folders of the computer from the pages: back up now, cancel, restore. The computer
// runs what is asked when it next asks its host.
func TestTheOwnerWorksOnTheFoldersOfAComputerOnItsHost(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	ctx := context.Background()
	p, err := c.backup(t, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.conn.Call(ctx, clientapi.OpSync, clientapi.SyncRequest{Version: "1.4.0", RestoreRoot: `C:\Restores`}, nil); err != nil {
		t.Fatal(err)
	}
	owner := h.visitor()
	owner.loginAs(userID)
	field := `name="server" value="` + c.name + `"`

	// Back up now, from the Backups page of the computer.
	res, body := owner.get("/backups?server=" + c.name)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `action="/backups/run"`) || !strings.Contains(body, field) {
		t.Fatalf("the Backups page of the computer for its owner = %d; want the button that backs it up now", res.StatusCode)
	}
	// The computer of this test does not listen: its current files are not shown, and nothing is read from the disk of the
	// host for them.
	if res, body := owner.get("/explorer?server=" + c.name + "&source=" + itoa(c.source)); res.StatusCode != http.StatusOK ||
		!strings.Contains(body, "not connected now") || strings.Contains(body, "a.txt") {
		t.Fatalf("the live view of the computer = %d", res.StatusCode)
	}
	if status, out := owner.api(http.MethodGet, "/api/v1/files?server="+c.name+"&source_id="+itoa(c.source), nil); status != http.StatusServiceUnavailable ||
		!strings.Contains(stringOf(out["error"]), "client_offline") {
		t.Fatalf("the live listing of the computer through the API = %d %v", status, out)
	}
	// A verification is asked for with the name of the computer: without it this server would verify a folder of its own.
	if !strings.Contains(body, `action="/backups/verify"`) || strings.Count(body, field) < 3 || !strings.Contains(body, "/history?") {
		t.Fatal("the Backups page of the computer offers no verification, or no way to browse its recovery points")
	}
	res, _ = owner.postForm("/backups/run", url.Values{"source_id": {itoa(c.source)}, "server": {c.name}})
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/jobs/") || !strings.Contains(loc, "server="+c.name) {
		t.Fatalf("back up now = %d %q", res.StatusCode, loc)
	}
	var jobID int64
	var by, state string
	if err := c.pool.QueryRow(ctx, `SELECT id, requested_by, state FROM jobs ORDER BY id DESC LIMIT 1`).Scan(&jobID, &by, &state); err != nil || by != userID || state != "queued" {
		t.Fatalf("the job of back up now = %d %s %s, %v", jobID, by, state, err)
	}
	if res, body := owner.get(loc); res.StatusCode != http.StatusOK || !strings.Contains(body, "/cancel") || !strings.Contains(body, field) {
		t.Fatalf("the job page for the owner = %d; want the button that cancels it", res.StatusCode)
	}
	if res, _ := owner.postForm("/jobs/"+itoa(jobID)+"/cancel", url.Values{"server": {c.name}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("cancel = %d", res.StatusCode)
	}
	if err := c.pool.QueryRow(ctx, `SELECT state FROM jobs WHERE id = $1`, jobID).Scan(&state); err != nil || state != "canceled" {
		t.Fatalf("the canceled job is %s, %v", state, err)
	}

	// A running job is stopped by the computer, which hears it in the answer to its next report.
	var started clientapi.JobStartAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobStart, clientapi.JobStartRequest{SourceID: c.source}, &started); err != nil {
		t.Fatal(err)
	}
	if err := c.conn.Call(ctx, clientapi.OpJobClaim, clientapi.JobRequest{ID: started.Job.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := owner.postForm("/jobs/"+itoa(started.Job.ID)+"/cancel", url.Values{"server": {c.name}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("cancel of a running job = %d", res.StatusCode)
	}
	var answer clientapi.JobReportAnswer
	if err := c.conn.Call(ctx, clientapi.OpJobReport, clientapi.JobReportRequest{ID: started.Job.ID, Phase: "scanning"}, &answer); err != nil || !answer.Cancel {
		t.Fatalf("the report after the cancel = %+v, %v; want cancel", answer, err)
	}
	if err := c.conn.Call(ctx, clientapi.OpJobFinish, clientapi.JobFinishRequest{ID: started.Job.ID, State: clientapi.JobCanceled}, nil); err != nil {
		t.Fatal(err)
	}

	// A restore, from the Time Machine of the computer and through the API.
	if res, body := owner.get("/history?source=" + c.name + ":" + itoa(c.source)); res.StatusCode != http.StatusOK || !strings.Contains(body, `action="/restore/preview"`) || !strings.Contains(body, field) {
		t.Fatalf("the Time Machine of the computer for its owner = %d; want the restore form", res.StatusCode)
	}
	req := map[string]any{"source_id": c.source, "point_id": p.ID, "paths": []string{"a.txt"}, "dest_name": "from-the-page", "policy": "skip"}
	status, out := owner.api(http.MethodPost, "/api/v1/restores/preview?server="+c.name, req)
	token, _ := out["confirmation_token"].(string)
	if status != http.StatusOK || token == "" || out["destination"] != `C:\Restores\from-the-page` {
		t.Fatalf("the preview of a restore onto the computer = %d %v", status, out)
	}
	req["confirmation_token"] = token
	if status, out := owner.api(http.MethodPost, "/api/v1/restores?server="+c.name, req); status != http.StatusAccepted {
		t.Fatalf("the start of the restore = %d %v", status, out)
	}
	var kind string
	if err := c.pool.QueryRow(ctx, `SELECT kind, requested_by FROM jobs ORDER BY id DESC LIMIT 1`).Scan(&kind, &by); err != nil || kind != "restore" || by != userID {
		t.Fatalf("the restore job = %s by %s, %v", kind, by, err)
	}

	// Nobody else: not an administrator, who sees nothing of the computer.
	admin := h.visitor()
	admin.loginAs(adminID)
	if res, _ := admin.postForm("/backups/run", url.Values{"source_id": {itoa(c.source)}, "server": {c.name}}); res.StatusCode != http.StatusNotFound {
		t.Fatalf("back up now by an administrator = %d, want 404", res.StatusCode)
	}
	if status, _ := admin.api(http.MethodPost, "/api/v1/backups?server="+c.name, map[string]any{"source_id": c.source}); status != http.StatusNotFound {
		t.Fatalf("back up now through the API by an administrator = %d, want 404", status)
	}
}

// Administrators see the computers (their computer, owner, host, state, version and space, never their folders) and
// manage the accounts that may back up their computers.
func TestAdministratorsSeeTheComputersAndManageTheAccounts(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	if _, err := c.backup(t, false); err != nil {
		t.Fatal(err)
	}
	admin := h.visitor()
	admin.loginAs(adminID)

	res, body := admin.get("/clients")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "PC-"+h.tag) || !strings.Contains(body, userID) || !strings.Contains(body, `href="/clients"`) {
		t.Fatalf("the page of the computers = %d; want the computer, its owner and the link in the navigation", res.StatusCode)
	}
	if strings.Contains(body, "Documents") || strings.Contains(body, c.dir) {
		t.Fatal("the page of the computers shows a folder of a computer to an administrator")
	}
	status, out := admin.api(http.MethodGet, "/api/v1/clients", nil)
	if status != http.StatusOK || !strings.Contains(stringOf(out["clients"]), c.name) || !strings.Contains(stringOf(out["accounts"]), userID) ||
		strings.Contains(stringOf(out), "Documents") {
		t.Fatalf("the API of the computers = %d %v", status, out)
	}

	// Allow an account, change its limit, take it away.
	if res, _ := admin.postForm("/clients/accounts", url.Values{"employee_id": {otherID}, "quota_gib": {"5"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("allow an account = %d", res.StatusCode)
	}
	acct, err := h.reg.Account(context.Background(), otherID)
	if err != nil || acct.QuotaBytes != 5<<30 || acct.OwnerName != "Carol Diaz" || acct.AllowedBy != adminID {
		t.Fatalf("the allowed account = %+v, %v", acct, err)
	}
	if status, out := admin.api(http.MethodPost, "/api/v1/client-accounts", map[string]any{"employee_id": otherID, "quota_gib": 7}); status != http.StatusOK || out["quota_bytes"] != float64(7<<30) {
		t.Fatalf("a new limit through the API = %d %v", status, out)
	}
	if res, _ := admin.postForm("/clients/accounts", url.Values{"employee_id": {"E9999"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("an employee ID that is not an account = %d, want 400", res.StatusCode)
	}
	if res, _ := admin.postForm("/clients/accounts/remove", url.Values{"employee_id": {otherID}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("take an account away = %d", res.StatusCode)
	}
	if _, err := h.reg.Account(context.Background(), otherID); err == nil {
		t.Fatal("the account is still allowed")
	}
	if status, _ := admin.api(http.MethodDelete, "/api/v1/client-accounts/"+otherID, nil); status != http.StatusNotFound {
		t.Fatalf("take away an account that is not allowed = %d, want 404", status)
	}
	var changes int
	if err := h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'client.account' AND actor = $1`, adminID).Scan(&changes); err != nil || changes != 3 {
		t.Fatalf("audit events of the accounts = %d, %v; want 3", changes, err)
	}

	// Nobody else.
	owner := h.visitor()
	owner.loginAs(userID)
	if res, body := owner.get("/clients"); res.StatusCode == http.StatusOK || strings.Contains(body, `href="/clients"`) {
		t.Fatalf("the page of the computers for a person who is not an administrator = %d", res.StatusCode)
	}
	if status, _ := owner.api(http.MethodGet, "/api/v1/clients", nil); status == http.StatusOK {
		t.Fatal("the API of the computers answered a person who is not an administrator")
	}
}
