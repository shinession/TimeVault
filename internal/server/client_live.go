package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"timevault/internal/access"
	"timevault/internal/auth"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/host"
	"timevault/internal/listing"
	"timevault/internal/pathutil"
	"timevault/internal/search"
	"timevault/internal/service"
)

// The live view and the search of a person's computer (1.5.0, docs/client-plan.md 3.8). The host asks the computer over
// the channel that the computer keeps open (internal/host, listen.go): the computer reads the folder from its disk, or
// searches with its own index, and the host marks the folder against the newest recovery point, which it keeps. Another
// server of the group asks the host, with the signed server-to-server API. Nothing is ever read from the disk of a server
// for a computer.

// errComputerOffline: the computer that a page asks about does not listen now; the page shows its history.
var errComputerOffline = errors.New("the computer is not connected now; its history is")

const (
	// clientLiveWait and clientSearchWait are how long a page waits for the computer.
	clientLiveWait   = 20 * time.Second
	clientSearchWait = 20 * time.Second
)

// askErr turns what the host or the computer said into the errors the pages know.
func askErr(err error) error {
	var ae *host.AnswerError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, host.ErrComputerOffline):
		return errComputerOffline
	case errors.As(err, &ae):
		switch ae.Key {
		case clientapi.ErrNotFound:
			return service.ErrNotFound
		case clientapi.ErrSourceUnavailable:
			return fmt.Errorf("%w: %s", service.ErrSourceUnavailable, ae.Message)
		case clientapi.ErrSearchUnavailable:
			return fmt.Errorf("%w: %s", service.ErrSearchUnavailable, ae.Message)
		case clientapi.ErrBadQuery:
			return fmt.Errorf("%w: %s", search.ErrBadQuery, ae.Message)
		}
	}
	return err
}

// clientLive lists a folder of a computer that this server keeps, as it is on the computer's disk now.
func (s *Server) clientLive(ctx context.Context, rc reach, src catalog.Source, rel string, o listing.Options) (service.LiveListing, error) {
	ctx, cancel := context.WithTimeout(ctx, clientLiveWait)
	defer cancel()
	var dir clientapi.LiveDir
	err := s.opts.Host.Ask(ctx, *rc.client(), clientapi.Request{Op: clientapi.RequestLive, Live: &clientapi.LiveRequest{SourceID: src.ID, Path: rel}}, &dir)
	if err != nil {
		return service.LiveListing{}, askErr(err)
	}
	entries := make([]service.LiveEntry, 0, len(dir.Entries))
	for _, e := range dir.Entries {
		entries = append(entries, service.LiveEntry{Name: e.Name, IsDir: e.IsDir, Special: e.Special, Size: e.Size, SizeKnown: e.SizeKnown, ModTime: e.ModTime})
	}
	return rc.rd.CompleteLive(ctx, src, dir.Path, entries, dir.Hidden, o)
}

// clientSearch searches the current files of a folder of a computer that this server keeps, with the computer's index.
func (s *Server) clientSearch(ctx context.Context, rc reach, src catalog.Source, q string, offset, limit int) (service.SearchPage, error) {
	ctx, cancel := context.WithTimeout(ctx, clientSearchWait)
	defer cancel()
	var a clientapi.SearchAnswer
	err := s.opts.Host.Ask(ctx, *rc.client(), clientapi.Request{Op: clientapi.RequestSearch,
		Search: &clientapi.SearchRequest{SourceID: src.ID, Text: q, Offset: offset, Limit: limit}}, &a)
	if err != nil {
		return service.SearchPage{Health: search.Health{State: search.StateDegraded, CheckedAt: time.Now()}}, askErr(err)
	}
	out := service.SearchPage{Total: a.Total, NextOffset: a.NextOffset, Dropped: a.Dropped, Health: search.Health{State: search.StateOK, CheckedAt: time.Now()}}
	for _, h := range a.Hits {
		out.Hits = append(out.Hits, service.SearchHit{Name: h.Name, Rel: h.Rel, DirRel: pathutil.ParentRel(h.Rel), IsDir: h.IsDir, Size: h.Size, ModTime: h.ModTime})
	}
	return out, nil
}

// peerClientLiveRequest and peerClientSearchRequest are the calls of another server about a computer that this server
// keeps (cluster.OpClientLive, cluster.OpClientSearch).
type peerClientLiveRequest struct {
	Client   string
	SourceID int64
	Path     string
	Options  listing.Options
}

type peerClientSearchRequest struct {
	Client        string
	SourceID      int64
	Query         string
	Offset, Limit int
}

// peerClientReach is the computer of a call of another server: one that this server keeps, with a folder that the person
// of the call may browse, as the pages of this server would decide it.
func (s *Server) peerClientReach(ctx context.Context, sess auth.Session, name string, sourceID int64) (reach, catalog.Source, error) {
	rc, err := s.reachOf(ctx, name)
	if err != nil {
		return reach{}, catalog.Source{}, err
	}
	if !s.hostsClient(rc) {
		return reach{}, catalog.Source{}, service.ErrNotFound
	}
	src, err := s.loadSourceAt(ctx, sess, rc, sourceID, access.Browse)
	if err != nil {
		return reach{}, catalog.Source{}, err
	}
	return rc, src, nil
}

func (s *Server) peerClientLive(w http.ResponseWriter, r *http.Request, sess auth.Session, body []byte) {
	var req peerClientLiveRequest
	if err := decodePeer(body, &req); err != nil {
		s.peerFail(w, err)
		return
	}
	rc, src, err := s.peerClientReach(r.Context(), sess, req.Client, req.SourceID)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	out, err := s.clientLive(r.Context(), rc, src, req.Path, req.Options)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) peerClientSearch(w http.ResponseWriter, r *http.Request, sess auth.Session, body []byte) {
	var req peerClientSearchRequest
	if err := decodePeer(body, &req); err != nil {
		s.peerFail(w, err)
		return
	}
	rc, src, err := s.peerClientReach(r.Context(), sess, req.Client, req.SourceID)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	out, err := s.clientSearch(r.Context(), rc, src, req.Query, req.Offset, req.Limit)
	if err != nil {
		s.peerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// clientListen is the held call of a computer.
func (s *Server) clientListen(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	out, err := s.opts.Host.Listen(r.Context(), bearer(r), clientapi.ListenHold*time.Second)
	if err != nil {
		if r.Context().Err() != nil {
			return // the computer went away
		}
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// clientAnswer takes the outcome of a request from the computer.
func (s *Server) clientAnswer(w http.ResponseWriter, r *http.Request) {
	var in clientapi.AnswerRequest
	if !decodeClient(w, r, &in) {
		return
	}
	if err := s.opts.Host.Answer(r.Context(), bearer(r), in); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}
