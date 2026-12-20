package server_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/clientapp"
	"timevault/internal/search"
)

// entryStatus finds an item of a listing of the API by name.
func entryStatus(out map[string]any, list, name string) (string, bool) {
	items, _ := out[list].([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		if m["name"] == name {
			s, _ := m["status"].(string)
			return s, true
		}
	}
	return "", false
}

// The live view and the search of a computer come from the computer (1.5.0): its host asks it over the channel that the
// computer keeps open and marks the folder against the newest recovery point. A job queued on the pages starts at once.
func TestTheLiveViewAndTheSearchOfAComputerComeFromTheComputer(t *testing.T) {
	h := newHostHarness(t)
	var mock *search.Mock
	p := newProgram(t, h, "test", func(o *clientapp.Options) {
		o.Index = func(context.Context, func(context.Context) ([]string, error)) search.Provider { return mock }
	})
	mock = search.NewMock([]search.Result{{Name: "q4-report.txt", Path: filepath.Join(p.dir, "sub", "q4-report.txt"), Size: 7, ModTime: time.Now()}})
	// The search of the computer is on unless the person switches it off.
	if v := p.app.View(); !v.Searchable || !v.SearchAvailable {
		t.Fatalf("a new program: searchable %v, available %v; want the search on", v.Searchable, v.SearchAvailable)
	}
	if err := p.app.Connect(h.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	p.done("sign-in")
	p.write("a.txt", "alpha")
	p.write("b.txt", "bravo")
	p.write("sub/c.txt", "charlie")
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir}); err != nil {
		t.Fatal(err)
	}
	p.done("the folder")
	v := p.until("the folder", func(v clientapp.View) bool { return len(v.Status.Sources) == 1 })
	src := v.Status.Sources[0]
	owner := h.visitor()
	owner.loginAs(userID)

	// Back up now on the pages: the computer is woken up and runs it at once, not with its next sync (15 seconds).
	started := time.Now()
	if status, out := owner.api(http.MethodPost, "/api/v1/backups?server="+v.Client, map[string]any{"source_id": src.ID}); status != http.StatusAccepted {
		t.Fatalf("back up now = %d %v", status, out)
	}
	p.until("the backup asked for on the pages", func(v clientapp.View) bool { return v.Status.Last[src.ID].State == clientapi.JobSucceeded })
	if took := time.Since(started); took > 8*time.Second {
		t.Fatalf("the backup asked for on the pages started after %s; the computer was not woken up", took)
	}

	// The folder as it is on the computer now.
	p.write("a.txt", "alpha, changed")
	p.write("new.txt", "new")
	if err := os.Remove(filepath.Join(p.dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	files := "/api/v1/files?server=" + v.Client + "&source_id=" + itoa(src.ID)
	status, out := owner.api(http.MethodGet, files, nil)
	if status != http.StatusOK {
		t.Fatalf("the live listing of the computer = %d %v", status, out)
	}
	for name, want := range map[string]string{"a.txt": "changed", "new.txt": "new", "sub": "protected"} {
		if got, ok := entryStatus(out, "entries", name); !ok || got != want {
			t.Errorf("%s in the live listing: %q, %v; want %s", name, got, ok, want)
		}
	}
	if _, ok := entryStatus(out, "deleted", "b.txt"); !ok {
		t.Errorf("b.txt is not among the deleted items: %v", out["deleted"])
	}
	if res, body := owner.get("/explorer?server=" + v.Client + "&source=" + itoa(src.ID)); res.StatusCode != http.StatusOK || !strings.Contains(body, "new.txt") {
		t.Fatalf("the Explorer of the computer = %d", res.StatusCode)
	}
	if status, out := owner.api(http.MethodGet, files+"&path=sub", nil); status != http.StatusOK || out["path"] != "sub" {
		t.Fatalf("a subfolder of the computer = %d %v", status, out)
	}
	if status, _ := owner.api(http.MethodGet, files+"&path=missing", nil); status != http.StatusNotFound {
		t.Fatalf("a folder that is not on the computer = %d, want 404", status)
	}
	if status, _ := owner.api(http.MethodGet, files+"&path=..%2F..", nil); status != http.StatusBadRequest && status != http.StatusNotFound {
		t.Fatalf("a path out of the folder = %d", status)
	}

	// The search of the computer, with its index.
	status, out = owner.api(http.MethodGet, "/api/v1/search?server="+v.Client+"&source_id="+itoa(src.ID)+"&q=report", nil)
	if status != http.StatusOK || !strings.Contains(stringOf(out["results"]), "q4-report.txt") || !strings.Contains(stringOf(out["results"]), "sub/q4-report.txt") {
		t.Fatalf("the search of the computer = %d %v", status, out)
	}

	// Nobody else.
	admin := h.visitor()
	admin.loginAs(adminID)
	if status, _ := admin.api(http.MethodGet, files, nil); status != http.StatusNotFound {
		t.Fatalf("the live listing of the computer for an administrator = %d, want 404", status)
	}

	// With the search switched off the computer says so.
	if err := p.app.SetSearchable(false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, out = owner.api(http.MethodGet, "/api/v1/search?server="+v.Client+"&source_id="+itoa(src.ID)+"&q=report", nil)
		if status == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the search of a computer whose search is off = %d %v", status, out)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// A computer that does not listen: its history only.
	other := h.signInClient("OTHER")
	var added clientapi.Source
	if code := h.call(clientapi.OpSourceAdd, clientapi.SourceRequest{Name: "Docs", RootPath: t.TempDir()}, other.Token, &added); code != http.StatusOK {
		t.Fatalf("a folder of the other computer = %d", code)
	}
	status, out = owner.api(http.MethodGet, "/api/v1/files?server="+other.Client+"&source_id="+itoa(added.ID), nil)
	if status != http.StatusServiceUnavailable || !strings.Contains(stringOf(out["error"]), "client_offline") {
		t.Fatalf("the live listing of a computer that does not listen = %d %v", status, out)
	}
	if res, body := owner.get("/explorer?server=" + other.Client + "&source=" + itoa(added.ID)); res.StatusCode != http.StatusOK || !strings.Contains(body, "not connected now") {
		t.Fatalf("the Explorer of a computer that does not listen = %d", res.StatusCode)
	}
}

// A scheduled backup of a computer asks its index first, as the scheduler of a server does with scheduler_probe: a folder in
// which nothing changed since its last complete scan is not scanned again; a change, a deletion or a scan older than a day
// makes it scan.
func TestAComputerSkipsTheScanOfAFolderThatItsIndexSeesUnchanged(t *testing.T) {
	h := newHostHarness(t)
	mock := search.NewMock(nil)
	p := newProgram(t, h, "test", func(o *clientapp.Options) {
		o.Index = func(context.Context, func(context.Context) ([]string, error)) search.Provider { return mock }
	})
	mock.SetProbe(p.dir, search.ProbeResult{Items: 3})
	if err := p.app.Connect(h.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	p.done("sign-in")
	p.write("a.txt", "alpha")
	p.write("b.txt", "bravo")
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir, ScheduleMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	p.done("the folder")
	v := p.until("the first scheduled backup", func(v clientapp.View) bool {
		return len(v.Status.Sources) == 1 && v.Status.Last[v.Status.Sources[0].ID].State == clientapi.JobSucceeded
	})
	src := v.Status.Sources[0]
	first := v.Status.Last[src.ID]
	if w, ok := p.store.LastWalk(src.ID); !ok || w.Items != 3 || !w.Clean {
		t.Fatalf("the scan was not kept for the probe: %+v, %v", w, ok)
	}
	pc, err := h.reg.PC(context.Background(), v.Client)
	if err != nil {
		t.Fatal(err)
	}
	backups := func() int {
		var n int
		if err := h.env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+pc.Schema+`.jobs WHERE kind = 'backup'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	jobsBefore := backups()

	// due makes the schedule ask for a backup now and waits for the runner to decide.
	due := func(what string, ok func(l clientapi.Source, v clientapp.View) bool) clientapp.View {
		t.Helper()
		p.store.SetLastBackup(src.ID, time.Now().Add(-2*time.Hour))
		p.app.Refresh()
		return p.until(what, func(v clientapp.View) bool { return ok(src, v) })
	}

	// Nothing changed: no scan, no job, and the interval starts again.
	v = due("the probe", func(src clientapi.Source, v clientapp.View) bool { return v.Status.Last[src.ID].Probed })
	if l := v.Status.Last[src.ID]; l.State != clientapi.JobUnchanged || backups() != jobsBefore {
		t.Fatalf("a folder that did not change: %+v, %d backups (was %d)", l, backups(), jobsBefore)
	}
	if at, ok := p.store.LastBackup(src.ID); !ok || time.Since(at) > time.Minute {
		t.Fatalf("the interval did not start again: %v", at)
	}

	// A change, a deletion (one item less), and a scan older than a day each make it scan.
	scans := first.ID
	for _, c := range []struct {
		name  string
		probe search.ProbeResult
		prep  func()
	}{
		{"a change", search.ProbeResult{Items: 3, Changed: true}, nil},
		{"a deletion", search.ProbeResult{Items: 2}, nil},
		{"a scan older than a day", search.ProbeResult{Items: 2}, func() {
			w, _ := p.store.LastWalk(src.ID)
			w.At = time.Now().Add(-25 * time.Hour)
			p.store.SetLastWalk(src.ID, w)
		}},
	} {
		mock.SetProbe(p.dir, c.probe)
		if c.prep != nil {
			c.prep()
		}
		prev := scans
		v = due(c.name, func(src clientapi.Source, v clientapp.View) bool {
			l := v.Status.Last[src.ID]
			return l.ID != 0 && l.ID != prev && !l.Probed
		})
		scans = v.Status.Last[src.ID].ID
	}
	// With its present count kept, the folder is skipped again.
	mock.SetProbe(p.dir, search.ProbeResult{Items: 2})
	due("the probe after the scans", func(src clientapi.Source, v clientapp.View) bool { return v.Status.Last[src.ID].Probed })
}
