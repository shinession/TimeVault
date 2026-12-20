package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"timevault/internal/clientapi"
)

// The owner of a computer says on the pages of its host who else may see a folder, administrators included; nobody else can,
// and a restore, which writes to the owner's disk, takes more than looking.
func TestTheOwnerSharesAFolderOfAComputer(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, false)
	p, err := c.backup(t, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.conn.Call(ctx, clientapi.OpSync, clientapi.SyncRequest{Version: "1.5.1", RestoreRoot: `C:\Restores`}, nil); err != nil {
		t.Fatal(err)
	}
	visitor := func(id string) *harness {
		v := h.visitor()
		v.loginAs(id)
		return v
	}
	owner, admin, other := visitor(userID), visitor(adminID), visitor(otherID)
	page := "/clients/share?server=" + c.name + "&source=" + itoa(c.source)
	history := "/history?source=" + c.name + ":" + itoa(c.source)

	if res, body := owner.get("/backups?server=" + c.name); res.StatusCode != http.StatusOK || !strings.Contains(body, "/clients/share?") {
		t.Fatalf("the Backups page of the owner = %d; want the way to share the folder", res.StatusCode)
	}
	res, body := owner.get(page)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Only you see this folder") || !strings.Contains(body, adminID) || strings.Contains(body, `value="guest"`) ||
		strings.Contains(body, `name="access_full"`) || strings.Contains(body, `value="user:`+userID+`"`) {
		t.Fatalf("the page that shares the folder = %d:\n%s", res.StatusCode, body)
	}
	rev := between(body, `name="access_rev" value="`, `"`)
	for who, v := range map[string]*harness{"an administrator": admin, "another person": other} {
		if res, _ := v.get(page); res.StatusCode != http.StatusNotFound {
			t.Errorf("the page for %s = %d, want 404", who, res.StatusCode)
		}
		if res, _ := v.postForm("/clients/share", url.Values{"server": {c.name}, "source": {itoa(c.source)}, "access_set": {"1"}, "access_browse": {"user:" + adminID}}); res.StatusCode != http.StatusNotFound {
			t.Errorf("sharing by %s = %d, want 404", who, res.StatusCode)
		}
	}
	share := func(fields url.Values) (*http.Response, string) {
		fields.Set("server", c.name)
		fields.Set("source", itoa(c.source))
		fields.Set("access_set", "1")
		return owner.postForm("/clients/share", fields)
	}
	for what, fields := range map[string]url.Values{
		"a guest": {"access_browse": {"guest"}}, "full control": {"access_full": {"user:" + adminID}}, "nobody that exists": {"access_browse": {"user:E9999"}},
	} {
		if res, _ := share(fields); res.StatusCode != http.StatusBadRequest {
			t.Errorf("sharing with %s = %d, want 400", what, res.StatusCode)
		}
	}
	if res, _ := admin.get(history); res.StatusCode != http.StatusNotFound {
		t.Fatalf("the Time Machine for an administrator before it was shared = %d", res.StatusCode)
	}

	// The owner sees the real folder.
	if res, body := owner.get(history); res.StatusCode != http.StatusOK || !strings.Contains(body, c.dir) || !strings.Contains(body, `value="selected"`) {
		t.Fatalf("the Time Machine for the owner = %d; want the real folder and the restore", res.StatusCode)
	}

	// Shared with an administrator to look.
	if res, _ := share(url.Values{"access_browse": {"user:" + adminID}, "access_rev": {rev}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("sharing the folder = %d", res.StatusCode)
	}
	if res, body := admin.get(history); res.StatusCode != http.StatusOK || !strings.Contains(body, "a.txt") || strings.Contains(body, c.dir) ||
		strings.Contains(body, `action="/restore/preview"`) && strings.Contains(body, `value="selected"`) || !strings.Contains(body, "only the owner") {
		t.Fatalf("the Time Machine for an administrator it was shared with = %d; want the files, no real folder and no restore (files %v, real folder %v, buttons %v, why %v)", res.StatusCode,
			strings.Contains(body, "a.txt"), strings.Contains(body, c.dir), strings.Contains(body, `value="selected"`), strings.Contains(body, "only the owner"))
	}
	if res, _ := other.get(history); res.StatusCode != http.StatusNotFound {
		t.Fatalf("the Time Machine for somebody else = %d", res.StatusCode)
	}
	if res, body := admin.get("/backups?server=" + c.name); res.StatusCode != http.StatusOK || strings.Contains(body, "/clients/share?") || strings.Contains(body, `action="/backups/run"`) {
		t.Fatalf("the Backups page for somebody who may look = %d; want no way to back up or to share", res.StatusCode)
	}
	restore := map[string]any{"source_id": c.source, "point_id": p.ID, "paths": []string{"a.txt"}, "dest_name": "r", "policy": "skip"}
	if status, _ := admin.api(http.MethodPost, "/api/v1/restores/preview?server="+c.name, restore); status != http.StatusForbidden {
		t.Fatalf("a restore onto the owner's computer by somebody who may look = %d, want 403", status)
	}

	// An old form does not bring back what was changed meanwhile.
	if res, body := share(url.Values{"access_rev": {rev}}); res.StatusCode != http.StatusConflict || !strings.Contains(body, "Shared") && !strings.Contains(body, "checked") {
		t.Fatalf("saving an old form = %d, want 409", res.StatusCode)
	}

	// Trusted with the backups, through the API: restore too.
	status, out := owner.api(http.MethodPut, "/api/v1/client-sources/"+itoa(c.source)+"/access?server="+c.name,
		map[string]any{"access": map[string]any{"backup": []string{"user:" + adminID}}})
	if status != http.StatusOK || !strings.Contains(stringOf(out["access"]), adminID) {
		t.Fatalf("sharing through the API = %d %v", status, out)
	}
	if status, _ := admin.api(http.MethodPost, "/api/v1/restores/preview?server="+c.name, restore); status != http.StatusOK {
		t.Fatalf("a restore by somebody who is trusted with the backups = %d", status)
	}
	if status, _ := admin.api(http.MethodPut, "/api/v1/client-sources/"+itoa(c.source)+"/access?server="+c.name, map[string]any{"access": map[string]any{}}); status != http.StatusNotFound {
		t.Fatalf("sharing by somebody who is trusted with the backups = %d, want 404", status)
	}

	// A change of the settings on the computer leaves it as it is, and it can be taken back.
	if err := c.conn.Call(ctx, clientapi.OpSourceUpdate, clientapi.SourceUpdateRequest{ID: c.source, Enabled: true, SourceRequest: clientapi.SourceRequest{Name: "My documents"}}, nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := admin.get(history); res.StatusCode != http.StatusOK {
		t.Fatalf("after a change on the computer the folder is not shared any more: %d", res.StatusCode)
	}
	if res, _ := share(url.Values{}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("taking it back = %d", res.StatusCode)
	}
	if res, _ := admin.get(history); res.StatusCode != http.StatusNotFound {
		t.Fatalf("after it was taken back an administrator still sees it: %d", res.StatusCode)
	}
	var events int
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'source.update' AND detail ? 'access' AND actor = $1`, userID).Scan(&events); err != nil || events != 3 {
		t.Fatalf("%d records of who may see the folder, %v; want 3", events, err)
	}
}

func between(s, before, after string) string {
	_, rest, _ := strings.Cut(s, before)
	out, _, _ := strings.Cut(rest, after)
	return out
}
