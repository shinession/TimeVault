package host

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/cluster"
)

// The channel from the host to a computer (1.5.0, docs/client-plan.md 3.8). A computer has no fixed address and may have a
// firewall, so it keeps a call open (listen) that the host answers as soon as it has something for it: requests of the
// pages, which the computer answers with a call of its own (answer), or a wake-up when a job was queued that is to start
// at once. A held call instead of a WebSocket: nothing to add to the program or to the reverse proxy, and the same delay.

// ErrComputerOffline: the computer does not listen now (it is off, the program does not run, or it is older than 1.5.0).
var ErrComputerOffline = errors.New("host: the computer is not connected now")

// AnswerError is a request that the computer refused or could not do; Key is one of the keys of clientapi.Error.
type AnswerError struct {
	Key, Message string
}

func (e *AnswerError) Error() string {
	return "host: the computer answered " + e.Key + ": " + e.Message
}

const (
	// connectedFor is how long a computer counts as listening after its last listen ended: the time to make the next one.
	connectedFor = 10 * time.Second
	// maxPending bounds the requests that wait for one computer.
	maxPending = 64
)

// line is the channel to one computer.
type line struct {
	mu        sync.Mutex
	pending   []clientapi.Request
	waiting   map[string]chan clientapi.AnswerRequest
	wake      bool
	listening int
	seen      time.Time
	signal    chan struct{}
}

func (h *Host) lineOf(name string) *line {
	h.linesMu.Lock()
	defer h.linesMu.Unlock()
	if h.lines == nil {
		h.lines = map[string]*line{}
	}
	l, ok := h.lines[name]
	if !ok {
		l = &line{waiting: map[string]chan clientapi.AnswerRequest{}, signal: make(chan struct{}, 1)}
		h.lines[name] = l
	}
	return l
}

func (l *line) notify() {
	select {
	case l.signal <- struct{}{}:
	default:
	}
}

// connected says whether the computer listens now, or did a moment ago.
func (l *line) connected(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.listening > 0 || now.Sub(l.seen) < connectedFor
}

// Connected says whether a computer listens now.
func (h *Host) Connected(name string) bool { return h.lineOf(name).connected(h.now()) }

// Listen is the held call of a computer: it returns the requests that wait for it and whether to sync at once, or nothing
// after hold.
func (h *Host) Listen(ctx context.Context, token string, hold time.Duration) (clientapi.ListenAnswer, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return clientapi.ListenAnswer{}, err
	}
	h.seen(ctx, pc.Name)
	l := h.lineOf(pc.Name)
	l.mu.Lock()
	l.listening++
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.listening--
		l.seen = h.now()
		l.mu.Unlock()
	}()
	timer := time.NewTimer(hold)
	defer timer.Stop()
	for {
		l.mu.Lock()
		if len(l.pending) > 0 || l.wake {
			out := clientapi.ListenAnswer{Requests: l.pending, Wake: l.wake}
			l.pending, l.wake = nil, false
			l.mu.Unlock()
			return out, nil
		}
		l.mu.Unlock()
		select {
		case <-l.signal:
		case <-timer.C:
			return clientapi.ListenAnswer{Requests: []clientapi.Request{}}, nil
		case <-ctx.Done():
			return clientapi.ListenAnswer{}, ctx.Err()
		}
	}
}

// Answer takes the outcome of a request from the computer that it was made of.
func (h *Host) Answer(ctx context.Context, token string, a clientapi.AnswerRequest) error {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return err
	}
	l := h.lineOf(pc.Name)
	l.mu.Lock()
	ch, ok := l.waiting[a.ID]
	delete(l.waiting, a.ID)
	l.mu.Unlock()
	if !ok {
		// Asked by a page that gave up waiting, or not asked at all.
		return fmt.Errorf("%w: no request %q waits for an answer", ErrMissing, a.ID)
	}
	ch <- a
	return nil
}

// Ask makes a request of a computer and waits for its answer, decoded into out, until ctx ends. It returns
// ErrComputerOffline when the computer does not listen, and an *AnswerError when it refused.
func (h *Host) Ask(ctx context.Context, pc cluster.PC, req clientapi.Request, out any) error {
	l := h.lineOf(pc.Name)
	if !l.connected(h.now()) {
		return ErrComputerOffline
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	req.ID = hex.EncodeToString(id)
	ch := make(chan clientapi.AnswerRequest, 1)
	l.mu.Lock()
	if len(l.pending) >= maxPending {
		l.mu.Unlock()
		return fmt.Errorf("%w: too many requests wait for the computer", ErrBusy)
	}
	l.waiting[req.ID] = ch
	l.pending = append(l.pending, req)
	l.mu.Unlock()
	l.notify()
	select {
	case a := <-ch:
		if a.Error != nil {
			return &AnswerError{Key: a.Error.Key, Message: a.Error.Message}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(a.Result, out); err != nil {
			return fmt.Errorf("host: the answer of the computer is not what it should be: %w", err)
		}
		return nil
	case <-ctx.Done():
		l.mu.Lock()
		delete(l.waiting, req.ID)
		for i, p := range l.pending {
			if p.ID == req.ID {
				l.pending = append(l.pending[:i], l.pending[i+1:]...)
				break
			}
		}
		l.mu.Unlock()
		return fmt.Errorf("%w (%v)", ErrComputerOffline, ctx.Err())
	}
}

// Wake makes a computer that listens sync at once, so that a job queued for it on the pages starts now.
func (h *Host) Wake(name string) {
	l := h.lineOf(name)
	l.mu.Lock()
	l.wake = true
	l.mu.Unlock()
	l.notify()
}
