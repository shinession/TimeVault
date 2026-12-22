package winperm

import (
	"strings"
	"sync"
	"time"
)

// Manager holds the System and writes the permissions of folders one at a time, in the background: Windows passes a
// change on to every file below the folder, which takes minutes for a large one, longer than a request may wait. It is
// also a drainer of the automatic update (update.Drainer): the service does not restart for a new version while a
// change is being written, because a change that stops half way leaves the files below with the old permissions.
type Manager struct {
	sys System
	now func() time.Time

	mu      sync.Mutex
	drained bool
	current *Write
	last    map[string]Write // the last finished write of each folder (lower-case path), at most lastKept
}

// lastKept is how many finished writes the manager remembers; the audit log keeps them all.
const lastKept = 64

// Write is a change of the permissions of a folder that is being written or was written.
type Write struct {
	Path    string
	Actor   string
	Started time.Time
	Ended   time.Time // zero while it runs
	Err     error
	done    chan struct{}
}

// Running says whether the write has not finished yet.
func (w Write) Running() bool { return w.Ended.IsZero() }

// Done is closed when the write has finished.
func (w *Write) Done() <-chan struct{} { return w.done }

// NewManager makes the manager of a System; now is the clock (nil: time.Now).
func NewManager(sys System, now func() time.Time) *Manager {
	if now == nil {
		now = time.Now
	}
	return &Manager{sys: sys, now: now, last: map[string]Write{}}
}

// System is the computer.
func (m *Manager) System() System { return m.sys }

// Begin starts do in the background as the write of the permissions of path by actor, unless a write runs already
// (ErrBusy) or the service is about to restart (ErrDraining). finished, when given, runs in the background goroutine with
// the write when do has returned. The returned Write is finished when its Done is closed.
func (m *Manager) Begin(path, actor string, do func() error, finished func(Write)) (*Write, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.drained {
		return nil, ErrDraining
	}
	if m.current != nil {
		return nil, ErrBusy
	}
	w := &Write{Path: path, Actor: actor, Started: m.now(), done: make(chan struct{})}
	m.current = w
	go func() {
		err := do()
		m.mu.Lock()
		w.Ended, w.Err = m.now(), err
		m.current = nil
		if len(m.last) >= lastKept {
			oldest := ""
			for k, v := range m.last {
				if oldest == "" || v.Ended.Before(m.last[oldest].Ended) {
					oldest = k
				}
			}
			delete(m.last, oldest)
		}
		m.last[strings.ToLower(w.Path)] = *w
		m.mu.Unlock()
		if finished != nil {
			finished(*w)
		}
		close(w.done)
	}()
	return w, nil
}

// Current is the write that runs now, if any.
func (m *Manager) Current() (Write, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil {
		return Write{}, false
	}
	return *m.current, true
}

// Last is the last finished write of the permissions of a folder, if the manager remembers one.
func (m *Manager) Last(path string) (Write, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.last[strings.ToLower(path)]
	return w, ok
}

// Drain refuses new writes; a write that runs goes on.
func (m *Manager) Drain() {
	m.mu.Lock()
	m.drained = true
	m.mu.Unlock()
}

// Resume takes writes again.
func (m *Manager) Resume() {
	m.mu.Lock()
	m.drained = false
	m.mu.Unlock()
}

// Running is 1 while a write runs, else 0.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil {
		return 1
	}
	return 0
}
