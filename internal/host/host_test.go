package host_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/db"
	"timevault/internal/db/dbtest"
	"timevault/internal/host"
	"timevault/internal/repository"
)

var ctx = context.Background()

type env struct {
	t     *testing.T
	reg   *cluster.Registry
	admin *pgxpool.Pool
	url   string
	host  *host.Host
	// tag makes the names of the computers of this test its own: the schemas of the clients are in the one database.
	tag string
	// schema is the schema of the register.
	schema string
}

// setSeen makes a client last heard of some time ago.
func (e *env) setSeen(name string, ago time.Duration) error {
	_, err := e.admin.Exec(ctx, `UPDATE `+e.schema+`.servers SET last_seen = now() - make_interval(secs => $2) WHERE name = $1`, name, ago.Seconds())
	return err
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newEnv is a register of its own with the server alpha, the host under test, and beta, another server of the group.
// E100 and E200 may use a client. The schemas of the clients that the test makes are dropped when it ends.
func newEnv(t *testing.T) *env {
	t.Helper()
	url := os.Getenv(dbtest.EnvURL)
	if url == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration test", dbtest.EnvURL)
	}
	schema := "tvtest_reg_" + random(5)
	if _, err := cluster.Install(ctx, url, schema); err != nil {
		t.Fatal(err)
	}
	admin, err := db.Connect(ctx, url, db.Options{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, admin: admin, url: url, reg: cluster.NewRegistry(admin, schema), tag: random(4), schema: schema}
	t.Cleanup(func() {
		if pcs, err := e.reg.PCs(context.Background(), ""); err == nil {
			for _, pc := range pcs {
				_, _ = admin.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+pgx.Identifier{pc.Schema}.Sanitize()+` CASCADE`)
			}
		}
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	for name, s := range map[string]string{"alpha": "tvtest_alpha_" + e.tag, "beta": "tvtest_beta_" + e.tag} {
		if err := e.reg.Register(ctx, name, s, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.reg.Detect(ctx); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"E100", "E200"} {
		if _, err := e.reg.AllowAccount(ctx, owner, "Person "+owner, 0, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	if e.host, err = host.New(host.Options{Registry: e.reg, Name: "alpha", URL: url, Root: filepath.Join(t.TempDir(), "clients")}); err != nil {
		t.Fatal(err)
	}
	// Before the schemas are dropped (cleanups run last first).
	t.Cleanup(e.host.Close)
	return e
}

// computer is a name of a computer that is this test's own.
func (e *env) computer(name string) string { return name + "-" + e.tag }

func (e *env) signIn(owner, computer, machine, takeOver string) (host.Session, error) {
	return e.host.SignIn(ctx, host.SignIn{Owner: owner, OwnerName: "Person " + owner, Computer: e.computer(computer),
		Machine: cluster.MachineHash(machine + e.tag), Version: "1.4.0", TakeOver: takeOver})
}

func (e *env) catalogOf(pc cluster.PC) *pgxpool.Pool {
	e.t.Helper()
	pool, err := db.Connect(ctx, e.url, db.Options{MaxConns: 2, SearchPath: pc.Schema})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(pool.Close)
	return pool
}

func TestASignInMakesAClientWithItsSchemaAndRepository(t *testing.T) {
	e := newEnv(t)
	if _, err := e.signIn("E300", "PC", "A", ""); !errors.Is(err, cluster.ErrNotAllowed) {
		t.Fatalf("a sign-in of an account that is not allowed = %v, want ErrNotAllowed", err)
	}
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	pc := s.PC
	if pc.Name != "pc-"+e.tag || pc.Schema != "tv_pc_pc_"+e.tag || pc.Host != "alpha" || pc.Owner != "E100" || pc.OwnerName != "Person E100" ||
		pc.Version != "1.4.0" || pc.State() != cluster.StateOnline || s.Token == "" || s.TookOver {
		t.Fatalf("the new client = %+v, token %q", pc, s.Token)
	}
	if v, found, err := db.CatalogVersion(ctx, e.admin, pc.Schema); err != nil || !found || v == 0 {
		t.Fatalf("the catalog of the client = %d, %v, %v", v, found, err)
	}
	repo, err := repository.Open(filepath.Join(e.host.Root(), pc.Name))
	if err != nil || pc.RepositoryRoot != repo.Root() || pc.RepositoryID != repo.ID() {
		t.Fatalf("the repository of the client: %v; register says %s (%s)", err, pc.RepositoryRoot, pc.RepositoryID)
	}
	if got, err := e.host.Client(ctx, s.Token); err != nil || got.Name != pc.Name {
		t.Fatalf("Client = %+v, %v", got, err)
	}

	// The same computer again is the same client, with a sign-in of its own.
	again, err := e.signIn("E100", "PC", "A", "")
	if err != nil || again.PC.Name != pc.Name || again.Token == s.Token {
		t.Fatalf("the same computer again = %+v, %v", again, err)
	}
	// Another account on that computer is refused.
	if _, err := e.signIn("E200", "PC", "A", ""); !errors.Is(err, cluster.ErrMachineTaken) {
		t.Fatalf("another account on the computer = %v, want ErrMachineTaken", err)
	}
	for what, in := range map[string]host.SignIn{
		"an id that is not a hash": {Owner: "E100", Computer: "X", Machine: "{1}"},
		"no computer":              {Owner: "E100", Machine: cluster.MachineHash("Z" + e.tag)},
		"a line break in a name":   {Owner: "E100", Computer: "X\r\n", Machine: cluster.MachineHash("Z" + e.tag)},
	} {
		if _, err := e.host.SignIn(ctx, in); !errors.Is(err, host.ErrInvalid) {
			t.Errorf("a sign-in with %s = %v, want ErrInvalid", what, err)
		}
	}
}

func TestASyncReportsTheClientAndTheSpaceOfItsAccount(t *testing.T) {
	e := newEnv(t)
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	pc, acct, err := e.host.Sync(ctx, s.Token, host.Presence{Version: "1.4.1", RestoreRoot: `C:\Restores`})
	if err != nil || pc.Version != "1.4.1" || pc.RestoreRoot != `C:\Restores` || acct.QuotaBytes != cluster.DefaultQuota || acct.Clients != 1 {
		t.Fatalf("Sync = %+v, %+v, %v", pc, acct, err)
	}
	// A sync without a restore folder keeps the one the client told before.
	if pc, _, err = e.host.Sync(ctx, s.Token, host.Presence{Version: "1.4.1"}); err != nil || pc.RestoreRoot != `C:\Restores` {
		t.Fatalf("a second Sync = %+v, %v", pc, err)
	}
	if _, _, err := e.host.Sync(ctx, s.Token, host.Presence{RestoreRoot: "C:\\a\nb"}); !errors.Is(err, host.ErrInvalid) {
		t.Fatalf("a restore folder with a line break = %v, want ErrInvalid", err)
	}
	if _, _, err := e.host.Sync(ctx, s.Token+"x", host.Presence{}); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatalf("a sync with a wrong sign-in = %v, want ErrUnknownToken", err)
	}
	if ok, err := e.host.Revoke(ctx, s.Token); err != nil || !ok {
		t.Fatalf("Revoke = %v, %v", ok, err)
	}
	if _, _, err := e.host.Sync(ctx, s.Token, host.Presence{}); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatalf("a sync after the sign-in ended = %v, want ErrUnknownToken", err)
	}
}

func TestANewComputerTakesTheClientOverWithItsFoldersSwitchedOff(t *testing.T) {
	e := newEnv(t)
	old, err := e.signIn("E100", "OLD", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	pool := e.catalogOf(old.PC)
	for _, name := range []string{"Documents", "Pictures"} {
		if _, err := catalog.NewStore(pool).CreateSource(ctx, catalog.NewSource{Name: name, RootPath: `C:\Users\ann\` + name, CreatedBy: "E100"}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.signIn("E200", "NEW", "B", old.PC.Name); !errors.Is(err, cluster.ErrNotOwner) {
		t.Fatalf("a take-over by another account = %v, want ErrNotOwner", err)
	}
	if _, err := e.signIn("E100", "NEW", "B", "nobody-"+e.tag); !errors.Is(err, cluster.ErrNotOwner) {
		t.Fatalf("a take-over of a client that does not exist = %v, want ErrNotOwner", err)
	}
	var on int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE enabled`).Scan(&on); err != nil || on != 2 {
		t.Fatalf("folders on after refused take-overs = %d, %v; want both still on", on, err)
	}

	got, err := e.signIn("E100", "NEW", "B", old.PC.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !got.TookOver || got.PC.Name != old.PC.Name || got.PC.Schema != old.PC.Schema || got.PC.Computer != e.computer("NEW") ||
		got.PC.Machine != cluster.MachineHash("B"+e.tag) {
		t.Fatalf("after the take-over: %+v", got)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE enabled`).Scan(&on); err != nil || on != 0 {
		t.Fatalf("folders on after the take-over = %d, %v; want none", on, err)
	}
	if _, err := e.host.Client(ctx, old.Token); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatalf("the sign-in of the old computer = %v, want ErrUnknownToken", err)
	}
	if _, err := e.host.Client(ctx, got.Token); err != nil {
		t.Fatalf("the sign-in of the new computer: %v", err)
	}
}

func TestAClientOfAnotherServerIsNotServedHere(t *testing.T) {
	e := newEnv(t)
	machine := cluster.MachineHash("C" + e.tag)
	pc, err := e.reg.AddPC(ctx, cluster.NewPC{Host: "beta", Owner: "E100", Computer: e.computer("BETA-PC"), Machine: machine, By: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.host.SignIn(ctx, host.SignIn{Owner: "E100", Computer: pc.Computer, Machine: machine}); !errors.Is(err, host.ErrOtherHost) {
		t.Fatalf("a sign-in of a client of beta = %v, want ErrOtherHost", err)
	}
	if _, err := e.signIn("E100", "NEW", "D", pc.Name); !errors.Is(err, host.ErrOtherHost) {
		t.Fatalf("a take-over of a client of beta = %v, want ErrOtherHost", err)
	}
	token, err := e.reg.IssueToken(ctx, pc.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.host.Sync(ctx, token, host.Presence{}); !errors.Is(err, host.ErrOtherHost) {
		t.Fatalf("a sync of a client of beta = %v, want ErrOtherHost", err)
	}
	var exists bool
	if err := e.admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, pc.Schema).Scan(&exists); err != nil || exists {
		t.Fatalf("this host made the schema of a client of beta: %v, %v", exists, err)
	}
}

func TestAHostNeedsTheRegisterOfVersion3AndAFolder(t *testing.T) {
	e := newEnv(t)
	if _, err := host.New(host.Options{Registry: e.reg, Name: "alpha", URL: e.url}); err == nil || !strings.Contains(err.Error(), "TIMEVAULT_CLIENT_ROOT") {
		t.Fatalf("New without a folder = %v", err)
	}
	if _, err := host.New(host.Options{Registry: cluster.NewRegistry(e.admin, "tvtest_reg_nowhere"), Name: "alpha", URL: e.url, Root: t.TempDir()}); !errors.Is(err, cluster.ErrRegisterTooOld) {
		t.Fatalf("New with a register that was not detected = %v, want ErrRegisterTooOld", err)
	}
}

// beginPoint starts a recovery point of a folder of a client, as a backup does: from then on the client has a backup.
func beginPoint(t *testing.T, pool *pgxpool.Pool, sourceID int64) {
	t.Helper()
	cat := catalog.NewStore(pool)
	lock, err := cat.LockSource(ctx, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Unlock()
	if _, _, err := cat.BeginPoint(ctx, lock); err != nil {
		t.Fatal(err)
	}
}

func TestSetupChoosesWhereTheContentOfAClientIs(t *testing.T) {
	e := newEnv(t)
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.PC.Storage != cluster.StorageServer {
		t.Fatalf("a new client keeps its content on %q, want the server", s.PC.Storage)
	}
	pc, err := e.host.Setup(ctx, s.Token, cluster.StorageFolder, `//NAS/backup/ann/`)
	if err != nil || pc.Storage != cluster.StorageFolder || pc.StoragePath != `\\NAS\backup\ann` || pc.RepositoryRoot != pc.StoragePath || pc.RepositoryID != "" {
		t.Fatalf("Setup with a shared folder = %+v, %v", pc, err)
	}
	for what, c := range map[string][2]string{
		"a shared folder that is no share": {cluster.StorageFolder, `C:\Backup`},
		"a path with the server":           {cluster.StorageServer, `\\nas\x`},
		"another kind of storage":          {"cloud", ""},
	} {
		if _, err := e.host.Setup(ctx, s.Token, c[0], c[1]); !errors.Is(err, host.ErrInvalid) {
			t.Errorf("Setup with %s = %v, want ErrInvalid", what, err)
		}
	}
	if pc, err = e.host.Setup(ctx, s.Token, cluster.StorageServer, ""); err != nil || pc.Storage != cluster.StorageServer ||
		pc.RepositoryRoot != filepath.Join(e.host.Root(), pc.Name) || pc.RepositoryID == "" {
		t.Fatalf("Setup back to the server = %+v, %v", pc, err)
	}

	// Once there is a backup, the place of the content is fixed.
	src, err := e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "Documents", RootPath: `C:\Users\ann\Documents`})
	if err != nil {
		t.Fatal(err)
	}
	beginPoint(t, e.catalogOf(pc), src.ID)
	if _, err := e.host.Setup(ctx, s.Token, cluster.StorageFolder, `\\nas\backup\ann`); !errors.Is(err, host.ErrStorageFixed) {
		t.Fatalf("Setup after a backup = %v, want ErrStorageFixed", err)
	}
	if pc, err = e.host.Setup(ctx, s.Token, cluster.StorageServer, ""); err != nil || pc.Storage != cluster.StorageServer {
		t.Fatalf("Setup to where it is already = %+v, %v; want nothing to change", pc, err)
	}
}

func TestTheFoldersOfAClient(t *testing.T) {
	e := newEnv(t)
	s, err := e.signIn("E100", "PC", "A", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.host.Sync(ctx, s.Token, host.Presence{Version: "1.4.0", RestoreRoot: `D:\Restores`}); err != nil {
		t.Fatal(err)
	}
	hourly, ten := 60, 10
	docs, err := e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "Documents", RootPath: `C:\Users\ann\Documents`,
		Excludes: []string{"*.tmp"}, ScheduleMinutes: &hourly, MaxVersions: &ten})
	if err != nil || docs.Name != "Documents" || !docs.Enabled || docs.CreatedBy != "E100" || docs.ScheduleMinutes == nil || *docs.ScheduleMinutes != 60 {
		t.Fatalf("AddSource = %+v, %v", docs, err)
	}
	for what, root := range map[string]string{
		"a folder inside another one": `C:\Users\ann\Documents\Work`,
		"the restore folder":          `D:\Restores`,
		"a network share":             `\\nas\ann`,
	} {
		if _, err := e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "X", RootPath: root}); !errors.Is(err, backup.ErrInvalidSource) {
			t.Errorf("AddSource with %s = %v, want ErrInvalidSource", what, err)
		}
	}
	pics, err := e.host.AddSource(ctx, s.Token, host.SourceRequest{Name: "Pictures", RootPath: `C:\Users\ann\Pictures`})
	if err != nil {
		t.Fatal(err)
	}
	if _, list, err := e.host.Sources(ctx, s.Token); err != nil || len(list) != 2 {
		t.Fatalf("Sources = %d, %v", len(list), err)
	}

	// Renamed, switched off, and the folder changed before the first backup.
	got, err := e.host.UpdateSource(ctx, s.Token, pics.ID, host.SourceRequest{Name: "Photos", RootPath: `E:\Photos`}, false)
	if err != nil || got.Name != "Photos" || got.RootPath != `E:\Photos` || got.Enabled || got.MaxVersions != nil {
		t.Fatalf("UpdateSource = %+v, %v", got, err)
	}
	// A limit is raised; a lower one, or one on a folder that had none, would delete versions and is refused for now.
	twenty := 20
	if got, err := e.host.UpdateSource(ctx, s.Token, docs.ID, host.SourceRequest{Name: "Documents", Excludes: []string{"*.tmp"}, ScheduleMinutes: &hourly, MaxVersions: &twenty}, true); err != nil || got.MaxVersions == nil || *got.MaxVersions != 20 {
		t.Fatalf("raising a limit = %+v, %v", got, err)
	}
	for what, c := range map[string]struct {
		id  int64
		max *int
	}{"a lower limit": {docs.ID, &ten}, "a limit on a folder that had none": {pics.ID, &ten}} {
		if _, err := e.host.UpdateSource(ctx, s.Token, c.id, host.SourceRequest{Name: "X", MaxVersions: c.max}, true); !errors.Is(err, host.ErrLimitLowered) {
			t.Errorf("%s = %v, want ErrLimitLowered", what, err)
		}
	}
	// An update sends every setting: a limit left out is no limit, which is a raise.
	if got, err := e.host.UpdateSource(ctx, s.Token, docs.ID, host.SourceRequest{Name: "Documents", Excludes: []string{"*.tmp"}}, true); err != nil || got.MaxVersions != nil || got.ScheduleMinutes != nil {
		t.Fatalf("an update without the limit and the schedule = %+v, %v; want both gone", got, err)
	}
	if _, err := e.host.UpdateSource(ctx, s.Token, 9999, host.SourceRequest{Name: "X"}, true); !errors.Is(err, host.ErrNoSuchSource) {
		t.Fatalf("UpdateSource of a folder that does not exist = %v, want ErrNoSuchSource", err)
	}
	// After the first backup the folder is fixed; the rest can still change.
	beginPoint(t, e.catalogOf(s.PC), pics.ID)
	if _, err := e.host.UpdateSource(ctx, s.Token, pics.ID, host.SourceRequest{Name: "Photos", RootPath: `F:\Photos`}, true); !errors.Is(err, backup.ErrInvalidSource) {
		t.Fatalf("changing the folder after a backup = %v, want ErrInvalidSource", err)
	}
	if got, err = e.host.UpdateSource(ctx, s.Token, pics.ID, host.SourceRequest{Name: "Photos 2"}, true); err != nil || got.Name != "Photos 2" || !got.Enabled || got.RootPath != `E:\Photos` {
		t.Fatalf("a change after a backup that keeps the folder = %+v, %v", got, err)
	}

	// What happened to the folders is in the audit trail of the client, by its owner.
	var creates, updates int
	if err := e.catalogOf(s.PC).QueryRow(ctx, `SELECT count(*) FILTER (WHERE action = 'source.create'), count(*) FILTER (WHERE action = 'source.update')
		FROM audit_events WHERE actor = 'E100'`).Scan(&creates, &updates); err != nil || creates != 2 || updates != 4 {
		t.Fatalf("audit events of the client = %d created, %d updated, %v; want 2 and 4", creates, updates, err)
	}
	if _, _, err := e.host.Sources(ctx, s.Token+"x"); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatalf("Sources with a wrong sign-in = %v", err)
	}
}
