package server_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/clientapp"
	"timevault/internal/cluster"
	"timevault/internal/search"
)

// Another server of the group shows the live view and the search of a computer through its host, which asks the computer
// and applies its own decision about the person of the call (1.5.0, docs/client-plan.md 3.8).
func TestAnotherServerAsksTheHostForTheLiveViewOfAComputer(t *testing.T) {
	lp := newLivePairHost(t)
	var mock *search.Mock
	p := newProgramTagged(t, "pair"+lp.regSchema[len(lp.regSchema)-6:], "test", func(o *clientapp.Options) {
		o.Index = func(context.Context, func(context.Context) ([]string, error)) search.Provider { return mock }
	})
	mock = search.NewMock([]search.Result{{Name: "budget.xlsx", Path: filepath.Join(p.dir, "budget.xlsx"), Size: 3, ModTime: time.Now()}})
	if err := p.app.SetSearchable(true); err != nil {
		t.Fatal(err)
	}
	if err := p.app.Connect(lp.beta.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("sign-in"); !m.OK {
		t.Fatalf("sign-in at the host = %+v", m)
	}
	p.write("budget.xlsx", "one")
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir, ScheduleMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	p.done("the folder")
	v := p.until("the first backup", func(v clientapp.View) bool {
		return len(v.Status.Sources) == 1 && v.Status.Last[v.Status.Sources[0].ID].State == clientapi.JobSucceeded
	})
	src := v.Status.Sources[0]
	p.write("later.txt", "after the backup")

	owner := lp.alpha.visitor()
	owner.loginAs(userID)
	files := "/api/v1/files?server=" + v.Client + "&source_id=" + itoa(src.ID)
	status, out := owner.api(http.MethodGet, files, nil)
	if status != http.StatusOK {
		t.Fatalf("the live listing of the computer on another server = %d %v", status, out)
	}
	if got, ok := entryStatus(out, "entries", "later.txt"); !ok || got != "new" {
		t.Fatalf("later.txt on another server: %q, %v", got, ok)
	}
	if got, ok := entryStatus(out, "entries", "budget.xlsx"); !ok || got != "protected" {
		t.Fatalf("budget.xlsx on another server: %q, %v", got, ok)
	}
	status, out = owner.api(http.MethodGet, "/api/v1/search?server="+v.Client+"&source_id="+itoa(src.ID)+"&q=budget", nil)
	if status != http.StatusOK || !strings.Contains(stringOf(out["results"]), "budget.xlsx") {
		t.Fatalf("the search of the computer on another server = %d %v", status, out)
	}
	if res, body := owner.get("/explorer?server=" + v.Client + "&source=" + itoa(src.ID)); res.StatusCode != http.StatusOK || !strings.Contains(body, "later.txt") {
		t.Fatalf("the Explorer of the computer on another server = %d", res.StatusCode)
	}

	// An administrator sees nothing of it there, and the host refuses a signed call for a person who may not browse it.
	admin := lp.alpha.visitor()
	admin.loginAs(adminID)
	if status, _ := admin.api(http.MethodGet, files, nil); status != http.StatusNotFound {
		t.Fatalf("the live listing of the computer for an administrator on another server = %d, want 404", status)
	}
	var answer map[string]any
	err := lp.alphaGroup.Call(context.Background(), "beta", cluster.OpClientLive, adminID, 10*time.Second,
		map[string]any{"Client": v.Client, "SourceID": src.ID, "Path": ""}, &answer)
	var pe *cluster.PeerError
	if !errors.As(err, &pe) || pe.Key != "errors.not_found" {
		t.Fatalf("a signed call of the host for an administrator = %v %v; want not found", err, answer)
	}
	// A server that does not keep computers does not know the call.
	err = lp.betaGroup.Call(context.Background(), "alpha", cluster.OpClientLive, userID, 10*time.Second,
		map[string]any{"Client": v.Client, "SourceID": src.ID, "Path": ""}, &answer)
	if !errors.As(err, &pe) || pe.Key != "errors.not_found" {
		t.Fatalf("the call of a server that keeps no computers = %v", err)
	}
}
