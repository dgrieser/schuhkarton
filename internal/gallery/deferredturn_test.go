package gallery

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

func deferredLibrary(t *testing.T) (*Library, *Item, string) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell fake")
	}
	l, _ := testLib(t, "a.jpg")
	bin := filepath.Join(t.TempDir(), "fake-exiftool")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\" >> \"$0.log\"\necho '1 image files updated'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	l.opt.ExifTool, l.opt.WriteFiles = bin, true
	l.opt.Window = schedule.Daily(0, 1)
	l.opsOn.Store(true)
	a := byRel(l, "a.jpg")
	a.W, a.H, a.Aspect = 40, 30, 4.0/3
	a.Faces = []Face{{X: .1, Y: .2, W: .3, H: .1}}
	if _, err := l.Ensure(t.Context(), a, VarSmall); err != nil {
		t.Fatal(err)
	}
	return l, a, bin + ".log"
}

func TestTurnSavedBeforeWrite(t *testing.T) {
	l, a, log := deferredLibrary(t)
	initial := a.key
	r, err := l.Rotate([]string{a.ID}, 90, "admin")
	if err != nil || r.Queued != 1 || r.Written != 0 || exists(log) || a.Rot != 90 || a.W != 30 || !near(a.Faces[0].X, .7) || !exists(l.CachePath(a, VarSmall)) {
		t.Fatalf("display: %+v %v", r, err)
	}
	if len(l.pendingTurns()) != 1 {
		t.Fatal("not scheduled")
	}
	if _, err := l.Rotate([]string{a.ID}, 270, "admin"); err != nil || a.key != initial || len(l.pendingTurns()) != 0 || exists(log) {
		t.Fatal("undo wrote to disk")
	}
	if _, err := l.Rotate([]string{a.ID}, 90, "admin"); err != nil {
		t.Fatal(err)
	}
	l2 := reopen(t, l)
	it := l2.Get(a.ID)
	if it.Rot != 90 || len(l2.pendingTurns()) != 1 || !near(it.Faces[0].X, .7) {
		t.Fatal("restart lost pending turn")
	}
	if err := l2.flushTurn(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	if err := l2.flushTurn(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil || strings.Count(string(b), "-Orientation#=6") != 1 || it.Orient != 6 || it.Rot != 0 || it.W != 30 || !near(it.Faces[0].X, .7) || len(l2.pendingTurns()) != 0 || !exists(l2.CachePath(it, VarSmall)) {
		t.Fatalf("write: %v %q %dx%d rot %d", err, b, it.W, it.H, it.Rot)
	}
}

func TestTurnDuringIndexWrite(t *testing.T) {
	l, a, _ := deferredLibrary(t)
	diskMu.Lock()
	defer diskMu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := l.Rotate([]string{a.ID}, 90, "admin")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("interactive rotation stalled behind a bulk save")
	}
}

func TestTurnReusesPreview(t *testing.T) {
	l, a, _ := deferredLibrary(t)
	if _, err := l.Ensure(t.Context(), a, VarLarge); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Rotate([]string{a.ID}, 90, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(l.Path(a), l.Path(a)+".away"); err != nil {
		t.Fatal(err)
	}
	p, err := l.Ensure(t.Context(), a, VarLarge)
	if err != nil {
		t.Fatal(err)
	}
	img, err := decodeFile(p)
	if err != nil || img.Bounds().Dx() >= img.Bounds().Dy() {
		t.Fatalf("expected portrait preview: %v", err)
	}
}

func TestTurnSkipsChangedFile(t *testing.T) {
	l, a, log := deferredLibrary(t)
	if _, err := l.Rotate([]string{a.ID}, 180, "admin"); err != nil {
		t.Fatal(err)
	}
	next := time.Now().Add(time.Hour)
	if err := os.Chtimes(l.Path(a), next, next); err != nil {
		t.Fatal(err)
	}
	if err := l.flushTurn(t.Context(), a.ID); err == nil || exists(log) || len(l.pendingTurns()) != 1 {
		t.Fatal("wrote to changed file")
	}
}

func TestCleanupCacheInvalidation(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	a := l.Items()[0]
	a.W, a.H = 100, 100
	counts := l.CleanupCounts()
	if counts[CleanSmall] != 1 {
		t.Fatal(counts)
	}
	counts[CleanSmall] = 10
	if l.CleanupCounts()[CleanSmall] != 1 {
		t.Fatal("returned mutable map")
	}
	if _, err := l.CleanupKeep(CleanSmall, []string{a.ID}, false); err != nil || l.CleanupCounts()[CleanSmall] != 0 {
		t.Fatal("keep stale")
	}
	l.setCheck(a, &checkInfo{Turn: 90, TurnChecked: true, Sure: .9, Shown: shownOrient(a)})
	if l.CleanupCounts()[CleanOrient] != 1 {
		t.Fatal("check stale")
	}
	l.opsOn.Store(true)
	if _, err := l.Enqueue(OpRotate, "admin", true, RotateArgs{IDs: []string{a.ID}, Deg: 90}); err != nil || l.CleanupCounts()[CleanOrient] != 0 {
		t.Fatal("queued stale")
	}
}

func TestTurnExifIntegration(t *testing.T) {
	et := FindExifTool("")
	if et == "" {
		t.Skip("exiftool missing")
	}
	l, a, _ := deferredLibrary(t)
	l.opt.ExifTool = et
	start := time.Now()
	if _, err := l.Rotate([]string{a.ID}, 90, "admin"); err != nil {
		t.Fatal(err)
	}
	t.Log("local rotation", time.Since(start))
	if err := l.flushTurn(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	out, err := exifToolCmd(et, "-s3", "-n", "-Orientation", l.Path(a)).Output()
	if err != nil || strings.TrimSpace(string(out)) != "6" || a.Rot != 0 || shownOrient(a) != 6 {
		t.Fatalf("orientation: %s %v", out, err)
	}
}
