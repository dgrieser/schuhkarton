package gallery

import (
	"context"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// nowOnly is a window open now (two hours each side) for the given kinds of
// work only.
func nowOnly(jobs ...string) schedule.Window {
	m := time.Now().Hour()*60 + time.Now().Minute()
	return schedule.Window{Rules: []schedule.Rule{{Days: schedule.AllDays,
		From: (m + 1440 - 120) % 1440, To: (m + 120) % 1440, Jobs: jobs}}}
}

func TestMediaLoopKeepsToItsWindow(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	it := byRel(l, "a.jpg")
	// another kind's pass leaves the thumbnails alone
	l.generate(context.Background(), schedule.JobFaces)
	if l.hasCached(it, VarSmall, false) {
		t.Fatal("thumbnail made in the pass of the faces")
	}
	loop := func(w schedule.Window) {
		l.opt.Window = w
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); l.mediaLoop(ctx, schedule.JobThumbs) }()
		l.media.kickJob(schedule.JobThumbs)
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && !l.hasCached(it, VarSmall, false); {
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		<-done
	}
	// only the faces may run now: no thumbnail
	loop(nowOnly(schedule.JobFaces))
	if l.hasCached(it, VarSmall, false) {
		t.Error("thumbnail made outside its window")
	}
	// the thumbnails' window: made
	loop(nowOnly(schedule.JobThumbs))
	if !l.hasCached(it, VarSmall, false) {
		t.Error("thumbnail not made in its window")
	}
}
