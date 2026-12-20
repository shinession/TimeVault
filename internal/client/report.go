package client

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode"

	"timevault/internal/backup"
	"timevault/internal/clientapi"
	"timevault/internal/restore"
)

// Limits of the reports, as the host takes them (internal/host).
const (
	reportEvents     = 100
	reportMessageMax = 2000
	// keepEvents is the most lines that wait while the host cannot be reached, and reportTimeout how long one report may take.
	keepEvents    = 2000
	reportTimeout = 30 * time.Second
	// DefaultReportEvery is how often a JobReporter sends what it gathered; the host ends a job that is not reported for
	// two minutes.
	DefaultReportEvery = 5 * time.Second
)

// JobReporter is the backup.Reporter of a job that the computer runs: it gathers the phase, the progress and the lines of
// the log and sends them with jobs/report every Every, when 100 lines wait, and on Flush. The engine calls it without a
// context and does not look at errors, so the last error of a report is kept for Err. A report is tried once: when the host is
// not reached, its lines wait for the next one.
type JobReporter struct {
	conn  *Conn
	job   int64
	every time.Duration
	ctx   context.Context

	// sending keeps the reports in order.
	sending sync.Mutex

	mu       sync.Mutex
	phase    string
	progress any // a backup.Progress or a restore.Progress
	events   []clientapi.JobEvent
	last     time.Time
	err      error
	// canceled: the host said that somebody stopped the job on the pages.
	canceled bool
	// shownPhase and shownProgress are the last phase and progress, kept after they are sent, for the window (Shown).
	shownPhase    string
	shownProgress any
}

var _ backup.Reporter = (*JobReporter)(nil)

// NewJobReporter reports the job of a computer until ctx ends; every of 0 means DefaultReportEvery.
func NewJobReporter(ctx context.Context, conn *Conn, job int64, every time.Duration) *JobReporter {
	if every <= 0 {
		every = DefaultReportEvery
	}
	once := *conn
	once.RetryFor = 0
	return &JobReporter{conn: &once, job: job, every: every, ctx: ctx, last: time.Now()}
}

func (r *JobReporter) Phase(name string) {
	r.mu.Lock()
	r.phase, r.shownPhase = name, name
	r.mu.Unlock()
	r.maybeFlush()
}

func (r *JobReporter) Progress(p backup.Progress) { r.setProgress(p) }

func (r *JobReporter) setProgress(p any) {
	r.mu.Lock()
	r.progress, r.shownProgress = p, p
	r.mu.Unlock()
	r.maybeFlush()
}

// Restore is the reporter for a restore job: the same reports, with the progress of a restore.
func (r *JobReporter) Restore() restore.Reporter { return restoreReporter{r} }

type restoreReporter struct{ *JobReporter }

func (r restoreReporter) Progress(p restore.Progress) { r.setProgress(p) }

// Event keeps a line of the log; a control character is made a space and a long line is cut, as the host wants them.
func (r *JobReporter) Event(level, message string) {
	if level != "warn" && level != "error" {
		level = "info"
	}
	message = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\t' {
			return ' '
		}
		return c
	}, message)
	if len(message) > reportMessageMax {
		message = message[:reportMessageMax]
	}
	if strings.TrimSpace(message) == "" {
		return
	}
	r.mu.Lock()
	r.events = append(r.events, clientapi.JobEvent{Level: level, Message: message})
	full := len(r.events)%reportEvents == 0
	r.mu.Unlock()
	if full {
		_ = r.Flush(r.ctx)
		return
	}
	r.maybeFlush()
}

func (r *JobReporter) maybeFlush() {
	r.mu.Lock()
	due := time.Since(r.last) >= r.every
	r.mu.Unlock()
	if due {
		_ = r.Flush(r.ctx)
	}
}

// Flush sends what was gathered since the last report; a report with nothing new still tells the host that the computer
// is there.
func (r *JobReporter) Flush(ctx context.Context) error {
	r.sending.Lock()
	defer r.sending.Unlock()
	for {
		r.mu.Lock()
		n := min(len(r.events), reportEvents)
		phase, progress, events := r.phase, r.progress, r.events[:n:n]
		r.phase, r.progress, r.events, r.last = "", nil, r.events[n:], time.Now()
		r.mu.Unlock()
		req := clientapi.JobReportRequest{ID: r.job, Phase: phase, Events: events}
		if progress != nil {
			if raw, err := json.Marshal(progress); err == nil {
				req.Progress = raw
			}
		}
		var a clientapi.JobReportAnswer
		send, cancel := context.WithTimeout(ctx, reportTimeout)
		err := r.conn.Call(send, clientapi.OpJobReport, req, &a)
		cancel()
		again, _ := transient(err)
		r.mu.Lock()
		r.err = err
		r.canceled = r.canceled || a.Cancel
		if again {
			// The host was not reached: what was to be said waits for the next report, the newest lines first to go when they are
			// too many.
			r.events = append(events, r.events...)
			if len(r.events) > keepEvents {
				r.events = r.events[:keepEvents]
			}
			if r.phase == "" {
				r.phase = phase
			}
			if r.progress == nil {
				r.progress = progress
			}
		}
		more := err == nil && len(r.events) > 0
		r.mu.Unlock()
		if !more {
			return err
		}
	}
}

// Canceled says that somebody stopped the job on the pages: the program stops the job (the context of the engine) and
// finishes it as canceled.
func (r *JobReporter) Canceled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.canceled
}

// Shown is the last phase and progress of the job, as the window of the program shows them.
func (r *JobReporter) Shown() (phase string, progress any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shownPhase, r.shownProgress
}

// Err is the error of the last report, nil when it was taken.
func (r *JobReporter) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}
