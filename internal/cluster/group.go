package cluster

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"timevault/internal/db"
	"timevault/internal/service"
)

const (
	// peerConns is the size of the read pool that is opened for each other server: a page reads one thing at a time.
	peerConns = 3
	// peerStatementTimeout ends a read of another server's schema that takes too long, so a slow server cannot hold the
	// pages of this one.
	peerStatementTimeout = 15 * time.Second
)

// State is how a server of the register looks to this one.
type State string

const (
	// StateOnline: it reported a short while ago.
	StateOnline State = "online"
	// StateOffline: it has not reported for a couple of minutes. Its history can still be read from the database.
	StateOffline State = "offline"
	// StateWaiting: it is registered but has not reported yet, so nothing is known about its version.
	StateWaiting State = "waiting"
	// StateIncompatible: it speaks another read contract than this program, so its schema is not read.
	StateIncompatible State = "incompatible"
)

// Entry is a server of the register and how it looks.
type Entry struct {
	Server
	// Self is the server that is running this program.
	Self  bool
	State State
	// Client is the client on a person's computer that the entry is, nil for a server. Its folders are private: the pages
	// decide who may see them by its owner and the grants of each folder, never by being an administrator.
	Client *PC
}

// Readable says whether the history of the server can be read from the database: it is this server, or it reported the read
// contract that this program speaks, whether it is online or not.
func (e Entry) Readable() bool {
	return e.Self || e.State == StateOnline || e.State == StateOffline
}

// Live is whether the live view, the search and the content of the versions of another server's folders can be asked of
// that server, and if not, why not.
type Live string

const (
	// LiveOK: the server is online and answers the server-to-server API.
	LiveOK Live = "ok"
	// LiveOffline: the server has not reported for a couple of minutes.
	LiveOffline Live = "offline"
	// LiveNotCallable: the server runs a version before 1.2.0, or has no key or no address (see the runbook).
	LiveNotCallable Live = "not_callable"
)

// Live says whether the live part of the folders of the server can be asked of it. It is LiveOK for this server.
func (e Entry) Live() Live {
	switch {
	case e.Self:
		return LiveOK
	case e.State != StateOnline:
		return LiveOffline
	case e.API != PeerAPI || e.APIURL == "" || e.PublicKey == "":
		return LiveNotCallable
	}
	return LiveOK
}

func stateOf(s Server, self bool) State {
	switch {
	case self:
		return StateOnline
	case s.Contract == 0:
		return StateWaiting
	case s.Contract != Contract:
		return StateIncompatible
	case s.LastSeen == nil || s.SeenAgo > OnlineWithin:
		return StateOffline
	}
	return StateOnline
}

// Errors of reading another server.
var (
	// ErrUnknownServer: the register has no such server.
	ErrUnknownServer = errors.New("cluster: no such server")
	// ErrSelf: the server asked for is the one that runs the program, which reads its own schema directly.
	ErrSelf = errors.New("cluster: that is this server")
	// ErrUnreachable: the read pool of the server could not be opened.
	ErrUnreachable = errors.New("cluster: the schema of that server cannot be read")
)

// NotReadableError says that a server is in the register but its history is not read: it has not reported yet, or it speaks a
// read contract that this program does not know.
type NotReadableError struct{ Entry Entry }

func (e *NotReadableError) Error() string {
	return fmt.Sprintf("cluster: the history of server %s is not read (%s)", e.Entry.Name, e.Entry.State)
}

// Options builds a Group.
type Options struct {
	// Pool is the pool of this server: its schema is the one that is looked up in the register.
	Pool *pgxpool.Pool
	// URL is the connection URL of the database, for the read pools of the other servers.
	URL string
	// Report says what this server tells the register about itself each time it reports.
	Report func() Report
	Log    *slog.Logger
	// Every is how often this server reports; zero means HeartbeatEvery.
	Every time.Duration
	// Registry is the schema of the register; empty means db.RegistrySchema. Only tests set it.
	Registry string
	// Key is the private key of this server (TIMEVAULT_CLUSTER_KEY): with it the server calls the other servers and answers
	// their calls. Without it this server neither calls nor answers, and the other servers show only the history of its
	// folders.
	Key ed25519.PrivateKey
}

// Group is this server as a member of a group of servers that share a database: it reports that it is alive, lists the
// servers, and gives the readers of the others.
type Group struct {
	reg    *Registry
	url    string
	report func() Report
	log    *slog.Logger
	every  time.Duration
	schema string
	name   string

	failing atomic.Bool
	mu      sync.Mutex
	peers   map[string]*peer

	// client calls the other servers and verifier checks their calls; both are nil without a key.
	client   *Client
	verifier *Verifier
	keysMu   sync.Mutex
	keys     map[string]ed25519.PublicKey
	keysAt   time.Time
}

type peer struct {
	schema string
	pool   *pgxpool.Pool
}

// Open returns the Group of this server, or nil when it is on its own: the register is not installed, or this server's
// schema is not in it. Nothing is asked of a server that is on its own, and it runs as it always did. A register that cannot
// be read is not an error either, because the service must start (it is told in the log); the group is what is lost.
func Open(ctx context.Context, o Options) (*Group, error) {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	schema, err := db.CurrentSchema(ctx, o.Pool)
	if err != nil {
		return nil, err
	}
	reg := NewRegistry(o.Pool, o.Registry)
	exists, err := reg.Exists(ctx)
	if err == nil && exists {
		// The register gets the columns that this version reports in. An account that may not change it (one account for each
		// server, with the register owned by another) leaves it as it is: the server then reads and reports the columns it
		// has, and the owner of the register upgrades it with "timevault-server cluster register".
		if applied, uerr := Upgrade(ctx, o.URL, o.Registry); uerr != nil {
			log.Warn("the register of the servers could not be upgraded for this version, so the live view of other servers' folders "+
				`is not offered until it is: run "timevault-server cluster upgrade" with the account that owns the register`, "error", uerr)
		} else if len(applied) > 0 {
			log.Info("the register of the servers was upgraded", "migrations", applied)
		}
		if err = reg.Detect(ctx); err == nil {
			var servers []Server
			if servers, err = reg.List(ctx); err == nil {
				for _, s := range servers {
					if s.Schema == schema {
						g := &Group{reg: reg, url: o.URL, report: o.Report, log: log, every: o.Every, schema: schema, name: s.Name, peers: map[string]*peer{}}
						if g.every <= 0 {
							g.every = HeartbeatEvery
						}
						if g.report == nil {
							g.report = func() Report { return Report{} }
						}
						if len(o.Key) == ed25519.PrivateKeySize {
							g.client = NewClient(s.Name, o.Key)
							g.verifier = NewVerifier(s.Name, g.publicKey, nil)
						}
						g.beat(ctx)
						return g, nil
					}
				}
			}
		}
	}
	if err != nil {
		log.Warn("the register of the servers cannot be read, so this server runs on its own; the other servers will not see it", "error", err)
	}
	return nil, nil
}

// Name is the name of this server in the register.
func (g *Group) Name() string { return g.name }

// Schema is the schema of this server.
func (g *Group) Schema() string { return g.schema }

// Registry is the register of the group, for a server that keeps the clients on people's computers (internal/host).
func (g *Group) Registry() *Registry { return g.reg }

// beat reports to the register; a failure is told once, and its end too.
func (g *Group) beat(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A register that another server upgraded is used fully from the next report on.
	if !g.reg.PeerColumns() || !g.reg.ClientColumns() {
		if err := g.reg.Detect(ctx); err != nil {
			g.log.Debug("the columns of the register could not be looked at", "error", err)
		}
	}
	rep := g.report()
	if g.client == nil {
		rep.APIURL, rep.PublicKey, rep.API = "", "", 0
	}
	ok, err := g.reg.Heartbeat(ctx, g.schema, rep)
	switch {
	case err != nil:
		if !g.failing.Swap(true) {
			g.log.Warn("this server could not report to the register of the servers, so the other servers see it as offline until it can", "error", err)
		}
	case !ok:
		if !g.failing.Swap(true) {
			g.log.Warn("this server is no longer in the register of the servers: register it again with \"timevault-server cluster register\"")
		}
	default:
		if g.failing.Swap(false) {
			g.log.Info("this server reports to the register of the servers again")
		}
	}
}

// Run reports until ctx ends.
func (g *Group) Run(ctx context.Context) {
	t := time.NewTicker(g.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			g.beat(ctx)
		}
	}
}

// Entries describes servers of the register as they look to the server whose schema is selfSchema.
func Entries(servers []Server, selfSchema string) []Entry {
	out := make([]Entry, len(servers))
	for i, s := range servers {
		self := s.Schema == selfSchema
		out[i] = Entry{Server: s, Self: self, State: stateOf(s, self)}
	}
	return out
}

// Servers lists the servers of the register, this one included, with how each looks now.
func (g *Group) Servers(ctx context.Context) ([]Entry, error) {
	servers, err := g.reg.List(ctx)
	if err != nil {
		return nil, err
	}
	return Entries(servers, g.schema), nil
}

// Clients lists the clients on people's computers of the register, by name, with how each looks. It is empty while the
// register does not have them (version 3).
func (g *Group) Clients(ctx context.Context) ([]Entry, error) {
	if !g.reg.ClientColumns() {
		return nil, nil
	}
	pcs, err := g.reg.PCs(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(pcs))
	for i := range pcs {
		pc := pcs[i]
		state := pc.State()
		if pc.Contract != PCContract {
			state = StateIncompatible
		}
		out[i] = Entry{Server: pc.Server, State: state, Client: &pc}
	}
	return out, nil
}

// Reader returns the Reader of another server, or of a client, and how it looks. It is read from its schema in the database
// whether it is online or not; one that has not reported or that speaks another read contract is not read
// (*NotReadableError). The pool behind the reader is kept for the next call.
func (g *Group) Reader(ctx context.Context, name string) (*service.Reader, Entry, error) {
	entries, err := g.Servers(ctx)
	if err != nil {
		return nil, Entry{}, err
	}
	clients, err := g.Clients(ctx)
	if err != nil {
		return nil, Entry{}, err
	}
	for _, e := range append(entries, clients...) {
		if e.Name != name {
			continue
		}
		rd, err := g.ReaderOf(ctx, e)
		return rd, e, err
	}
	return nil, Entry{}, ErrUnknownServer
}

// ReaderOf is Reader for an entry that Servers returned, so that a page that reads several servers asks the register once.
func (g *Group) ReaderOf(ctx context.Context, e Entry) (*service.Reader, error) {
	switch {
	case e.Self:
		return nil, ErrSelf
	case !e.Readable():
		return nil, &NotReadableError{Entry: e}
	}
	pool, err := g.poolFor(ctx, e)
	if err != nil {
		return nil, err
	}
	roots := service.Roots{Repository: e.RepositoryRoot, Restore: e.RestoreRoot, RestoreDisplay: e.RestoreDisplayRoot}
	return service.NewReader(pool, func() service.Roots { return roots }), nil
}

// poolFor returns the read-only pool on the schema of a server, opening it the first time (or when the register names
// another schema for the server).
func (g *Group) poolFor(ctx context.Context, e Entry) (*pgxpool.Pool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.peers[e.Name]; p != nil {
		if p.schema == e.Schema {
			return p.pool, nil
		}
		p.pool.Close()
		delete(g.peers, e.Name)
	}
	pool, err := db.Connect(ctx, g.url, db.Options{MaxConns: peerConns, SearchPath: e.Schema, ReadOnly: true, StatementTimeout: peerStatementTimeout})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	g.peers[e.Name] = &peer{schema: e.Schema, pool: pool}
	return pool, nil
}

// Close closes the read pools of the other servers.
func (g *Group) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for name, p := range g.peers {
		p.pool.Close()
		delete(g.peers, name)
	}
}

// CanCall says whether this server has a key, so that it can call the other servers and answer them.
func (g *Group) CanCall() bool { return g.client != nil }

// Call calls an operation of the server called name for person (see Client.Do). The server is looked up in the register,
// so a call follows the state the server reports.
func (g *Group) Call(ctx context.Context, name, op, person string, timeout time.Duration, in, out any) error {
	if g.client == nil {
		return ErrNoKey
	}
	entries, err := g.Servers(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name == name && !e.Self {
			return g.client.Do(ctx, e, op, person, timeout, in, out)
		}
	}
	return ErrUnknownServer
}

// Verify checks a call that this server received (see Verifier.Verify). Without a key this server answers no call.
func (g *Group) Verify(ctx context.Context, r *http.Request, body []byte) (Call, error) {
	if g.verifier == nil {
		return Call{}, fmt.Errorf("%w: this server has no key", ErrUnauthenticated)
	}
	return g.verifier.Verify(ctx, r, body)
}

// keysFor is how long the public keys of the register are used before they are read again; a key that is not among them
// is looked for at once.
const keysFor = 15 * time.Second

// publicKey gives the public key of another server of the register that may call this one: it reports the API of this
// version and a key. A server that is not in the register, that is this one, or that has no key is not one.
func (g *Group) publicKey(ctx context.Context, name string) (ed25519.PublicKey, bool, error) {
	g.keysMu.Lock()
	defer g.keysMu.Unlock()
	if k, ok := g.keys[name]; ok && time.Since(g.keysAt) < keysFor {
		return k, true, nil
	}
	entries, err := g.Servers(ctx)
	if err != nil {
		return nil, false, err
	}
	keys := make(map[string]ed25519.PublicKey, len(entries))
	for _, e := range entries {
		if e.Self || e.API != PeerAPI {
			continue
		}
		if k, ok := ParsePublicKey(e.PublicKey); ok {
			keys[e.Name] = k
		}
	}
	g.keys, g.keysAt = keys, time.Now()
	k, ok := keys[name]
	return k, ok, nil
}
