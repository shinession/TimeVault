package clientapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"timevault/internal/backup"
	"timevault/internal/client"
	"timevault/internal/clientapi"
	"timevault/internal/cluster"
	"timevault/internal/search"
	"timevault/internal/update"
)

// Autostart is the start of the program with Windows (a scheduled task with the highest rights); nil where there is none.
type Autostart interface {
	Enabled() bool
	Set(on bool) error
}

// Options is what an App needs.
type Options struct {
	Store *Store
	// Version is the version of this program, Computer the name of the computer, MachineID its id (MachineGuid).
	Version   string
	Computer  string
	MachineID string
	// DefaultRestoreRoot is the restore folder until the person chooses one.
	DefaultRestoreRoot string
	// HTTP makes the calls to the host; nil means a client that notices a lost connection within about a minute.
	HTTP *http.Client
	// OpenURL opens an address in the browser of the person (single sign-on, the pages of the host).
	OpenURL func(string) error
	// Index starts the search index of the computer over the folders that roots gives, until ctx ends, and returns its
	// provider; used unless the person switched the search off. Nil: the computer has no search.
	Index func(ctx context.Context, roots func(context.Context) ([]string, error)) search.Provider
	// Update replaces the program with the one the host offers (SelfUpdate); nil: no update. Restart is called when it
	// did: the program ends and starts again; it must return at once.
	Update    func(ctx context.Context, src update.Source, version string) error
	Restart   func()
	Autostart Autostart
	Log       *slog.Logger
	// OnChange is called when the View changed; it must return at once.
	OnChange func()
	// RunnerRetry is how long the runner waits after the host could not be reached; 0 means a minute.
	RunnerRetry time.Duration
	// SSOEvery is how often a single sign-on is asked about; 0 means a second.
	SSOEvery time.Duration
}

// Message is what the window says about the last action: Key names the text (the keys of clientapi.Error and the ones
// below), Detail is the text of the host or of the error.
type Message struct {
	OK     bool   `json:"ok"`
	Key    string `json:"key"`
	Detail string `json:"detail,omitempty"`
}

// The keys of Message besides those of clientapi.Error.
const (
	MsgConnected   = "connected"
	MsgSignedIn    = "signed_in"
	MsgSignedOut   = "signed_out"
	MsgEnded       = "sign_in_ended" // the host ended the sign-in
	MsgSaved       = "saved"
	MsgStarted     = "backup_started"
	MsgStopped     = "job_stopped"
	MsgUnreachable = "unreachable"
	MsgOldHost     = "old_host" // the host speaks another version of the protocol
	MsgNoFolder    = "no_folder"
	MsgBusy        = "busy_here" // another action of the window runs
	MsgSSOFailed   = "sso_failed"
	MsgInvalid     = "invalid"
	MsgFailed      = "failed"
)

// Phases of the window.
const (
	PhaseConnect = "connect" // no host yet
	PhaseSignIn  = "signin"  // a host, no sign-in
	PhaseReady   = "ready"
)

// View is what the window shows.
type View struct {
	Version   string `json:"version"`
	Computer  string `json:"computer"`
	Phase     string `json:"phase"`
	Host      string `json:"host,omitempty"`
	HostName  string `json:"host_name,omitempty"`
	Client    string `json:"client,omitempty"`
	Owner     string `json:"owner,omitempty"`
	OwnerName string `json:"owner_name,omitempty"`
	// Busy is the action that runs, Message what the last one said.
	Busy    string   `json:"busy,omitempty"`
	Message *Message `json:"message,omitempty"`
	// SSO is set while a single sign-on waits for the browser.
	SSO                *SSOView `json:"sso,omitempty"`
	RestoreRoot        string   `json:"restore_root"`
	Searchable         bool     `json:"searchable"`
	SearchAvailable    bool     `json:"search_available"`
	Autostart          bool     `json:"autostart"`
	AutostartAvailable bool     `json:"autostart_available"`
	TookOver           bool     `json:"took_over"`
	// UpdateBlocked: the host runs a newer version, and this program does not take it because the host does not offer it as a
	// signed release; the IT department installs the new version.
	UpdateBlocked bool `json:"update_blocked"`
	// NewFolder is what the form of a new folder proposes.
	NewFolder Folder        `json:"new_folder"`
	Language  string        `json:"language"`
	Status    client.Status `json:"status"`
	// Seq changes with every change of the view.
	Seq uint64 `json:"seq"`
}

// SSOView is a single sign-on that waits.
type SSOView struct {
	URL string `json:"url"`
}

// App is the program on the computer.
type App struct {
	o   Options
	log *slog.Logger

	mu      sync.Mutex
	busy    string
	msg     *Message
	sso     *SSOView
	runner  *client.Runner
	stopRun context.CancelFunc
	runDone chan struct{}
	seq     uint64
	ctx     context.Context
	closing bool
}

// New makes the program on the computer from its settings.
func New(o Options) *App {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.HTTP == nil {
		// No Timeout here: it would cut off a large file that takes longer to restore. client.Conn bounds each call.
		o.HTTP = &http.Client{Transport: transport()}
	}
	if o.SSOEvery <= 0 {
		o.SSOEvery = time.Second
	}
	return &App{o: o, log: o.Log, ctx: context.Background()}
}

func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	// A notebook that changed its network or slept holds connections that nobody answers any more.
	t.DialContext = (&net.Dialer{Timeout: 20 * time.Second,
		KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 20 * time.Second, Interval: 10 * time.Second, Count: 4}}).DialContext
	return t
}

// Start starts the work of a computer that is signed in. ctx ends it.
func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	a.startRunner()
}

// Close stops the work and waits for the runner to end, at most timeout.
func (a *App) Close(timeout time.Duration) {
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	a.stopRunner(timeout)
}

func (a *App) changed() {
	a.mu.Lock()
	a.seq++
	a.mu.Unlock()
	if a.o.OnChange != nil {
		a.o.OnChange()
	}
}

func (a *App) conn(s Settings) *client.Conn {
	return &client.Conn{Base: s.Host, Token: a.o.Store.Token(), HTTP: a.o.HTTP}
}

func (a *App) restoreRoot() string {
	if r := a.o.Store.Get().RestoreRoot; r != "" {
		return r
	}
	return a.o.DefaultRestoreRoot
}

// startRunner starts the runner when the computer is signed in and none runs.
func (a *App) startRunner() {
	s := a.o.Store.Get()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runner != nil || a.closing || s.Host == "" || a.o.Store.Token() == "" {
		return
	}
	r := client.NewRunner(client.RunnerConfig{
		Conn: a.conn(s), Version: a.o.Version, Computer: a.o.Computer, RestoreRoot: a.restoreRoot,
		Schedule: a.o.Store, Walks: a.o.Store, Update: a.o.Update, OnChange: a.changed, Log: a.log, Retry: a.o.RunnerRetry,
	})
	ctx, cancel := context.WithCancel(a.ctx)
	done := make(chan struct{})
	a.runner, a.stopRun, a.runDone = r, cancel, done
	// The listener answers the requests of the pages (the live view, the search) and wakes the runner for a job to start
	// at once (1.5.0). The index, unless the person switched the search off, covers the monitored folders. Backups read the
	// files as they are, as on a server: the client makes no snapshots (VSS) in this version.
	var provider search.Provider
	if !s.SearchOff && a.o.Index != nil {
		provider = a.o.Index(ctx, func(context.Context) ([]string, error) {
			var roots []string
			for _, src := range r.Status().Sources {
				roots = append(roots, src.RootPath)
			}
			return roots, nil
		})
	}
	// A scheduled backup asks the index first, and skips the scan of a folder in which nothing changed.
	if prober, ok := provider.(search.ChangeProber); ok {
		r.UseIndex(prober)
	}
	listener := client.NewListener(client.ListenerConfig{Conn: a.conn(s), Sources: func() []clientapi.Source { return r.Status().Sources },
		Search: provider, Wake: r.Wake, Log: a.log, Retry: a.o.RunnerRetry})
	go func() { _ = listener.Run(ctx) }()
	go func() {
		defer close(done)
		err := r.Run(ctx)
		if errors.Is(err, client.ErrUpdated) {
			a.mu.Lock()
			if a.runner == r {
				a.runner, a.stopRun, a.runDone = nil, nil, nil
			}
			a.mu.Unlock()
			if a.o.Restart != nil {
				a.o.Restart()
			}
			return
		}
		if errors.Is(err, client.ErrSignedOut) {
			a.log.Warn("the host ended the sign-in of this computer", "err", err)
			_ = a.o.Store.Update(func(s *Settings) { s.Token = "" })
			a.mu.Lock()
			if a.runner == r {
				a.runner, a.stopRun, a.runDone = nil, nil, nil
			}
			a.msg = &Message{Key: MsgEnded}
			a.mu.Unlock()
			a.changed()
		}
	}()
}

// stopRunner stops the runner and waits for it, at most timeout.
func (a *App) stopRunner(timeout time.Duration) {
	a.mu.Lock()
	stop, done := a.stopRun, a.runDone
	a.runner, a.stopRun, a.runDone = nil, nil, nil
	a.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-done:
	case <-time.After(timeout):
		a.log.Warn("the work of the program did not end in time")
	}
}

// restartRunner starts the runner again, so that a changed setting (the search) applies; a job that runs is stopped.
func (a *App) restartRunner() {
	a.stopRunner(30 * time.Second)
	a.startRunner()
}

// View is what the window shows now.
func (a *App) View() View {
	s := a.o.Store.Get()
	v := View{NewFolder: newFolder(), Version: a.o.Version, Computer: a.o.Computer, Host: s.Host, HostName: s.HostName, Client: s.Client, Owner: s.Owner,
		OwnerName: s.OwnerName, RestoreRoot: a.restoreRoot(), TookOver: s.TookOver, Language: s.Language,
		Searchable: a.o.Index != nil && !s.SearchOff, SearchAvailable: a.o.Index != nil}
	switch {
	case s.Host == "":
		v.Phase = PhaseConnect
	case a.o.Store.Token() == "":
		v.Phase = PhaseSignIn
	default:
		v.Phase = PhaseReady
	}
	if a.o.Autostart != nil {
		v.AutostartAvailable, v.Autostart = true, a.o.Autostart.Enabled()
	}
	a.mu.Lock()
	v.Busy, v.Seq = a.busy, a.seq
	if a.msg != nil {
		m := *a.msg
		v.Message = &m
	}
	if a.sso != nil {
		sso := *a.sso
		v.SSO = &sso
	}
	r := a.runner
	a.mu.Unlock()
	if r != nil {
		v.Status = r.Status()
	}
	if v.Status.Sources == nil {
		v.Status.Sources = []clientapi.Source{}
	}
	v.UpdateBlocked = update.Newer(v.Status.HostVersion, a.o.Version) && !v.Status.HostSigned
	return v
}

// errBusy: another action of the window runs.
var errBusy error = &invalidError{key: MsgBusy, detail: "another action runs"}

// do runs an action in the background: the window calls the actions on its own thread, which must not wait for the host.
// The outcome is in the View.
func (a *App) do(name string, f func(ctx context.Context) (*Message, error)) error {
	a.mu.Lock()
	if a.busy != "" {
		a.mu.Unlock()
		return errBusy
	}
	a.busy, a.msg = name, nil
	a.mu.Unlock()
	a.changed()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		m, err := f(ctx)
		if err != nil {
			m = messageOf(err)
			a.log.Info("an action of the window failed", "action", name, "err", err)
		}
		a.mu.Lock()
		a.busy, a.msg = "", m
		a.mu.Unlock()
		a.changed()
	}()
	return nil
}

// messageOf says an error for the window.
func messageOf(err error) *Message {
	var api *client.APIError
	var inv *invalidError
	switch {
	case errors.As(err, &api):
		return &Message{Key: api.Key, Detail: api.Message}
	case errors.As(err, &inv):
		return &Message{Key: inv.key, Detail: inv.detail}
	}
	if client.Unreachable(err) {
		return &Message{Key: MsgUnreachable, Detail: err.Error()}
	}
	return &Message{Key: MsgFailed, Detail: err.Error()}
}

// invalidError is a value from the window that cannot be used.
type invalidError struct{ key, detail string }

func (e *invalidError) Error() string { return e.key + ": " + e.detail }

func invalid(key, detail string) error { return &invalidError{key: key, detail: detail} }

// hosts are the addresses to try for what the person typed: that one, or, without http:// or https:// before it, first with
// https and then with http. The window shows the one that answered.
func hosts(address string) ([]string, error) {
	first, err := normalizeHost(address)
	if err != nil || strings.Contains(address, "://") {
		return []string{first}, err
	}
	return []string{first, "http://" + strings.TrimPrefix(first, "https://")}, nil
}

// normalizeHost makes the address of a host from what the person typed: http(s)://server[/path], without a trailing
// slash. An address without a scheme is taken as https.
func normalizeHost(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", invalid(MsgInvalid, "the address of the server is missing")
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", invalid(MsgInvalid, "the address of the server must be like https://server/tv")
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/"), nil
}

// helloTimeout is how long a host may take to say who it is.
const helloTimeout = 20 * time.Second

// Connect chooses the host: it has to keep clients and speak this version of the protocol.
func (a *App) Connect(address string) error {
	bases, err := hosts(address)
	if err != nil {
		return err
	}
	if a.o.Store.Token() != "" {
		return invalid(MsgInvalid, "sign out first")
	}
	return a.do("connect", func(ctx context.Context) (*Message, error) {
		var hello clientapi.HelloAnswer
		base, err := "", error(nil)
		for _, base = range bases {
			try, cancel := context.WithTimeout(ctx, helloTimeout)
			err = (&client.Conn{Base: base, HTTP: a.o.HTTP}).Call(try, clientapi.OpHello, struct{}{}, &hello)
			cancel()
			if err == nil || !client.Unreachable(err) {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		switch {
		case hello.API != clientapi.Version:
			return &Message{Key: MsgOldHost, Detail: fmt.Sprintf("the server speaks version %d of the protocol, this program %d", hello.API, clientapi.Version)}, nil
		case !hello.Accepts:
			return &Message{Key: clientapi.ErrNotAHost}, nil
		}
		if err := a.o.Store.Update(func(s *Settings) {
			if s.Host != base {
				s.Client = "" // a client of another host
			}
			s.Host, s.HostName = base, hello.Host
		}); err != nil {
			return nil, err
		}
		return &Message{OK: true, Key: MsgConnected, Detail: hello.Host}, nil
	})
}

// ForgetHost goes back to choosing a host; only without a sign-in.
func (a *App) ForgetHost() error {
	if a.o.Store.Token() != "" {
		return invalid(MsgInvalid, "sign out first")
	}
	if err := a.o.Store.Update(func(s *Settings) { s.Host, s.HostName = "", "" }); err != nil {
		return err
	}
	a.changed()
	return nil
}

func (a *App) machine() string { return cluster.MachineHash(a.o.MachineID) }

// takeOverName makes the name of the client to take over from what the person typed: the name of the old computer or of
// its client.
func takeOverName(typed string) string {
	if strings.TrimSpace(typed) == "" {
		return ""
	}
	return cluster.PCName(typed)
}

// signedIn keeps a sign-in and starts the work.
func (a *App) signedIn(in clientapi.SignInAnswer) (*Message, error) {
	sealed, err := a.o.Store.SealToken(in.Token)
	if err != nil {
		return nil, err
	}
	first := false
	if err := a.o.Store.Update(func(s *Settings) {
		if in.TookOver || in.Client != s.Client {
			// The schedule and the scans of another computer, or of another host, are not this one's: the folders have the same
			// numbers there.
			s.LastBackup, s.Walks, s.Retries = nil, nil, nil
		}
		s.Token, s.Client, s.Owner, s.OwnerName, s.TookOver = sealed, in.Client, in.Owner, in.OwnerName, in.TookOver
		if in.Host != "" {
			s.HostName = in.Host
		}
		first = !s.AutostartSet
		s.AutostartSet = true
	}); err != nil {
		return nil, err
	}
	if first && a.o.Autostart != nil {
		if err := a.o.Autostart.Set(true); err != nil {
			a.log.Warn("the start with Windows could not be set up", "err", err)
		}
	}
	a.startRunner()
	return &Message{OK: true, Key: MsgSignedIn, Detail: in.OwnerName}, nil
}

// SignIn signs the computer in with a company account and its password. takeOver names the old computer whose backups
// this one takes over, or is empty.
func (a *App) SignIn(login, password, takeOver string) error {
	s := a.o.Store.Get()
	if s.Host == "" {
		return invalid(MsgInvalid, "choose the server first")
	}
	if strings.TrimSpace(login) == "" || password == "" {
		return invalid(MsgInvalid, "the account and the password are needed")
	}
	return a.do("signin", func(ctx context.Context) (*Message, error) {
		var in clientapi.SignInAnswer
		err := (&client.Conn{Base: s.Host, HTTP: a.o.HTTP}).Call(ctx, clientapi.OpSignIn, clientapi.SignInRequest{
			Login: strings.TrimSpace(login), Password: password, Computer: a.o.Computer, Machine: a.machine(), Version: a.o.Version,
			TakeOver: takeOverName(takeOver)}, &in)
		if err != nil {
			return nil, err
		}
		return a.signedIn(in)
	})
}

// SignInWindows signs the computer in with the Windows account of the person: the sign-on page of the host opens in the
// browser, and the program asks the host until it is done.
func (a *App) SignInWindows(takeOver string) error {
	s := a.o.Store.Get()
	if s.Host == "" {
		return invalid(MsgInvalid, "choose the server first")
	}
	if a.o.OpenURL == nil {
		return invalid(MsgInvalid, "this program cannot open a browser")
	}
	return a.do("sso", func(ctx context.Context) (*Message, error) {
		conn := &client.Conn{Base: s.Host, HTTP: a.o.HTTP}
		var start clientapi.SSOStartAnswer
		if err := conn.Call(ctx, clientapi.OpSSOStart, struct{}{}, &start); err != nil {
			return nil, err
		}
		if err := a.o.OpenURL(start.URL); err != nil {
			return nil, fmt.Errorf("the browser could not be opened: %w", err)
		}
		a.mu.Lock()
		a.sso = &SSOView{URL: start.URL}
		a.mu.Unlock()
		a.changed()
		defer func() {
			a.mu.Lock()
			a.sso = nil
			a.mu.Unlock()
		}()
		expires := time.Duration(start.ExpiresIn) * time.Second
		if expires <= 0 {
			expires = 5 * time.Minute
		}
		ctx, cancel := context.WithTimeout(ctx, expires+5*time.Second)
		defer cancel()
		tick := time.NewTicker(a.o.SSOEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return &Message{Key: MsgSSOFailed, Detail: "expired"}, nil
			case <-tick.C:
			}
			var poll clientapi.SSOPollAnswer
			if err := conn.Call(ctx, clientapi.OpSSOPoll, clientapi.SSOPollRequest{Token: start.Token, Computer: a.o.Computer, Machine: a.machine(),
				Version: a.o.Version, TakeOver: takeOverName(takeOver)}, &poll); err != nil {
				return nil, err
			}
			switch poll.Status {
			case "pending":
				continue
			case "ok":
				if poll.SignIn == nil {
					return &Message{Key: MsgSSOFailed, Detail: "no sign-in"}, nil
				}
				return a.signedIn(*poll.SignIn)
			default:
				return &Message{Key: MsgSSOFailed, Detail: poll.Status}, nil
			}
		}
	})
}

// SignOut ends the sign-in of the computer on the host and here. Its backups stay on the host.
func (a *App) SignOut() error {
	s := a.o.Store.Get()
	return a.do("signout", func(ctx context.Context) (*Message, error) {
		a.stopRunner(30 * time.Second)
		if err := a.conn(s).Call(ctx, clientapi.OpRevoke, struct{}{}, nil); err != nil {
			var api *client.APIError
			if !errors.As(err, &api) || api.Key != clientapi.ErrUnauthenticated {
				a.log.Warn("the host could not be told of the sign-out", "err", err)
			}
		}
		if err := a.o.Store.Update(func(s *Settings) { s.Token, s.TookOver = "", false }); err != nil {
			return nil, err
		}
		return &Message{OK: true, Key: MsgSignedOut}, nil
	})
}

// Folder is a folder as the window sends it.
type Folder struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Path            string   `json:"path"`
	Excludes        []string `json:"excludes"`
	ScheduleMinutes int      `json:"schedule_minutes"` // 0: only when asked
	MaxVersions     int      `json:"max_versions"`     // 0: no limit
	KeepDeletedDays int      `json:"keep_deleted_days"`
	Enabled         bool     `json:"enabled"`
	ConfirmPrune    bool     `json:"confirm_prune"`
}

// newFolder is what the form of a new folder proposes: a backup a day, and what a server proposes for the excludes and the days
// that deleted files are kept.
func newFolder() Folder {
	return Folder{ScheduleMinutes: 24 * 60, KeepDeletedDays: backup.DefaultKeepDeletedDays, Excludes: backup.DefaultExcludes, Enabled: true}
}

func optional(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// request is the folder as the host takes it. cur is the folder as it is, nil for a new one: its place is only looked at on
// the disk when it is another one or the folder is switched on, so that a folder that is gone (deleted, or on a drive that is
// not there) can still be switched off and its other settings changed.
func (f Folder) request(cur *clientapi.Source) (clientapi.SourceRequest, error) {
	path := strings.TrimSpace(f.Path)
	if !filepath.IsAbs(path) {
		return clientapi.SourceRequest{}, invalid(MsgNoFolder, path)
	}
	path = filepath.Clean(path)
	if cur == nil || !strings.EqualFold(path, filepath.Clean(cur.RootPath)) || (f.Enabled && !cur.Enabled) {
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			return clientapi.SourceRequest{}, invalid(MsgNoFolder, path)
		}
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = filepath.Base(path)
	}
	var excludes []string
	for _, e := range f.Excludes {
		if e = strings.TrimSpace(e); e != "" {
			excludes = append(excludes, e)
		}
	}
	return clientapi.SourceRequest{Name: name, RootPath: path, Excludes: excludes, ScheduleMinutes: optional(f.ScheduleMinutes),
		MaxVersions: optional(f.MaxVersions), KeepDeletedDays: optional(f.KeepDeletedDays)}, nil
}

func (a *App) ready() (Settings, error) {
	s := a.o.Store.Get()
	if s.Host == "" || a.o.Store.Token() == "" {
		return s, invalid(MsgInvalid, "sign in first")
	}
	return s, nil
}

// folder is a folder of the computer as the runner last heard of it, nil when it does not know it.
func (a *App) folder(id int64) *clientapi.Source {
	a.mu.Lock()
	r := a.runner
	a.mu.Unlock()
	if r == nil {
		return nil
	}
	for _, src := range r.Status().Sources {
		if src.ID == id {
			return &src
		}
	}
	return nil
}

// wakeRunner makes the runner sync now, so that the window shows the change.
func (a *App) wakeRunner() {
	a.mu.Lock()
	r := a.runner
	a.mu.Unlock()
	if r != nil {
		r.Wake()
	}
}

// Refresh asks the host now what it has for the computer (jobs asked for on the pages, the space used).
func (a *App) Refresh() { a.wakeRunner() }

// AddFolder adds a folder of the computer to its backups. It has to be on this computer.
func (a *App) AddFolder(f Folder) error {
	s, err := a.ready()
	if err != nil {
		return err
	}
	req, err := f.request(nil)
	if err != nil {
		return err
	}
	return a.do("folder", func(ctx context.Context) (*Message, error) {
		if err := a.conn(s).Call(ctx, clientapi.OpSourceAdd, req, nil); err != nil {
			return nil, err
		}
		a.wakeRunner()
		return &Message{OK: true, Key: MsgSaved}, nil
	})
}

// UpdateFolder changes a folder: all of its settings, with whether it is on. A lower limit needs ConfirmPrune.
func (a *App) UpdateFolder(f Folder) error {
	s, err := a.ready()
	if err != nil {
		return err
	}
	req, err := f.request(a.folder(f.ID))
	if err != nil {
		return err
	}
	return a.do("folder", func(ctx context.Context) (*Message, error) {
		if err := a.conn(s).Call(ctx, clientapi.OpSourceUpdate, clientapi.SourceUpdateRequest{ID: f.ID, SourceRequest: req, Enabled: f.Enabled,
			ConfirmPrune: f.ConfirmPrune}, nil); err != nil {
			return nil, err
		}
		if f.Enabled {
			// A folder that the person switched on after the computer took the backups over has been checked.
			_ = a.o.Store.Update(func(s *Settings) { s.TookOver = false })
		}
		a.wakeRunner()
		return &Message{OK: true, Key: MsgSaved}, nil
	})
}

// BackUpNow asks for a backup of a folder now.
func (a *App) BackUpNow(source int64) error {
	if _, err := a.ready(); err != nil {
		return err
	}
	a.mu.Lock()
	r := a.runner
	a.mu.Unlock()
	if r == nil {
		return invalid(MsgInvalid, "the program does not work now")
	}
	return a.do("backup", func(ctx context.Context) (*Message, error) {
		if err := r.StartBackup(ctx, source); err != nil {
			return nil, err
		}
		return &Message{OK: true, Key: MsgStarted}, nil
	})
}

// StopJob stops the job that runs on this computer.
func (a *App) StopJob() error {
	a.mu.Lock()
	r := a.runner
	a.mu.Unlock()
	if r == nil || !r.Cancel() {
		return invalid(MsgInvalid, "no job runs")
	}
	a.mu.Lock()
	a.msg = &Message{OK: true, Key: MsgStopped}
	a.mu.Unlock()
	a.changed()
	return nil
}

// SetStorage chooses where the content of the computer is: on the host (server), or in a shared folder of its own
// (folder, \\server\share\folder). It can change only before the first backup.
func (a *App) SetStorage(kind, path string) error {
	s, err := a.ready()
	if err != nil {
		return err
	}
	req := clientapi.SetupRequest{Storage: kind}
	if kind == clientapi.StorageFolder {
		req.StoragePath = strings.TrimSpace(path)
	}
	return a.do("storage", func(ctx context.Context) (*Message, error) {
		if err := a.conn(s).Call(ctx, clientapi.OpSetup, req, nil); err != nil {
			return nil, err
		}
		a.wakeRunner()
		return &Message{OK: true, Key: MsgSaved}, nil
	})
}

// SetRestoreRoot chooses the folder below which restores are written: a folder on a local disk of this computer, made
// when it is missing. The host learns of it with the next sync.
func (a *App) SetRestoreRoot(path string) error {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
		return invalid(MsgNoFolder, path)
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(path, 0o755); err != nil {
		return invalid(MsgNoFolder, path)
	}
	if err := a.o.Store.Update(func(s *Settings) { s.RestoreRoot = path }); err != nil {
		return err
	}
	a.mu.Lock()
	a.msg = &Message{OK: true, Key: MsgSaved}
	a.mu.Unlock()
	a.wakeRunner()
	a.changed()
	return nil
}

// SetSearchable switches the search index of the computer on or off; it applies at once.
func (a *App) SetSearchable(on bool) error {
	if a.o.Index == nil {
		return invalid(MsgInvalid, "this program has no search")
	}
	if err := a.o.Store.Update(func(s *Settings) { s.SearchOff = !on }); err != nil {
		return err
	}
	go a.restartRunner()
	a.changed()
	return nil
}

// SetAutostart switches the start with Windows on or off.
func (a *App) SetAutostart(on bool) error {
	if a.o.Autostart == nil {
		return invalid(MsgInvalid, "the start with Windows is not available")
	}
	if err := a.o.Autostart.Set(on); err != nil {
		return err
	}
	a.changed()
	return nil
}

// SetLanguage chooses the language of the window: "", en or zh.
func (a *App) SetLanguage(lang string) error {
	if lang != "" && lang != "en" && lang != "zh" {
		return invalid(MsgInvalid, lang)
	}
	if err := a.o.Store.Update(func(s *Settings) { s.Language = lang }); err != nil {
		return err
	}
	a.changed()
	return nil
}

// HistoryURL is the page of the host with the backups of this computer.
func (a *App) HistoryURL() string {
	s := a.o.Store.Get()
	if s.Host == "" || s.Client == "" {
		return ""
	}
	return s.Host + "/backups?server=" + url.QueryEscape(s.Client)
}

// OpenHistory opens the backups of this computer on the pages of the host, where the person browses and restores them.
func (a *App) OpenHistory() error {
	u := a.HistoryURL()
	if u == "" || a.o.OpenURL == nil {
		return invalid(MsgInvalid, "sign in first")
	}
	return a.o.OpenURL(u)
}
