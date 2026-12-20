package backup

import (
	"context"
	"sync"
)

// Gate keeps the deletion of repository objects apart from backups. An Engine has one for its own runs and sweeps; the
// host of the clients on people's computers keeps one for each client whose content it has, because their backups run on
// those computers (internal/host).
//
// A backup that meets a file whose content is already in the repository does not write it again, and the
// content only becomes referenced when the run writes its versions into the catalog. Deleting object files
// while a run is in progress could therefore take away content the run relies on. Runs share the gate; a
// sweep has it alone.
//
// A sweep never waits: it gets the gate or is refused, so a backup is only ever held up by a sweep that is
// running, never by one that is waiting for its turn. The zero value is ready to use.
type Gate struct {
	mu   sync.Mutex
	runs int
	// sweeping is closed when the sweep in progress ends; it is nil while there is none.
	sweeping chan struct{}
}

// Enter takes the shared side. It waits while a sweep is in progress, calling waiting (when it is not nil)
// once before it does, and gives up when ctx ends.
func (g *Gate) Enter(ctx context.Context, waiting func()) error {
	told := false
	for {
		g.mu.Lock()
		sweep := g.sweeping
		if sweep == nil {
			g.runs++
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		if !told && waiting != nil {
			told = true
			waiting()
		}
		select {
		case <-sweep:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// TryEnter takes the shared side unless a sweep is in progress; it never waits.
func (g *Gate) TryEnter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.sweeping != nil {
		return false
	}
	g.runs++
	return true
}

// Leave gives back the shared side.
func (g *Gate) Leave() {
	g.mu.Lock()
	g.runs--
	g.mu.Unlock()
}

// TryExclusive takes the exclusive side, unless a run or another sweep has the gate.
func (g *Gate) TryExclusive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.runs > 0 || g.sweeping != nil {
		return false
	}
	g.sweeping = make(chan struct{})
	return true
}

// Release gives back the exclusive side and lets the waiting runs go on.
func (g *Gate) Release() {
	g.mu.Lock()
	close(g.sweeping)
	g.sweeping = nil
	g.mu.Unlock()
}
