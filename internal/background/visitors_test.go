package background

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestOverlappingVisitorsAndWindowEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var visitors Visitors
		background, cancel := context.WithCancel(visitors.Background(t.Context()))
		defer cancel()
		first, last := visitors.Begin(), visitors.Begin()
		done := make(chan error, 1)
		go func() { done <- Wait(background) }()
		first()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("work resumed while the second visitor was reading")
		default:
		}
		last()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		leave := visitors.Begin()
		defer leave()
		go func() { done <- Wait(background) }()
		synctest.Wait()
		cancel()
		if err := <-done; err != context.Canceled {
			t.Fatalf("window ended: %v", err)
		}
	})
}

func TestActivityPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var v Visitors
		ctx := v.Background(t.Context())
		v.Activity(30 * time.Second)
		done := make(chan error, 1)
		go func() { done <- Wait(ctx) }()
		start := time.Now()
		if err := Wait(Interactive(ctx)); err != nil || time.Since(start) != 0 {
			t.Fatal("edit stalled")
		}
		time.Sleep(20 * time.Second)
		v.Activity(30 * time.Second)
		needed := make(chan struct{})
		close(needed)
		if WaitUnless(ctx, needed) != nil || time.Since(start) != 20*time.Second {
			t.Fatal("joined transcode stalled")
		}
		if err := <-done; err != nil || time.Since(start) != 50*time.Second {
			t.Fatalf("resume: %v after %v", err, time.Since(start))
		}
	})
}
