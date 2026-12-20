package backup

import (
	"context"
	"io"
	"time"

	"timevault/internal/catalog"
	"timevault/internal/repository"
)

// Catalog is what the engine needs of the catalog. *catalog.Store is one; the client of a person's computer has another,
// which asks the server that keeps the catalog (internal/client).
type Catalog interface {
	LockSource(ctx context.Context, sourceID int64) (*catalog.SourceLock, error)
	GetSource(ctx context.Context, id int64) (catalog.Source, error)
	ListSources(ctx context.Context) ([]catalog.SourceSummary, error)

	LatestCommitted(ctx context.Context, sourceID int64) (catalog.Point, error)
	GetPoint(ctx context.Context, id int64) (catalog.Point, error)
	RootNode(ctx context.Context, sourceID int64) (int64, error)
	ChildrenAt(ctx context.Context, parent int64, seq int) (map[string]catalog.Entry, error)
	WalkAt(ctx context.Context, parent int64, seq int, rel string, fn catalog.WalkFunc) error

	BeginPoint(ctx context.Context, lock *catalog.SourceLock) (p catalog.Point, prevSeq int, err error)
	ApplyDir(ctx context.Context, p catalog.Point, prevSeq int, parent int64, changes []catalog.Change, objects []catalog.ObjectRef) (catalog.ApplyResult, error)
	CommitPoint(ctx context.Context, lock *catalog.SourceLock, p catalog.Point, st catalog.Stats, manifest []byte) error
	FailPoint(ctx context.Context, lock *catalog.SourceLock, p catalog.Point, state, reason string) error
	DiscardPoint(ctx context.Context, lock *catalog.SourceLock, p catalog.Point) error

	ComputeManifest(ctx context.Context, sourceID int64, seq int) ([]byte, error)
	SetVerification(ctx context.Context, pointID int64, status string) error

	PruneVersions(ctx context.Context, lock *catalog.SourceLock, opts catalog.PruneOptions) (catalog.PruneResult, error)
	ExpireDeleted(ctx context.Context, lock *catalog.SourceLock, opts catalog.ExpireOptions) (catalog.ExpireResult, error)
	UnreferencedObjects(ctx context.Context, after []byte, limit int) ([]catalog.ObjectRef, error)
	ForgetObject(ctx context.Context, sha []byte) (bool, error)
}

// Repository is what the engine needs of the content store. *repository.Store is one; the client has another, which
// uploads to the server.
type Repository interface {
	Put(ctx context.Context, r io.Reader) (info repository.Info, created bool, err error)
	Stat(h repository.Hash) (int64, error)
	Check(h repository.Hash) (int64, error)
	Verify(ctx context.Context, h repository.Hash, size int64) error
	Delete(h repository.Hash) error
	Barrier() error
	CleanTmp(maxAge time.Duration) (int, error)
	Health() repository.Health
	SweepChunks(ctx context.Context, keep time.Duration) (repository.ChunkSweep, error)
}

var (
	_ Catalog    = (*catalog.Store)(nil)
	_ Repository = (*repository.Store)(nil)
)

// Snapshot is a frozen view of the volume of a folder: files that programs have open can be read from it, and nothing in it
// changes while it is read.
type Snapshot interface {
	// Path is where the folder is in the view.
	Path() string
	// Close gives the view up.
	Close()
}
