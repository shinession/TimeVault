package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"timevault/internal/client"
	"timevault/internal/clientapi"
	"timevault/internal/clientapp"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/repository"
	"timevault/internal/restore"
)

// badNetwork loses calls of the jobs of a computer while it is on: every eighth before it reaches the host, and every eighth
// answer on its way back, after the host did what was asked.
type badNetwork struct {
	on         atomic.Bool
	n          atomic.Int64
	lost, late atomic.Int64
}

var errNetwork = errors.New("the network is away")

func (b *badNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	_, op, _ := strings.Cut(r.URL.Path, clientapi.Path)
	if !b.on.Load() || !(strings.HasPrefix(op, "catalog/") || strings.HasPrefix(op, "content/") || op == clientapi.OpJobClaim || op == clientapi.OpJobFinish ||
		op == clientapi.OpJobReport || op == clientapi.OpJobItems) {
		return http.DefaultTransport.RoundTrip(r)
	}
	switch b.n.Add(1) % 8 {
	case 1:
		b.lost.Add(1)
		return nil, errNetwork
	case 5:
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		b.late.Add(1)
		return nil, errNetwork
	}
	return http.DefaultTransport.RoundTrip(r)
}

// The program backs up and restores over a network that loses every fourth call of its jobs, half of them after the host did
// what was asked: everything arrives, once.
func TestTheProgramWorksOverABadNetwork(t *testing.T) {
	h := newHostHarness(t)
	network := &badNetwork{}
	p := newProgram(t, h, "test", func(o *clientapp.Options) { o.HTTP = &http.Client{Transport: network} })
	if err := p.app.Connect(h.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	p.done("sign-in")
	big := make([]byte, 9<<20)
	_, _ = rand.Read(big)
	p.write("a.txt", "alpha")
	p.write("docs/b.txt", "bravo")
	p.write("big.bin", string(big))
	network.on.Store(true)
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir}); err != nil {
		t.Fatal(err)
	}
	p.done("the folder")
	v := p.until("the folder", func(v clientapp.View) bool { return len(v.Status.Sources) == 1 })
	src := v.Status.Sources[0]
	patiently := func(what string, ok func(clientapp.View) bool) clientapp.View {
		t.Helper()
		deadline := time.Now().Add(4 * time.Minute)
		for {
			if v := p.app.View(); ok(v) {
				return v
			}
			if time.Now().After(deadline) {
				t.Fatalf("waited for %s: %+v", what, p.app.View().Status)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	backup := func() client.JobResult {
		t.Helper()
		was := p.app.View().Status.Last[src.ID].ID
		if err := p.app.BackUpNow(src.ID); err != nil {
			t.Fatal(err)
		}
		v := patiently("the backup", func(v clientapp.View) bool { return v.Status.Last[src.ID].ID > was && v.Status.Job == nil })
		return v.Status.Last[src.ID]
	}
	first := backup()
	if first.State != clientapi.JobSucceeded {
		t.Fatalf("the first backup = %+v", first)
	}
	p.write("a.txt", "alpha, changed")
	if second := backup(); second.State != clientapi.JobSucceeded {
		t.Fatalf("the second backup = %+v", second)
	}

	// A restore of the first recovery point.
	ctx := context.Background()
	p.app.Refresh()
	patiently("the host", func(v clientapp.View) bool { return v.Status.Online })
	pc, err := h.reg.PC(ctx, v.Client)
	if err != nil {
		t.Fatal(err)
	}
	req := restore.Request{SourceID: src.ID, PointID: first.Point, Paths: []string{""}, DestName: "back", Policy: restore.PolicySkip}
	_, token, err := h.host.PreviewRestore(ctx, pc, userID, req)
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.host.StartRestore(ctx, pc, userID, req, token, false)
	if err != nil {
		t.Fatal(err)
	}
	if l := patiently("the restore", func(v clientapp.View) bool { return v.Status.Last[src.ID].ID == job.ID }).Status.Last[src.ID]; l.State != clientapi.JobSucceeded {
		t.Fatalf("the restore = %+v", l)
	}
	network.on.Store(false)
	for rel, want := range map[string]string{"a.txt": "alpha", "docs/b.txt": "bravo", "big.bin": string(big)} {
		got, err := os.ReadFile(filepath.Join(p.app.View().RestoreRoot, "back", "Documents", filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("the restored %s: %d bytes, %v", rel, len(got), err)
		}
	}
	if network.lost.Load() < 3 || network.late.Load() < 3 {
		t.Fatalf("only %d calls and %d answers were lost", network.lost.Load(), network.late.Load())
	}
	pool, err := db.Connect(ctx, os.Getenv(dbtest.EnvURL), db.Options{MaxConns: 1, SearchPath: pc.Schema})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var points, versions, failed, finished, items, running int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM recovery_points), (SELECT count(*) FROM node_versions WHERE NOT is_dir),
		(SELECT count(*) FROM jobs WHERE state <> 'succeeded'), (SELECT count(*) FROM audit_events WHERE action = 'backup.finish'),
		(SELECT count(*) FROM restore_items WHERE NOT is_dir), (SELECT count(*) FROM jobs WHERE state = 'running')`).
		Scan(&points, &versions, &failed, &finished, &items, &running); err != nil {
		t.Fatal(err)
	}
	if points != 2 || versions != 4 || failed != 0 || finished != 2 || running != 0 {
		t.Fatalf("%d recovery points, %d versions of files, %d jobs that did not succeed, %d finished backups, %d running; want 2, 4, 0, 2, 0",
			points, versions, failed, finished, running)
	}
	if items != 3 {
		t.Fatalf("%d outcomes of restored files, want 3", items)
	}
}

// A scheduled backup that failed is tried again soon, not after the whole interval; a folder that is gone can be switched off.
func TestAFailedBackupIsTriedAgainSoon(t *testing.T) {
	h := newHostHarness(t)
	p := newProgram(t, h, "test", nil)
	if err := p.app.Connect(h.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	p.done("sign-in")
	p.write("a.txt", "alpha")
	gone := p.dir + "-away"
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir, ScheduleMinutes: 1440, MaxVersions: 9}); err != nil {
		t.Fatal(err)
	}
	p.done("the folder")
	v := p.until("the first backup", func(v clientapp.View) bool {
		return len(v.Status.Sources) == 1 && v.Status.Last[v.Status.Sources[0].ID].State == clientapi.JobSucceeded && v.Status.Job == nil
	})
	src := v.Status.Sources[0]
	if _, again := p.store.LastRetry(src.ID); again {
		t.Fatal("a backup that succeeded is to be tried again")
	}
	if err := os.Rename(p.dir, gone); err != nil {
		t.Fatal(err)
	}
	if err := p.app.BackUpNow(src.ID); err != nil {
		t.Fatal(err)
	}
	v = p.until("the failed backup", func(v clientapp.View) bool { return v.Status.Last[src.ID].State == clientapi.JobFailed })
	retry, ok := p.store.LastRetry(src.ID)
	last := v.Status.Last[src.ID]
	if !ok || retry.Failures != 1 || last.Retry == nil || time.Until(*last.Retry) > 6*time.Minute || time.Until(*last.Retry) < 4*time.Minute {
		t.Fatalf("the next try = %+v, %+v; want it in about five minutes", retry, last)
	}

	// The folder is gone: it can be switched off, with its other settings kept, but not switched on.
	off := clientapp.Folder{ID: src.ID, Name: src.Name, Path: src.RootPath, ScheduleMinutes: 1440, MaxVersions: 9}
	if err := p.app.UpdateFolder(off); err != nil {
		t.Fatalf("switching a folder off that is gone = %v", err)
	}
	if m := p.done("switch off"); !m.OK {
		t.Fatalf("switching a folder off that is gone = %+v", m)
	}
	p.until("the folder off", func(v clientapp.View) bool { return len(v.Status.Sources) == 1 && !v.Status.Sources[0].Enabled })
	off.Enabled = true
	if err := p.app.UpdateFolder(off); err == nil || !strings.Contains(err.Error(), clientapp.MsgNoFolder) {
		t.Fatalf("switching it on = %v", err)
	}
	if err := os.Rename(gone, p.dir); err != nil {
		t.Fatal(err)
	}
	if err := p.app.UpdateFolder(off); err != nil {
		t.Fatal(err)
	}
	if m := p.done("switch on"); !m.OK {
		t.Fatalf("switch on = %+v", m)
	}
	if err := p.app.BackUpNow(src.ID); err != nil {
		t.Fatal(err)
	}
	p.until("a backup again", func(v clientapp.View) bool {
		return v.Status.Last[src.ID].State == clientapi.JobSucceeded && v.Status.Job == nil
	})
	if _, again := p.store.LastRetry(src.ID); again {
		t.Fatal("after a backup that succeeded it is still to be tried again")
	}
}

// An address without http:// or https:// is tried with https first.
func TestAnAddressWithoutItsSchemeIsTriedBothWays(t *testing.T) {
	h := newHostHarness(t)
	p := newProgram(t, h, "test", nil)
	if err := p.app.Connect(strings.TrimPrefix(h.srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	if m := p.done("connect"); !m.OK || p.app.View().Host != h.srv.URL {
		t.Fatalf("connect = %+v to %q", m, p.app.View().Host)
	}
	if err := p.app.ForgetHost(); err != nil {
		t.Fatal(err)
	}
	if err := p.app.Connect("https://" + strings.TrimPrefix(h.srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	if m := p.done("connect with https"); m.OK || m.Key != clientapp.MsgUnreachable {
		t.Fatalf("an address with https that has none = %+v; want it not tried with http", m)
	}
}

// schedule is a Schedule that only a test looks at.
type schedule struct{ mu sync.Mutex }

func (*schedule) LastBackup(int64) (time.Time, bool)   { return time.Now(), true }
func (*schedule) SetLastBackup(int64, time.Time)       {}
func (*schedule) LastRetry(int64) (client.Retry, bool) { return client.Retry{}, false }
func (*schedule) SetRetry(int64, client.Retry)         {}

// A computer with its own shared folder verifies it and deletes there what no version needs, when its host asks.
func TestTheProgramLooksAfterItsOwnSharedFolder(t *testing.T) {
	h := newHostHarness(t)
	c := newComputer(t, h, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := client.NewRunner(client.RunnerConfig{Conn: c.conn, Version: "test", Schedule: &schedule{}, Retry: 100 * time.Millisecond,
		OpenFolder: func(string) (*repository.Store, error) { return c.repo, nil }})
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	wait := func(kind, state string) client.JobResult {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			r.Wake()
			if l := r.Status().Last[c.source]; l.Kind == kind && l.State == state {
				return l
			}
			if time.Now().After(deadline) {
				t.Fatalf("waited for %s %s: %+v", kind, state, r.Status())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if err := r.StartBackup(ctx, c.source); err != nil {
		t.Fatal(err)
	}
	first := wait(clientapi.KindBackup, clientapi.JobSucceeded)

	owner := h.visitor()
	owner.loginAs(userID)
	verify := url.Values{"source_id": {itoa(c.source)}, "point_id": {itoa(first.Point)}, "deep": {"1"}, "server": {c.name}}
	res, _ := owner.postForm("/backups/verify", verify)
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "server="+c.name) {
		t.Fatalf("verify = %d %q", res.StatusCode, loc)
	}
	wait(clientapi.KindVerify, clientapi.JobSucceeded)
	state := func() (s string) {
		t.Helper()
		if err := c.pool.QueryRow(ctx, `SELECT verification FROM recovery_points WHERE id = $1`, first.Point).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if state() != "verified" {
		t.Fatalf("the recovery point is %s", state())
	}

	// A limit of one version: the host deletes the version, the computer its content.
	if err := c.conn.Call(ctx, clientapi.OpSourceUpdate, clientapi.SourceUpdateRequest{ID: c.source, Enabled: true, ConfirmPrune: true,
		SourceRequest: clientapi.SourceRequest{Name: "Documents", MaxVersions: ptr(1)}}, nil); err != nil {
		t.Fatal(err)
	}
	old, kept := repository.Hash(sha256.Sum256([]byte("alpha"))), repository.Hash(sha256.Sum256([]byte("alpha, second")))
	c.write(t, "a.txt", "alpha, second")
	if err := r.StartBackup(ctx, c.source); err != nil {
		t.Fatal(err)
	}
	l := wait(clientapi.KindPrune, clientapi.JobSucceeded)
	if _, err := c.repo.Stat(old); !errors.Is(err, repository.ErrMissing) {
		t.Fatalf("the content of the version that went is still in the shared folder (%v), after %+v", err, l)
	}
	if _, err := c.repo.Stat(kept); err != nil {
		t.Fatalf("the content of the version that stays: %v", err)
	}

	// Content that is gone is found.
	if err := c.repo.Delete(kept); err != nil {
		t.Fatal(err)
	}
	var newest int64
	if err := c.pool.QueryRow(ctx, `SELECT max(id) FROM recovery_points WHERE state = 'committed'`).Scan(&newest); err != nil {
		t.Fatal(err)
	}
	verify.Set("point_id", itoa(newest))
	owner.postForm("/backups/verify", verify)
	if l := wait(clientapi.KindVerify, clientapi.JobFailed); !strings.Contains(l.Error, "1 missing") {
		t.Fatalf("the verification with a file gone = %+v", l)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }
