package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"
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
	// ctx ends the calls that the engine makes without a context of their own: it is the one of the job.
	ctx context.Context

	mu    sync.Mutex
	known map[repository.Hash]int64
	// full: the host refused content because the account has used its space or its disk is full.
	full bool
}

var (
	_ backup.Repository  = (*Repository)(nil)
	_ restore.Repository = (*Repository)(nil)
)

// NewRepository is the repository for a job that the computer claimed; ctx is the one of the job.
func NewRepository(ctx context.Context, conn *Conn, job int64) *Repository {
	return &Repository{conn: conn, job: job, ctx: ctx, known: map[repository.Hash]int64{}}
}

// Full says whether the host had no room for the content of the job: trying again soon would not help.
func (r *Repository) Full() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.full
}

// noteFull remembers an answer that there is no room.
func (r *Repository) noteFull(key string) {
	if key == clientapi.ErrQuota || key == clientapi.ErrNoSpace {
		r.mu.Lock()
		r.full = true
		r.mu.Unlock()
	}
}

// headPool keeps the buffers of the first bytes of a file, which decide whether it is stored whole or in pieces.
var headPool = sync.Pool{New: func() any { b := make([]byte, clientapi.ChunkThreshold); return &b }}

// piecesAtOnce is how many pieces are asked about together: at most 16 of 4 MiB are held at a time.
const piecesAtOnce = 16

func (r *Repository) remember(h repository.Hash, size int64) {
	r.mu.Lock()
	r.known[h] = size
	r.mu.Unlock()
}

// upload sends the bytes of an object, a piece or a list.
func (r *Repository) upload(ctx context.Context, op string, h repository.Hash, data []byte) (bool, error) {
	var a clientapi.ContentPutAnswer
	err := r.conn.exchange(ctx, op+"?job="+strconv.FormatInt(r.job, 10)+"&hash="+h.String(), "application/octet-stream", data, uploadTimeout, &a)
	var api *APIError
	if errors.As(err, &api) {
		r.noteFull(api.Key)
	}
	return a.Created, err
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
	var a clientapi.ContentStatAnswer
	if err := r.conn.Call(r.ctx, clientapi.OpContentStat, clientapi.ContentStatRequest{Job: r.job, Objects: []string{h.String()}}, &a); err != nil {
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
	return r.conn.Call(r.ctx, clientapi.OpContentBarrier, clientapi.JobContentRequest{Job: r.job}, nil)
}

// CleanTmp does nothing: the computer has no temporary files of the repository; the host cleans its own.
func (r *Repository) CleanTmp(time.Duration) (int, error) { return 0, nil }

// Health asks the host whether it can take content now (its disk, and the space of the account).
func (r *Repository) Health() repository.Health {
	var a clientapi.ContentHealthAnswer
	if err := r.conn.Call(r.ctx, clientapi.OpContentHealth, clientapi.JobContentRequest{Job: r.job}, &a); err != nil {
		return repository.Health{Detail: err.Error()}
	}
	r.noteFull(a.Key)
	return repository.Health{OK: a.OK, Detail: a.Detail}
}

// Open reads an object from the host, for a restore. The reader asks the host when it is first read, again from the place
// it was moved to after a Seek, and again from where it was when the download broke, so that a large file is not started anew.
func (r *Repository) Open(h repository.Hash) (io.ReadSeekCloser, error) {
	size, err := r.stat(h)
	if err != nil {
		return nil, err
	}
	return &remoteObject{ctx: r.ctx, conn: r.conn, hash: h, size: size}, nil
}

// remoteObject is an object of the host read over HTTP with Range.
type remoteObject struct {
	ctx  context.Context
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
	if len(p) == 0 {
		return 0, nil
	}
	n := 0
	err := o.conn.retry(o.ctx, func() error {
		if o.body == nil {
			body, err := o.conn.Download(o.ctx, o.hash, o.pos)
			if err != nil {
				return err
			}
			o.body = body
		}
		var err error
		if n, err = o.body.Read(p); n > 0 {
			o.pos += int64(n)
			if err != nil {
				o.drop() // the next read asks for the rest
			}
			return nil
		}
		if err == nil {
			return nil
		}
		o.drop()
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF // the file goes on after this
		}
		return err
	})
	return n, err
}

// drop gives the download up.
func (o *remoteObject) drop() {
	if o.body != nil {
		_ = o.body.Close()
		o.body = nil
	}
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
	if pos != o.pos {
		o.drop()
	}
	o.pos = pos
	return pos, nil
}

func (o *remoteObject) Close() error {
	o.drop()
	return nil
}

// The rest is the host's work.

func (r *Repository) Verify(context.Context, repository.Hash, int64) error { return ErrNotOnClient }
func (r *Repository) Delete(repository.Hash) error                         { return ErrNotOnClient }
func (r *Repository) SweepChunks(context.Context, time.Duration) (repository.ChunkSweep, error) {
	return repository.ChunkSweep{}, ErrNotOnClient
}
