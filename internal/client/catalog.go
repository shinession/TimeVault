package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/restore"
)

// ErrNotOnClient: that work of the catalog is the host's (the deletion of old versions and of content, the
// verification of content kept on the host), not the computer's.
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

// WalkAt reads the lines that the host streams and gives every entry to fn. A walk that the host did not end with its End
// line was cut off, and is an error.
func (c *Catalog) WalkAt(ctx context.Context, parent int64, seq int, rel string, fn catalog.WalkFunc) error {
	r := c.req()
	r.Parent, r.Seq, r.Rel = parent, seq, rel
	resp, err := c.conn.post(ctx, clientapi.OpCatalogWalk, r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var line clientapi.CatalogWalkLine
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return fmt.Errorf("client: a line of the walk is not what it should be: %w", err)
		}
		switch {
		case line.Error != nil:
			return &APIError{Status: resp.StatusCode, Key: line.Error.Key, Message: line.Error.Message}
		case line.End:
			return nil
		case line.Entry != nil:
			if err := fn(line.Rel, *line.Entry); err != nil {
				return err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("client: read the walk: %w", err)
	}
	return errors.New("client: the walk was cut off before its end")
}

func (c *Catalog) BeginPoint(ctx context.Context, lock *catalog.SourceLock) (catalog.Point, int, error) {
	if err := c.checkSource(lock.SourceID()); err != nil {
		return catalog.Point{}, 0, err
	}
	var a clientapi.CatalogBeginAnswer
	err := c.conn.Call(ctx, clientapi.OpCatalogBegin, c.req(), &a)
	return a.Point, a.PrevSeq, err
}

// ApplyDir sends the changes of one folder, in several calls when they are more than clientapi.MaxApplyChanges. That is
// safe: nothing of the point is visible before its commit, and a point that fails is cleaned up whole.
func (c *Catalog) ApplyDir(ctx context.Context, p catalog.Point, prevSeq int, parent int64, changes []catalog.Change, objects []catalog.ObjectRef) (catalog.ApplyResult, error) {
	res := catalog.ApplyResult{NodeIDs: map[string]int64{}}
	const n = clientapi.MaxApplyChanges
	for i := 0; i < len(changes) || i < len(objects); i += n {
		r := c.req()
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
	r := c.req()
	r.PointID, r.Stats, r.Manifest = p.ID, &st, manifest
	return c.conn.Call(ctx, clientapi.OpCatalogCommit, r, nil)
}

func (c *Catalog) FailPoint(ctx context.Context, _ *catalog.SourceLock, p catalog.Point, state, reason string) error {
	r := c.req()
	r.PointID, r.State, r.Reason = p.ID, state, reason
	return c.conn.Call(ctx, clientapi.OpCatalogFail, r, nil)
}

func (c *Catalog) DiscardPoint(ctx context.Context, _ *catalog.SourceLock, p catalog.Point) error {
	r := c.req()
	r.PointID = p.ID
	return c.conn.Call(ctx, clientapi.OpCatalogDiscard, r, nil)
}

// The rest is the host's work.

func (c *Catalog) ComputeManifest(context.Context, int64, int) ([]byte, error) {
	return nil, ErrNotOnClient
}
func (c *Catalog) SetVerification(context.Context, int64, string) error { return ErrNotOnClient }
func (c *Catalog) PruneVersions(context.Context, *catalog.SourceLock, catalog.PruneOptions) (catalog.PruneResult, error) {
	return catalog.PruneResult{}, ErrNotOnClient
}
func (c *Catalog) ExpireDeleted(context.Context, *catalog.SourceLock, catalog.ExpireOptions) (catalog.ExpireResult, error) {
	return catalog.ExpireResult{}, ErrNotOnClient
}
func (c *Catalog) UnreferencedObjects(context.Context, []byte, int) ([]catalog.ObjectRef, error) {
	return nil, ErrNotOnClient
}
func (c *Catalog) ForgetObject(context.Context, []byte) (bool, error) { return false, ErrNotOnClient }
