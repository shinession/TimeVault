// Package host is the side of a server that keeps the clients on people's computers (docs/client-plan.md, 3.1 and 3.4).
// A client holds no database password: its host signs it in, registers it in the register of the servers, makes its schema
// and its repository folder, and reports for it. This package does that work; internal/server answers the calls of the
// protocol (internal/clientapi) with it.
package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/cluster"
	"timevault/internal/db"
	"timevault/internal/repository"
	"timevault/migrations"
)

// Errors of the host.
var (
	// ErrOtherHost: the client is kept by another server of the group. A client signs in to its own host only; moving a
	// client to another host is not part of this version.
	ErrOtherHost = errors.New("host: that client is kept by another server of the group")
	// ErrInvalid: what the computer sent is not usable (a name, a version, a folder or the id of the computer).
	ErrInvalid = errors.New("host: the request is not usable")
)

// checkField refuses a text with a control character or of more than max bytes, and an empty one when it is required.
func checkField(what, s string, required bool, max int) error {
	switch {
	case strings.IndexFunc(s, unicode.IsControl) >= 0:
		return fmt.Errorf("%w: the %s holds a control character", ErrInvalid, what)
	case len(s) > max:
		return fmt.Errorf("%w: the %s is longer than %d bytes", ErrInvalid, what, max)
	case required && strings.TrimSpace(s) == "":
		return fmt.Errorf("%w: the %s is missing", ErrInvalid, what)
	}
	return nil
}

// Options builds a Host.
type Options struct {
	// Registry is the register of the group, and Name the name of this server in it.
	Registry *cluster.Registry
	Name     string
	// URL is the connection URL of the database; the schema of a client is made and migrated with it.
	URL string
	// Root is the folder below which each client whose content is on this server has a repository folder of its own
	// (TIMEVAULT_CLIENT_ROOT).
	Root string
	Log  *slog.Logger
	// Now is the clock of the time limit of the jobs of the clients; nil means time.Now. Only tests set it.
	Now func() time.Time
	// MinFree is the free space that the disk of Root keeps: content that would leave less is refused (no_space). Zero
	// means DefaultMinFree.
	MinFree uint64
}

// seenEvery is how often a client that runs a job is recorded as there.
const seenEvery = 30 * time.Second

// DefaultMinFree is the free space that the disk of the clients keeps unless Options.MinFree says otherwise.
const DefaultMinFree = 1 << 30

// Host keeps the clients.
type Host struct {
	reg  *cluster.Registry
	name string
	url  string
	root string
	log  *slog.Logger

	// mu keeps two sign-ins of one client from making its schema at the same time.
	mu sync.Mutex

	// pools are the pools on the schemas of the clients that were used since the start, by schema. Each has at most
	// clientConns connections, and pgxpool closes a connection that has been idle for 30 minutes.
	poolsMu sync.Mutex
	pools   map[string]*pgxpool.Pool

	// recovered are the schemas whose jobs this process has looked at since it started (see ready); recoverMu keeps the
	// first use of a schema to one call at a time.
	recoverMu sync.Mutex
	recovered map[string]bool

	// active is the job that each client runs now, by the name of the client (jobs.go); gates are the gates of the sweep
	// of the repositories of the clients whose content is on this server, by name.
	jobsMu sync.Mutex
	active map[string]*running
	gates  map[string]*backup.Gate
	// finished is the last job that each computer finished, by the name of the client (Finish).
	finished map[string]ended

	// seenAt is when each client was last recorded as there by seen, by name.
	seenMu sync.Mutex
	seenAt map[string]time.Time

	// verifying are the verifications that this host runs, by client and job (verify.go); verifyOne lets one run at a time.
	verifyMu  sync.Mutex
	verifying map[verifyKey]context.CancelFunc
	verifyOne chan struct{}

	now func() time.Time

	// repos are the repositories of the clients whose content is on this server, by name (content.go).
	reposMu sync.Mutex
	repos   map[string]*repository.Store
	minFree uint64

	// restoreKey signs the confirmations of the restores that the pages plan (restore.go).
	restoreKey []byte

	// lines are the channels to the computers that listen, by the name of the client (listen.go).
	linesMu sync.Mutex
	lines   map[string]*line

	// bg is the work in the background (maintain.go); bgCtx ends when the host closes.
	bg       sync.WaitGroup
	bgCtx    context.Context
	bgCancel context.CancelFunc
}

// clientConns is the size of the pool of one client: a client runs one job at a time, whose source lock holds one
// connection while it runs, and asks one thing at a time.
const clientConns = 3

// New returns the Host. The register must have the clients (version 3).
func New(o Options) (*Host, error) {
	switch {
	case o.Registry == nil || o.Name == "":
		return nil, errors.New("host: a host needs the register of the servers and its name in it")
	case !o.Registry.ClientColumns():
		return nil, cluster.ErrRegisterTooOld
	case strings.TrimSpace(o.Root) == "":
		return nil, errors.New("host: the folder of the clients (TIMEVAULT_CLIENT_ROOT) is not set")
	}
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, fmt.Errorf("host: the folder of the clients: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("host: make the folder of the clients: %w", err)
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	minFree := o.MinFree
	if minFree == 0 {
		minFree = DefaultMinFree
	}
	h := &Host{reg: o.Registry, name: o.Name, url: o.URL, root: root, log: log, now: now, pools: map[string]*pgxpool.Pool{},
		recovered: map[string]bool{}, active: map[string]*running{}, gates: map[string]*backup.Gate{},
		finished: map[string]ended{}, seenAt: map[string]time.Time{}, verifying: map[verifyKey]context.CancelFunc{}, verifyOne: make(chan struct{}, 1),
		repos: map[string]*repository.Store{}, minFree: minFree, restoreKey: newRestoreKey()}
	h.bgCtx, h.bgCancel = context.WithCancel(context.Background())
	return h, nil
}

// Close stops the work in the background, ends the jobs that the clients run now, as failed, and closes the pools on the
// schemas of the clients.
func (h *Host) Close() {
	h.bgCancel()
	h.bg.Wait()
	h.endAll(context.Background(), "the server that keeps this computer stopped while the job ran")
	h.poolsMu.Lock()
	defer h.poolsMu.Unlock()
	for schema, p := range h.pools {
		p.Close()
		delete(h.pools, schema)
	}
}

// Name is the name of this server in the register.
func (h *Host) Name() string { return h.name }

// Root is the folder of the repositories of the clients.
func (h *Host) Root() string { return h.root }

// repositoryDir is the repository folder of a client whose content is on this server.
func (h *Host) repositoryDir(pc cluster.PC) string { return filepath.Join(h.root, pc.Name) }

// SignIn is what a sign-in asks for, after the account and its password were checked.
type SignIn struct {
	// Owner is the employee ID of the account that signed in, OwnerName its name.
	Owner, OwnerName string
	// Computer is the name of the computer, Machine the SHA-256 of its id, Version the version of the program on it.
	Computer, Machine, Version string
	// TakeOver names a client of the same account that this computer takes over; empty for none.
	TakeOver string
}

// Session is a client that signed in.
type Session struct {
	PC    cluster.PC
	Token string
	// TookOver says that the computer took the client over from another one, so every folder of the client was switched off.
	TookOver bool
}

// SignIn signs a computer in for an account that an administrator allowed: the client of the computer when the register
// knows it, the client named by TakeOver when the computer takes it over, or a new client. The schema and the repository
// folder of the client are made when they are missing. The errors are cluster.ErrNotAllowed, cluster.ErrMachineTaken,
// cluster.ErrNotOwner, ErrOtherHost, or a failure of the database or the disk.
func (h *Host) SignIn(ctx context.Context, in SignIn) (Session, error) {
	if err := cluster.ValidMachine(in.Machine); err != nil {
		return Session{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := errors.Join(checkField("name of the computer", in.Computer, true, 255), checkField("version", in.Version, false, 64),
		checkField("client to take over", in.TakeOver, false, 64)); err != nil {
		return Session{}, err
	}
	if _, err := h.reg.Account(ctx, in.Owner); err != nil {
		return Session{}, err
	}
	pc, err := h.reg.PCOfMachine(ctx, in.Machine)
	switch {
	case err == nil:
		// The computer is a client already: the same client again.
		if pc.Owner != in.Owner {
			return Session{}, cluster.ErrMachineTaken
		}
		if pc.Host != h.name {
			return Session{}, ErrOtherHost
		}
		return h.start(ctx, pc, in)
	case !errors.Is(err, cluster.ErrUnknownPC):
		return Session{}, err
	case in.TakeOver != "":
		return h.takeOver(ctx, in)
	}
	pc, err = h.reg.AddPC(ctx, cluster.NewPC{Host: h.name, Owner: in.Owner, OwnerName: in.OwnerName, Computer: in.Computer,
		Machine: in.Machine, By: "signin:" + in.Owner})
	if err != nil {
		return Session{}, err
	}
	h.log.Info("a computer became a client of this server", "client", pc.Name, "owner", pc.Owner, "schema", pc.Schema)
	return h.start(ctx, pc, in)
}

// takeOver gives a client of the account to the computer that signs in. Every folder of the client is switched off first,
// so that the empty folders of the new computer are not recorded as "everything was deleted" (docs/client-plan.md, 3.6).
func (h *Host) takeOver(ctx context.Context, in SignIn) (Session, error) {
	old, err := h.reg.PC(ctx, in.TakeOver)
	switch {
	case errors.Is(err, cluster.ErrUnknownPC):
		// Said the same way as a client of another account, so that the names of clients cannot be tried out.
		return Session{}, cluster.ErrNotOwner
	case err != nil:
		return Session{}, err
	case old.Owner != in.Owner:
		return Session{}, cluster.ErrNotOwner
	case old.Host != h.name:
		return Session{}, ErrOtherHost
	}
	if err := h.provision(ctx, old); err != nil {
		return Session{}, err
	}
	off, err := h.switchOff(ctx, old)
	if err != nil {
		return Session{}, err
	}
	token, err := h.reg.TakeOver(ctx, old.Name, in.Owner, in.Computer, in.Machine)
	if err != nil {
		return Session{}, err
	}
	h.log.Info("a computer took a client over", "client", old.Name, "owner", old.Owner, "folders_switched_off", off)
	pc, err := h.reg.PC(ctx, old.Name)
	if err != nil {
		return Session{}, err
	}
	if err := h.report(ctx, pc, in.Version, in.Computer, ""); err != nil {
		return Session{}, err
	}
	return Session{PC: pc, Token: token, TookOver: true}, nil
}

// start makes what the client needs, gives it a sign-in and reports it as there.
func (h *Host) start(ctx context.Context, pc cluster.PC, in SignIn) (Session, error) {
	if err := h.provision(ctx, pc); err != nil {
		return Session{}, err
	}
	token, err := h.reg.IssueToken(ctx, pc.Name, in.Computer)
	if err != nil {
		return Session{}, err
	}
	if err := h.report(ctx, pc, in.Version, in.Computer, ""); err != nil {
		return Session{}, err
	}
	if pc, err = h.reg.PC(ctx, pc.Name); err != nil {
		return Session{}, err
	}
	return Session{PC: pc, Token: token}, nil
}

// provision makes the schema of the client with the catalog of this version in it, and its repository folder when its
// content is on this server. It does nothing that is there already.
func (h *Host) provision(ctx context.Context, pc cluster.PC) error {
	if err := db.ValidSchemaName(pc.Schema); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	admin, err := db.Connect(ctx, h.url, db.Options{MaxConns: 1})
	if err != nil {
		return err
	}
	_, err = admin.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS `+pgx.Identifier{pc.Schema}.Sanitize())
	admin.Close()
	if err != nil {
		return fmt.Errorf("host: make the schema %s of the client %s: %w", pc.Schema, pc.Name, err)
	}
	pool, err := h.clientPool(ctx, pc)
	if err != nil {
		return err
	}
	if applied, err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		return fmt.Errorf("host: make the catalog of the client %s: %w", pc.Name, err)
	} else if len(applied) > 0 {
		h.log.Info("the catalog of a client was made or brought up to date", "client", pc.Name, "migrations", len(applied))
	}
	if pc.Storage == cluster.StorageServer {
		if _, err := repository.OpenWith(h.repositoryDir(pc), repository.Options{Chunked: true}); err != nil {
			return fmt.Errorf("host: make the repository folder of the client %s: %w", pc.Name, err)
		}
	}
	return nil
}

// clientPool is the pool on the schema of a client, opened the first time. The pool is kept until Close.
func (h *Host) clientPool(ctx context.Context, pc cluster.PC) (*pgxpool.Pool, error) {
	h.poolsMu.Lock()
	defer h.poolsMu.Unlock()
	if p := h.pools[pc.Schema]; p != nil {
		return p, nil
	}
	if err := db.ValidSchemaName(pc.Schema); err != nil {
		return nil, err
	}
	p, err := db.Connect(ctx, h.url, db.Options{MaxConns: clientConns, SearchPath: pc.Schema})
	if err != nil {
		return nil, err
	}
	h.pools[pc.Schema] = p
	return p, nil
}

// ready is the pool on the schema of a client, for everything but making the schema. The first time this process uses the
// schema, a job that is still marked running there belongs to an earlier process of this host, which ended while the
// computer ran it: the job is marked failed and its unfinished recovery points are aborted. No job of this process can be
// running there yet, because a job is claimed through ready.
func (h *Host) ready(ctx context.Context, pc cluster.PC) (*pgxpool.Pool, error) {
	pool, err := h.clientPool(ctx, pc)
	if err != nil {
		return nil, err
	}
	h.recoverMu.Lock()
	defer h.recoverMu.Unlock()
	if h.recovered[pc.Schema] {
		return pool, nil
	}
	tag, err := pool.Exec(ctx, `UPDATE jobs SET state = 'failed', finished_at = now(),
		error = 'interrupted: the server that keeps this computer restarted while the job ran' WHERE state = 'running'`)
	if err != nil {
		return nil, fmt.Errorf("host: look at the jobs of the client %s: %w", pc.Name, err)
	}
	points, err := catalog.NewStore(pool).RecoverStalePoints(ctx)
	if err != nil {
		return nil, fmt.Errorf("host: look at the recovery points of the client %s: %w", pc.Name, err)
	}
	if tag.RowsAffected() > 0 || points > 0 {
		h.log.Warn("jobs of a client were interrupted by a restart of this server", "client", pc.Name, "jobs", tag.RowsAffected(), "points", points)
	}
	h.recovered[pc.Schema] = true
	h.resumeVerifies(pc, pool)
	return pool, nil
}

// switchOff switches every folder of a client off and says how many were on.
func (h *Host) switchOff(ctx context.Context, pc cluster.PC) (int64, error) {
	pool, err := h.ready(ctx, pc)
	if err != nil {
		return 0, err
	}
	tag, err := pool.Exec(ctx, `UPDATE sources SET enabled = false WHERE enabled`)
	if err != nil {
		return 0, fmt.Errorf("host: switch the folders of the client %s off: %w", pc.Name, err)
	}
	return tag.RowsAffected(), nil
}

// report records in the register that the client is there, with what it says about itself.
func (h *Host) report(ctx context.Context, pc cluster.PC, version, computer, restoreRoot string) error {
	rep := cluster.PCReport{Version: version, Computer: computer, RestoreRoot: restoreRoot,
		RepositoryID: pc.RepositoryID, RepositoryRoot: pc.RepositoryRoot}
	switch {
	case pc.Storage == cluster.StorageServer && (pc.RepositoryID == "" || pc.RepositoryRoot != h.repositoryDir(pc)):
		// The id of the repository is read from its folder once; afterwards the register has it.
		rep.RepositoryRoot = h.repositoryDir(pc)
		if repo, err := repository.Open(rep.RepositoryRoot); err == nil {
			rep.RepositoryID = repo.ID()
		} else {
			h.log.Warn("the repository folder of a client cannot be opened", "client", pc.Name, "error", err)
		}
	case pc.Storage == cluster.StorageFolder && pc.RepositoryRoot != pc.StoragePath:
		// The repository is the shared folder, which only the client reaches; its id is not known here.
		rep.RepositoryRoot, rep.RepositoryID = pc.StoragePath, ""
	}
	if restoreRoot == "" {
		rep.RestoreRoot = pc.RestoreRoot
	}
	ok, err := h.reg.PCHeartbeat(ctx, pc.Name, rep)
	if err != nil {
		return err
	}
	if !ok {
		return cluster.ErrUnknownPC
	}
	return nil
}

// Client is the client of a sign-in, or cluster.ErrUnknownToken; ErrOtherHost when another server keeps it.
func (h *Host) Client(ctx context.Context, token string) (cluster.PC, error) {
	tok, err := h.reg.Authenticate(ctx, token)
	if err != nil {
		return cluster.PC{}, err
	}
	pc, err := h.reg.PC(ctx, tok.PC)
	switch {
	case errors.Is(err, cluster.ErrUnknownPC):
		return cluster.PC{}, cluster.ErrUnknownToken
	case err != nil:
		return cluster.PC{}, err
	case pc.Host != h.name:
		return cluster.PC{}, ErrOtherHost
	}
	return pc, nil
}

// Presence is what a client says when it asks its host (clientapi.SyncRequest).
type Presence struct {
	Version, Computer, RestoreRoot string
	// Idle says that the computer runs no job now.
	Idle bool
	// Checked are the folders whose schedule ran without a scan, because the index of the computer saw no change.
	Checked []int64
}

// maxChecked is the most folders in Presence.Checked.
const maxChecked = 1000

// Sync records that the client of a sign-in is there and returns it with its account.
func (h *Host) Sync(ctx context.Context, token string, p Presence) (cluster.PC, cluster.Account, error) {
	if err := errors.Join(checkField("version", p.Version, false, 64), checkField("name of the computer", p.Computer, false, 255),
		checkField("restore folder", p.RestoreRoot, false, 1024)); err != nil {
		return cluster.PC{}, cluster.Account{}, err
	}
	if len(p.Checked) > maxChecked {
		return cluster.PC{}, cluster.Account{}, fmt.Errorf("%w: at most %d folders in one call", ErrInvalid, maxChecked)
	}
	pc, err := h.Client(ctx, token)
	if err != nil {
		return cluster.PC{}, cluster.Account{}, err
	}
	if err := h.report(ctx, pc, p.Version, p.Computer, strings.TrimSpace(p.RestoreRoot)); err != nil {
		return cluster.PC{}, cluster.Account{}, err
	}
	if p.Idle {
		h.endLost(ctx, pc.Name)
	}
	if len(p.Checked) > 0 {
		pool, err := h.ready(ctx, pc)
		if err != nil {
			return cluster.PC{}, cluster.Account{}, err
		}
		for _, id := range p.Checked {
			if err := catalog.NewStore(pool).MarkRun(ctx, id); err != nil {
				return cluster.PC{}, cluster.Account{}, err
			}
		}
	}
	acct, err := h.reg.Account(ctx, pc.Owner)
	if err != nil {
		return cluster.PC{}, cluster.Account{}, err
	}
	if pc, err = h.reg.PC(ctx, pc.Name); err != nil {
		return cluster.PC{}, cluster.Account{}, err
	}
	return pc, acct, nil
}

// Revoke ends a sign-in and says whether it was there.
func (h *Host) Revoke(ctx context.Context, token string) (bool, error) {
	return h.reg.RevokeToken(ctx, token)
}
