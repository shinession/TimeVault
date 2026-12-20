package server_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"timevault/internal/auth"
	"timevault/internal/clientapi"
	"timevault/internal/clientapp"
	"timevault/internal/restore"
	"timevault/internal/server"
	"timevault/internal/update"
)

// sealer is the Protector of the tests: it turns the sign-in around and marks it, so that the settings file shows whether
// the sign-in was kept as it is.
type sealer struct{}

func (sealer) Protect(plain []byte) ([]byte, error) {
	out := make([]byte, len(plain))
	for i, b := range plain {
		out[len(plain)-1-i] = b ^ 0x5a
	}
	return append([]byte("sealed:"), out...), nil
}

func (sealer) Unprotect(sealed []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(sealed, []byte("sealed:"))
	if !ok {
		return nil, errors.New("not sealed here")
	}
	out := make([]byte, len(rest))
	for i, b := range rest {
		out[len(rest)-1-i] = b ^ 0x5a
	}
	return out, nil
}

type program struct {
	t     *testing.T
	app   *clientapp.App
	store *clientapp.Store
	dir   string
}

func newProgram(t *testing.T, h *hostHarness, version string, tune func(*clientapp.Options)) *program {
	t.Helper()
	return newProgramTagged(t, h.tag, version, tune)
}

// newProgramTagged is the program of the computer PC-<tag>.
func newProgramTagged(t *testing.T, tag, version string, tune func(*clientapp.Options)) *program {
	t.Helper()
	store, err := clientapp.OpenStore(t.TempDir(), sealer{})
	if err != nil {
		t.Fatal(err)
	}
	o := clientapp.Options{Store: store, Version: version, Computer: "PC-" + tag, MachineID: "machine-" + tag,
		DefaultRestoreRoot: filepath.Join(t.TempDir(), "Restores"), RunnerRetry: 100 * time.Millisecond, SSOEvery: 20 * time.Millisecond}
	if tune != nil {
		tune(&o)
	}
	p := &program{t: t, app: clientapp.New(o), store: store, dir: filepath.Join(t.TempDir(), "Documents")}
	ctx, cancel := context.WithCancel(context.Background())
	p.app.Start(ctx)
	t.Cleanup(func() {
		cancel()
		p.app.Close(10 * time.Second)
	})
	return p
}

// until waits for the view of the program to be what ok says.
func (p *program) until(what string, ok func(v clientapp.View) bool) clientapp.View {
	p.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		v := p.app.View()
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("waited for %s; the view is %+v, message %+v", what, v, v.Message)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// done waits for the action of the window to end and returns what it said.
func (p *program) done(what string) clientapp.Message {
	p.t.Helper()
	v := p.until(what, func(v clientapp.View) bool { return v.Busy == "" && v.Message != nil })
	return *v.Message
}

func (p *program) write(rel, text string) {
	p.t.Helper()
	path := filepath.Join(p.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func TestTheProgramOnAComputerSignsInBacksUpAndRestores(t *testing.T) {
	h := newHostHarness(t)
	p := newProgram(t, h, "test", nil)
	if v := p.app.View(); v.Phase != clientapp.PhaseConnect {
		t.Fatalf("a new program is in the phase %q", v.Phase)
	}
	if err := p.app.Connect("::not a server"); err == nil {
		t.Fatal("an address that is not one was taken")
	}
	if err := p.app.Connect(h.srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	if m := p.done("connect"); !m.OK || m.Key != clientapp.MsgConnected || m.Detail != "alpha" {
		t.Fatalf("connect = %+v", m)
	}
	if v := p.app.View(); v.Phase != clientapp.PhaseSignIn || v.Host != h.srv.URL || v.HostName != "alpha" {
		t.Fatalf("after connect: %+v", v)
	}

	if err := p.app.SignIn(userID, "wrong", ""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("a wrong password"); m.OK || m.Key != clientapi.ErrInvalidCredentials {
		t.Fatalf("a wrong password = %+v", m)
	}
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("sign-in"); !m.OK || m.Key != clientapp.MsgSignedIn {
		t.Fatalf("sign-in = %+v", m)
	}
	v := p.app.View()
	if v.Phase != clientapp.PhaseReady || v.Owner != userID || v.OwnerName != "Alice Wong" || v.Client == "" {
		t.Fatalf("after the sign-in: %+v", v)
	}
	token := p.store.Token()
	raw, err := os.ReadFile(p.store.Path())
	if err != nil || token == "" || strings.Contains(string(raw), token) {
		t.Fatalf("the settings keep the sign-in as it is (or none): %v", err)
	}

	// A folder with a schedule is backed up at once: it was never backed up.
	p.write("a.txt", "alpha")
	p.write("docs/b.txt", "bravo")
	if err := p.app.AddFolder(clientapp.Folder{Path: filepath.Join(p.dir, "missing")}); err == nil {
		t.Fatal("a folder that is not there was taken")
	}
	if err := p.app.AddFolder(clientapp.Folder{Path: p.dir, ScheduleMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	if m := p.done("the folder"); !m.OK {
		t.Fatalf("add the folder = %+v", m)
	}
	v = p.until("the scheduled backup", func(v clientapp.View) bool {
		return len(v.Status.Sources) == 1 && v.Status.Last[v.Status.Sources[0].ID].State == clientapi.JobSucceeded
	})
	src := v.Status.Sources[0]
	first := v.Status.Last[src.ID]
	if src.Name != "Documents" || !src.Enabled || first.Point == 0 || v.Status.Storage != clientapi.StorageServer || v.Status.HostVersion != "test" {
		t.Fatalf("after the first backup: %+v, %+v", v.Status, first)
	}
	if _, ok := p.store.LastBackup(src.ID); !ok {
		t.Fatal("the schedule does not know of the backup")
	}

	// Back up now.
	p.write("c.txt", "charlie")
	if err := p.app.BackUpNow(src.ID); err != nil {
		t.Fatal(err)
	}
	p.until("the backup asked for", func(v clientapp.View) bool {
		l := v.Status.Last[src.ID]
		return l.ID != first.ID && l.State == clientapi.JobSucceeded
	})

	// A restore asked for on the pages: the program runs it into its restore folder.
	pc, err := h.reg.PC(context.Background(), v.Client)
	if err != nil {
		t.Fatal(err)
	}
	req := restore.Request{SourceID: src.ID, PointID: first.Point, Paths: []string{"a.txt", "docs"}, DestName: "back", Policy: restore.PolicySkip}
	p.app.Refresh() // the host learns of the restore folder
	var token2 string
	deadline := time.Now().Add(20 * time.Second)
	for {
		if pc, err = h.reg.PC(context.Background(), v.Client); err == nil && pc.RestoreRoot != "" {
			if _, token2, err = h.host.PreviewRestore(context.Background(), pc, userID, req); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the host does not know the restore folder: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	job, err := h.host.StartRestore(context.Background(), pc, userID, req, token2, false)
	if err != nil {
		t.Fatal(err)
	}
	p.app.Refresh()
	p.until("the restore", func(v clientapp.View) bool {
		return v.Status.Last[src.ID].ID == job.ID && v.Status.Last[src.ID].Kind == "restore"
	})
	if l := p.app.View().Status.Last[src.ID]; l.State != clientapi.JobSucceeded {
		t.Fatalf("the restore ended %+v", l)
	}
	root := p.app.View().RestoreRoot
	for rel, want := range map[string]string{"a.txt": "alpha", "docs/b.txt": "bravo"} {
		got, err := os.ReadFile(filepath.Join(root, "back", filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("the restored %s = %q, %v", rel, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "back", "c.txt")); err == nil {
		t.Fatal("the restore wrote a file of a later backup")
	}

	// The host ends the sign-in: the program asks for a new one.
	if _, err := h.reg.DisallowAccount(context.Background(), userID); err != nil {
		t.Fatal(err)
	}
	p.app.Refresh()
	v = p.until("the end of the sign-in", func(v clientapp.View) bool { return v.Phase == clientapp.PhaseSignIn })
	if v.Message == nil || v.Message.Key != clientapp.MsgEnded {
		t.Fatalf("the message after the host ended the sign-in = %+v", v.Message)
	}
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("a sign-in of an account taken away"); m.Key != clientapi.ErrNotAllowed {
		t.Fatalf("a sign-in of an account taken away = %+v", m)
	}

	// Allowed again: the same client, then signed out.
	if _, err := h.reg.AllowAccount(context.Background(), userID, "Alice Wong", 0, "test"); err != nil {
		t.Fatal(err)
	}
	if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("the second sign-in"); !m.OK || p.app.View().Client != v.Client {
		t.Fatalf("the second sign-in = %+v, client %s (was %s)", m, p.app.View().Client, v.Client)
	}
	old := p.store.Token()
	if err := p.app.SignOut(); err != nil {
		t.Fatal(err)
	}
	if m := p.done("sign-out"); !m.OK || m.Key != clientapp.MsgSignedOut || p.app.View().Phase != clientapp.PhaseSignIn {
		t.Fatalf("sign-out = %+v, phase %s", m, p.app.View().Phase)
	}
	if _, err := h.host.Client(context.Background(), old); err == nil {
		t.Fatal("the host still knows the sign-in after the sign-out")
	}
}

func TestTheProgramOnAComputerSignsInWithWindows(t *testing.T) {
	// Without single sign-on on the host the program says so.
	plain := newHostHarness(t)
	p := newProgram(t, plain, "test", func(o *clientapp.Options) { o.OpenURL = func(string) error { return nil } })
	if err := p.app.Connect(plain.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignInWindows(""); err != nil {
		t.Fatal(err)
	}
	if m := p.done("single sign-on"); m.Key != clientapi.ErrSSOOff {
		t.Fatalf("single sign-on on a host without it = %+v", m)
	}

	h := newHostHarness(t, func(o *server.Options) { o.SSOHost, o.SSORequireSameIP = ssoHost, true })
	opened := make(chan string, 1)
	p = newProgram(t, h, "test", func(o *clientapp.Options) {
		o.OpenURL = func(u string) error { opened <- u; return nil }
	})
	if err := p.app.Connect(h.srv.URL); err != nil {
		t.Fatal(err)
	}
	p.done("connect")
	if err := p.app.SignInWindows(""); err != nil {
		t.Fatal(err)
	}
	var address string
	select {
	case address = <-opened:
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not open the sign-on page")
	}
	_, token, ok := strings.Cut(address, "token=")
	if !ok || !strings.HasPrefix(address, ssoHost) {
		t.Fatalf("the program opened %q", address)
	}
	if v := p.until("the wait for the browser", func(v clientapp.View) bool { return v.SSO != nil }); v.SSO.URL != address || v.Busy != "sso" {
		t.Fatalf("while the browser is open: %+v", v)
	}
	// The sign-on service answers; the clock of the host moves on, so that it may be asked again.
	h.dir.setSSO(token, auth.SSOResult{Status: "ok", ECode: userID, WindowsUser: `CO\e1001`, IP: "127.0.0.1", At: time.Now()})
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				h.clock.Advance(2 * time.Second)
			}
		}
	}()
	if m := p.done("single sign-on"); !m.OK || m.Key != clientapp.MsgSignedIn {
		t.Fatalf("single sign-on = %+v", m)
	}
	if v := p.app.View(); v.Phase != clientapp.PhaseReady || v.Owner != userID || v.SSO != nil {
		t.Fatalf("after single sign-on: %+v", v)
	}
}

func TestTheProgramOnAComputerTakesTheSignedReleaseOfItsHost(t *testing.T) {
	text, _, err := update.NewReleaseKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := update.ParseReleaseKey(text)
	if err != nil {
		t.Fatal(err)
	}
	keys := []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}
	dir := t.TempDir()
	built, offered := filepath.Join(dir, "built.exe"), filepath.Join(dir, "timevault.exe")
	if err := os.WriteFile(built, []byte("the program of the host"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(offered, []byte("not signed"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHostHarness(t, func(o *server.Options) { o.ClientProgram, o.Version, o.ReleaseKeys = offered, "1.6.0", keys })
	exe := filepath.Join(t.TempDir(), "timevault.exe")
	if err := os.WriteFile(exe, []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	var restarts atomic.Int32
	signIn := func(version string, keys []ed25519.PublicKey) (*program, *clientapp.Store) {
		t.Helper()
		var store *clientapp.Store
		p := newProgram(t, h, version, func(o *clientapp.Options) {
			store = o.Store
			o.Update = clientapp.SelfUpdate(o.Store, exe, version, keys)
			o.Restart = func() { restarts.Add(1) }
		})
		if err := p.app.Connect(h.srv.URL); err != nil {
			t.Fatal(err)
		}
		p.done("connect")
		if err := p.app.SignIn(userID, "alice-secret", ""); err != nil {
			t.Fatal(err)
		}
		p.done("sign-in")
		return p, store
	}
	signOut := func(p *program) {
		t.Helper()
		if err := p.app.SignOut(); err != nil {
			t.Fatal(err)
		}
		p.done("sign-out")
	}
	untouched := func(what string) {
		t.Helper()
		if got, _ := os.ReadFile(exe); string(got) != "the old program" || restarts.Load() != 0 {
			t.Fatalf("%s: the program is %q after %d restarts", what, got, restarts.Load())
		}
	}

	// A program that is not a signed release is not taken, and the window says so.
	p, _ := signIn("1.0.0", keys)
	p.until("the version of the host", func(v clientapp.View) bool { return v.UpdateBlocked })
	untouched("a program without a signature")
	signOut(p)

	// Signed, but not with a key that this program knows: downloaded, refused, and not asked for again soon.
	if err := os.Remove(offered); err != nil {
		t.Fatal(err)
	}
	if err := update.SignFile(built, offered, "1.6.0", key); err != nil {
		t.Fatal(err)
	}
	p, store := signIn("1.0.0", update.ReleaseKeys())
	p.until("the refusal of the program", func(clientapp.View) bool { return store.Get().UpdateVersion == "1.6.0" })
	untouched("a program signed with another key")
	if _, err := os.Stat(update.StagedPath(exe)); err == nil {
		t.Fatal("the refused program was left on the disk")
	}
	signOut(p)

	// A newer program than the one of its host stays as it is.
	p, _ = signIn("1.7.0", keys)
	if v := p.until("the version of the host", func(v clientapp.View) bool { return v.Status.HostVersion == "1.6.0" }); v.UpdateBlocked {
		t.Fatal("a program that is newer than its host asks for another one")
	}
	p.app.Refresh()
	time.Sleep(300 * time.Millisecond)
	untouched("an older host")
	signOut(p)

	// The signed release of the host, over http, while something holds the program that was downloaded: a virus scanner or a
	// folder window lets it be read, but not renamed.
	staged := update.StagedPath(exe)
	if raw, err := os.ReadFile(offered); err != nil || os.WriteFile(staged, raw, 0o755) != nil {
		t.Fatal("the program could not be staged")
	}
	held, err := os.Open(staged)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	_, store = signIn("1.0.0", keys)
	deadline := time.Now().Add(20 * time.Second)
	for restarts.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the program did not take the version of its host")
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, err := os.ReadFile(exe)
	if err != nil || !strings.HasPrefix(string(got), "the program of the host") || update.VerifyFile(exe, "1.6.0", keys) != nil {
		t.Fatalf("the program after the update = %q, %v", got, err)
	}
	kept, err := os.ReadFile(update.PreviousPath(exe, "1.0.0"))
	if err != nil || string(kept) != "the old program" {
		t.Fatalf("the program before the update was not kept: %q, %v", kept, err)
	}
	if s := store.Get(); s.UpdateVersion != "1.6.0" {
		t.Fatalf("the settings do not know of the update: %+v", s)
	}
	// The same version is not put in place again soon, even if the program still says the old one.
	src := clientapp.SelfUpdate(store, exe, "1.0.0", keys)
	if err := src(context.Background(), fakeSource{}, "1.6.0"); err != nil {
		t.Fatalf("the same version again = %v; want nothing done", err)
	}
}

// fakeSource offers a program of the version 1.6.0, as the host of the test does, that must not be downloaded.
type fakeSource struct{}

func (fakeSource) Address() string { return "fake" }
func (fakeSource) Manifest(context.Context) (update.Manifest, error) {
	return update.Manifest{LatestVersion: "1.6.0", SHA256: strings.Repeat("0", 64), Size: 1, PackageURL: "x"}, nil
}
func (fakeSource) Open(context.Context, update.Manifest) (io.ReadCloser, int64, error) {
	return nil, 0, errors.New("not to be downloaded")
}
