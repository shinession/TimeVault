package client

import (
	"context"
	"crypto/rand"
	"log/slog"

	"timevault/internal/clientapi"
	"timevault/internal/restore"
)

// NewRestorer is the restore.Manager for a restore job that the computer claimed: the catalog of the job over HTTP, the
// content from repo (a Repository of the host, or the repository in the computer's own shared folder), the restore folder
// of the computer as its root, and the outcome of every item sent to the host (jobs/items). The computer runs Execute with
// the request of the job.
func NewRestorer(conn *Conn, job, source int64, repo restore.Repository, root string, log *slog.Logger) (*restore.Manager, error) {
	// The confirmations of plans are the host's; the key of this Manager signs nothing that leaves it.
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return restore.New(restore.Config{
		Catalog: NewCatalog(conn, job, source), Repository: repo, Root: root, TokenKey: key, Logger: log,
		StoreItems: func(ctx context.Context, jobID int64, rows []restore.StoredItem) error {
			return conn.Call(ctx, clientapi.OpJobItems, clientapi.JobItemsRequest{ID: jobID, Items: rows, Call: newCall()}, nil)
		},
	})
}
