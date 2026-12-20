package host

import (
	"context"
	"errors"
	"fmt"
	"io"

	"timevault/internal/chunk"
	"timevault/internal/cluster"
	"timevault/internal/jobs"
	"timevault/internal/platform"
	"timevault/internal/repository"
)

// The content of the clients whose content is on this server (docs/client-plan.md, 3.4). The backup engine on the computer
// stores content through backup.Repository; on the computer that is client.Repository, which asks the host what is missing
// and uploads only that: a file smaller than repository.ChunkThreshold whole, a larger one in its pieces and then the list of
// its pieces, as the repository of the client stores it (repository.OpenWith with Chunked). Content is stored only for a job
// that the computer runs, while the host holds the gate of the sweep for it, and every upload is a sign of life of the job.
// What is stored is added to the space of the client at once (cluster.AddPCUsage); content beyond the limit of the account is
// refused (ErrQuota), and so is content that would leave the disk with less than its free space (ErrNoSpace).

// Errors of the content of the clients.
var (
	// ErrNotOnHost: the content of the client is in its own shared folder, which the client writes itself.
	ErrNotOnHost = errors.New("host: the content of this computer is in its own shared folder, not on this server")
	// ErrQuota: the content would go beyond the limit of space of the account.
	ErrQuota = errors.New("host: this account has used its space")
	// ErrNoSpace: the disk of the clients has too little free space.
	ErrNoSpace = errors.New("host: the disk of this server has too little free space")
	// ErrMissing: content that the call relies on is not on this server (a piece of a list, or what is to be downloaded).
	ErrMissing = errors.New("host: that content is not on this server")
)

// repoOf is the repository of a client whose content is on this server, opened the first time.
func (h *Host) repoOf(pc cluster.PC) (*repository.Store, error) {
	if pc.Storage != cluster.StorageServer {
		return nil, ErrNotOnHost
	}
	h.reposMu.Lock()
	defer h.reposMu.Unlock()
	if r := h.repos[pc.Name]; r != nil {
		return r, nil
	}
	r, err := repository.OpenWith(h.repositoryDir(pc), repository.Options{Chunked: true})
	if err != nil {
		return nil, fmt.Errorf("host: open the repository of the client %s: %w", pc.Name, err)
	}
	h.repos[pc.Name] = r
	return r, nil
}

// contentJob is the running job of a call of the content and the repository of its client; store says that the call
// stores content, which only a backup does. The job's mutex is given back at once: uploads run side by side (the engine
// reads several files at a time), and the end of the job waits for them (done) before it gives the lock and the gate back.
func (h *Host) contentJob(ctx context.Context, token string, jobID int64, store bool) (*running, *repository.Store, func(), error) {
	r, err := h.catalogJob(ctx, token, jobID)
	if err != nil {
		return nil, nil, nil, err
	}
	if store && r.job.Kind != jobs.KindBackup {
		r.mu.Unlock()
		return nil, nil, nil, fmt.Errorf("%w: only a backup stores content", ErrInvalid)
	}
	repo, err := h.repoOf(r.pc)
	if err != nil {
		r.mu.Unlock()
		return nil, nil, nil, err
	}
	return r, repo, r.read(), nil
}

// room checks that n more bytes fit into the limit of the account of the client and onto the disk.
func (h *Host) room(ctx context.Context, pc cluster.PC, n int64) error {
	acct, err := h.reg.Account(ctx, pc.Owner)
	if err != nil {
		return err
	}
	if acct.UsedBytes+n > acct.QuotaBytes {
		return ErrQuota
	}
	free, _, err := platform.DiskSpace(h.root)
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return nil
		}
		return fmt.Errorf("host: look at the free space of the disk of the clients: %w", err)
	}
	if free < h.minFree+uint64(n) {
		return ErrNoSpace
	}
	return nil
}

// stored counts content that was stored for a client.
func (h *Host) stored(ctx context.Context, pc cluster.PC, n int64) {
	if err := h.reg.AddPCUsage(context.WithoutCancel(ctx), pc.Name, n); err != nil {
		h.log.Warn("the space of a client could not be counted", "client", pc.Name, "bytes", n, "error", err)
	}
}

// register records content that was stored for a job in the catalog of the client before a version refers to it, so that the
// sweep finds it when the backup never gets that far.
func (h *Host) register(ctx context.Context, r *running, hash repository.Hash, size int64) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO objects (sha256, size) VALUES ($1, $2) ON CONFLICT (sha256) DO NOTHING`, hash[:], size)
	if err != nil {
		return fmt.Errorf("host: record the content of the client %s: %w", r.pc.Name, err)
	}
	return nil
}

// Piece is a piece of a file as the computer names it.
type Piece struct {
	Hash repository.Hash
	Size int64
}

// Missing says which of the objects and pieces are not on this server, for a job that the computer runs.
func (h *Host) Missing(ctx context.Context, token string, jobID int64, objects []repository.Hash, pieces []Piece) ([]repository.Hash, []repository.Hash, error) {
	_, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	var mo, mp []repository.Hash
	for _, o := range objects {
		if _, err := repo.Stat(o); err != nil {
			mo = append(mo, o)
		}
	}
	for _, p := range pieces {
		if !repo.HasChunk(p.Hash, p.Size) {
			mp = append(mp, p.Hash)
		}
	}
	return mo, mp, nil
}

// readAll reads the body of an upload of at most max bytes.
func readAll(body io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, max+1))
	if err != nil {
		return nil, fmt.Errorf("host: read the content: %w", err)
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%w: the content is larger than %d bytes", ErrInvalid, max)
	}
	return data, nil
}

// put stores content with the space checked and counted; has says whether it is there already.
func (h *Host) put(ctx context.Context, r *running, data []byte, has func() bool, store func() (bool, error)) (bool, error) {
	if has() {
		return false, nil
	}
	if err := h.room(ctx, r.pc, int64(len(data))); err != nil {
		if errors.Is(err, ErrQuota) || errors.Is(err, ErrNoSpace) {
			r.crowded.Store(true)
		}
		return false, err
	}
	created, err := store()
	if errors.Is(err, repository.ErrCorrupt) {
		return false, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err != nil {
		return false, err
	}
	if created {
		h.stored(ctx, r.pc, int64(len(data)))
	}
	return created, nil
}

// PutObject stores a whole file smaller than repository.ChunkThreshold, which must have the hash h.
func (h *Host) PutObject(ctx context.Context, token string, jobID int64, hash repository.Hash, body io.Reader) (bool, error) {
	r, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return false, err
	}
	defer done()
	data, err := readAll(body, repository.ChunkThreshold-1)
	if err != nil {
		return false, err
	}
	return h.put(ctx, r, data, func() bool { _, err := repo.Stat(hash); return err == nil }, func() (bool, error) {
		if err := h.register(ctx, r, hash, int64(len(data))); err != nil {
			return false, err
		}
		return repo.PutBytes(hash, data)
	})
}

// PutPiece stores a piece of a larger file, which must have the hash h.
func (h *Host) PutPiece(ctx context.Context, token string, jobID int64, hash repository.Hash, body io.Reader) (bool, error) {
	r, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return false, err
	}
	defer done()
	data, err := readAll(body, chunk.Max)
	if err != nil {
		return false, err
	}
	return h.put(ctx, r, data, func() bool { return repo.HasChunk(hash, int64(len(data))) }, func() (bool, error) { return repo.PutChunk(hash, data) })
}

// PutList stores the list of the pieces of a file with the hash h, in the encoding of the repository (repository.List);
// every piece must be there (ErrMissing).
func (h *Host) PutList(ctx context.Context, token string, jobID int64, hash repository.Hash, body io.Reader) (bool, error) {
	r, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return false, err
	}
	defer done()
	data, err := readAll(body, repository.MaxListBytes)
	if err != nil {
		return false, err
	}
	l, err := repository.DecodeList(data)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if l.Size() < repository.ChunkThreshold {
		return false, fmt.Errorf("%w: a file smaller than %d bytes is stored whole", ErrInvalid, repository.ChunkThreshold)
	}
	created, err := h.put(ctx, r, data, func() bool { _, err := repo.Stat(hash); return err == nil }, func() (bool, error) {
		if err := h.register(ctx, r, hash, l.Size()); err != nil {
			return false, err
		}
		return repo.PutList(hash, l)
	})
	if errors.Is(err, repository.ErrMissing) {
		return false, fmt.Errorf("%w: %v", ErrMissing, err)
	}
	return created, err
}

// Stat says the size of each of the objects that are on this server, and that all their pieces are there
// (repository.Store.Check); the others are left out.
func (h *Host) Stat(ctx context.Context, token string, jobID int64, objects []repository.Hash) (map[repository.Hash]int64, error) {
	_, repo, done, err := h.contentJob(ctx, token, jobID, false)
	if err != nil {
		return nil, err
	}
	defer done()
	out := make(map[repository.Hash]int64, len(objects))
	for _, o := range objects {
		if size, err := repo.Check(o); err == nil {
			out[o] = size
		}
	}
	return out, nil
}

// Barrier makes what was stored for the job durable, before the catalog refers to it.
func (h *Host) Barrier(ctx context.Context, token string, jobID int64) error {
	_, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return err
	}
	defer done()
	return repo.Barrier()
}

// ContentHealth says whether the repository of the client can take content, for a job that the computer runs. full is
// ErrQuota or ErrNoSpace when there is no room, which is then why it cannot.
func (h *Host) ContentHealth(ctx context.Context, token string, jobID int64) (health repository.Health, full, err error) {
	r, repo, done, err := h.contentJob(ctx, token, jobID, true)
	if err != nil {
		return repository.Health{}, nil, err
	}
	defer done()
	health = repo.Health()
	health.Path = "" // the folder of the server is not the computer's to know
	// OK says that at least one more byte fits.
	if health.OK {
		if err := h.room(ctx, r.pc, 1); err != nil {
			health.OK, health.Detail = false, err.Error()
			if errors.Is(err, ErrQuota) || errors.Is(err, ErrNoSpace) {
				r.crowded.Store(true)
				full = err
			}
		}
	}
	return health, full, nil
}

// Open opens an object of the client of a sign-in for reading, for a restore on the computer: a file, or a file stored in
// pieces read as one. It needs no running job: the content is the computer's own.
func (h *Host) Open(ctx context.Context, token string, hash repository.Hash) (io.ReadSeekCloser, int64, error) {
	pc, err := h.Client(ctx, token)
	if err != nil {
		return nil, 0, err
	}
	repo, err := h.repoOf(pc)
	if err != nil {
		return nil, 0, err
	}
	size, err := repo.Stat(hash)
	if errors.Is(err, repository.ErrMissing) {
		return nil, 0, ErrMissing
	}
	if err != nil {
		return nil, 0, err
	}
	f, err := repo.Open(hash)
	if errors.Is(err, repository.ErrMissing) {
		return nil, 0, ErrMissing
	}
	return f, size, err
}
