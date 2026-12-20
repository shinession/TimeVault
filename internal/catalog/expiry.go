package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ExpireOptions tunes ExpireDeleted.
type ExpireOptions struct {
	// Days is how long a deleted file is kept, counted from the recovery point that found it gone. At least 1.
	Days int
	// BatchPaths is how many files and folders one transaction handles; 0 means 500.
	BatchPaths int
}

// ExpireResult tells what ExpireDeleted deleted.
type ExpireResult struct {
	// Files is the number of deleted files whose history went, and Versions the number of their versions.
	Files, Versions int64
	// Folders is the number of deleted folders whose history went.
	Folders int64
	// PointsMarked is the number of recovery points newly flagged partial.
	PointsMarked int
}

// ExpirePreview tells what ExpireDeleted would delete.
type ExpirePreview struct {
	Files, Versions, Folders int64
}

// Any reports whether there is anything to delete.
func (p ExpirePreview) Any() bool { return p.Files+p.Folders > 0 }

const (
	// expiryPointSQL finds the newest recovery point of a source that is older than the days to keep, 0 when there
	// is none. $1 is the source, $2 the days. What was gone at that point has been gone for longer than that.
	//
	// Only the points before the first one that is not old enough count. The times of the points follow their numbers
	// unless the clock of the database server was wrong once, and a single point that such a clock dated long ago must
	// not make everything before it look old.
	expiryPointSQL = `
		WITH recent AS (
			SELECT min(seq) AS seq FROM recovery_points
			WHERE source_id = $1 AND state = 'committed' AND captured_at > now() - make_interval(days => $2)
		)
		SELECT coalesce(max(p.seq), 0) FROM recovery_points p, recent
		WHERE p.source_id = $1 AND p.state = 'committed' AND (recent.seq IS NULL OR p.seq < recent.seq)`

	// expiredVersion says that the version v belongs to a path that was gone at recovery point $2 already and has
	// not come back since: none of its versions is valid at that point or later. A version that is still open counts
	// as valid, also one that a backup wrote which has not finished. Together with the preview below and the
	// deletion it decides what goes, so the three cannot disagree.
	//
	// Nothing that was still there at point $2 is touched, so every recovery point since then stays as it is.
	expiredVersion = `v.source_id = $1 AND v.last_point < $2 AND NOT EXISTS (
		      SELECT 1 FROM node_versions w WHERE w.node_id = v.node_id AND (w.last_point IS NULL OR w.last_point >= $2))`

	// A child is always created after its folder, so this order puts the contents of a folder before the folder.
	expiredPathsSQL = `SELECT DISTINCT v.node_id FROM node_versions v WHERE ` + expiredVersion + ` ORDER BY v.node_id DESC`

	expiredPreviewSQL = `
		SELECT count(*) FILTER (WHERE files > 0), coalesce(sum(files), 0)::bigint, count(*) FILTER (WHERE files = 0)
		FROM (SELECT count(*) FILTER (WHERE NOT v.is_dir) AS files FROM node_versions v WHERE ` + expiredVersion + ` GROUP BY v.node_id) g`

	expireDeleteSQL = `
		DELETE FROM node_versions v WHERE ` + expiredVersion + ` AND v.node_id = ANY($3::bigint[])
		RETURNING v.node_id, v.first_point, v.last_point, v.is_dir`

	// A path that has no version left and holds nothing is forgotten too. The root of a source always stays.
	forgetPathsSQL = `
		DELETE FROM nodes n
		WHERE n.id = ANY($1::bigint[]) AND n.parent_id IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM node_versions v WHERE v.node_id = n.id)
		  AND NOT EXISTS (SELECT 1 FROM nodes c WHERE c.parent_id = n.id)`
)

// expiryPoint is the newest recovery point of a source that is older than days, or 0.
func (s *Store) expiryPoint(ctx context.Context, sourceID int64, days int) (int, error) {
	if days < 1 {
		return 0, fmt.Errorf("catalog: deleted files must be kept for at least 1 day, got %d", days)
	}
	var seq int
	if err := s.pool.QueryRow(ctx, expiryPointSQL, sourceID, days).Scan(&seq); err != nil {
		return 0, fmt.Errorf("catalog: find the recovery points older than %d days: %w", days, err)
	}
	return seq, nil
}

// PreviewExpired tells what ExpireDeleted would delete now if deleted files were kept for the given number of days.
// It changes nothing and needs no lock.
func (s *Store) PreviewExpired(ctx context.Context, sourceID int64, days int) (ExpirePreview, error) {
	var p ExpirePreview
	seq, err := s.expiryPoint(ctx, sourceID, days)
	if err != nil || seq == 0 {
		return p, err
	}
	if err := s.pool.QueryRow(ctx, expiredPreviewSQL, sourceID, seq).Scan(&p.Files, &p.Versions, &p.Folders); err != nil {
		return ExpirePreview{}, fmt.Errorf("catalog: preview the deleted files to expire: %w", err)
	}
	return p, nil
}

// ExpireDeleted deletes the whole history of the files and folders of a source that a recovery point older than
// opts.Days found gone and that have not come back since, and flags the recovery points that showed them as partial.
// The recovery points of the last opts.Days days are never touched.
//
// A file that was moved or renamed is a deleted file at its old path; its content stays in the repository as long
// as the version at the new path, or any other version, needs it. A file that a new exclude pattern leaves out counts
// as deleted as well, because the backups no longer see it.
//
// The lock is the caller's proof that it is the only writer of the source. Paths are handled in batches, each in one
// transaction that also flags the recovery points, so an interrupted run can be repeated. Content that no version
// needs any more is left in the repository until it is swept.
func (s *Store) ExpireDeleted(ctx context.Context, lock *SourceLock, opts ExpireOptions) (ExpireResult, error) {
	var res ExpireResult
	if lock == nil {
		return res, errors.New("catalog: expiring deleted files needs the lock of the source")
	}
	batch := opts.BatchPaths
	if batch < 1 {
		batch = defaultPruneBatch
	}
	seq, err := s.expiryPoint(ctx, lock.sourceID, opts.Days)
	if err != nil || seq == 0 {
		return res, err
	}
	rows, err := s.pool.Query(ctx, expiredPathsSQL, lock.sourceID, seq)
	if err != nil {
		return res, fmt.Errorf("catalog: find deleted files to expire: %w", err)
	}
	paths, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return res, fmt.Errorf("catalog: find deleted files to expire: %w", err)
	}
	for start := 0; start < len(paths); start += batch {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		done, err := s.expireBatch(ctx, lock.sourceID, seq, paths[start:min(start+batch, len(paths))])
		if err != nil {
			return res, err
		}
		res.Files += done.Files
		res.Versions += done.Versions
		res.Folders += done.Folders
		res.PointsMarked += done.PointsMarked
	}
	return res, nil
}

func (s *Store) expireBatch(ctx context.Context, sourceID int64, seq int, paths []int64) (ExpireResult, error) {
	var res ExpireResult
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("catalog: expire: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	rows, err := tx.Query(ctx, expireDeleteSQL, sourceID, seq, paths)
	if err != nil {
		return res, fmt.Errorf("catalog: delete the versions of deleted files: %w", err)
	}
	files := make(map[int64]int64) // path -> its file versions
	var spans []span
	var node int64
	var sp span
	var isDir bool
	if _, err := pgx.ForEachRow(rows, []any{&node, &sp.first, &sp.last, &isDir}, func() error {
		spans = append(spans, sp)
		if isDir {
			files[node] += 0
		} else {
			files[node]++
		}
		return nil
	}); err != nil {
		return res, fmt.Errorf("catalog: delete the versions of deleted files: %w", err)
	}
	if len(spans) == 0 {
		return res, nil
	}
	for _, versions := range files {
		if versions == 0 {
			res.Folders++
			continue
		}
		res.Files++
		res.Versions += versions
	}

	lo, hi := mergeSpans(spans)
	tag, err := tx.Exec(ctx, pruneFlagPartialSQL, sourceID, lo, hi)
	if err != nil {
		return ExpireResult{}, fmt.Errorf("catalog: flag partial recovery points: %w", err)
	}
	res.PointsMarked = int(tag.RowsAffected())

	// Folders inside folders go one level at a time: a statement does not see what it deletes itself.
	for {
		tag, err := tx.Exec(ctx, forgetPathsSQL, paths)
		if err != nil {
			return ExpireResult{}, fmt.Errorf("catalog: forget deleted paths: %w", err)
		}
		if tag.RowsAffected() == 0 {
			break
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ExpireResult{}, fmt.Errorf("catalog: commit expiry: %w", err)
	}
	return res, nil
}
