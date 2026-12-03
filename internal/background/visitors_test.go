package background

import (
	"context"
	"testing"
	"testing/synctest"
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
