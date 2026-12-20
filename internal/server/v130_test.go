package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// deletedLongAgo backs up the source with old.txt in two versions, deletes it, and dates all of that 100 days back.
func deletedLongAgo(h *harness) {
	h.t.Helper()
	seed(h)
	h.env.Write("old.txt", "old one")
	h.env.Backup()
	h.env.Write("old.txt", "old two")
	h.env.Backup()
	h.env.Remove("old.txt")
	h.env.Backup()
	if _, err := h.env.Pool.Exec(context.Background(), `UPDATE recovery_points SET captured_at = captured_at - interval '100 days'`); err != nil {
		h.t.Fatal(err)
	}
}

func TestSettingsShowAndConfirmTheDaysDeletedFilesAreKept(t *testing.T) {
	h := newHarness(t)
	deletedLongAgo(h)
	bob := h.visitor()
	bob.loginAs(adminID)
	id := itoa(h.env.Src.ID)

	_, body := bob.get("/settings?edit=" + id)
	if !strings.Contains(body, `name="keep_deleted_days" value="0"`) || !strings.Contains(body, "<dt>Deleted files kept</dt><dd>For good</dd>") {
		t.Fatalf("the settings page does not offer the days:\n%s", body)
	}
	assertCSPClean(t, "/settings", body)
	// The form for a new folder proposes half a year.
	if _, body := bob.get("/settings?add=1"); !strings.Contains(body, `name="keep_deleted_days" value="180"`) {
		t.Errorf("the form for a new folder does not propose 180 days:\n%s", body)
	}

	form := url.Values{"name": {"Team Files"}, "root_path": {h.env.SrcDir}, "excludes": {"*.tmp\n"}, "enabled": {"1"}, "keep_deleted_days": {"90"}}
	res, body := bob.postForm("/settings/sources/"+id, form)
	if res.StatusCode != http.StatusConflict || !strings.Contains(body, "permanently deletes every backup of 1 file(s) that are no longer in the folder (2 version(s)). Tick the box") ||
		strings.Contains(body, "older version(s)") || !strings.Contains(body, `name="confirm_prune"`) || !strings.Contains(body, `name="keep_deleted_days" value="90"`) {
		t.Fatalf("90 days without confirmation = %d\n%s", res.StatusCode, body)
	}
	if h.versionsOfFile("old.txt") != 2 {
		t.Fatal("a refused change deleted something")
	}
	form.Set("confirm_prune", "1")
	if res, _ := bob.postForm("/settings/sources/"+id, form); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("confirmed change = %d", res.StatusCode)
	}
	waitUntil(t, "the deleted file to go", func() bool { return h.versionsOfFile("old.txt") == 0 })
	h.cleanupsEnded()
	if _, body := bob.get("/settings"); !strings.Contains(body, "<dd>90 day(s) after they were deleted</dd>") {
		t.Errorf("the settings page does not show the days:\n%s", body)
	}
	if res, _ := bob.get("/versions?source=" + id + "&path=old.txt"); res.StatusCode != http.StatusNotFound {
		t.Errorf("the versions page of the file that went = %d", res.StatusCode)
	}

	for _, bad := range []string{"abc", "-1", "3651", "2.5"} {
		form.Set("keep_deleted_days", bad)
		if res, body := bob.postForm("/settings/sources/"+id, form); res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "whole number from 0 to 3650") {
			t.Errorf("keep_deleted_days=%q = %d\n%s", bad, res.StatusCode, body)
		}
	}
	bob.get("/lang?set=zh")
	if _, body := bob.get("/settings?edit=" + id); !strings.Contains(body, "已删除文件保留的天数") || !strings.Contains(body, "删除后保留 90 天") {
		t.Errorf("the Chinese settings page lacks the days:\n%s", body)
	}
	for _, none := range []string{"", "0"} {
		form.Set("keep_deleted_days", none)
		if res, _ := bob.postForm("/settings/sources/"+id, form); res.StatusCode != http.StatusSeeOther {
			t.Fatalf("keep_deleted_days=%q = %d", none, res.StatusCode)
		}
		if _, out := bob.api("GET", "/api/v1/sources", nil); out["sources"].([]any)[0].(map[string]any)["keep_deleted_days"] != nil {
			t.Errorf("keep_deleted_days=%q must keep deleted files for good: %v", none, out)
		}
	}
}

func TestAPIAppliesTheDaysDeletedFilesAreKept(t *testing.T) {
	h := newHarness(t)
	deletedLongAgo(h)
	bob := h.visitor()
	bob.loginAs(adminID)
	path := "/api/v1/sources/" + itoa(h.env.Src.ID)

	status, out := bob.api("PATCH", path, map[string]any{"keep_deleted_days": 90})
	errObj, _ := out["error"].(map[string]any)
	if status != http.StatusConflict || errObj["code"] != "prune_not_confirmed" || !strings.Contains(errObj["message"].(string), "every backup of 1 file(s)") {
		t.Fatalf("90 days without confirmation = %d %v", status, out)
	}
	if status, out := bob.api("PATCH", path, map[string]any{"keep_deleted_days": 180}); status != http.StatusOK || out["keep_deleted_days"] != float64(180) || out["max_versions"] != nil {
		t.Fatalf("180 days delete nothing and need no confirmation: %d %v", status, out)
	}
	h.cleanupsEnded()
	if status, out := bob.api("PATCH", path, map[string]any{"name": "Team"}); status != http.StatusOK || out["keep_deleted_days"] != float64(180) {
		t.Errorf("a rename must keep the days: %d %v", status, out)
	}
	if status, out := bob.api("PATCH", path, map[string]any{"keep_deleted_days": 90, "confirm_prune": true}); status != http.StatusOK || out["keep_deleted_days"] != float64(90) {
		t.Fatalf("with confirmation = %d %v", status, out)
	}
	waitUntil(t, "the deleted file to go", func() bool { return h.versionsOfFile("old.txt") == 0 })
	h.cleanupsEnded()
	for _, bad := range []any{-1, 3651, "many"} {
		if status, out := bob.api("PATCH", path, map[string]any{"keep_deleted_days": bad}); status != http.StatusBadRequest {
			t.Errorf("keep_deleted_days=%v = %d %v, want 400", bad, status, out)
		}
	}
	if status, out := bob.api("PATCH", path, map[string]any{"keep_deleted_days": nil}); status != http.StatusOK || out["keep_deleted_days"] != nil {
		t.Errorf("null = %d %v", status, out)
	}

	// A new folder is told its days; without them it keeps deleted files for good, as it keeps every version.
	status, out = bob.api("POST", "/api/v1/sources", map[string]any{"name": "Docs", "root_path": t.TempDir(), "keep_deleted_days": 30})
	if status != http.StatusCreated || out["keep_deleted_days"] != float64(30) {
		t.Errorf("creating a folder with days = %d %v", status, out)
	}
	status, out = bob.api("POST", "/api/v1/sources", map[string]any{"name": "Plain", "root_path": t.TempDir()})
	if status != http.StatusCreated || out["keep_deleted_days"] != nil {
		t.Errorf("creating a folder without days = %d %v", status, out)
	}
}
