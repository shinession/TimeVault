// Package client is the side of the client on a person's computer that talks to its host (docs/client-plan.md, 3.4 and
// 3.7): the calls of the protocol (internal/clientapi), the catalog and the repository of the computer over HTTP, so that the
// backup engine of internal/backup runs on the computer against the catalog that the host keeps, the runner of its jobs and
// the listener. The program around it (the rights, the window) is internal/clientapp and internal/clientui.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/repository"
)

// Conn is the connection of a computer to its host: the address of the host's pages (such as http://server/tv) and the
// sign-in of the computer.
//
// A backup or a restore makes many calls for hours, over a network that a notebook leaves and comes back to. With RetryFor a
// call that the host did not answer is made again until that time is over; every call of a job may be, because the host
// recognises a call that it has done already (clientapi.CatalogRequest.Call).
type Conn struct {
	Base  string
	Token string
	// HTTP makes the calls; nil means http.DefaultClient. It should have no Timeout of its own: that would also cut off the
	// answers that take long to read, such as a large file. The calls are bounded here.
	HTTP *http.Client
	// RetryFor is how long a call that could not reach the host is tried again; 0 means once only.
	RetryFor time.Duration
	// OnWait is called with the error when a call is about to be tried again, and with nil when the host answers again.
	OnWait func(err error)

	// pause replaces the waiting between two tries; only tests set it.
	pause func(ctx context.Context, d time.Duration) error
}

const (
	// answerTimeout is how long the host may take for the answer to a call, and uploadTimeout for a call that carries
	// content.
	answerTimeout = 5 * time.Minute
	uploadTimeout = 10 * time.Minute
	// stallTimeout is how long a stream of the host may go without a byte before it is given up and asked for again.
	stallTimeout = 2 * time.Minute
	// The pause between two tries doubles from retryFirst to retryMost.
	retryFirst = time.Second
	retryMost  = 30 * time.Second
	// failedTries is how often a call is tried again that the host answered with a failure of its own (500): it may be a
	// database that restarts, but it may also fail every time.
	failedTries = 5
)

// APIError is a call that the host refused or failed: Key is one of the keys of clientapi.Error. An error with the key
// not_found is also catalog.ErrNotFound, so that the engine reads it as it reads the catalog of its own process.
type APIError struct {
	Status       int
	Key, Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("client: the host answered %d %s: %s", e.Status, e.Key, e.Message)
}

// Unwrap makes an answer not_found catalog.ErrNotFound.
func (e *APIError) Unwrap() error {
	if e.Key == clientapi.ErrNotFound {
		return catalog.ErrNotFound
	}
	return nil
}

// transient says whether trying a call again may help: the host was not reached, its answer broke off, or the proxy in front
// of it says that it is not there (it restarts). failed says that the host itself failed, which may help a few times only.
func transient(err error) (yes, failed bool) {
	var api *APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true, false
		case http.StatusInternalServerError:
			return true, true
		}
		return false, false
	}
	var ue *url.Error
	var ne net.Error
	switch {
	case errors.As(err, &ue), errors.As(err, &ne), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, errStalled), errors.Is(err, errCutOff),
		errors.Is(err, errNoAnswer):
		return true, false
	}
	return false, false
}

// Unreachable says whether an error means that the host was not reached, rather than that it refused or failed.
func Unreachable(err error) bool {
	yes, failed := transient(err)
	return yes && !failed
}

// errNoAnswer: the host did not answer in time. It hides the context.DeadlineExceeded of one try, which the engine would take
// for a job that somebody canceled.
var errNoAnswer = errors.New("client: the host did not answer in time")

func noAnswer(ctx context.Context, err error) error {
	if err != nil && ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return fmt.Errorf("%w (%v)", errNoAnswer, err)
	}
	return err
}

// retry runs f until it succeeds, fails for good, or RetryFor is over.
func (c *Conn) retry(ctx context.Context, f func() error) error {
	var began time.Time
	waited, failures := false, 0
	for pause := retryFirst; ; pause = min(2*pause, retryMost) {
		err := noAnswer(ctx, f())
		if err == nil {
			if waited && c.OnWait != nil {
				c.OnWait(nil)
			}
			return nil
		}
		again, failed := transient(err)
		if failed {
			failures++
		}
		if !again || ctx.Err() != nil || c.RetryFor <= 0 || failures > failedTries {
			return err
		}
		if began.IsZero() {
			began = time.Now()
		}
		if time.Since(began)+pause > c.RetryFor {
			return fmt.Errorf("%w (tried again for %s)", err, time.Since(began).Round(time.Second))
		}
		waited = true
		if c.OnWait != nil {
			c.OnWait(err)
		}
		wait := c.pause
		if wait == nil {
			wait = sleep
		}
		if wait(ctx, pause) != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// newCall names a call that writes, so that the host recognises it when it is sent again.
func newCall() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Conn) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// send sends one call with a body of the given type and returns the answer when the host accepted it; the caller closes its
// body.
func (c *Conn) send(ctx context.Context, path, contentType string, body []byte, tune func(*http.Request)) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.Base, "/")+clientapi.Path+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if tune != nil {
		tune(req)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		op, _, _ := strings.Cut(path, "?")
		return nil, fmt.Errorf("client: call %s: %w", op, err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	return resp, nil
}

// apiError reads the refusal in an answer that is not 200.
func apiError(resp *http.Response) error {
	var e clientapi.Error
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(raw, &e) != nil || e.Key == "" {
		e = clientapi.Error{Key: clientapi.ErrInternal, Message: strings.TrimSpace(string(raw))}
	}
	return &APIError{Status: resp.StatusCode, Key: e.Key, Message: e.Message}
}

// decode reads a JSON answer.
func decode(r io.Reader, out any) error { return json.NewDecoder(r).Decode(out) }

// Call sends one call of the protocol and decodes the answer into out (nil: the answer is not read).
func (c *Conn) Call(ctx context.Context, op string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("client: encode the call %s: %w", op, err)
	}
	return c.exchange(ctx, op, "application/json", body, answerTimeout, out)
}

// exchange sends a call and reads its answer, again when the host was not reached (retry), each time within limit.
func (c *Conn) exchange(ctx context.Context, path, contentType string, body []byte, limit time.Duration, out any) error {
	return c.retry(ctx, func() error {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		resp, err := c.send(ctx, path, contentType, body, nil)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if out == nil {
			_, err := io.Copy(io.Discard, resp.Body)
			return err
		}
		if err := decode(resp.Body, out); err != nil {
			op, _, _ := strings.Cut(path, "?")
			return fmt.Errorf("client: the answer to %s is not what it should be: %w", op, err)
		}
		return nil
	})
}

// errStalled: the host sent nothing for stallTimeout. errCutOff: a stream ended before its end.
var (
	errStalled = errors.New("client: the host sent nothing for too long")
	errCutOff  = errors.New("client: the answer was cut off before its end")
)

// stream is the body of an answer that may take as long as it needs, as long as bytes come: each read has its own limit,
// and the time between two reads does not count.
type stream struct {
	body    io.ReadCloser
	cancel  context.CancelFunc
	stalled *time.Timer
	// partial says that the host sent a part, as a Range asks for.
	partial bool
	mu      sync.Mutex
	gaveUp  bool
}

// open sends a call whose answer is read as a stream; it is made once.
func (c *Conn) open(ctx context.Context, op string, in any, tune func(*http.Request)) (*stream, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("client: encode the call %s: %w", op, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &stream{cancel: cancel}
	s.stalled = time.AfterFunc(answerTimeout, func() {
		s.mu.Lock()
		s.gaveUp = true
		s.mu.Unlock()
		cancel()
	})
	resp, err := c.send(ctx, op, "application/json", body, tune)
	s.stalled.Stop()
	if err != nil {
		cancel()
		return nil, err
	}
	s.body, s.partial = resp.Body, resp.StatusCode == http.StatusPartialContent
	return s, nil
}

func (s *stream) Read(p []byte) (int, error) {
	s.stalled.Reset(stallTimeout)
	n, err := s.body.Read(p)
	s.stalled.Stop()
	if err != nil && !errors.Is(err, io.EOF) {
		s.mu.Lock()
		if s.gaveUp {
			err = errStalled
		}
		s.mu.Unlock()
	}
	return n, err
}

func (s *stream) Close() error {
	s.stalled.Stop()
	s.cancel()
	return s.body.Close()
}

// Download reads an object of the computer from the host, from the byte from on (Range), once; a Repository goes on by itself
// where a download broke. The caller closes the reader.
func (c *Conn) Download(ctx context.Context, hash repository.Hash, from int64) (io.ReadCloser, error) {
	s, err := c.open(ctx, clientapi.OpContentDownload, clientapi.ContentDownloadRequest{Hash: hash.String()}, func(r *http.Request) {
		if from > 0 {
			r.Header.Set("Range", "bytes="+strconv.FormatInt(from, 10)+"-")
		}
	})
	if err != nil {
		return nil, err
	}
	if from > 0 && !s.partial {
		_ = s.Close()
		return nil, errors.New("client: the host sent the whole file instead of the part that was asked for")
	}
	return s, nil
}
