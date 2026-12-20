package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/update"
)

// The program that the host offers to its computers (docs/client-plan.md, 3.7): the program of the server is also the
// client, so a computer with an older version than its host downloads it from there, checks its SHA-256, its size and the
// signature of the release (internal/update, sign.go), and replaces itself. Only a signed-in computer may ask.

// programInfo is the SHA-256 of the offered program, kept as long as the file has the same size and time.
type programInfo struct {
	mu      sync.Mutex
	size    int64
	modTime time.Time
	sha256  string
	// signed says that the program is a signed release of the version of this server.
	signed bool
}

// errNoProgram: this server offers no program to its computers.
var errNoProgram = fmt.Errorf("this server offers no program to its computers")

// programFile opens the offered program and says what it is.
func (s *Server) programFile() (*os.File, clientapi.ProgramAnswer, error) {
	if s.opts.ClientProgram == "" {
		return nil, clientapi.ProgramAnswer{}, errNoProgram
	}
	f, err := os.Open(s.opts.ClientProgram)
	if err != nil {
		return nil, clientapi.ProgramAnswer{}, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, clientapi.ProgramAnswer{}, err
	}
	p := &s.program
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sha256 == "" || p.size != st.Size() || !p.modTime.Equal(st.ModTime()) {
		sum := sha256.New()
		if _, err := io.Copy(sum, f); err != nil {
			f.Close()
			return nil, clientapi.ProgramAnswer{}, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			f.Close()
			return nil, clientapi.ProgramAnswer{}, err
		}
		keys := s.opts.ReleaseKeys
		if keys == nil {
			keys = update.ReleaseKeys()
		}
		err := update.VerifyOpen(f, s.opts.Version, keys)
		if err != nil {
			s.log.Warn("the program of this server is not a signed release, so the computers that it keeps do not take it: release it with scripts\\release.ps1 and the release key",
				"reason", err)
		}
		p.size, p.modTime, p.sha256, p.signed = st.Size(), st.ModTime(), hex.EncodeToString(sum.Sum(nil)), err == nil
	}
	return f, clientapi.ProgramAnswer{Version: s.opts.Version, SHA256: p.sha256, Size: p.size, Signed: p.signed}, nil
}

// offers says whether this server has a program for its computers, and whether it is a signed release, the only kind they take.
func (s *Server) offers() (program, signed bool) {
	f, answer, err := s.programFile()
	if err != nil {
		return false, false
	}
	f.Close()
	return true, answer.Signed
}

// clientProgram says which program the host offers.
func (s *Server) clientProgram(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	if _, err := s.opts.Host.Client(r.Context(), bearer(r)); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	f, answer, err := s.programFile()
	if err != nil {
		s.programFailed(w, r, err)
		return
	}
	f.Close()
	writeJSON(w, http.StatusOK, answer)
}

// clientProgramDownload sends the offered program, with Range, so that a download that broke goes on where it stopped.
func (s *Server) clientProgramDownload(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !decodeClient(w, r, &in) {
		return
	}
	if _, err := s.opts.Host.Client(r.Context(), bearer(r)); err != nil {
		s.clientFailed(w, r, err)
		return
	}
	f, answer, err := s.programFile()
	if err != nil {
		s.programFailed(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-SHA256", answer.SHA256)
	http.ServeContent(&deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w)}, r, "", time.Time{}, f)
}

func (s *Server) programFailed(w http.ResponseWriter, r *http.Request, err error) {
	if err == errNoProgram {
		clientError(w, http.StatusNotFound, clientapi.ErrNotFound, "this server offers no program to its computers")
		return
	}
	clientError(w, http.StatusInternalServerError, clientapi.ErrInternal, s.internalRef(r, fmt.Errorf("the program for the computers (%s): %w", s.opts.ClientProgram, err)))
}
