package clientapp

import (
	"context"
	"time"

	"timevault/internal/client"
	"timevault/internal/update"
)

// updateAgain is how long the program waits before it puts the same version of the host in place again: a host whose
// program is not of the version it says would otherwise be downloaded with every sync.
const updateAgain = 6 * time.Hour

// SelfUpdate is the Options.Update of the program at exe, of version current: it downloads the program of the host next to
// exe (update.Download checks its size and SHA-256), puts it in place of exe (update.Swap keeps the running one as
// exe.old-<version>), and returns client.ErrUpdated, so that the program starts again.
func SelfUpdate(store *Store, exe, current string) func(ctx context.Context, src update.Source, version string) error {
	return func(ctx context.Context, src update.Source, version string) error {
		m, err := src.Manifest(ctx)
		if err != nil {
			return err
		}
		if update.SameVersion(m.LatestVersion, current) {
			return nil
		}
		s := store.Get()
		if update.SameVersion(s.UpdateVersion, m.LatestVersion) && time.Since(s.UpdateAt) < updateAgain {
			return nil
		}
		staged := update.StagedPath(exe)
		if err := update.Download(ctx, src, m, staged); err != nil {
			return err
		}
		if _, err := update.Swap(exe, staged, current); err != nil {
			return err
		}
		_ = store.Update(func(s *Settings) { s.UpdateVersion, s.UpdateAt = m.LatestVersion, time.Now().UTC() })
		return client.ErrUpdated
	}
}
