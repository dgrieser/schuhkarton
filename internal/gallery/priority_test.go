package gallery

import (
	"context"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
)

func TestPrioGateOrder(t *testing.T) {
	var g prioGate
	ctx := context.Background()
	releaseThumbs := g.hold(rankThumbs)
	releaseVideo := g.hold(rankVideo)

	waited := func(rank int) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			g.wait(ctx, rank)
			close(done)
		}()
		return done
	}
	thumbs, video, other := waited(rankThumbs), waited(rankVideo), waited(rankOther)
	select {
	case <-thumbs:
	case <-time.After(time.Second):
		t.Fatal("thumbnails waited")
	}
	select {
	case <-video:
		t.Fatal("videos went before the thumbnails")
	case <-other:
		t.Fatal("other work went before the thumbnails")
	case <-time.After(50 * time.Millisecond):
	}
	releaseThumbs()
	releaseThumbs() // twice: counted once
	select {
	case <-video:
	case <-time.After(time.Second):
		t.Fatal("videos still wait")
	}
	select {
	case <-other:
		t.Fatal("other work went before the videos")
	case <-time.After(50 * time.Millisecond):
	}
	releaseVideo()
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("other work still waits")
	}
}

func TestWaitTurnOnlyBulk(t *testing.T) {
	l := &Library{}
	defer l.prio.hold(rankThumbs)()
	// a request or CLI command does not wait
	if err := l.waitTurn(context.Background(), rankOther); err != nil {
		t.Fatal(err)
	}
	var v background.Visitors
	ctx, cancel := context.WithTimeout(v.Background(context.Background()), 50*time.Millisecond)
	defer cancel()
	if err := l.waitTurn(ctx, rankOther); err == nil {
		t.Fatal("bulk work did not wait for the thumbnails")
	}
	if err := l.waitTurn(v.Background(context.Background()), rankThumbs); err != nil {
		t.Fatal(err)
	}
}
