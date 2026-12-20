package cluster_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/cluster"
)

var (
	machineA = cluster.MachineHash("{11111111-1111-1111-1111-111111111111}")
	machineB = cluster.MachineHash("{22222222-2222-2222-2222-222222222222}")
	machineC = cluster.MachineHash("{33333333-3333-3333-3333-333333333333}")
)

func bytesOf(n int64) *int64 { return &n }

// newHostRegistry is a register of version 3 with one server, alpha, that keeps clients.
func newHostRegistry(t *testing.T) (*cluster.Registry, string, string, *pgxpool.Pool) {
	t.Helper()
	reg, schema, url, admin := newRegistry(t)
	ctx := context.Background()
	if err := reg.Register(ctx, "alpha", "tvtest_alpha", "me"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Detect(ctx); err != nil || !reg.ClientColumns() {
		t.Fatalf("Detect = %v, ClientColumns %v", err, reg.ClientColumns())
	}
	return reg, schema, url, admin
}

func addPC(t *testing.T, reg *cluster.Registry, owner, computer, machine string) cluster.PC {
	t.Helper()
	pc, err := reg.AddPC(context.Background(), cluster.NewPC{Host: "alpha", Owner: owner, Computer: computer, Machine: machine, By: "test"})
	if err != nil {
		t.Fatalf("AddPC(%s, %s): %v", owner, computer, err)
	}
	return pc
}

func TestTheNameOfAPCIsMadeFromItsComputer(t *testing.T) {
	for computer, want := range map[string]string{
		"DESKTOP-AB12CD":          "desktop-ab12cd",
		"  Laptop of Ann  ":       "laptop-of-ann",
		"PC.example.local":        "pc-example-local",
		"--x--":                   "x",
		"a__b":                    "a__b",
		"ÄÖÜ":                     "pc",
		"":                        "pc",
		strings.Repeat("ab-", 20): "ab-ab-ab-ab-ab-ab-ab-ab-ab-a",
	} {
		got := cluster.PCName(computer)
		if got != want {
			t.Errorf("PCName(%q) = %q, want %q", computer, got, want)
		}
		if err := cluster.ValidName(got); err != nil {
			t.Errorf("PCName(%q) = %q is not a usable name: %v", computer, got, err)
		}
	}
	if cluster.MachineHash(" {ABC} ") != cluster.MachineHash("{abc}") || len(machineA) != 64 || machineA == machineB {
		t.Fatal("MachineHash must ignore case and spaces, give 64 hex digits, and differ between computers")
	}
}

// The row of a client reports read contract 2, so a server up to 1.3.0 does not read it, and the register refuses it with
// contract 1. The servers of this version leave the clients out of the list of servers.
func TestAPCIsNotReadAsAServer(t *testing.T) {
	reg, schema, _, admin := newHostRegistry(t)
	ctx := context.Background()

	nc := cluster.NewPC{Host: "alpha", Owner: "E100", Computer: "DESKTOP-ANN", Machine: machineA, By: "test"}
	if _, err := reg.AddPC(ctx, nc); !errors.Is(err, cluster.ErrNotAllowed) {
		t.Fatalf("AddPC for an account that is not allowed = %v, want ErrNotAllowed", err)
	}
	if _, err := reg.AllowAccount(ctx, "E100", "Ann", 0, "admin"); err != nil {
		t.Fatal(err)
	}
	other := nc
	other.Host = "nobody"
	if _, err := reg.AddPC(ctx, other); !errors.Is(err, cluster.ErrUnknownServer) {
		t.Fatalf("AddPC with a host that is not a server = %v, want ErrUnknownServer", err)
	}
	pc, err := reg.AddPC(ctx, nc)
	if err != nil {
		t.Fatal(err)
	}
	if pc.Name != "desktop-ann" || pc.Schema != "tv_pc_desktop_ann" || pc.Contract != cluster.PCContract || pc.Host != "alpha" ||
		pc.Owner != "E100" || pc.OwnerName != "Ann" || pc.Computer != "DESKTOP-ANN" || pc.Machine != machineA ||
		pc.Storage != cluster.StorageServer || pc.State() != cluster.StateWaiting || pc.RegisteredBy != "test" {
		t.Fatalf("the new PC = %+v", pc)
	}

	servers, err := reg.List(ctx)
	if err != nil || len(servers) != 1 || servers[0].Name != "alpha" {
		t.Fatalf("List = %+v, %v; want the server only", servers, err)
	}
	// What a server of 1.3.0 reads: every row, with stateOf as it is in that version.
	rows, err := admin.Query(ctx, `SELECT name, schema, contract FROM `+schema+`.servers ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var all []cluster.Server
	for rows.Next() {
		var s cluster.Server
		if err := rows.Scan(&s.Name, &s.Schema, &s.Contract); err != nil {
			t.Fatal(err)
		}
		all = append(all, s)
	}
	for _, e := range cluster.Entries(all, "tvtest_alpha") {
		if e.Name == pc.Name && (e.State != cluster.StateIncompatible || e.Readable()) {
			t.Fatalf("a server of 1.3.0 sees the PC as %s, readable %v; want incompatible and not read", e.State, e.Readable())
		}
	}
	for _, stmt := range []string{
		`UPDATE ` + schema + `.servers SET contract = 1 WHERE name = 'desktop-ann'`,
		`UPDATE ` + schema + `.servers SET owner = '' WHERE name = 'desktop-ann'`,
		`INSERT INTO ` + schema + `.servers (name, schema, kind, host, owner, machine) VALUES ('x', 'tv_pc_x', 'client', 'alpha', 'E100', '` + machineC + `')`,
	} {
		if _, err := admin.Exec(ctx, stmt); err == nil {
			t.Errorf("the register accepted a client row that a server of 1.3.0 would read: %s", stmt)
		}
	}

	if _, err := reg.AddPC(ctx, nc); !errors.Is(err, cluster.ErrMachineTaken) {
		t.Fatalf("a second PC for the same computer = %v, want ErrMachineTaken", err)
	}
	// A name or a schema that is taken gets the next number.
	if got := addPC(t, reg, "E100", "ALPHA", machineB); got.Name != "alpha-2" || got.Schema != "tv_pc_alpha_2" {
		t.Fatalf("a computer named like the host = %s in %s", got.Name, got.Schema)
	}
	if got := addPC(t, reg, "E100", "desk-b", cluster.MachineHash("4")); got.Schema != "tv_pc_desk_b" {
		t.Fatalf("desk-b = %s in %s", got.Name, got.Schema)
	}
	if got := addPC(t, reg, "E100", "desk_b", cluster.MachineHash("5")); got.Name != "desk_b-2" || got.Schema != "tv_pc_desk_b_2" {
		t.Fatalf("desk_b, whose schema is taken = %s in %s", got.Name, got.Schema)
	}

	for what, bad := range map[string]cluster.NewPC{
		"a machine that is not a hash":      {Host: "alpha", Owner: "E100", Computer: "C", Machine: "{1111}"},
		"no computer":                       {Host: "alpha", Owner: "E100", Machine: machineC},
		"a shared folder without its path":  {Host: "alpha", Owner: "E100", Computer: "C", Machine: machineC, Storage: cluster.StorageFolder},
		"a path with content on the host":   {Host: "alpha", Owner: "E100", Computer: "C", Machine: machineC, StoragePath: `\\nas\pc`},
		"an unknown kind of storage":        {Host: "alpha", Owner: "E100", Computer: "C", Machine: machineC, Storage: "cloud"},
		"a control character in a computer": {Host: "alpha", Owner: "E100", Computer: "C\n", Machine: machineC},
	} {
		if _, err := reg.AddPC(ctx, bad); err == nil {
			t.Errorf("AddPC with %s was accepted", what)
		}
	}
	nas, err := reg.AddPC(ctx, cluster.NewPC{Host: "alpha", Owner: "E100", OwnerName: "Ann B.", Computer: "NAS-PC", Machine: machineC,
		Storage: cluster.StorageFolder, StoragePath: `\\nas\backup\ann`})
	if err != nil || nas.Storage != cluster.StorageFolder || nas.StoragePath != `\\nas\backup\ann` || nas.OwnerName != "Ann B." {
		t.Fatalf("a PC with its own shared folder = %+v, %v", nas, err)
	}

	// The host reports for its clients.
	if ok, err := reg.PCHeartbeat(ctx, "nobody", cluster.PCReport{Version: "1.4.0"}); err != nil || ok {
		t.Fatalf("a report for a client that is not registered = %v, %v", ok, err)
	}
	if ok, err := reg.PCHeartbeat(ctx, "alpha", cluster.PCReport{Version: "1.4.0"}); err != nil || ok {
		t.Fatalf("a report for a client that names a server = %v, %v; want false", ok, err)
	}
	rep := cluster.PCReport{Version: "1.4.0", Computer: "DESKTOP-ANN2", RepositoryID: "r-1", RepositoryRoot: `D:\Clients\desktop-ann`, RestoreRoot: `C:\Restores`, UsedBytes: bytesOf(12345)}
	if ok, err := reg.PCHeartbeat(ctx, pc.Name, rep); err != nil || !ok {
		t.Fatalf("PCHeartbeat = %v, %v", ok, err)
	}
	if _, err := reg.PCHeartbeat(ctx, pc.Name, cluster.PCReport{UsedBytes: bytesOf(-1)}); err == nil {
		t.Fatal("a negative space was accepted")
	}
	got, err := reg.PC(ctx, pc.Name)
	if err != nil || got.Version != "1.4.0" || got.Computer != "DESKTOP-ANN2" || got.RepositoryRoot != rep.RepositoryRoot ||
		got.RestoreRoot != rep.RestoreRoot || got.UsedBytes != 12345 || got.State() != cluster.StateOnline || got.Contract != cluster.PCContract {
		t.Fatalf("after a report: %+v, %v", got, err)
	}
	if byMachine, err := reg.PCOfMachine(ctx, machineA); err != nil || byMachine.Name != pc.Name {
		t.Fatalf("PCOfMachine = %+v, %v", byMachine, err)
	}
	if _, err := reg.PC(ctx, "alpha"); !errors.Is(err, cluster.ErrUnknownPC) {
		t.Fatalf("PC of a server = %v, want ErrUnknownPC", err)
	}
	if list, err := reg.PCs(ctx, "E100"); err != nil || len(list) != 5 {
		t.Fatalf("PCs of E100 = %d, %v", len(list), err)
	}
	if list, err := reg.PCs(ctx, "E999"); err != nil || len(list) != 0 {
		t.Fatalf("PCs of another account = %d, %v", len(list), err)
	}
}

func TestTheSpaceOfAnAccountIsTheSumOfItsPCs(t *testing.T) {
	reg, _, _, _ := newHostRegistry(t)
	ctx := context.Background()

	a, err := reg.AllowAccount(ctx, " E100 ", "Ann", 0, "admin")
	if err != nil || a.Owner != "E100" || a.QuotaBytes != cluster.DefaultQuota || a.AllowedBy != "admin" || a.UsedBytes != 0 || a.Clients != 0 {
		t.Fatalf("a new account = %+v, %v", a, err)
	}
	if a, err = reg.AllowAccount(ctx, "E100", "", 10<<30, "other"); err != nil || a.QuotaBytes != 10<<30 || a.OwnerName != "Ann" || a.AllowedBy != "admin" {
		t.Fatalf("a new limit = %+v, %v", a, err)
	}
	if a, err = reg.AllowAccount(ctx, "E100", "Ann C.", 0, "other"); err != nil || a.QuotaBytes != 10<<30 || a.OwnerName != "Ann C." {
		t.Fatalf("allowed again without a limit = %+v, %v; want the limit kept", a, err)
	}
	if _, err := reg.AllowAccount(ctx, "E100", "", -1, "admin"); err == nil {
		t.Fatal("a negative limit was accepted")
	}
	if _, err := reg.AllowAccount(ctx, "  ", "", 0, "admin"); err == nil {
		t.Fatal("an empty employee ID was accepted")
	}
	if _, err := reg.AllowAccount(ctx, "E200", "Bob", 0, "admin"); err != nil {
		t.Fatal(err)
	}

	one, two := addPC(t, reg, "E100", "one", machineA), addPC(t, reg, "E100", "two", machineB)
	for pc, used := range map[string]int64{one.Name: 3 << 30, two.Name: 4 << 30} {
		if ok, err := reg.PCHeartbeat(ctx, pc, cluster.PCReport{Version: "1.4.0", UsedBytes: bytesOf(used)}); err != nil || !ok {
			t.Fatalf("PCHeartbeat(%s) = %v, %v", pc, ok, err)
		}
	}
	if a, err = reg.Account(ctx, "E100"); err != nil || a.UsedBytes != 7<<30 || a.Clients != 2 {
		t.Fatalf("Account = %+v, %v; want 7 GiB in 2 clients", a, err)
	}
	accounts, err := reg.Accounts(ctx)
	if err != nil || len(accounts) != 2 || accounts[0].Owner != "E100" || accounts[1].Owner != "E200" || accounts[1].UsedBytes != 0 || accounts[1].Clients != 0 {
		t.Fatalf("Accounts = %+v, %v", accounts, err)
	}
	if _, err := reg.Account(ctx, "E999"); !errors.Is(err, cluster.ErrNotAllowed) {
		t.Fatalf("Account of an account that is not allowed = %v, want ErrNotAllowed", err)
	}

	// The host adds what it stores; a report without a space leaves it as it is, and the space never goes below zero.
	if err := reg.AddPCUsage(ctx, one.Name, 1<<30); err != nil {
		t.Fatal(err)
	}
	if ok, err := reg.PCHeartbeat(ctx, one.Name, cluster.PCReport{Version: "1.4.1"}); err != nil || !ok {
		t.Fatalf("PCHeartbeat = %v, %v", ok, err)
	}
	if a, err = reg.Account(ctx, "E100"); err != nil || a.UsedBytes != 8<<30 {
		t.Fatalf("after storing 1 GiB more = %+v, %v; want 8 GiB", a, err)
	}
	if err := reg.AddPCUsage(ctx, two.Name, -(10 << 30)); err != nil {
		t.Fatal(err)
	}
	if pc, err := reg.PC(ctx, two.Name); err != nil || pc.UsedBytes != 0 {
		t.Fatalf("after taking away more than there was = %+v, %v; want 0", pc, err)
	}
	if err := reg.AddPCUsage(ctx, "nobody", 1); !errors.Is(err, cluster.ErrUnknownPC) {
		t.Fatalf("AddPCUsage of no client = %v", err)
	}
}

func TestTheSignInsOfAPC(t *testing.T) {
	reg, schema, _, admin := newHostRegistry(t)
	ctx := context.Background()
	if _, err := reg.AllowAccount(ctx, "E100", "Ann", 0, "admin"); err != nil {
		t.Fatal(err)
	}
	pc := addPC(t, reg, "E100", "DESKTOP-ANN", machineA)

	token, err := reg.IssueToken(ctx, pc.Name, "DESKTOP-ANN")
	if err != nil || len(token) < 40 {
		t.Fatalf("IssueToken = %q, %v", token, err)
	}
	var stored []byte
	if err := admin.QueryRow(ctx, `SELECT token_sha256 FROM `+schema+`.client_tokens`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256([]byte(token)); !bytes.Equal(stored, sum[:]) {
		t.Fatal("the register must keep the SHA-256 of the sign-in, and nothing else of it")
	}
	got, err := reg.Authenticate(ctx, token)
	if err != nil || got.PC != pc.Name || got.Owner != "E100" || got.Computer != "DESKTOP-ANN" || got.LastUsedAt == nil ||
		time.Since(got.CreatedAt) > time.Minute {
		t.Fatalf("Authenticate = %+v, %v", got, err)
	}
	if again, err := reg.Authenticate(ctx, token); err != nil || again.LastUsedAt == nil || !again.LastUsedAt.Equal(*got.LastUsedAt) {
		t.Fatalf("a second use within a minute = %+v, %v; want the time of the first kept", again, err)
	}
	for _, bad := range []string{"", token + "x", strings.Repeat("a", 200)} {
		if _, err := reg.Authenticate(ctx, bad); !errors.Is(err, cluster.ErrUnknownToken) {
			t.Errorf("Authenticate(%.10q...) = %v, want ErrUnknownToken", bad, err)
		}
	}
	if _, err := reg.IssueToken(ctx, "nobody", ""); !errors.Is(err, cluster.ErrUnknownPC) {
		t.Fatalf("IssueToken for a client that is not registered = %v", err)
	}
	if _, err := reg.IssueToken(ctx, "alpha", ""); !errors.Is(err, cluster.ErrUnknownPC) {
		t.Fatalf("IssueToken for a server = %v, want ErrUnknownPC", err)
	}

	if ok, err := reg.RevokeToken(ctx, token); err != nil || !ok {
		t.Fatalf("RevokeToken = %v, %v", ok, err)
	}
	if _, err := reg.Authenticate(ctx, token); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatalf("a revoked sign-in = %v", err)
	}
	if ok, _ := reg.RevokeToken(ctx, token); ok {
		t.Fatal("revoking twice must say that it was not there")
	}

	first, _ := reg.IssueToken(ctx, pc.Name, "")
	if _, err := reg.IssueToken(ctx, pc.Name, ""); err != nil {
		t.Fatal(err)
	}
	if n, err := reg.RevokePCTokens(ctx, pc.Name); err != nil || n != 2 {
		t.Fatalf("RevokePCTokens = %d, %v", n, err)
	}
	if _, err := reg.Authenticate(ctx, first); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatal("a sign-in survived RevokePCTokens")
	}

	// An account that is no longer allowed loses its sign-ins at once, and gets no new ones; its PC stays.
	third, _ := reg.IssueToken(ctx, pc.Name, "")
	if ok, err := reg.DisallowAccount(ctx, "E100"); err != nil || !ok {
		t.Fatalf("DisallowAccount = %v, %v", ok, err)
	}
	if _, err := reg.Authenticate(ctx, third); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatal("a sign-in survived the end of its account")
	}
	if _, err := reg.IssueToken(ctx, pc.Name, ""); !errors.Is(err, cluster.ErrNotAllowed) {
		t.Fatalf("IssueToken for an account that is not allowed = %v, want ErrNotAllowed", err)
	}
	if _, err := reg.PC(ctx, pc.Name); err != nil {
		t.Fatalf("the PC must stay when its account is disallowed: %v", err)
	}

	// Taking the client out of the register ends its sign-ins.
	if _, err := reg.AllowAccount(ctx, "E100", "", 0, "admin"); err != nil {
		t.Fatal(err)
	}
	fourth, _ := reg.IssueToken(ctx, pc.Name, "")
	if ok, err := reg.Remove(ctx, pc.Name); err != nil || !ok {
		t.Fatalf("Remove = %v, %v", ok, err)
	}
	if _, err := reg.Authenticate(ctx, fourth); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatal("a sign-in survived the removal of its client")
	}
}

func TestANewComputerTakesOverAPC(t *testing.T) {
	reg, _, _, _ := newHostRegistry(t)
	ctx := context.Background()
	for _, owner := range []string{"E100", "E200"} {
		if _, err := reg.AllowAccount(ctx, owner, "", 0, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	old := addPC(t, reg, "E100", "OLD-PC", machineA)
	addPC(t, reg, "E100", "OTHER-PC", machineB)
	oldToken, err := reg.IssueToken(ctx, old.Name, "OLD-PC")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := reg.TakeOver(ctx, old.Name, "E200", "NEW-PC", machineC); !errors.Is(err, cluster.ErrNotOwner) {
		t.Fatalf("a take-over by another account = %v, want ErrNotOwner", err)
	}
	if _, err := reg.TakeOver(ctx, old.Name, "E100", "OTHER-PC", machineB); !errors.Is(err, cluster.ErrMachineTaken) {
		t.Fatalf("a take-over by a computer that is a client already = %v, want ErrMachineTaken", err)
	}
	if _, err := reg.Authenticate(ctx, oldToken); err != nil {
		t.Fatalf("a take-over that failed must change nothing: %v", err)
	}
	if _, err := reg.TakeOver(ctx, "nobody", "E100", "NEW-PC", machineC); !errors.Is(err, cluster.ErrUnknownPC) {
		t.Fatalf("a take-over of a client that is not registered = %v", err)
	}

	newToken, err := reg.TakeOver(ctx, old.Name, "E100", "NEW-PC", machineC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Authenticate(ctx, oldToken); !errors.Is(err, cluster.ErrUnknownToken) {
		t.Fatal("the sign-in of the old computer must end")
	}
	if tok, err := reg.Authenticate(ctx, newToken); err != nil || tok.PC != old.Name || tok.Computer != "NEW-PC" {
		t.Fatalf("the sign-in of the new computer = %+v, %v", tok, err)
	}
	pc, err := reg.PC(ctx, old.Name)
	if err != nil || pc.Machine != machineC || pc.Computer != "NEW-PC" || pc.Schema != old.Schema {
		t.Fatalf("the PC after the take-over = %+v, %v; want the new computer and the same schema", pc, err)
	}
}

// A register of version 2 (made by 1.2.0 or 1.3.0) gets the clients when it is upgraded; until then the functions of the
// clients refuse, and the servers keep working. The servers of 1.3.0 still register in it afterwards.
func TestARegisterOfVersion2GetsTheClientsWhenItIsUpgraded(t *testing.T) {
	reg, schema, url, admin := newRegistry(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`DROP TABLE ` + schema + `.client_tokens, ` + schema + `.client_accounts`,
		`ALTER TABLE ` + schema + `.servers DROP COLUMN kind CASCADE, DROP COLUMN host, DROP COLUMN owner CASCADE, DROP COLUMN owner_name,
			DROP COLUMN computer, DROP COLUMN machine CASCADE, DROP COLUMN storage CASCADE, DROP COLUMN storage_path CASCADE, DROP COLUMN used_bytes`,
		`DELETE FROM ` + schema + `.schema_migrations WHERE version = 3`,
	} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.Register(ctx, "alpha", "tvtest_alpha", "me"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Detect(ctx); err != nil || !reg.PeerColumns() || reg.ClientColumns() {
		t.Fatalf("Detect on a register of version 2 = %v, peer %v, clients %v", err, reg.PeerColumns(), reg.ClientColumns())
	}
	if _, err := reg.AllowAccount(ctx, "E100", "", 0, "admin"); !errors.Is(err, cluster.ErrRegisterTooOld) {
		t.Fatalf("AllowAccount in a register of version 2 = %v, want ErrRegisterTooOld", err)
	}
	if servers, err := reg.List(ctx); err != nil || len(servers) != 1 {
		t.Fatalf("List of a register of version 2 = %+v, %v", servers, err)
	}

	if applied, err := cluster.Upgrade(ctx, url, schema); err != nil || len(applied) != 1 || !strings.Contains(applied[0], "0003") {
		t.Fatalf("Upgrade = %v, %v", applied, err)
	}
	if err := reg.Detect(ctx); err != nil || !reg.ClientColumns() {
		t.Fatalf("Detect after the upgrade = %v, clients %v", err, reg.ClientColumns())
	}
	// A server of 1.3.0 registers with the columns it knows; the row is a server.
	if _, err := admin.Exec(ctx, `INSERT INTO `+schema+`.servers (name, schema, registered_by) VALUES ('beta', 'tvtest_beta', 'cli:old')`); err != nil {
		t.Fatalf("a registration as 1.3.0 makes it: %v", err)
	}
	if servers, err := reg.List(ctx); err != nil || len(servers) != 2 || servers[0].Name != "alpha" || servers[1].Name != "beta" {
		t.Fatalf("List after the upgrade = %+v, %v", servers, err)
	}
	if _, err := reg.AllowAccount(ctx, "E100", "", 0, "admin"); err != nil {
		t.Fatal(err)
	}
	if pc := addPC(t, reg, "E100", "PC", machineA); pc.Host != "alpha" {
		t.Fatalf("a PC after the upgrade = %+v", pc)
	}
}

// What a host needs in the register, as docs/client-plan.md lists it, is enough for everything it does for its clients, and
// does not let it give a client to another person.
func TestAHostWithTheDocumentedGrantsCanKeepClients(t *testing.T) {
	_, schema, url, admin := newHostRegistry(t)
	ctx := context.Background()
	var super bool
	if err := admin.QueryRow(ctx, `SELECT usesuper FROM pg_user WHERE usename = current_user`).Scan(&super); err != nil || !super {
		t.Skip("the test database account is not a superuser, so it cannot make a role to act as")
	}
	role := "tvtest_host_" + schema[len(schema)-10:]
	if _, err := admin.Exec(ctx, `CREATE ROLE `+role+` NOLOGIN`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP OWNED BY `+role)
		_, _ = admin.Exec(context.Background(), `DROP ROLE `+role)
	})
	for _, stmt := range []string{
		`GRANT USAGE ON SCHEMA ` + schema + ` TO ` + role,
		`GRANT SELECT, INSERT ON ` + schema + `.servers TO ` + role,
		`GRANT UPDATE (version, contract, repository_id, repository_root, restore_root, restore_display_root, last_seen, api_url, public_key, api,
			computer, machine, used_bytes, storage, storage_path) ON ` + schema + `.servers TO ` + role,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ` + schema + `.client_accounts, ` + schema + `.client_tokens TO ` + role,
	} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	cfg.ConnConfig.RuntimeParams["role"] = role
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	reg := cluster.NewRegistry(pool, schema)
	if err := reg.Detect(ctx); err != nil || !reg.ClientColumns() {
		t.Fatalf("Detect as the host = %v, clients %v", err, reg.ClientColumns())
	}
	if _, err := reg.AllowAccount(ctx, "E100", "Ann", 0, "admin"); err != nil {
		t.Fatalf("AllowAccount as the host: %v", err)
	}
	if _, err := reg.AllowAccount(ctx, "E100", "", 5<<30, "admin"); err != nil {
		t.Fatalf("a new limit as the host: %v", err)
	}
	pc := addPC(t, reg, "E100", "DESKTOP-ANN", machineA)
	if ok, err := reg.PCHeartbeat(ctx, pc.Name, cluster.PCReport{Version: "1.4.0", UsedBytes: bytesOf(1)}); err != nil || !ok {
		t.Fatalf("PCHeartbeat as the host = %v, %v", ok, err)
	}
	token, err := reg.IssueToken(ctx, pc.Name, "DESKTOP-ANN")
	if err != nil {
		t.Fatalf("IssueToken as the host: %v", err)
	}
	if _, err := reg.Authenticate(ctx, token); err != nil {
		t.Fatalf("Authenticate as the host: %v", err)
	}
	if _, err := reg.TakeOver(ctx, pc.Name, "E100", "NEW-PC", machineB); err != nil {
		t.Fatalf("TakeOver as the host: %v", err)
	}
	if _, err := reg.PCs(ctx, ""); err != nil {
		t.Fatalf("PCs as the host: %v", err)
	}
	if err := reg.SetPCStorage(ctx, pc.Name, cluster.StorageFolder, `\\nas\pc`); err != nil {
		t.Fatalf("SetPCStorage as the host: %v", err)
	}
	if _, err := reg.Accounts(ctx); err != nil {
		t.Fatalf("Accounts as the host: %v", err)
	}
	if ok, err := reg.DisallowAccount(ctx, "E100"); err != nil || !ok {
		t.Fatalf("DisallowAccount as the host = %v, %v", ok, err)
	}

	// Nothing more: the owner, the host and the kind of a row are not changed by a host, and it takes no row out.
	for _, stmt := range []string{
		`UPDATE ` + schema + `.servers SET owner = 'E999' WHERE name = '` + pc.Name + `'`,
		`UPDATE ` + schema + `.servers SET kind = 'server' WHERE name = '` + pc.Name + `'`,
		`UPDATE ` + schema + `.servers SET host = 'beta' WHERE name = '` + pc.Name + `'`,
		`DELETE FROM ` + schema + `.servers WHERE name = '` + pc.Name + `'`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Errorf("the host could run: %s", stmt)
		}
	}
}
