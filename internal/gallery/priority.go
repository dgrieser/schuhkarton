package gallery

import (
	"context"
	"sync"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// Background work takes turns by rank: while thumbnails are being made,
// everything else waits, and while videos are being prepared, everything
// below them waits. A new photo without a thumbnail is a grey tile in the
// gallery; the other work only adds to what is already usable.
const (
	rankThumbs = iota // thumbnails and the large previews of photos
	rankVideo         // video previews and the H.264 copies browsers play
	rankOther         // faces, imports, re-encoding, duplicates, remote jobs …
)

// prioGate counts the passes of each rank that are running.
type prioGate struct {
	mu   sync.Mutex
	busy [rankOther]int
	free chan struct{} // closed when a count drops to zero
}

// hold marks a pass of rank as running until the returned func is called.
func (g *prioGate) hold(rank int) func() {
	g.mu.Lock()
	g.busy[rank]++
	g.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.busy[rank]--
			if g.busy[rank] == 0 && g.free != nil {
				close(g.free)
				g.free = nil
			}
			g.mu.Unlock()
		})
	}
}

// ahead tells whether a pass of a higher rank (a lower number) runs.
func (g *prioGate) ahead(rank int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.aheadLocked(rank)
}

func (g *prioGate) aheadLocked(rank int) bool {
	for r := range min(rank, len(g.busy)) {
		if g.busy[r] > 0 {
			return true
		}
	}
	return false
}

// turn returns a channel closed once no pass of a higher rank runs (or
// ctx ends).
func (g *prioGate) turn(ctx context.Context, rank int) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		g.wait(ctx, rank)
		close(ch)
	}()
	return ch
}

// wait returns once no pass of a higher rank (a lower number) runs, or
// with the error of ctx.
func (g *prioGate) wait(ctx context.Context, rank int) error {
	for {
		g.mu.Lock()
		if !g.aheadLocked(rank) {
			g.mu.Unlock()
			return ctx.Err()
		}
		if g.free == nil {
			g.free = make(chan struct{})
		}
		free := g.free
		g.mu.Unlock()
		select {
		case <-free:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// waitTurn is background.Wait for bulk work of a rank: it also lets the
// work of higher ranks go first. Work that is not bulk work (a request,
// a CLI command) does not wait.
func (l *Library) waitTurn(ctx context.Context, rank int) error {
	if err := background.Wait(ctx); err != nil {
		return err
	}
	if !background.Bulk(ctx) {
		return ctx.Err()
	}
	if err := l.prio.wait(ctx, rank); err != nil {
		return err
	}
	return background.Wait(ctx) // visitors who came meanwhile
}
