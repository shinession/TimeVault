package host

import (
	"context"
	"fmt"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/jobs"
	"timevault/internal/pathutil"
)

// The catalog of a client over HTTP (docs/client-plan.md, 3.4). The backup engine on the computer works on the interface
// backup.Catalog; on the computer that interface calls these operations, and the host runs them on the schema of the client
// under the source lock that it holds for the job. The catalog trusts the engine of its own process; a computer is another
// process, so everything it names is checked here: the folder is the folder of the job, a node or a version is below it, the
// recovery point is the one the job builds. Every call is a sign of life of the job (ReportWithin).
//
// The writes and the short reads keep the job's mutex for their whole time, so that a finish, the time limit or another
// write never comes in between. The reads that can take long (children, walk) only count themselves in the job, and its end
// waits for them.

// Limits of one call of the catalog.
const (
	maxApplyObjects = clientapi.MaxApplyChanges
	maxRel          = 32 << 10
)

// catalogJob is the running job of a call of the catalog, with its mutex held, and records the sign of life.
func (h *Host) catalogJob(ctx context.Context, token string, jobID int64) (*running, error) {
	r, err := h.runningJob(ctx, token, jobID)
	if err != nil {
		return nil, err
	}
	r.last = h.now()
	return r, nil
}

// Catalog runs one operation of the catalog (clientapi.OpCatalog*, but walk: CatalogWalk) for the job that the client of a
// sign-in runs, and returns what the operation answers.
func (h *Host) Catalog(ctx context.Context, token, op string, req clientapi.CatalogRequest) (any, error) {
	r, err := h.catalogJob(ctx, token, req.Job)
	if err != nil {
		return nil, err
	}
	if op == clientapi.OpCatalogChildren {
		return h.children(ctx, r, req)
	}
	defer r.mu.Unlock()
	writes := false
	switch op {
	case clientapi.OpCatalogBegin, clientapi.OpCatalogApply, clientapi.OpCatalogCommit, clientapi.OpCatalogFail, clientapi.OpCatalogDiscard:
		if r.job.Kind != jobs.KindBackup {
			return nil, fmt.Errorf("%w: only a backup writes the catalog", ErrInvalid)
		}
		writes = true
	case clientapi.OpCatalogManifest, clientapi.OpCatalogVerified:
		if r.job.Kind != jobs.KindVerify {
			return nil, fmt.Errorf("%w: only a verification does that", ErrInvalid)
		}
	case clientapi.OpCatalogUnreferenced, clientapi.OpCatalogForget:
		if r.job.Kind != jobs.KindPrune {
			return nil, fmt.Errorf("%w: only a cleanup does that", ErrInvalid)
		}
	}
	if err := checkField("name of the call", req.Call, false, 64); err != nil {
		return nil, err
	}
	if writes && req.Call != "" && req.Call == r.lastCall {
		return r.lastAnswer, nil // sent again because its answer was lost: it is done already
	}
	out, err := h.catalogOp(ctx, r, op, req)
	if err == nil && writes && req.Call != "" {
		r.lastCall, r.lastAnswer = req.Call, out
	}
	return out, err
}

// catalogOp runs one operation of the catalog, with r.mu held.
func (h *Host) catalogOp(ctx context.Context, r *running, op string, req clientapi.CatalogRequest) (any, error) {
	cat := catalog.NewStore(r.pool)
	switch op {
	case clientapi.OpCatalogManifest:
		sum, err := cat.ComputeManifest(ctx, r.src.ID, req.Seq)
		return clientapi.CatalogManifestAnswer{Manifest: sum}, err
	case clientapi.OpCatalogVerified:
		if pointID, _, ok := VerifyRequest(r.job); !ok || pointID != req.PointID {
			return nil, fmt.Errorf("%w: that is not the recovery point the job verifies", ErrInvalid)
		}
		if req.State != catalog.VerificationVerified && req.State != catalog.VerificationFailed {
			return nil, fmt.Errorf("%w: %q is not what a verification finds", ErrInvalid, req.State)
		}
		return struct{}{}, cat.SetVerification(ctx, req.PointID, req.State)
	case clientapi.OpCatalogUnreferenced:
		if (len(req.Hash) != 0 && len(req.Hash) != 32) || req.Limit < 1 || req.Limit > clientapi.MaxContentList {
			return nil, fmt.Errorf("%w: a page of content is at most %d hashes after a SHA-256", ErrInvalid, clientapi.MaxContentList)
		}
		view, err := h.sweepView(ctx, r.pool, false)
		if err != nil {
			return nil, err
		}
		list, err := view.UnreferencedObjects(ctx, req.Hash, req.Limit)
		if list == nil {
			list = []catalog.ObjectRef{}
		}
		return list, err
	case clientapi.OpCatalogForget:
		if len(req.Hash) != 32 {
			return nil, fmt.Errorf("%w: content is named by its SHA-256", ErrInvalid)
		}
		ok, err := cat.ForgetObject(ctx, req.Hash)
		return clientapi.CatalogForgetAnswer{Forgotten: ok}, err
	case clientapi.OpCatalogSources:
		// For a restore: the computer checks that its restore folder overlaps none of its folders.
		return cat.ListSources(ctx)
	case clientapi.OpCatalogResolve:
		if err := checkField("path", req.Rel, false, maxRel); err != nil {
			return nil, err
		}
		return cat.ResolveAt(ctx, r.src.ID, req.Seq, req.Rel)
	case clientapi.OpCatalogSource:
		return cat.GetSource(ctx, r.src.ID)
	case clientapi.OpCatalogLatest:
		return cat.LatestCommitted(ctx, r.src.ID)
	case clientapi.OpCatalogPoint:
		p, err := cat.GetPoint(ctx, req.PointID)
		if err == nil && p.SourceID != r.src.ID {
			return nil, catalog.ErrNotFound
		}
		return p, err
	case clientapi.OpCatalogRoot:
		node, err := cat.RootNode(ctx, r.src.ID)
		return clientapi.CatalogRootAnswer{Node: node}, err
	case clientapi.OpCatalogBegin:
		if r.point != nil {
			return nil, fmt.Errorf("%w: the job builds its recovery point already", ErrInvalid)
		}
		p, prev, err := cat.BeginPoint(ctx, r.lock)
		if err != nil {
			return nil, err
		}
		r.point, r.pointPrev = &p, prev
		return clientapi.CatalogBeginAnswer{Point: p, PrevSeq: prev}, nil
	case clientapi.OpCatalogApply:
		if err := h.checkApply(ctx, r, req); err != nil {
			return nil, err
		}
		return cat.ApplyDir(ctx, *r.point, r.pointPrev, req.Parent, req.Changes, req.Objects)
	case clientapi.OpCatalogCommit:
		if err := r.building(req.PointID); err != nil {
			return nil, err
		}
		if err := checkStats(req.Stats, req.Manifest); err != nil {
			return nil, err
		}
		if err := cat.CommitPoint(ctx, r.lock, *r.point, *req.Stats, req.Manifest); err != nil {
			return nil, err
		}
		r.committed, r.point = r.point.ID, nil
		return struct{}{}, nil
	case clientapi.OpCatalogFail:
		if err := r.building(req.PointID); err != nil {
			return nil, err
		}
		if req.State != catalog.StateFailed && req.State != catalog.StateAborted {
			return nil, fmt.Errorf("%w: a recovery point ends failed or aborted", ErrInvalid)
		}
		if err := cat.FailPoint(ctx, r.lock, *r.point, req.State, truncateReason(req.Reason)); err != nil {
			return nil, err
		}
		r.point = nil
		return struct{}{}, nil
	case clientapi.OpCatalogDiscard:
		if err := r.building(req.PointID); err != nil {
			return nil, err
		}
		if err := cat.DiscardPoint(ctx, r.lock, *r.point); err != nil {
			return nil, err
		}
		r.point = nil
		return struct{}{}, nil
	}
	return nil, fmt.Errorf("%w: no such operation of the catalog", ErrInvalid)
}

// building checks that id is the recovery point that the job builds.
func (r *running) building(id int64) error {
	if r.point == nil || r.point.ID != id {
		return fmt.Errorf("%w: that is not the recovery point the job builds", ErrInvalid)
	}
	return nil
}

// below checks that a node is one of the folder of the job.
func (h *Host) below(ctx context.Context, r *running, node int64) error {
	var ok bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id = $1 AND source_id = $2)`, node, r.src.ID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: that node is not one of the folder of the job", ErrInvalid)
	}
	return nil
}

// read counts a long read in the job and gives its mutex back; done ends it.
func (r *running) read() (done func()) {
	r.ops.Add(1)
	r.mu.Unlock()
	return r.ops.Done
}

// children answers the entries below a node of the folder at a recovery point.
func (h *Host) children(ctx context.Context, r *running, req clientapi.CatalogRequest) (any, error) {
	if err := h.below(ctx, r, req.Parent); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	defer r.read()()
	return catalog.NewStore(r.pool).ChildrenAt(ctx, req.Parent, req.Seq)
}

// CatalogWalk gives every entry below a node of the folder of the job at a recovery point to fn, as catalog.Store.WalkAt
// does; rel is the path of the node, which the paths given to fn start with.
func (h *Host) CatalogWalk(ctx context.Context, token string, req clientapi.CatalogRequest, fn catalog.WalkFunc) error {
	r, err := h.catalogJob(ctx, token, req.Job)
	if err != nil {
		return err
	}
	if err := h.below(ctx, r, req.Parent); err != nil {
		r.mu.Unlock()
		return err
	}
	if err := checkField("path", req.Rel, false, maxRel); err != nil {
		r.mu.Unlock()
		return err
	}
	defer r.read()()
	return catalog.NewStore(r.pool).WalkAt(ctx, req.Parent, req.Seq, req.Rel, fn)
}

// checkApply checks the changes of one folder before they are written: the job builds its point, the folder is a node of
// the folder of the job, every name is a usable name, a version that is changed or deleted is the open version of a node
// directly below the folder, and an added name has no open version there.
func (h *Host) checkApply(ctx context.Context, r *running, req clientapi.CatalogRequest) error {
	if err := r.building(req.PointID); err != nil {
		return err
	}
	switch {
	case req.PrevSeq != r.pointPrev:
		return fmt.Errorf("%w: the previous recovery point is %d, not %d", ErrInvalid, r.pointPrev, req.PrevSeq)
	case len(req.Changes) > clientapi.MaxApplyChanges || len(req.Objects) > maxApplyObjects:
		return fmt.Errorf("%w: at most %d changes and %d objects in one call", ErrInvalid, clientapi.MaxApplyChanges, maxApplyObjects)
	}
	if err := h.below(ctx, r, req.Parent); err != nil {
		return err
	}
	for _, o := range req.Objects {
		if len(o.SHA256) != 32 || o.Size < 0 {
			return fmt.Errorf("%w: an object is a SHA-256 and a size", ErrInvalid)
		}
	}
	keys := map[string]bool{}
	var added []string
	var nodes, versions, closed []int64
	var wasDir []bool
	for _, c := range req.Changes {
		if err := pathutil.ValidateName(c.Name); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		key := pathutil.NameKey(c.Name)
		if keys[key] {
			return fmt.Errorf("%w: the name %q is changed twice", ErrInvalid, c.Name)
		}
		keys[key] = true
		if c.Kind != catalog.ChangeDelete {
			switch {
			case c.State != catalog.VersionOK && c.State != catalog.VersionSkipped:
				return fmt.Errorf("%w: %q is not the state of a version", ErrInvalid, c.State)
			case c.Size < 0:
				return fmt.Errorf("%w: a size cannot be negative", ErrInvalid)
			case !c.IsDir && c.State == catalog.VersionOK && len(c.SHA256) != 32:
				return fmt.Errorf("%w: a file that was read has its SHA-256", ErrInvalid)
			case (c.IsDir || c.State == catalog.VersionSkipped) && len(c.SHA256) != 0:
				return fmt.Errorf("%w: a folder or a file that was not read has no SHA-256", ErrInvalid)
			}
		}
		switch c.Kind {
		case catalog.ChangeAdd:
			added = append(added, c.Name)
		case catalog.ChangeModify, catalog.ChangeDelete:
			nodes, versions, wasDir = append(nodes, c.NodeID), append(versions, c.VersionID), append(wasDir, c.WasDir)
			closed = append(closed, c.VersionID)
		default:
			return fmt.Errorf("%w: %d is not a kind of change", ErrInvalid, c.Kind)
		}
	}
	if len(versions) > 0 {
		var n int
		if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM unnest($1::bigint[], $2::bigint[], $3::boolean[]) AS c(node, version, was_dir)
			JOIN node_versions v ON v.id = c.version AND v.node_id = c.node AND v.last_point IS NULL AND v.is_dir = c.was_dir
			JOIN nodes n ON n.id = c.node AND n.parent_id = $4 AND n.source_id = $5`,
			nodes, versions, wasDir, req.Parent, r.src.ID).Scan(&n); err != nil {
			return err
		}
		if n != len(versions) {
			return fmt.Errorf("%w: a changed or deleted entry is not an open version directly below the folder", ErrInvalid)
		}
	}
	if len(added) > 0 {
		var n int
		if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM nodes n JOIN node_versions v ON v.node_id = n.id AND v.last_point IS NULL
			WHERE n.parent_id = $1 AND n.name = ANY($2::text[]) AND NOT v.id = ANY($3::bigint[])`,
			req.Parent, added, append([]int64{}, closed...)).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: an added name is in the folder already", ErrInvalid)
		}
	}
	return nil
}

// checkStats checks what a commit says about its recovery point.
func checkStats(st *catalog.Stats, manifest []byte) error {
	switch {
	case st == nil:
		return fmt.Errorf("%w: a commit says what the recovery point holds", ErrInvalid)
	case len(manifest) != 32:
		return fmt.Errorf("%w: the manifest of a recovery point is a SHA-256", ErrInvalid)
	case st.Consistency != "" && st.Consistency != catalog.ConsistencyLiveScan && st.Consistency != catalog.ConsistencyVSS:
		return fmt.Errorf("%w: %q is not how files are read", ErrInvalid, st.Consistency)
	}
	for _, n := range []int64{st.FileCount, st.DirCount, st.TotalBytes, st.AddedCount, st.ModifiedCount, st.DeletedCount,
		st.NewObjectCount, st.NewObjectBytes, st.SkippedCount} {
		if n < 0 {
			return fmt.Errorf("%w: a count cannot be negative", ErrInvalid)
		}
	}
	return nil
}
