package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/restore"
)

// ErrNotOnClient: that work is the host's (the deletion of old versions, and the deletion and the verification of content kept
// on the host), not the computer's.
var ErrNotOnClient = errors.New("client: that is done by the host, not on the computer")

// Catalog is the catalog of the computer as the backup engine sees it while the computer runs a job: every operation is a
// call of the host, which answers for the folder of the job only, under the source lock it holds for the job.
type Catalog struct {
	conn        *Conn
	job, source int64
}

var (
	_ backup.Catalog  = (*Catalog)(nil)
	_ restore.Catalog = (*Catalog)(nil)
)

// NewCatalog is the catalog for a job that the computer claimed (jobs/claim), of the folder source.
func NewCatalog(conn *Conn, job, source int64) *Catalog {
	return &Catalog{conn: conn, job: job, source: source}
}

func (c *Catalog) req() clientapi.CatalogRequest { return clientapi.CatalogRequest{Job: c.job} }

// write is req for a call that writes, with a name by which the host knows it when it is sent again.
func (c *Catalog) write() clientapi.CatalogRequest {
	return clientapi.CatalogRequest{Job: c.job, Call: newCall()}
}

func (c *Catalog) checkSource(id int64) error {
	if id != c.source {
		return fmt.Errorf("client: the job is for folder %d, not %d", c.source, id)
	}
	return nil
}

// LockSource gives the lock of the folder of the job. The host took it when the job was claimed and gives it back when the
// job ends, so nothing is asked here and Unlock does nothing.
func (c *Catalog) LockSource(_ context.Context, sourceID int64) (*catalog.SourceLock, error) {
	if err := c.checkSource(sourceID); err != nil {
		return nil, err
	}
	return catalog.NewSourceLock(sourceID, nil), nil
}

func (c *Catalog) GetSource(ctx context.Context, id int64) (catalog.Source, error) {
	var src catalog.Source
	if err := c.checkSource(id); err != nil {
		return src, err
	}
	return src, c.conn.Call(ctx, clientapi.OpCatalogSource, c.req(), &src)
}

// ListSources lists the folders of the computer: a restore checks that its restore folder overlaps none of them.
func (c *Catalog) ListSources(ctx context.Context) ([]catalog.SourceSummary, error) {
	var out []catalog.SourceSummary
	return out, c.conn.Call(ctx, clientapi.OpCatalogSources, c.req(), &out)
}

// ResolveAt is the entry at rel in the folder of the job at a recovery point, for a restore.
func (c *Catalog) ResolveAt(ctx context.Context, sourceID int64, seq int, rel string) (catalog.Entry, error) {
	var e catalog.Entry
	if err := c.checkSource(sourceID); err != nil {
		return e, err
	}
	r := c.req()
	r.Seq, r.Rel = seq, rel
	return e, c.conn.Call(ctx, clientapi.OpCatalogResolve, r, &e)
}

func (c *Catalog) LatestCommitted(ctx context.Context, sourceID int64) (catalog.Point, error) {
	var p catalog.Point
	if err := c.checkSource(sourceID); err != nil {
		return p, err
	}
	return p, c.conn.Call(ctx, clientapi.OpCatalogLatest, c.req(), &p)
}

func (c *Catalog) GetPoint(ctx context.Context, id int64) (catalog.Point, error) {
	var p catalog.Point
	r := c.req()
	r.PointID = id
	return p, c.conn.Call(ctx, clientapi.OpCatalogPoint, r, &p)
}

func (c *Catalog) RootNode(ctx context.Context, sourceID int64) (int64, error) {
	if err := c.checkSource(sourceID); err != nil {
		return 0, err
	}
	var a clientapi.CatalogRootAnswer
	return a.Node, c.conn.Call(ctx, clientapi.OpCatalogRoot, c.req(), &a)
}

func (c *Catalog) ChildrenAt(ctx context.Context, parent int64, seq int) (map[string]catalog.Entry, error) {
	r := c.req()
	r.Parent, r.Seq = parent, seq
	out := map[string]catalog.Entry{}
	return out, c.conn.Call(ctx, clientapi.OpCatalogChildren, r, &out)
}

// WalkAt gives every entry that the host streams to fn. The walk is read to its end first, into a temporary file, and again
// when it broke: fn may take hours (a restore writes the files from it), and neither the host nor a proxy keeps an answer open
// that long.
func (c *Catalog) WalkAt(ctx context.Context, parent int64, seq int, rel string, fn catalog.WalkFunc) error {
	f, err := os.CreateTemp("", "timevault-walk-*")
	if err != nil {
		return fmt.Errorf("client: keep the list of the folder: %w", err)
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	r := c.req()
	r.Parent, r.Seq, r.Rel = parent, seq, rel
	if err := c.conn.retry(ctx, func() error {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := f.Truncate(0); err != nil {
			return err
		}
		return c.keepWalk(ctx, r, f)
	}); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return eachLine(f, func(line clientapi.CatalogWalkLine) error {
		if line.Entry == nil {
			return nil
		}
		return fn(line.Rel, *line.Entry)
	})
}

// keepWalk copies the lines of a walk to w. A walk that the host did not end with its End line was cut off, and is an error.
func (c *Catalog) keepWalk(ctx context.Context, r clientapi.CatalogRequest, w io.Writer) error {
	s, err := c.conn.open(ctx, clientapi.OpCatalogWalk, r, nil)
	if err != nil {
		return err
	}
	defer s.Close()
	out := bufio.NewWriterSize(w, 256<<10)
	ended := false
	enc := json.NewEncoder(out)
	err = eachLine(s, func(line clientapi.CatalogWalkLine) error {
		switch {
		case line.Error != nil:
			status := http.StatusOK
			if line.Error.Key == clientapi.ErrInternal {
				status = http.StatusInternalServerError
			}
			return &APIError{Status: status, Key: line.Error.Key, Message: line.Error.Message}
		case line.End:
			ended = true
			return nil
		}
		return enc.Encode(line)
	})
	switch {
	case err != nil:
		return err
	case !ended:
		return fmt.Errorf("the list of the folder: %w", errCutOff)
	}
	return out.Flush()
}

// eachLine gives every line of a walk to fn.
func eachLine(r io.Reader, fn func(clientapi.CatalogWalkLine) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var line clientapi.CatalogWalkLine
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			// The last line of an answer that broke off is not whole.
			return fmt.Errorf("%w: a line of the list of the folder cannot be read: %v", errCutOff, err)
		}
		if err := fn(line); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("client: read the list of the folder: %w", err)
	}
	return nil
}

func (c *Catalog) BeginPoint(ctx context.Context, lock *catalog.SourceLock) (catalog.Point, int, error) {
	if err := c.checkSource(lock.SourceID()); err != nil {
		return catalog.Point{}, 0, err
	}
	var a clientapi.CatalogBeginAnswer
	err := c.conn.Call(ctx, clientapi.OpCatalogBegin, c.write(), &a)
	return a.Point, a.PrevSeq, err
}

// ApplyDir sends the changes of one folder, in several calls when they are more than clientapi.MaxApplyChanges. That is
// safe: nothing of the point is visible before its commit, and a point that fails is cleaned up whole.
func (c *Catalog) ApplyDir(ctx context.Context, p catalog.Point, prevSeq int, parent int64, changes []catalog.Change, objects []catalog.ObjectRef) (catalog.ApplyResult, error) {
	res := catalog.ApplyResult{NodeIDs: map[string]int64{}}
	const n = clientapi.MaxApplyChanges
	for i := 0; i < len(changes) || i < len(objects); i += n {
		r := c.write()
		r.PointID, r.PrevSeq, r.Parent = p.ID, prevSeq, parent
		r.Changes, r.Objects = changes[min(i, len(changes)):min(i+n, len(changes))], objects[min(i, len(objects)):min(i+n, len(objects))]
		var part catalog.ApplyResult
		if err := c.conn.Call(ctx, clientapi.OpCatalogApply, r, &part); err != nil {
			return res, err
		}
		for name, id := range part.NodeIDs {
			res.NodeIDs[name] = id
		}
		res.DescendantsClosed += part.DescendantsClosed
	}
	return res, nil
}

func (c *Catalog) CommitPoint(ctx context.Context, _ *catalog.SourceLock, p catalog.Point, st catalog.Stats, manifest []byte) error {
	r := c.write()
	r.PointID, r.Stats, r.Manifest = p.ID, &st, manifest
	return c.conn.Call(ctx, clientapi.OpCatalogCommit, r, nil)
}

func (c *Catalog) FailPoint(ctx context.Context, _ *catalog.SourceLock, p catalog.Point, state, reason string) error {
	r := c.write()
	r.PointID, r.State, r.Reason = p.ID, state, reason
	return c.conn.Call(ctx, clientapi.OpCatalogFail, r, nil)
}

func (c *Catalog) DiscardPoint(ctx context.Context, _ *catalog.SourceLock, p catalog.Point) error {
	r := c.write()
	r.PointID = p.ID
	return c.conn.Call(ctx, clientapi.OpCatalogDiscard, r, nil)
}

// What follows is for the jobs on the computer's own shared folder: its verification and its cleanup.

func (c *Catalog) ComputeManifest(ctx context.Context, sourceID int64, seq int) ([]byte, error) {
	if err := c.checkSource(sourceID); err != nil {
		return nil, err
	}
	r := c.req()
	r.Seq = seq
	var a clientapi.CatalogManifestAnswer
	err := c.conn.Call(ctx, clientapi.OpCatalogManifest, r, &a)
	return a.Manifest, err
}

func (c *Catalog) SetVerification(ctx context.Context, pointID int64, status string) error {
	r := c.req()
	r.PointID, r.State = pointID, status
	return c.conn.Call(ctx, clientapi.OpCatalogVerified, r, nil)
}

func (c *Catalog) UnreferencedObjects(ctx context.Context, after []byte, limit int) ([]catalog.ObjectRef, error) {
	r := c.req()
	r.Hash, r.Limit = after, limit
	var out []catalog.ObjectRef
	err := c.conn.Call(ctx, clientapi.OpCatalogUnreferenced, r, &out)
	return out, err
}

func (c *Catalog) ForgetObject(ctx context.Context, sha []byte) (bool, error) {
	r := c.req()
	r.Hash = sha
	var a clientapi.CatalogForgetAnswer
	err := c.conn.Call(ctx, clientapi.OpCatalogForget, r, &a)
	return a.Forgotten, err
}

// The rest is the host's work.

func (c *Catalog) PruneVersions(context.Context, *catalog.SourceLock, catalog.PruneOptions) (catalog.PruneResult, error) {
	return catalog.PruneResult{}, ErrNotOnClient
}
func (c *Catalog) ExpireDeleted(context.Context, *catalog.SourceLock, catalog.ExpireOptions) (catalog.ExpireResult, error) {
	return catalog.ExpireResult{}, ErrNotOnClient
}
