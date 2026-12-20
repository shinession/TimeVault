package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
)

// fakeHost answers the calls of a computer with handle and remembers them.
type fakeHost struct {
	mu    sync.Mutex
	calls []string
	reqs  []clientapi.CatalogRequest
}

func newFakeHost(t *testing.T, handle func(op string, body []byte, w http.ResponseWriter)) (*fakeHost, *Conn) {
	t.Helper()
	f := &fakeHost{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op := strings.TrimPrefix(r.URL.Path, clientapi.Path)
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "headers", http.StatusTeapot)
			return
		}
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.calls = append(f.calls, op)
		var req clientapi.CatalogRequest
		if json.Unmarshal(body, &req) == nil {
			f.reqs = append(f.reqs, req)
		}
		f.mu.Unlock()
		handle(op, body, w)
	}))
	t.Cleanup(srv.Close)
	return f, &Conn{Base: srv.URL + "/", Token: "tok"}
}

func TestAnAnswerNotFoundIsTheNotFoundOfTheCatalog(t *testing.T) {
	_, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(clientapi.Error{Key: clientapi.ErrNotFound, Message: "none"})
	})
	_, err := NewCatalog(conn, 7, 3).LatestCommitted(context.Background(), 3)
	var api *APIError
	if !errors.Is(err, catalog.ErrNotFound) || !errors.As(err, &api) || api.Status != http.StatusNotFound {
		t.Fatalf("LatestCommitted = %v, want catalog.ErrNotFound", err)
	}
	if _, err := NewCatalog(conn, 7, 3).LatestCommitted(context.Background(), 4); err == nil {
		t.Fatal("a folder that is not the one of the job was asked for")
	}
}

func TestTheChangesOfALargeFolderAreSentInParts(t *testing.T) {
	f, conn := newFakeHost(t, func(op string, body []byte, w http.ResponseWriter) {
		var req clientapi.CatalogRequest
		_ = json.Unmarshal(body, &req)
		res := catalog.ApplyResult{NodeIDs: map[string]int64{}, DescendantsClosed: 1}
		for _, c := range req.Changes {
			res.NodeIDs[c.Name] = int64(len(c.Name))
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	changes := make([]catalog.Change, 2*clientapi.MaxApplyChanges+10)
	for i := range changes {
		changes[i] = catalog.Change{Kind: catalog.ChangeAdd, Name: fmt.Sprintf("f%05d", i)}
	}
	objects := []catalog.ObjectRef{{SHA256: make([]byte, 32), Size: 1}}
	res, err := NewCatalog(conn, 7, 3).ApplyDir(context.Background(), catalog.Point{ID: 11}, 4, 9, changes, objects)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 3 || len(res.NodeIDs) != len(changes) || res.DescendantsClosed != 3 {
		t.Fatalf("%d calls, %d nodes, %d closed; want 3 calls, every node, 3 closed", len(f.reqs), len(res.NodeIDs), res.DescendantsClosed)
	}
	for i, r := range f.reqs {
		if r.Job != 7 || r.PointID != 11 || r.PrevSeq != 4 || r.Parent != 9 || len(r.Changes) > clientapi.MaxApplyChanges {
			t.Fatalf("call %d = job %d point %d prev %d parent %d with %d changes", i, r.Job, r.PointID, r.PrevSeq, r.Parent, len(r.Changes))
		}
	}
	if len(f.reqs[0].Objects) != 1 || len(f.reqs[1].Objects) != 0 {
		t.Fatal("the objects must be sent once")
	}
	// A folder without changes asks nothing.
	if _, err := NewCatalog(conn, 7, 3).ApplyDir(context.Background(), catalog.Point{ID: 11}, 4, 9, nil, nil); err != nil || len(f.reqs) != 3 {
		t.Fatalf("an empty folder = %v, %d calls", err, len(f.reqs))
	}
}

func TestAWalkMustEndWithItsEndLine(t *testing.T) {
	lines := map[string]string{}
	_, conn := newFakeHost(t, func(_ string, body []byte, w http.ResponseWriter) {
		var req clientapi.CatalogRequest
		_ = json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(lines[req.Rel]))
	})
	entry := `{"rel":"docs/a.txt","entry":{"Name":"a.txt","Size":5}}` + "\n"
	lines["whole"] = entry + entry + `{"end":true}` + "\n"
	lines["cut"] = entry
	lines["failed"] = entry + `{"error":{"key":"job_not_running","message":"stop"}}` + "\n"
	cat := NewCatalog(conn, 7, 3)
	var got []string
	walk := func(rel string) error {
		got = nil
		return cat.WalkAt(context.Background(), 9, 1, rel, func(r string, e catalog.Entry) error {
			got = append(got, r+":"+e.Name)
			return nil
		})
	}
	if err := walk("whole"); err != nil || len(got) != 2 || got[0] != "docs/a.txt:a.txt" {
		t.Fatalf("a whole walk = %v, %v", got, err)
	}
	if err := walk("cut"); err == nil || !strings.Contains(err.Error(), "cut off") {
		t.Fatalf("a walk without its end = %v, want an error", err)
	}
	var api *APIError
	if err := walk("failed"); !errors.As(err, &api) || api.Key != clientapi.ErrJobNotRunning {
		t.Fatalf("a walk that failed on the way = %v", err)
	}
}

func TestTheReporterSendsLinesAsTheHostTakesThem(t *testing.T) {
	var mu sync.Mutex
	var reports []clientapi.JobReportRequest
	_, conn := newFakeHost(t, func(_ string, body []byte, w http.ResponseWriter) {
		var r clientapi.JobReportRequest
		_ = json.Unmarshal(body, &r)
		mu.Lock()
		reports = append(reports, r)
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	})
	rep := NewJobReporter(context.Background(), conn, 7, 1<<40)
	rep.Phase("scanning")
	rep.Event("debug", "a\nb\x00c")
	rep.Event("info", "  ")
	rep.Event("warn", strings.Repeat("x", 3000))
	if len(reports) != 0 {
		t.Fatal("the reporter sent before it was due")
	}
	if err := rep.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := reports[0]
	if r.ID != 7 || r.Phase != "scanning" || len(r.Events) != 2 || r.Events[0].Level != "info" || r.Events[0].Message != "a b c" || len(r.Events[1].Message) != reportMessageMax {
		t.Fatalf("the report = %+v", r)
	}
	for i := 0; i < reportEvents; i++ {
		rep.Event("info", "line")
	}
	if len(reports) != 2 || len(reports[1].Events) != reportEvents {
		t.Fatalf("%d reports; want one sent as soon as %d lines wait", len(reports), reportEvents)
	}
}
