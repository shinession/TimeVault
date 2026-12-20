package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"timevault/internal/backup"
	"timevault/internal/chunk"
	"timevault/internal/clientapi"
	"timevault/internal/repository"
	"timevault/internal/restore"
)

// Repository is the repository of the computer as the backup engine sees it while the computer runs a job, when the content
// is on the host: it asks the host what is missing and uploads only that, as the repository of a client stores it (a file
// smaller than clientapi.ChunkThreshold whole, a larger one in pieces cut by internal/chunk and then the list of its pieces),
// so that a new version of a large file sends only the pieces that changed.
//
// It remembers what it stored or found stored during the job: the host holds the gate of the sweep while the job runs, so
// nothing is deleted meanwhile, and the check of the engine before the commit asks the host only for what it does not know.
type Repository struct {
	conn *Conn
	job  int64

	mu    sync.Mutex
	known map[repository.Hash]int64
}

var (
	_ backup.Repository  = (*Repository)(nil)
	_ restore.Repository = (*Repository)(nil)
)

// NewRepository is the repository for a job that the computer claimed.
func NewRepository(conn *Conn, job int64) *Repository {
	return &Repository{conn: conn, job: job, known: map[repository.Hash]int64{}}
}

// headPool keeps the buffers of the first bytes of a file, which decide whether it is stored whole or in pieces.
var headPool = sync.Pool{New: func() any { b := make([]byte, clientapi.ChunkThreshold); return &b }}

// piecesAtOnce is how many pieces are asked about together: at most 16 of 4 MiB are held at a time.
const piecesAtOnce = 16

// callTimeout bounds a call that the engine makes without a context.
const callTimeout = time.Minute

func (r *Repository) remember(h repository.Hash, size int64) {
	r.mu.Lock()
	r.known[h] = size
	r.mu.Unlock()
}

// upload sends the bytes of an object, a piece or a list.
func (r *Repository) upload(ctx context.Context, op string, h repository.Hash, data []byte) (bool, error) {
	url := strings.TrimRight(r.conn.Base, "/") + clientapi.Path + op + "?job=" + strconv.FormatInt(r.job, 10) + "&hash=" + h.String()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+r.conn.Token)
	resp, err := r.conn.http().Do(req)
	if err != nil {
		return false, fmt.Errorf("client: upload %s: %w", op, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, apiError(resp)
	}
	var a clientapi.ContentPutAnswer
	if err := decode(resp.Body, &a); err != nil {
		return false, fmt.Errorf("client: the answer to %s: %w", op, err)
	}
	return a.Created, nil
}

// Put stores everything read from rd, as repository.Store.Put of a repository with pieces does, and says what was new.
func (r *Repository) Put(ctx context.Context, rd io.Reader) (repository.Info, bool, error) {
	buf := headPool.Get().(*[]byte)
	defer headPool.Put(buf)
	head := *buf
	n, err := io.ReadFull(rd, head)
	switch {
	case err == nil:
		return r.putPieces(ctx, head, rd)
	case !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF):
		return repository.Info{}, false, &repository.SourceError{Err: err}
	}
	data := head[:n]
	info := repository.Info{Hash: repository.Hash(sha256.Sum256(data)), Size: int64(n)}
	var missing clientapi.ContentMissingAnswer
	if err := r.conn.Call(ctx, clientapi.OpContentMissing, clientapi.ContentMissingRequest{Job: r.job, Objects: []string{info.Hash.String()}}, &missing); err != nil {
		return info, false, err
	}
	created := false
	if len(missing.Objects) > 0 {
		if created, err = r.upload(ctx, clientapi.OpContentObject, info.Hash, data); err != nil {
			return info, false, err
		}
		if created {
			info.Added = info.Size
		}
	}
	r.remember(info.Hash, info.Size)
	return info, created, nil
}

// putPieces cuts the file of which head is the beginning and rd the rest into pieces, sends the ones the host does not
// have, a few at a time, and then the list.
func (r *Repository) putPieces(ctx context.Context, head []byte, rd io.Reader) (repository.Info, bool, error) {
	var info repository.Info
	whole := sha256.New()
	c := chunk.New(io.TeeReader(io.MultiReader(bytes.NewReader(head), &sourceReader{rd}), whole))
	var list repository.List
	var batch [][]byte
	send := func() error {
		if len(batch) == 0 {
			return nil
		}
		req := clientapi.ContentMissingRequest{Job: r.job, Pieces: make([]clientapi.ContentPieceRef, len(batch))}
		hs := make([]repository.Hash, len(batch))
		for i, piece := range batch {
			hs[i] = repository.Hash(sha256.Sum256(piece))
			req.Pieces[i] = clientapi.ContentPieceRef{Hash: hs[i].String(), Size: int64(len(piece))}
		}
		var missing clientapi.ContentMissingAnswer
		if err := r.conn.Call(ctx, clientapi.OpContentMissing, req, &missing); err != nil {
			return err
		}
		need := make(map[string]bool, len(missing.Pieces))
		for _, h := range missing.Pieces {
			need[h] = true
		}
		for i, piece := range batch {
			if !need[hs[i].String()] {
				continue
			}
			need[hs[i].String()] = false // a piece that is twice in the batch is sent once
			added, err := r.upload(ctx, clientapi.OpContentPiece, hs[i], piece)
			if err != nil {
				return err
			}
			if added {
				info.Added += int64(len(piece))
			}
		}
		batch = batch[:0]
		return nil
	}
	for {
		piece, err := c.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return info, false, err
		}
		h := repository.Hash(sha256.Sum256(piece))
		list = append(list, repository.Piece{Hash: h, Size: uint32(len(piece))})
		batch = append(batch, append([]byte(nil), piece...))
		if len(batch) == piecesAtOnce {
			if err := send(); err != nil {
				return info, false, err
			}
		}
	}
	if err := send(); err != nil {
		return info, false, err
	}
	copy(info.Hash[:], whole.Sum(nil))
	info.Size = list.Size()
	created, err := r.upload(ctx, clientapi.OpContentList, info.Hash, list.Encode())
	if err != nil {
		return info, false, err
	}
	r.remember(info.Hash, info.Size)
	return info, created, nil
}

// sourceReader marks an error of reading the file as one of the source, as repository.Store.Put does, so that the engine
// records the file as not captured instead of failing the backup.
type sourceReader struct{ r io.Reader }

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = &repository.SourceError{Err: err}
	}
	return n, err
}

// stat asks the host for the size of one object; check is the size, or repository.ErrMissing.
func (r *Repository) stat(h repository.Hash) (int64, error) {
	r.mu.Lock()
	size, ok := r.known[h]
	r.mu.Unlock()
	if ok {
		return size, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var a clientapi.ContentStatAnswer
	if err := r.conn.Call(ctx, clientapi.OpContentStat, clientapi.ContentStatRequest{Job: r.job, Objects: []string{h.String()}}, &a); err != nil {
		return 0, err
	}
	size, ok = a.Sizes[h.String()]
	if !ok {
		return 0, fmt.Errorf("%w: %s", repository.ErrMissing, h)
	}
	r.remember(h, size)
	return size, nil
}

// Stat is the size of an object; ErrMissing when the host does not have it with all its pieces.
func (r *Repository) Stat(h repository.Hash) (int64, error) { return r.stat(h) }

// Check is Stat: the host answers only for objects whose pieces are all there.
func (r *Repository) Check(h repository.Hash) (int64, error) { return r.stat(h) }

// Barrier asks the host to make what was stored durable.
func (r *Repository) Barrier() error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return r.conn.Call(ctx, clientapi.OpContentBarrier, clientapi.JobContentRequest{Job: r.job}, nil)
}

// CleanTmp does nothing: the computer has no temporary files of the repository; the host cleans its own.
func (r *Repository) CleanTmp(time.Duration) (int, error) { return 0, nil }

// Health asks the host whether it can take content now (its disk, and the space of the account).
func (r *Repository) Health() repository.Health {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var a clientapi.ContentHealthAnswer
	if err := r.conn.Call(ctx, clientapi.OpContentHealth, clientapi.JobContentRequest{Job: r.job}, &a); err != nil {
		return repository.Health{Detail: err.Error()}
	}
	return repository.Health{OK: a.OK, Detail: a.Detail}
}

// Open reads an object from the host, for a restore. The reader asks the host when it is first read, and again from the
// place it was moved to after a Seek, so a restore that is cut off goes on where it stopped.
func (r *Repository) Open(h repository.Hash) (io.ReadSeekCloser, error) {
	size, err := r.stat(h)
	if err != nil {
		return nil, err
	}
	return &remoteObject{conn: r.conn, hash: h, size: size}, nil
}

// remoteObject is an object of the host read over HTTP with Range.
type remoteObject struct {
	conn *Conn
	hash repository.Hash
	size int64
	pos  int64
	body io.ReadCloser
}

func (o *remoteObject) Read(p []byte) (int, error) {
	if o.pos >= o.size {
		return 0, io.EOF
	}
	if o.body == nil {
		body, err := o.conn.Download(context.Background(), o.hash, o.pos)
		if err != nil {
			return 0, err
		}
		o.body = body
	}
	n, err := o.body.Read(p)
	o.pos += int64(n)
	if errors.Is(err, io.EOF) && o.pos < o.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (o *remoteObject) Seek(offset int64, whence int) (int64, error) {
	var pos int64
	switch whence {
	case io.SeekStart:
		pos = offset
	case io.SeekCurrent:
		pos = o.pos + offset
	case io.SeekEnd:
		pos = o.size + offset
	default:
		return 0, errors.New("client: invalid whence")
	}
	if pos < 0 {
		return 0, errors.New("client: negative position")
	}
	if pos != o.pos && o.body != nil {
		_ = o.body.Close()
		o.body = nil
	}
	o.pos = pos
	return pos, nil
}

func (o *remoteObject) Close() error {
	if o.body != nil {
		return o.body.Close()
	}
	return nil
}

// The rest is the host's work.

func (r *Repository) Verify(context.Context, repository.Hash, int64) error { return ErrNotOnClient }
func (r *Repository) Delete(repository.Hash) error                         { return ErrNotOnClient }
func (r *Repository) SweepChunks(context.Context, time.Duration) (repository.ChunkSweep, error) {
	return repository.ChunkSweep{}, ErrNotOnClient
}
