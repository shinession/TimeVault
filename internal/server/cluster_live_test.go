package server_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/access"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/config"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/host"
	"timevault/internal/repository"
	"timevault/internal/search"
	"timevault/internal/server"
	"timevault/internal/service"
)

// livePair is two complete servers of one group, alpha and beta, each with its schema, its key and an HTTP server, and
// each reporting the address of that HTTP server: the pages of alpha ask beta for the live part of beta's folders (step 2
// of ADR 0019), and the other way round.
type livePair struct {
	t           *testing.T
	alpha, beta *harness
	alphaGroup  *cluster.Group
	betaGroup   *cluster.Group
	reg         *cluster.Registry
	regSchema   string
	admin       *pgxpool.Pool
	keys        map[string]ed25519.PrivateKey
	mu          sync.Mutex
	urls        map[string]string
	stops       map[string]context.CancelFunc
	dbURL       string
	// hostOn names the server that keeps people's computers (newLivePairHost), hosts its host.
	hostOn string
	hosts  map[string]*host.Host
}

func newLivePair(t *testing.T) *livePair {
	t.Helper()
	return newLivePairWith(t, "")
}

// newLivePairHost is a pair in which beta keeps people's computers (TIMEVAULT_CLIENT_ROOT), with userID allowed.
func newLivePairHost(t *testing.T) *livePair {
	t.Helper()
	return newLivePairWith(t, "beta")
}

func newLivePairWith(t *testing.T, hostOn string) *livePair {
	t.Helper()
	dbURL := os.Getenv(dbtest.EnvURL)
	if dbURL == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration test", dbtest.EnvURL)
	}
	ctx := context.Background()
	lp := &livePair{t: t, dbURL: dbURL, keys: map[string]ed25519.PrivateKey{}, urls: map[string]string{}, stops: map[string]context.CancelFunc{},
		hostOn: hostOn, hosts: map[string]*host.Host{}}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	lp.regSchema = "tvtest_reg_" + hex.EncodeToString(b)
	if _, err := cluster.Install(ctx, dbURL, lp.regSchema); err != nil {
		t.Fatal(err)
	}
	var err error
	if lp.admin, err = db.Connect(ctx, dbURL, db.Options{MaxConns: 3}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if pcs, err := lp.reg.PCs(context.Background(), ""); err == nil {
			for _, pc := range pcs {
				_, _ = lp.admin.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+pgx.Identifier{pc.Schema}.Sanitize()+` CASCADE`)
			}
		}
		_, _ = lp.admin.Exec(context.Background(), `DROP SCHEMA `+lp.regSchema+` CASCADE`)
		lp.admin.Close()
	})
	lp.reg = cluster.NewRegistry(lp.admin, lp.regSchema)
	if err := lp.reg.Detect(ctx); err != nil {
		t.Fatal(err)
	}
	if hostOn != "" {
		if _, err := lp.reg.AllowAccount(ctx, userID, "Alice Wong", 0, "test"); err != nil {
			t.Fatal(err)
		}
	}
	lp.beta, lp.betaGroup = lp.server("beta")
	lp.alpha, lp.alphaGroup = lp.server("alpha")
	lp.setURL("beta", lp.beta.srv.URL)
	lp.setURL("alpha", lp.alpha.srv.URL)
	lp.waitCallable("alpha")
	lp.waitCallable("beta")
	return lp
}

// server builds one server of the pair: its harness, its register entry and its group, which reports every 100 ms.
func (lp *livePair) server(name string) (*harness, *cluster.Group) {
	t := lp.t
	_, key, _ := ed25519.GenerateKey(nil)
	lp.keys[name] = key
	var members *cluster.Group
	tune := func(cfg *service.Config, _ *config.Deployment) {
		ctx := context.Background()
		schema, err := db.CurrentSchema(ctx, cfg.Pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := lp.reg.Register(ctx, name, schema, "test"); err != nil {
			t.Fatal(err)
		}
		repo := cfg.Repo
		members, err = cluster.Open(ctx, cluster.Options{
			Pool: cfg.Pool, URL: lp.dbURL, Registry: lp.regSchema, Key: key, Every: 100 * time.Millisecond,
			Report: func() cluster.Report {
				rep := cluster.Report{Version: "1.2.0", RepositoryID: repo.ID(), RepositoryRoot: repo.Root()}
				lp.mu.Lock()
				u := lp.urls[name]
				lp.mu.Unlock()
				if u != "" {
					rep.APIURL, rep.PublicKey, rep.API = u, cluster.PublicKeyString(key), cluster.PeerAPI
				}
				return rep
			},
		})
		if err != nil || members == nil {
			t.Fatalf("Open %s = %v, %v", name, members, err)
		}
		if name == lp.hostOn {
			keeper, err := host.New(host.Options{Registry: members.Registry(), Name: members.Name(), URL: lp.dbURL, Root: filepath.Join(t.TempDir(), "clients")})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(keeper.Close)
			lp.hosts[name] = keeper
		}
		runCtx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { members.Run(runCtx); close(done) }()
		lp.stops[name] = func() { cancel(); <-done }
		t.Cleanup(members.Close)
		t.Cleanup(func() { cancel(); <-done })
	}
	h := newHarnessOpts(t, tune, func(o *server.Options) { o.Group, o.Host = members, lp.hosts[name] })
	return h, members
}

func (lp *livePair) setURL(name, u string) {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	lp.urls[name] = u
}

// waitCallable waits until the register says that a server can be called.
func (lp *livePair) waitCallable(name string) {
	lp.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		servers, err := lp.reg.List(context.Background())
		if err != nil {
			lp.t.Fatal(err)
		}
		for _, s := range servers {
			if s.Name == name && s.API == cluster.PeerAPI && s.APIURL != "" && s.PublicKey != "" {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	lp.t.Fatalf("%s never reported that it can be called", name)
}

// pause stops the reports of a server, so that a test can change its row of the register.
func (lp *livePair) pause(name string) { lp.stops[name]() }

func (lp *livePair) sql(stmt string, args ...any) {
	lp.t.Helper()
	if _, err := lp.admin.Exec(context.Background(), strings.ReplaceAll(stmt, "REG.", lp.regSchema+"."), args...); err != nil {
		lp.t.Fatalf("%s: %v", stmt, err)
	}
}

func TestTheExplorerShowsTheFolderOfAnotherServerAsItIsNow(t *testing.T) {
	lp := newLivePair(t)
	b := lp.beta.env
	b.Write("a.txt", "alpha")
	b.Write("docs/b.txt", "bravo")
	b.Write("docs/old.txt", "old")
	b.Backup()
	b.Write("a.txt", "alpha, changed on beta")
	b.Write("c.txt", "new on beta")
	b.Remove("docs/old.txt")
	if lp.alpha.env.Src.ID != b.Src.ID {
		t.Fatalf("the test wants the same folder number on both servers (%d, %d)", lp.alpha.env.Src.ID, b.Src.ID)
	}
	id := itoa(b.Src.ID)

	guest := lp.alpha.visitor()
	res, body := guest.get("/explorer?server=beta&source=" + id)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the Explorer of a folder of beta = %d\n%s", res.StatusCode, body)
	}
	// What is on the disk of beta now, marked against beta's newest backup; alpha's folder with the same number is empty.
	mustContain(t, "the Explorer of beta's folder", body, "a.txt", "c.txt", "docs", "Server beta", "tv-chip-changed", "tv-chip-new",
		`href="/explorer?path=docs&amp;server=beta&amp;source=`+id+`"`, `href="/versions?path=a.txt&amp;server=beta&amp;source=`+id+`"`)
	mustNotContain(t, "the Explorer of beta's folder", body, b.SrcDir, "This server has no key")
	assertCSPClean(t, "the Explorer of beta's folder", body)
	_, own := guest.get("/explorer?source=" + id)
	mustNotContain(t, "the Explorer of alpha's own folder", own, "c.txt")

	_, body = guest.get("/explorer?server=beta&source=" + id + "&path=docs")
	mustContain(t, "a subfolder of beta's folder", body, "b.txt", "old.txt", "tv-chip-deleted")

	status, out := guest.api("GET", "/api/v1/files?server=beta&source_id="+id, nil)
	if status != http.StatusOK || out["server"] != "beta" {
		t.Fatalf("api files of beta = %d %v", status, out)
	}
	got := map[string]string{}
	for _, e := range out["entries"].([]any) {
		m := e.(map[string]any)
		got[m["name"].(string)] = fmt.Sprint(m["status"])
	}
	if got["a.txt"] != "changed" || got["c.txt"] != "new" || got["docs"] != "protected" {
		t.Errorf("api files of beta: %v", got)
	}
}

func TestTheSearchOfAnotherServersFolderUsesThatServersIndex(t *testing.T) {
	lp := newLivePair(t)
	b := lp.beta.env
	b.Write("report-2026.xlsx", "numbers")
	b.Backup()
	lp.beta.search.set(search.NewMock([]search.Result{
		{Name: "report-2026.xlsx", Path: filepath.Join(b.SrcDir, "report-2026.xlsx"), Size: 7, ModTime: time.Now()},
	}))
	id := itoa(b.Src.ID)
	guest := lp.alpha.visitor()
	res, body := guest.get("/explorer?server=beta&source=" + id + "&q=report")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("a search of beta's folder = %d", res.StatusCode)
	}
	mustContain(t, "a search of beta's folder", body, "report-2026.xlsx", `name="server" value="beta"`)
	mustNotContain(t, "a search of beta's folder", body, "Search is not available", b.SrcDir)
	status, out := guest.api("GET", "/api/v1/search?server=beta&source_id="+id+"&q=report", nil)
	if status != http.StatusOK || out["server"] != "beta" || fmt.Sprint(out["total"]) != "1" {
		t.Fatalf("api search of beta = %d %v", status, out)
	}
	// Alpha's own index is off: its own folder says so, beta's index is not asked for it.
	_, body = guest.get("/explorer?source=" + itoa(lp.alpha.env.Src.ID) + "&q=report")
	mustNotContain(t, "a search of alpha's own folder", body, "report-2026.xlsx")
}

func TestTheOwnerAppliesItsOwnPermissionsToThePersonOfTheCall(t *testing.T) {
	lp := newLivePair(t)
	ctx := context.Background()
	only, err := access.Spec{Browse: []string{userID}}.List()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "s.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret, err := catalog.NewStore(lp.beta.env.Pool).CreateSource(ctx, catalog.NewSource{
		Name: "Beta secret", RootPath: root, CreatedBy: "test", DisplayPath: `\\beta\secret`, Access: only,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/explorer?server=beta&source=" + itoa(secret.ID)

	if res, _ := lp.alpha.visitor().get(path); res.StatusCode != http.StatusNotFound {
		t.Errorf("a guest on a folder only one account may browse = %d, want 404", res.StatusCode)
	}
	carol := lp.alpha.visitor()
	carol.loginAs(otherID)
	if res, _ := carol.get(path); res.StatusCode != http.StatusNotFound {
		t.Errorf("another account = %d, want 404", res.StatusCode)
	}
	alice := lp.alpha.visitor()
	alice.loginAs(userID)
	res, body := alice.get(path)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the account that may browse = %d", res.StatusCode)
	}
	mustContain(t, "the folder for the account that may browse", body, "s.txt")
	mustNotContain(t, "the folder for the account that may browse", body, root)

	// The owner checks again whatever the caller decided: a call for another person is refused there.
	var out map[string]any
	err = lp.alphaGroup.Call(ctx, "beta", cluster.OpLive, otherID, 5*time.Second, map[string]any{"SourceID": secret.ID}, &out)
	var pe *cluster.PeerError
	if !errors.As(err, &pe) || pe.Status != http.StatusNotFound {
		t.Errorf("a call for a person who may not browse = %v, want 404", err)
	}
	// A person the owner does not know is refused, never taken for a guest.
	err = lp.alphaGroup.Call(ctx, "beta", cluster.OpLive, "E-NOBODY", 5*time.Second, map[string]any{"SourceID": lp.beta.env.Src.ID}, &out)
	if !errors.As(err, &pe) || pe.Status != http.StatusForbidden {
		t.Errorf("a call for an unknown person = %v, want 403", err)
	}

	// The local administrator of alpha is not known on beta: only the history.
	local := lp.alpha.visitor()
	local.login()
	res, body = local.get("/explorer?server=beta&source=" + itoa(lp.beta.env.Src.ID))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the local administrator on beta's folder = %d", res.StatusCode)
	}
	mustContain(t, "the local administrator on beta's folder", body, "is not known on the other servers")
}

func TestTheContentOfAnotherServersVersionsIsCheckedByThatServer(t *testing.T) {
	lp := newLivePair(t)
	b := lp.beta.env
	b.Write("a.txt", "first")
	b.Backup()
	b.Write("a.txt", "second, longer")
	b.Backup()
	id := itoa(b.Src.ID)
	guest := lp.alpha.visitor()
	versions := func() (bool, map[string]bool) {
		status, out := guest.api("GET", "/api/v1/history/versions?server=beta&source_id="+id+"&path=a.txt", nil)
		if status != http.StatusOK {
			t.Fatalf("api versions of beta = %d %v", status, out)
		}
		present := map[string]bool{}
		for _, v := range out["versions"].([]any) {
			m := v.(map[string]any)
			present[fmt.Sprint(m["size"])] = m["object_present"] == true
		}
		return out["content_checked"] == true, present
	}
	checked, present := versions()
	if !checked || !present["5"] || !present["14"] {
		t.Fatalf("checked %v, present %v", checked, present)
	}
	// Take the first version's content out of beta's repository: beta says it is missing.
	sum := sha256.Sum256([]byte("first"))
	h, err := repository.HashFromBytes(sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Repo.Delete(h); err != nil {
		t.Fatal(err)
	}
	if checked, present = versions(); !checked || present["5"] || !present["14"] {
		t.Fatalf("after the removal: checked %v, present %v", checked, present)
	}
	_, body := guest.get("/versions?server=beta&source=" + id + "&path=a.txt")
	mustContain(t, "the versions page of beta", body, "Content missing")
	mustNotContain(t, "the versions page of beta", body, "Recorded")
}

func TestThePagesSayWhyAnotherServerCannotBeAsked(t *testing.T) {
	lp := newLivePair(t)
	lp.beta.env.Write("a.txt", "alpha")
	lp.beta.env.Backup()
	lp.pause("beta")
	id := itoa(lp.beta.env.Src.ID)
	guest := lp.alpha.visitor()
	page := func(what string, want string) {
		t.Helper()
		res, body := guest.get("/explorer?server=beta&source=" + id)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: the Explorer = %d", what, res.StatusCode)
		}
		mustContain(t, what, body, want, `href="/history?server=beta&amp;source=`+id+`"`)
		mustNotContain(t, what, body, "tv-chip-protected")
	}
	lp.sql(`UPDATE REG.servers SET api = 0 WHERE name = 'beta'`)
	page("a server of an earlier version", "cannot be asked for its live view")
	_, servers := guest.get("/servers")
	mustContain(t, "the Servers page", servers, "History only")

	lp.sql(`UPDATE REG.servers SET api = $1, api_url = 'http://127.0.0.1:1' WHERE name = 'beta'`, cluster.PeerAPI)
	page("a server that does not answer", "did not answer")
	status, out := guest.api("GET", "/api/v1/files?server=beta&source_id="+id, nil)
	if status != http.StatusServiceUnavailable || !strings.Contains(fmt.Sprint(out), "peer_unreachable") {
		t.Errorf("api files of a server that does not answer = %d %v", status, out)
	}

	lp.sql(`UPDATE REG.servers SET api_url = $1, last_seen = now() - interval '10 minutes' WHERE name = 'beta'`, lp.beta.srv.URL)
	page("a server that is offline", "is offline")
}

func TestTheOwnerRefusesACallItCannotTrust(t *testing.T) {
	lp := newLivePair(t)
	lp.beta.env.Write("a.txt", "alpha")
	id := itoa(lp.beta.env.Src.ID)

	// A call that is not signed: refused, and beta logs it.
	req, err := http.NewRequest(http.MethodPost, lp.beta.srv.URL+cluster.PeerPath+cluster.OpLive, strings.NewReader(`{"SourceID":`+id+`}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an unsigned call = %d, want 401", res.StatusCode)
	}
	if !strings.Contains(lp.beta.logs.String(), "a call of another server was refused") {
		t.Errorf("beta did not log the refusal:\n%s", lp.beta.logs.String())
	}
	// An operation that does not exist.
	res, err = http.Post(lp.beta.srv.URL+cluster.PeerPath+"delete", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown operation = %d, want 404", res.StatusCode)
	}

	// The register holds another key for alpha than the one alpha signs with (before beta has read any key).
	lp.pause("alpha")
	_, other, _ := ed25519.GenerateKey(nil)
	lp.sql(`UPDATE REG.servers SET public_key = $1 WHERE name = 'alpha'`, cluster.PublicKeyString(other))
	_, body := lp.alpha.visitor().get("/explorer?server=beta&source=" + id)
	mustContain(t, "a call that beta does not trust", body, "did not accept the call of this server")
	mustNotContain(t, "a call that beta does not trust", body, "a.txt")
}

// A server that reports a key but not the API of this version is not one that may call: its calls are refused.
func TestTheOwnerRefusesAServerThatDoesNotReportTheAPI(t *testing.T) {
	lp := newLivePair(t)
	lp.beta.env.Write("a.txt", "alpha")
	lp.pause("alpha")
	lp.sql(`UPDATE REG.servers SET api = 0 WHERE name = 'alpha'`)
	_, body := lp.alpha.visitor().get("/explorer?server=beta&source=" + itoa(lp.beta.env.Src.ID))
	mustContain(t, "a call of a server that does not report the API", body, "did not accept the call of this server")
	mustNotContain(t, "a call of a server that does not report the API", body, "a.txt")
}
