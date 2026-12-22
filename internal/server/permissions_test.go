package server_test

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"timevault/internal/server"
	"timevault/internal/winperm"
)

// The Permissions pages (ADR 0024) against a computer in memory (winperm.Fake): no real share, group or folder
// permission is made or changed by these tests.

var (
	pE1001  = winperm.Principal{SID: "S-1-5-21-5-5-5-1101", Name: `CO\E1001`, Kind: winperm.KindUser}
	pCommon = winperm.Principal{SID: "S-1-5-21-5-5-5-1513", Name: `CO\MES-PQE-Common`, Kind: winperm.KindGroup}
	full    = func(p winperm.Principal) winperm.Entry {
		return winperm.Entry{Principal: p, Mask: winperm.MaskFull, Flags: winperm.FlagsStandard}
	}
)

type permHarness struct {
	*harness
	fake *winperm.Fake
	mgr  *winperm.Manager
	// team is a folder on the disk with a folder Private in it; it is not shared yet.
	team string
}

func newPermHarness(t *testing.T) *permHarness {
	t.Helper()
	fake := winperm.NewFake()
	mgr := winperm.NewManager(fake, nil)
	h := newHarnessOpts(t, nil, func(o *server.Options) { o.Windows = mgr })
	root := t.TempDir()
	team := filepath.Join(root, "Team")
	if err := os.MkdirAll(filepath.Join(team, "Private"), 0o755); err != nil {
		t.Fatal(err)
	}
	fake.AddAccount(pE1001)
	fake.AddAccount(pCommon)
	system, _ := fake.Lookup(winperm.SIDSystem)
	admins, _ := fake.Lookup(winperm.SIDAdministrators)
	fake.AddFolder(root, true, full(system), full(admins))
	fake.AddFolder(team, false)
	fake.AddFolder(filepath.Join(team, "Private"), false)
	return &permHarness{harness: h, fake: fake, mgr: mgr, team: team}
}

var revField = regexp.MustCompile(`name="rev" value="([0-9a-f]+)"`)

// revs are the digests of the forms of a folder page: the share's first on the page of the shared folder, then the
// folder's.
func (h *permHarness) revs(path string) []string {
	h.t.Helper()
	res, body := h.get(path)
	if res.StatusCode != http.StatusOK {
		h.t.Fatalf("%s = %d %s", path, res.StatusCode, body)
	}
	var out []string
	for _, m := range revField.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

func (h *permHarness) share(name string) {
	h.t.Helper()
	res, body := h.postForm("/permissions/shares", url.Values{"name": {name}, "path": {h.team}, "remark": {"the team"}})
	if res.StatusCode != http.StatusSeeOther {
		h.t.Fatalf("share = %d %s", res.StatusCode, body)
	}
}

func (h *permHarness) folderACL(rel string) winperm.ACL {
	h.t.Helper()
	acl, err := h.fake.FolderACL(filepath.Join(h.team, rel))
	if err != nil {
		h.t.Fatal(err)
	}
	return acl
}

func (h *permHarness) auditDetails(action string) []map[string]any {
	h.t.Helper()
	status, out := h.api("GET", "/api/v1/audit?action="+action, nil)
	if status != http.StatusOK {
		h.t.Fatalf("audit = %d %v", status, out)
	}
	var details []map[string]any
	for _, e := range out["events"].([]any) {
		ev := e.(map[string]any)
		d, _ := ev["detail"].(map[string]any)
		if d == nil {
			d = map[string]any{}
		}
		d["_result"], d["_target"] = ev["result"], ev["target_id"]
		details = append(details, d)
	}
	return details
}

func TestPermissionsAreForAdministratorsOfAWindowsServer(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	res, body := h.get("/permissions")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-nav="permissions"`) {
		t.Fatalf("administrator: %d, nav link %t", res.StatusCode, strings.Contains(body, `data-nav="permissions"`))
	}
	for _, step := range []string{"perm.shares", "perm.add_share", "perm.groups", "perm.add_group"} {
		if !strings.Contains(body, `data-tour="`+step+`"`) {
			t.Errorf("/permissions has no step %q", step)
		}
	}
	assertCSPClean(t, "/permissions", body)

	user := h.visitor()
	user.loginAs(userID)
	if res, body := user.get("/permissions"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("an account that is not an administrator: %d", res.StatusCode)
	} else if strings.Contains(body, `data-nav="permissions"`) {
		t.Fatal("the navigation offers the Permissions page to an account that is not an administrator")
	}
	if res, _ := user.postForm("/permissions/groups", url.Values{"name": {"Sneaky"}}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a group made by an account that is not an administrator: %d", res.StatusCode)
	}
	if _, err := h.fake.Group("Sneaky"); err == nil {
		t.Fatal("the group was made")
	}
	if res, _ := h.visitor().get("/permissions"); res.StatusCode == http.StatusOK {
		t.Fatal("a visitor who has not signed in sees the page")
	}

	plain := newHarness(t) // a server without the Windows part
	plain.login()
	if res, body := plain.get("/permissions"); res.StatusCode != http.StatusNotFound || strings.Contains(body, `data-nav="permissions"`) {
		t.Fatalf("without Windows: %d", res.StatusCode)
	}
}

func TestShareAFolderAndGiveItPermissions(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	h.share("Team")
	sh, err := h.fake.Share("Team")
	if err != nil || !strings.EqualFold(sh.Path, h.team) || sh.Remark != "the team" {
		t.Fatalf("share = %+v %v", sh, err)
	}
	if got := sh.Permissions.Explicit(); len(got) != 1 || got[0].Principal.SID != winperm.SIDAuthenticatedUsers || got[0].ShareLevel() != winperm.LevelFull {
		t.Fatalf("share permissions = %+v", got)
	}
	for name, v := range map[string]url.Values{
		"a share of Windows": {"name": {"C$"}, "path": {h.team}},
		"a whole drive":      {"name": {"Drive"}, "path": {filepath.VolumeName(h.team) + `\`}},
		"a missing folder":   {"name": {"Gone"}, "path": {filepath.Join(h.team, "gone")}},
		"a network path":     {"name": {"Net"}, "path": {`\\server\share`}},
		"the same name":      {"name": {"team"}, "path": {h.team}},
	} {
		if res, _ := h.postForm("/permissions/shares", v); res.StatusCode != http.StatusBadRequest && res.StatusCode != http.StatusConflict {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	made := filepath.Join(h.team, "New")
	if res, _ := h.postForm("/permissions/shares", url.Values{"name": {"New"}, "path": {made}, "create": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("share with a new folder = %d", res.StatusCode)
	}
	if info, err := os.Stat(made); err != nil || !info.IsDir() {
		t.Fatal("the folder was not made")
	}

	revs := h.revs("/permissions/folder?share=Team")
	if len(revs) != 2 {
		t.Fatalf("revs = %v", revs)
	}
	_, page := h.get("/permissions/folder?share=Team")
	for _, step := range []string{"perm.share_card", "perm.ntfs", "perm.subfolders"} {
		if !strings.Contains(page, `data-tour="`+step+`"`) {
			t.Errorf("the folder page has no step %q", step)
		}
	}
	assertCSPClean(t, "/permissions/folder", page)
	if !strings.Contains(page, "Private") || !strings.Contains(page, `\\`) {
		t.Fatal("the folder page lists no subfolder or network path")
	}
	res, body := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "rev": {revs[1]}, "ecount": {"0"}, "inherit": {"1"},
		"add_who": {userID}, "add_level": {"modify"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save = %d %s", res.StatusCode, body)
	}
	acl := h.folderACL("")
	if own := acl.Explicit(); len(own) != 1 || own[0].Principal.SID != pE1001.SID || own[0].FolderLevel() != winperm.LevelModify {
		t.Fatalf("the employee ID was not given Modify as CO\\%s: %+v", userID, own)
	}
	if acl.Protected || h.fake.Writes != 1 {
		t.Fatalf("protected %t, writes %d", acl.Protected, h.fake.Writes)
	}
	requested := h.auditDetails("permission.request")
	if len(requested) != 1 || !slices.Contains(toStrings(requested[0]["after"]), `CO\E1001: modify`) || len(toStrings(requested[0]["before"])) != 0 {
		t.Fatalf("permission.request = %v", requested)
	}
	var finished []map[string]any
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if finished = h.auditDetails("permission.finish"); len(finished) == 1 {
			break
		}
	}
	if len(finished) != 1 || finished[0]["_result"] != "ok" || finished[0]["share"] != "Team" {
		t.Fatalf("permission.finish = %v", finished)
	}
	if len(h.auditDetails("share.create")) != 2 {
		t.Fatal("the shares are not in the audit log")
	}

	// A form made from a list that changed meanwhile writes nothing.
	res, _ = h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "rev": {revs[1]}, "ecount": {"0"}, "inherit": {"1"},
		"add_who": {"Everyone"}, "add_level": {"read"}})
	if res.StatusCode != http.StatusSeeOther || h.fake.Writes != 1 {
		t.Fatalf("stale form: %d, writes %d", res.StatusCode, h.fake.Writes)
	}
	if _, page := h.get("/permissions/folder?share=Team"); !strings.Contains(page, "Somebody changed these permissions") {
		t.Fatal("the stale form is not told")
	}

	// The folder in it gets a list of its own: the entries it took are copied, then one is taken away.
	revs = h.revs("/permissions/folder?share=Team&path=Private")
	if len(revs) != 1 {
		t.Fatalf("revs of Private = %v", revs)
	}
	res, body = h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "path": {"Private"}, "rev": {revs[0]}, "ecount": {"0"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("own list = %d %s", res.StatusCode, body)
	}
	private := h.folderACL("Private")
	if !private.Protected || len(private.Inherited()) != 0 || len(private.Explicit()) != 3 {
		t.Fatalf("Private = %+v", private)
	}
	revs = h.revs("/permissions/folder?share=Team&path=Private")
	i := slices.IndexFunc(private.Explicit(), func(e winperm.Entry) bool { return e.Principal.SID == pE1001.SID })
	j := slices.IndexFunc(private.Explicit(), func(e winperm.Entry) bool { return e.Principal.SID == winperm.SIDSystem })
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "path": {"Private"}, "rev": {revs[0]}, "ecount": {"3"},
		"e" + strconv.Itoa(j) + "_remove": {"1"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("taking SYSTEM away = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "path": {"Private"}, "rev": {revs[0]}, "ecount": {"3"},
		"e" + strconv.Itoa(i) + "_remove": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("taking the employee away = %d", res.StatusCode)
	}
	if slices.ContainsFunc(h.folderACL("Private").Explicit(), func(e winperm.Entry) bool { return e.Principal.SID == pE1001.SID }) {
		t.Fatal("the employee is still in the list of Private")
	}
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "rev": {"x"}, "add_who": {"nobody-known"}, "add_level": {"read"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("an unknown account = %d", res.StatusCode)
	}
}

func TestAPathCannotLeaveTheShare(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	h.share("Team")
	for _, rel := range []string{`..`, `..\..`, `Private\..\..`, `C:\Windows`, `Private:stream`, `Missing`, `System Volume Information`} {
		if res, _ := h.get("/permissions/folder?share=Team&path=" + url.QueryEscape(rel)); res.StatusCode != http.StatusNotFound {
			t.Errorf("%q = %d", rel, res.StatusCode)
		}
	}
	if res, _ := h.get("/permissions/folder?share=ADMIN$"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a share of Windows = %d", res.StatusCode)
	}
	if res, _ := h.get("/permissions/folder?share=Team&path=Private"); res.StatusCode != http.StatusOK {
		t.Fatalf("Private = %d", res.StatusCode)
	}
}

// A junction in a share that points out of it is neither listed nor followed: its permissions would be those of a folder
// that is not in the share.
func TestAJunctionDoesNotLeadOutOfTheShare(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	h.share("Team")
	outside := filepath.Join(filepath.Dir(h.team), "Outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	h.fake.AddFolder(outside, false)
	link := filepath.Join(h.team, "Escape")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Skipf("no junction could be made: %v %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
	h.fake.AddFolder(link, false) // Windows would read the permissions of Outside through it: only TimeVault's check stops it
	if res, _ := h.get("/permissions/folder?share=Team&path=Escape"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("the junction = %d", res.StatusCode)
	}
	if _, page := h.get("/permissions/folder?share=Team"); strings.Contains(page, "Escape") {
		t.Fatal("the junction is listed among the folders")
	}
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "path": {"Escape"}, "rev": {"x"}, "inherit": {"1"},
		"add_who": {"Everyone"}, "add_level": {"full"}}); res.StatusCode != http.StatusNotFound || h.fake.Writes != 0 {
		t.Fatalf("saving through the junction = %d, writes %d", res.StatusCode, h.fake.Writes)
	}
}

// The top of a drive is shown but not changed: a change would be passed on to every file of the drive.
func TestThePermissionsOfAWholeDriveAreNotChanged(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	drive := filepath.VolumeName(h.team) + `\`
	if err := h.fake.AddShare("Whole", drive, ""); err != nil {
		t.Fatal(err)
	}
	system, _ := h.fake.Lookup(winperm.SIDSystem)
	h.fake.AddFolder(drive, true, full(system))
	revs := h.revs("/permissions/folder?share=Whole")
	if _, page := h.get("/permissions/folder?share=Whole"); !strings.Contains(page, "This is the top of a drive") {
		t.Fatal("the page does not say that a drive is not changed here")
	}
	res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Whole"}, "rev": {revs[1]}, "ecount": {"1"}, "add_who": {"Everyone"}, "add_level": {"read"}})
	if res.StatusCode != http.StatusBadRequest || h.fake.Writes != 0 {
		t.Fatalf("a change of a drive = %d, writes %d", res.StatusCode, h.fake.Writes)
	}
}

func TestALargeFolderIsWrittenInTheBackground(t *testing.T) {
	h := newPermHarness(t)
	defer server.SetPermWait(50 * time.Millisecond)()
	h.login()
	h.share("Team")
	revs := h.revs("/permissions/folder?share=Team")
	h.fake.Gate = make(chan struct{})
	res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "rev": {revs[1]}, "ecount": {"0"}, "inherit": {"1"},
		"add_who": {`CO\MES-PQE-Common`}, "add_level": {"full"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save = %d", res.StatusCode)
	}
	if _, page := h.get("/permissions/folder?share=Team"); !strings.Contains(page, "The permissions of this folder are being written") {
		t.Fatal("the page does not say that the permissions are being written")
	}
	other := h.revs("/permissions/folder?share=Team&path=Private")
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "path": {"Private"}, "rev": {other[0]}}); res.StatusCode != http.StatusConflict {
		t.Fatalf("a second change while one is written = %d", res.StatusCode)
	}
	h.fake.Gate <- struct{}{}
	deadline := time.Now().Add(10 * time.Second)
	for h.mgr.Running() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	h.fake.Gate = nil
	if _, page := h.get("/permissions/folder?share=Team"); !strings.Contains(page, "Last changed here by admin") {
		t.Fatal("the page does not say that the change has finished")
	}
	var finished []map[string]any
	for time.Now().Before(deadline) {
		if finished = h.auditDetails("permission.finish"); len(finished) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(finished) != 1 || finished[0]["_result"] != "ok" {
		t.Fatalf("finish = %v", finished)
	}
	// While the service waits to restart for a new version, no change starts.
	h.mgr.Drain()
	revs = h.revs("/permissions/folder?share=Team")
	if res, _ := h.postForm("/permissions/folder", url.Values{"share": {"Team"}, "rev": {revs[1]}, "ecount": {"1"}, "e0_remove": {"1"}, "inherit": {"1"}}); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("while draining = %d", res.StatusCode)
	}
}

func TestShareSettingsAndRemovingAShare(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	h.share("Team")
	revs := h.revs("/permissions/folder?share=Team")
	post := func(v url.Values) int {
		v.Set("share", "Team")
		res, _ := h.postForm("/permissions/share", v)
		return res.StatusCode
	}
	if s := post(url.Values{"rev": {revs[0]}, "scount": {"1"}, "remark": {"new remark"}}); s != http.StatusSeeOther {
		t.Fatalf("remark = %d", s)
	}
	if sh, _ := h.fake.Share("Team"); sh.Remark != "new remark" || len(sh.Permissions.Explicit()) != 1 {
		t.Fatalf("share = %+v", sh)
	}
	if s := post(url.Values{"rev": {revs[0]}, "scount": {"1"}, "remark": {"new remark"}, "s0_remove": {"1"}}); s != http.StatusBadRequest {
		t.Fatalf("an empty share list = %d", s)
	}
	if s := post(url.Values{"rev": {revs[0]}, "scount": {"1"}, "remark": {"new remark"}, "s0_level": {"read"}, "add_who": {userID}, "add_level": {"full"}}); s != http.StatusSeeOther {
		t.Fatalf("levels = %d", s)
	}
	sh, _ := h.fake.Share("Team")
	if got := sh.Permissions.Explicit(); len(got) != 2 || got[0].ShareLevel() != winperm.LevelRead || got[1].Principal.SID != pE1001.SID {
		t.Fatalf("share permissions = %+v", got)
	}
	if d := h.auditDetails("share.update"); len(d) != 2 {
		t.Fatalf("share.update events = %v", d)
	}
	if res, _ := h.postForm("/permissions/share/delete", url.Values{"share": {"Team"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("removing without the tick = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/share/delete", url.Values{"share": {"Team"}, "confirm": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("removing = %d", res.StatusCode)
	}
	if _, err := h.fake.Share("Team"); err == nil {
		t.Fatal("the share is still there")
	}
	if _, err := os.Stat(h.team); err != nil {
		t.Fatal("removing the share removed the folder")
	}
	if d := h.auditDetails("share.delete"); len(d) != 1 || d[0]["_target"] != "Team" {
		t.Fatalf("share.delete = %v", d)
	}
}

func TestLocalGroupsAndTheirMembers(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	res, body := h.postForm("/permissions/groups", url.Values{"name": {"IQA"}, "comment": {"quality"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("make = %d %s", res.StatusCode, body)
	}
	if res, _ := h.postForm("/permissions/groups", url.Values{"name": {"bad/name"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("a bad name = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/group/members", url.Values{"name": {"IQA"}, "who": {userID}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("add = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/group/members", url.Values{"name": {"IQA"}, "who": {`CO\MES-PQE-Common`}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("add a domain group = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/group/members", url.Values{"name": {"IQA"}, "who": {"nobody-known"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("add an unknown account = %d", res.StatusCode)
	}
	members, _ := h.fake.Members("IQA")
	if len(members) != 2 || members[0].SID != pE1001.SID {
		t.Fatalf("members = %+v", members)
	}
	res, page := h.get("/permissions/group?name=IQA")
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `CO\E1001`) {
		t.Fatalf("group page = %d", res.StatusCode)
	}
	for _, step := range []string{"perm.members", "perm.add_member"} {
		if !strings.Contains(page, `data-tour="`+step+`"`) {
			t.Errorf("the group page has no step %q", step)
		}
	}
	assertCSPClean(t, "/permissions/group", page)
	if res, _ := h.postForm("/permissions/group/members/remove", url.Values{"name": {"IQA"}, "sid": {pE1001.SID}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("remove = %d", res.StatusCode)
	}
	if members, _ := h.fake.Members("IQA"); len(members) != 1 {
		t.Fatalf("members after = %+v", members)
	}
	d := h.auditDetails("group.member")
	if len(d) != 3 || d[0]["removed"] != `CO\E1001` || d[2]["added"] != `CO\E1001` {
		t.Fatalf("group.member = %v", d)
	}
	// The groups of Windows itself are shown, not changed.
	for path, v := range map[string]url.Values{
		"/permissions/group/members":        {"name": {"Administrators"}, "who": {userID}},
		"/permissions/group/members/remove": {"name": {"Administrators"}, "sid": {pE1001.SID}},
		"/permissions/group/delete":         {"name": {"Administrators"}, "confirm": {"1"}},
	} {
		if res, _ := h.postForm(path, v); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s on Administrators = %d", path, res.StatusCode)
		}
	}
	if res, page := h.get("/permissions/group?name=Administrators"); res.StatusCode != http.StatusOK || strings.Contains(page, `/permissions/group/members`) {
		t.Fatalf("the page of Administrators offers changes (%d)", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/group/delete", url.Values{"name": {"IQA"}}); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("deleting without the tick = %d", res.StatusCode)
	}
	if res, _ := h.postForm("/permissions/group/delete", url.Values{"name": {"IQA"}, "confirm": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete = %d", res.StatusCode)
	}
	if _, err := h.fake.Group("IQA"); err == nil {
		t.Fatal("the group is still there")
	}
	if d := h.auditDetails("group.delete"); len(d) != 1 || !slices.Contains(toStrings(d[0]["members"]), `CO\MES-PQE-Common`) {
		t.Fatalf("group.delete = %v", d)
	}
}

func TestOnlyAdministratorsReadTheEventsAboutWindows(t *testing.T) {
	h := newPermHarness(t)
	h.login()
	h.share("Team")
	if res, _ := h.postForm("/permissions/groups", url.Values{"name": {"IQA"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatal("make a group")
	}
	user := h.visitor()
	user.loginAs(userID)
	status, out := user.api("GET", "/api/v1/audit", nil)
	if status != http.StatusOK {
		t.Fatalf("audit = %d", status)
	}
	for _, e := range out["events"].([]any) {
		if tt, _ := e.(map[string]any)["target_type"].(string); strings.HasPrefix(tt, "win_") {
			t.Fatalf("an account that is not an administrator reads %v", e)
		}
	}
	if res, page := user.get("/audit"); res.StatusCode != http.StatusOK || strings.Contains(page, `value="share.create"`) || strings.Contains(page, "Folder shared") {
		t.Fatalf("the audit page offers or lists the events about Windows to an account that is not an administrator (%d)", res.StatusCode)
	}
	if _, page := h.get("/audit"); !strings.Contains(page, `value="share.create"`) || !strings.Contains(page, "Folder shared") {
		t.Fatal("the audit page does not offer or list the events about Windows to the administrator")
	}
}

func TestThePageSaysWhenWindowsRefusesToBeRead(t *testing.T) {
	h := newPermHarness(t)
	h.fake.ReadErr = winperm.ErrNotAdmin
	h.login()
	res, page := h.get("/permissions")
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "does not run with administrator rights") {
		t.Fatalf("page = %d", res.StatusCode)
	}
}
