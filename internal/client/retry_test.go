package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/repository"
)

// patient tries calls again without waiting, and counts the pauses.
func patient(conn *Conn, pauses *int) *Conn {
	c := *conn
	c.RetryFor = time.Hour
	c.pause = func(ctx context.Context, _ time.Duration) error {
		*pauses++
		return ctx.Err()
	}
	return &c
}

// cut breaks the connection of an answer.
func cut(w http.ResponseWriter) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		conn.Close()
	}
}

func TestACallIsMadeAgainWhileTheHostIsAway(t *testing.T) {
	var step int
	_, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		step++
		switch step {
		case 1:
			cut(w)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>nginx</html>"))
		case 3:
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{"node":`))
			cut(w)
		default:
			_, _ = w.Write([]byte(`{"node":7}`))
		}
	})
	if _, err := NewCatalog(conn, 1, 3).RootNode(context.Background(), 3); err == nil || step != 1 || !Unreachable(err) {
		t.Fatalf("without RetryFor: %v after %d calls; want one call that says that the host was not reached", err, step)
	}
	step = 0
	var pauses int
	var said []bool
	c := patient(conn, &pauses)
	c.OnWait = func(err error) { said = append(said, err == nil) }
	node, err := NewCatalog(c, 1, 3).RootNode(context.Background(), 3)
	if err != nil || node != 7 || step != 4 || pauses != 3 {
		t.Fatalf("RootNode = %d, %v after %d calls and %d pauses", node, err, step, pauses)
	}
	if len(said) != 4 || said[0] || !said[3] {
		t.Fatalf("OnWait was told %v; want three times that it waits, then that it goes on", said)
	}

	// A refusal is an answer: it is not asked again. A failure of the host is, but not for ever.
	for status, want := range map[int]int{http.StatusConflict: 1, http.StatusInsufficientStorage: 1, http.StatusInternalServerError: failedTries + 1} {
		calls := 0
		_, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
			calls++
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(clientapi.Error{Key: clientapi.ErrInternal, Message: "x"})
		})
		var api *APIError
		if _, err := NewCatalog(patient(conn, &pauses), 1, 3).RootNode(context.Background(), 3); !errors.As(err, &api) || api.Status != status || calls != want {
			t.Errorf("an answer %d = %v after %d calls, want %d", status, err, calls, want)
		}
	}

	// Not after the job was stopped, and no longer than RetryFor.
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, conn = newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		if calls++; calls == 3 {
			cancel()
		}
		cut(w)
	})
	if _, err := NewCatalog(patient(conn, &pauses), 1, 3).RootNode(ctx, 3); err == nil || calls > 4 {
		t.Fatalf("after the job was stopped: %v, %d calls", err, calls)
	}
	short := *conn
	short.RetryFor = 1
	calls = 10
	if _, err := NewCatalog(&short, 1, 3).RootNode(context.Background(), 3); err == nil || calls != 11 || !Unreachable(err) {
		t.Fatalf("with no time for another try: %v, %d calls", err, calls-10)
	}
}

// A try that took too long is not a job that somebody canceled: the engine would write that into the recovery point.
func TestAHostThatDoesNotAnswerIsNotACancel(t *testing.T) {
	_, conn := newFakeHost(t, func(string, []byte, http.ResponseWriter) { time.Sleep(300 * time.Millisecond) })
	err := conn.exchange(context.Background(), clientapi.OpCatalogRoot, "application/json", []byte("{}"), 20*time.Millisecond, nil)
	if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || !Unreachable(err) {
		t.Fatalf("a call that was not answered in time = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := conn.Call(ctx, clientapi.OpCatalogRoot, struct{}{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("a call of a canceled job = %v, want context.Canceled", err)
	}
}

// Every write has a name of its own, which stays the same when it is sent again.
func TestAWriteKeepsItsNameWhenItIsSentAgain(t *testing.T) {
	var n int
	f, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		if n++; n%2 == 1 {
			cut(w) // done on the host, but the answer is lost
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	var pauses int
	cat := NewCatalog(patient(conn, &pauses), 7, 3)
	lock := catalog.NewSourceLock(3, nil)
	p, _, err := cat.BeginPoint(context.Background(), lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.CommitPoint(context.Background(), lock, p, catalog.Stats{}, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.LatestCommitted(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 6 || f.reqs[0].Call == "" || f.reqs[0].Call != f.reqs[1].Call || f.reqs[2].Call != f.reqs[3].Call || f.reqs[0].Call == f.reqs[2].Call ||
		f.reqs[4].Call != "" {
		t.Fatalf("the names of the calls: %+v", f.reqs)
	}
}

// The walk is read to its end before the first entry is given away, and from the beginning when it broke: nothing is given
// twice, and a restore that takes hours between two entries loses nothing.
func TestAWalkThatBreaksIsReadAgain(t *testing.T) {
	line := `{"rel":"docs/a.txt","entry":{"Name":"a.txt","Size":5}}` + "\n"
	var n int
	_, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		switch n++; n {
		case 1:
			_, _ = w.Write([]byte(line))
			w.(http.Flusher).Flush()
			cut(w)
		case 2:
			_, _ = w.Write([]byte(line + line + `{"rel":"docs/b`)) // the last line is not whole
		case 3:
			_, _ = w.Write([]byte(line + `{"error":{"key":"internal","message":"the database restarts"}}` + "\n"))
		default:
			_, _ = w.Write([]byte(line + line + line + `{"end":true}` + "\n"))
		}
	})
	var pauses, got int
	err := NewCatalog(patient(conn, &pauses), 7, 3).WalkAt(context.Background(), 9, 1, "docs", func(rel string, e catalog.Entry) error {
		if n != 4 {
			t.Errorf("an entry was given away after %d calls", n)
		}
		got++
		return nil
	})
	if err != nil || got != 3 || n != 4 {
		t.Fatalf("WalkAt = %v with %d entries after %d calls", err, got, n)
	}
	stop := errors.New("stop")
	n = 10
	if err := NewCatalog(patient(conn, &pauses), 7, 3).WalkAt(context.Background(), 9, 1, "docs", func(string, catalog.Entry) error { return stop }); err != stop || n != 11 {
		t.Fatalf("an error of the one who walks = %v after %d calls; want it as it is, once", err, n-10)
	}
}

// A download that breaks goes on where it stopped.
func TestADownloadGoesOnWhereItBroke(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	var mu sync.Mutex
	var ranges []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, clientapi.OpContentStat) {
			var in clientapi.ContentStatRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			_ = json.NewEncoder(w).Encode(clientapi.ContentStatAnswer{Sizes: map[string]int64{in.Objects[0]: int64(len(data))}})
			return
		}
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		n := len(ranges)
		mu.Unlock()
		if n == 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if n < 4 { // breaks after a part
			http.ServeContent(&breaking{ResponseWriter: w, left: 300_000}, r, "", time.Time{}, bytes.NewReader(data))
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	var pauses int
	repo := NewRepository(context.Background(), patient(&Conn{Base: srv.URL, Token: "tok"}, &pauses), 1)
	f, err := repo.Open(repository.Hash{1})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read %d of %d bytes, %v (right: %v)", len(got), len(data), err, bytes.Equal(got, data))
	}
	if len(ranges) != 4 || ranges[0] != "" || ranges[1] == "" || ranges[1] != ranges[2] || ranges[3] <= ranges[2] {
		t.Fatalf("the downloads asked for %q; want the whole, then twice from where it broke, then from further on", ranges)
	}
	// A job that was stopped does not wait for the host.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo = NewRepository(ctx, &Conn{Base: srv.URL, Token: "tok", RetryFor: time.Hour}, 1)
	repo.remember(repository.Hash{1}, int64(len(data)))
	if f, err = repo.Open(repository.Hash{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Read(make([]byte, 10)); !errors.Is(err, context.Canceled) {
		t.Fatalf("a read of a stopped job = %v", err)
	}
}

// breaking gives up the connection after some bytes.
type breaking struct {
	http.ResponseWriter
	left int
}

func (b *breaking) Write(p []byte) (int, error) {
	if b.left <= 0 {
		cut(b.ResponseWriter)
		return 0, errors.New("broken")
	}
	n, err := b.ResponseWriter.Write(p[:min(len(p), b.left)])
	b.left -= n
	if err == nil && b.left <= 0 {
		b.ResponseWriter.(http.Flusher).Flush()
		cut(b.ResponseWriter)
		return n, errors.New("broken")
	}
	return n, err
}

// A stream may take as long as it wants, but not without a byte for too long.
func TestAStreamThatStalls(t *testing.T) {
	hang := make(chan struct{})
	_, conn := newFakeHost(t, func(_ string, _ []byte, w http.ResponseWriter) {
		_, _ = w.Write([]byte("first"))
		w.(http.Flusher).Flush()
		<-hang
	})
	defer close(hang)
	s, err := conn.open(context.Background(), clientapi.OpCatalogWalk, struct{}{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	buf := make([]byte, 5)
	if _, err := io.ReadFull(s, buf); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { s.stalled.Reset(0) }) // as if stallTimeout were over
	if _, err := s.Read(buf); !errors.Is(err, errStalled) || !Unreachable(err) {
		t.Fatalf("a read of a stream that stalls = %v", err)
	}
}

// The lines of the log wait while the host cannot be reached.
func TestAReportWaitsForTheHost(t *testing.T) {
	var mu sync.Mutex
	var got []clientapi.JobReportRequest
	away := true
	_, conn := newFakeHost(t, func(_ string, body []byte, w http.ResponseWriter) {
		mu.Lock()
		defer mu.Unlock()
		if away {
			cut(w)
			return
		}
		var r clientapi.JobReportRequest
		_ = json.Unmarshal(body, &r)
		got = append(got, r)
		_, _ = w.Write([]byte(`{}`))
	})
	rep := NewJobReporter(context.Background(), conn, 7, 1<<40)
	rep.Phase("scanning")
	for i := 0; i < 250; i++ {
		rep.Event("info", "line")
	}
	if err := rep.Flush(context.Background()); !Unreachable(err) {
		t.Fatalf("a report to a host that is away = %v", err)
	}
	mu.Lock()
	away = false
	mu.Unlock()
	if err := rep.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, r := range got {
		if len(r.Events) > reportEvents {
			t.Fatalf("a report with %d lines", len(r.Events))
		}
		lines += len(r.Events)
	}
	if lines != 250 || got[0].Phase != "scanning" {
		t.Fatalf("%d lines in %d reports, the first in the phase %q", lines, len(got), got[0].Phase)
	}
}

func TestHowSoonAFailedBackupIsTriedAgain(t *testing.T) {
	day := 24 * time.Hour
	for _, c := range []struct {
		n        int
		interval time.Duration
		full     bool
		want     time.Duration
	}{
		{1, day, false, 5 * time.Minute}, {2, day, false, 15 * time.Minute}, {6, day, false, 4 * time.Hour}, {60, day, false, 4 * time.Hour},
		{4, time.Hour, false, time.Hour}, {5, time.Hour, false, time.Hour}, {0, day, false, 5 * time.Minute},
		{1, time.Hour, true, day}, {1, 7 * day, true, 7 * day},
	} {
		if got := retryAfter(c.n, c.interval, c.full); got != c.want {
			t.Errorf("retryAfter(%d, %v, %v) = %v, want %v", c.n, c.interval, c.full, got, c.want)
		}
	}
}
