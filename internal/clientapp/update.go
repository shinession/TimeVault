package clientapp

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"time"

	"timevault/internal/client"
	"timevault/internal/update"
)

// updateAgain is how long the program waits before it puts the same version of the host in place again: a host whose
// program is not of the version it says would otherwise be downloaded with every sync.
const updateAgain = 6 * time.Hour

// SelfUpdate is the Options.Update of the program at exe, of version current: it downloads the program of the host next to
// exe (update.Download checks its size and SHA-256), checks that it is a newer release signed with one of keys, puts it in
// place of exe (update.Swap keeps the running one as exe.old-<version>), and returns client.ErrUpdated, so that the program
// starts again. The program runs with administrator rights and comes from the host over http too, so without the signature
// nothing is put in place.
func SelfUpdate(store *Store, exe, current string, keys []ed25519.PublicKey) func(ctx context.Context, src update.Source, version string) error {
	return func(ctx context.Context, src update.Source, version string) error {
		m, err := src.Manifest(ctx)
		if err != nil {
			return err
		}
		if !update.Newer(m.LatestVersion, current) {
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
		tried := func() {
			_ = store.Update(func(s *Settings) { s.UpdateVersion, s.UpdateAt = m.LatestVersion, time.Now().UTC() })
		}
		if err := update.VerifyFile(staged, m.LatestVersion, keys); err != nil {
			_ = os.Remove(staged)
			tried() // it is not downloaded again with every sync
			return fmt.Errorf("the program of the host was not put in place: %w", err)
		}
		if _, err := update.Swap(exe, staged, current); err != nil {
			return err
		}
		tried()
		return client.ErrUpdated
	}
}
