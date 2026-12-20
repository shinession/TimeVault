package client

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/pathutil"
	"timevault/internal/search"
	"timevault/internal/service"
)

// The listener is the computer's end of the channel from its host (1.5.0, docs/client-plan.md 3.8): it keeps a listen open,
// answers the requests of the pages (a folder as it is on the disk, a search with the computer's index), and wakes the
// runner when a job was queued that is to start at once. It only reads: names, sizes and times of the items below the
// monitored folders that the host knows, never the content of a file.

// ListenerConfig is what a Listener needs.
type ListenerConfig struct {
	Conn *Conn
	// Sources are the monitored folders of the computer as the runner last heard them from the host.
	Sources func() []clientapi.Source
	// Search is the index of the computer for search and the sizes of folders; nil: the computer has no search.
	Search search.Provider
	// Wake makes the runner sync now.
	Wake func()
	Log  *slog.Logger
	// Retry is how long the listener waits after a listen failed; 0 means 10 seconds. A host that does not know listen
	// (older than 1.5.0) is asked again after 10 minutes.
	Retry time.Duration
}

// maxConcurrentRequests bounds the requests that the computer works on at once.
const maxConcurrentRequests = 4

// Listener answers the requests of the host. Run it once.
type Listener struct {
	cfg  ListenerConfig
	log  *slog.Logger
	work chan struct{}
}

// NewListener makes the listener of a computer.
func NewListener(cfg ListenerConfig) *Listener {
	l := &Listener{cfg: cfg, log: cfg.Log, work: make(chan struct{}, maxConcurrentRequests)}
	if l.log == nil {
		l.log = slog.New(slog.DiscardHandler)
	}
	if l.cfg.Retry <= 0 {
		l.cfg.Retry = 10 * time.Second
	}
	return l
}

// Run listens until ctx ends (nil) or the sign-in of the computer ended (ErrSignedOut).
func (l *Listener) Run(ctx context.Context) error {
	for {
		var a clientapi.ListenAnswer
		err := l.cfg.Conn.Call(ctx, clientapi.OpListen, struct{}{}, &a)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if err = signedOut(err); errors.Is(err, ErrSignedOut) {
				return err
			}
			wait := l.cfg.Retry
			var api *APIError
			if errors.As(err, &api) && api.Key == clientapi.ErrInvalidRequest {
				wait = 10 * time.Minute // a host older than 1.5.0
			}
			l.log.Debug("the host could not be listened to", "err", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
			continue
		}
		if a.Wake && l.cfg.Wake != nil {
			l.cfg.Wake()
		}
		for _, req := range a.Requests {
			select {
			case l.work <- struct{}{}:
			case <-ctx.Done():
				return nil
			}
			go func(req clientapi.Request) {
				defer func() { <-l.work }()
				l.answer(ctx, req)
			}(req)
		}
	}
}

// answer does one request and sends its outcome.
func (l *Listener) answer(ctx context.Context, req clientapi.Request) {
	result, failure := l.do(ctx, req)
	out := clientapi.AnswerRequest{ID: req.ID, Error: failure}
	if failure == nil {
		raw, err := json.Marshal(result)
		if err != nil {
			out.Error = &clientapi.Error{Key: clientapi.ErrInternal, Message: err.Error()}
		} else {
			out.Result = raw
		}
	}
	if err := l.cfg.Conn.Call(ctx, clientapi.OpAnswer, out, nil); err != nil && ctx.Err() == nil {
		l.log.Debug("an answer could not be sent to the host", "op", req.Op, "err", err)
	}
}

// source is a monitored folder of the computer by its number.
func (l *Listener) source(id int64) (clientapi.Source, bool) {
	if l.cfg.Sources == nil {
		return clientapi.Source{}, false
	}
	for _, s := range l.cfg.Sources() {
		if s.ID == id {
			return s, true
		}
	}
	return clientapi.Source{}, false
}

// failure says an error of the service for the host.
func failure(err error) *clientapi.Error {
	switch {
	case errors.Is(err, service.ErrNotFound), errors.Is(err, pathutil.ErrUnsafePath):
		return &clientapi.Error{Key: clientapi.ErrNotFound, Message: "no such folder"}
	case errors.Is(err, service.ErrSourceUnavailable):
		return &clientapi.Error{Key: clientapi.ErrSourceUnavailable, Message: "the folder cannot be read now"}
	case errors.Is(err, search.ErrBadQuery):
		return &clientapi.Error{Key: clientapi.ErrBadQuery, Message: "that is not a search"}
	case errors.Is(err, service.ErrSearchUnavailable):
		return &clientapi.Error{Key: clientapi.ErrSearchUnavailable, Message: "the search of the computer does not answer"}
	}
	return &clientapi.Error{Key: clientapi.ErrInternal, Message: "the computer failed"}
}

func (l *Listener) do(ctx context.Context, req clientapi.Request) (any, *clientapi.Error) {
	switch {
	case req.Op == clientapi.RequestLive && req.Live != nil:
		src, ok := l.source(req.Live.SourceID)
		if !ok {
			return nil, &clientapi.Error{Key: clientapi.ErrNotFound, Message: "no such monitored folder"}
		}
		rel, entries, hidden, err := service.ReadLiveDir(src.RootPath, req.Live.Path)
		if err != nil {
			return nil, failure(err)
		}
		if l.cfg.Search != nil {
			service.FillFolderSizes(ctx, l.cfg.Search, entries, filepath.Join(src.RootPath, filepath.FromSlash(rel)))
		}
		out := clientapi.LiveDir{Path: rel, Entries: make([]clientapi.LiveItem, 0, len(entries)), Hidden: hidden}
		for _, e := range entries {
			out.Entries = append(out.Entries, clientapi.LiveItem{Name: e.Name, IsDir: e.IsDir, Special: e.Special, Size: e.Size,
				SizeKnown: e.SizeKnown, ModTime: e.ModTime})
		}
		return out, nil
	case req.Op == clientapi.RequestSearch && req.Search != nil:
		src, ok := l.source(req.Search.SourceID)
		if !ok {
			return nil, &clientapi.Error{Key: clientapi.ErrNotFound, Message: "no such monitored folder"}
		}
		if l.cfg.Search == nil {
			return nil, &clientapi.Error{Key: clientapi.ErrSearchUnavailable, Message: "the search of this computer is switched off"}
		}
		page, err := service.SearchIn(ctx, l.cfg.Search, src.RootPath, req.Search.Text, req.Search.Offset, req.Search.Limit)
		if err != nil {
			return nil, failure(err)
		}
		out := clientapi.SearchAnswer{Hits: make([]clientapi.SearchHit, 0, len(page.Hits)), Total: page.Total, NextOffset: page.NextOffset, Dropped: page.Dropped}
		for _, h := range page.Hits {
			out.Hits = append(out.Hits, clientapi.SearchHit{Name: h.Name, Rel: h.Rel, IsDir: h.IsDir, Size: h.Size, ModTime: h.ModTime})
		}
		return out, nil
	}
	return nil, &clientapi.Error{Key: clientapi.ErrInvalidRequest, Message: "this program does not know the request " + req.Op}
}
