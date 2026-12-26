package gallery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMediaTodoOnlyRequestedJob(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	l.opt.OverflowDir = t.TempDir()
	ctx := l.Visitors.Background(t.Context())
	l.tiers.localList.Store(&cacheWalk{done: make(chan struct{})})
	l.tiers.overflowList.Store(&cacheWalk{done: make(chan struct{})})
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if a, b, _, c := l.mediaTodo(ctx, "faces"); len(a)+len(b)+len(c) != 0 || ctx.Err() != nil {
		t.Fatal("face job waited for a cache walk or scheduled unrelated work")
	}
	l.tiers.localList.Store(nil)
	if l.haveThumb(ctx)(l.Items()[0]) || ctx.Err() != nil {
		t.Fatal("checking small previews touched the overflow tier")
	}
	l.tiers.overflowList.Store(nil)
}

func TestCacheTiers(t *testing.T) {
	defer func(g time.Duration) { spillGrace = g }(spillGrace)
	spillGrace = 0
	overflowSameDiskOK = true
	defer func() { overflowSameDiskOK = false }()
	root, over := t.TempDir(), t.TempDir()
	for i := range 4 {
		saveJPEG(t, filepath.Join(root, "2020", "IMG_2020010"+string(rune('1'+i))+"_120000.jpg"), picture(int64(200+i), 1600, 1200, 0), 90)
	}
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 2, Previews: true,
		MaxCache: 0, OverflowDir: over})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	l.GenerateAll(ctx)
	it := l.Items()[0]
	if !exists(l.CachePath(it, VarLarge)) {
		t.Fatal("no large preview in tier 1")
	}

	l.spill(ctx) // cap 0: every large file moves
	if exists(l.CachePath(it, VarLarge)) || !exists(l.overflowFile(it.key, VarLarge)) {
		t.Fatal("large preview not moved to tier 2")
	}
	if !exists(l.CachePath(it, VarSmall)) || exists(l.overflowFile(it.key, VarSmall)) {
		t.Error("thumbnail left tier 1")
	}
	if p, err := l.Ensure(ctx, it, VarLarge); err != nil || !strings.HasPrefix(p, over) {
		t.Errorf("served from %q (%v), want tier 2", p, err)
	}
	if exists(l.CachePath(it, VarLarge)) {
		t.Error("tier 2 file made again in tier 1")
	}
	l.mediaTodo(context.Background()) // counts a moved preview as there
	l.GenerateAll(ctx)
	if exists(l.CachePath(it, VarLarge)) {
		t.Error("background made a moved preview again")
	}

	// a written file: its tier 2 preview moves to the new key along
	old := it.key
	f, _ := os.OpenFile(l.Path(it), os.O_APPEND|os.O_WRONLY, 0)
	f.Write([]byte{0})
	f.Close()
	os.Chtimes(l.Path(it), time.Now(), time.Now().Add(time.Minute))
	l.afterWrite(it, 0)
	if it.key == old || exists(l.overflowFile(old, VarLarge)) || !exists(l.overflowFile(it.key, VarLarge)) {
		t.Error("tier 2 preview did not follow the new key")
	}
	// written during the grace time: no copy stays here under the new key
	it2 := l.Items()[1]
	// as just after a move: in tier 2, and still here until spillGrace ends
	tmp, err := copyToTemp(ctx, l.overflowFile(it2.key, VarLarge), l.CachePath(it2, VarLarge))
	if err != nil {
		t.Fatal(err)
	}
	os.Rename(tmp, l.CachePath(it2, VarLarge))
	old2 := it2.key
	f, _ = os.OpenFile(l.Path(it2), os.O_APPEND|os.O_WRONLY, 0)
	f.Write([]byte{0})
	f.Close()
	os.Chtimes(l.Path(it2), time.Now(), time.Now().Add(2*time.Minute))
	l.afterWrite(it2, 0)
	if it2.key == old2 || exists(l.CachePath(it2, VarLarge)) || !exists(l.overflowFile(it2.key, VarLarge)) {
		t.Error("copy in tier 1 left under the new key")
	}
	l.removeDerivatives(it.key, 0, it.Kind)
	if exists(l.overflowFile(it.key, VarLarge)) {
		t.Error("tier 2 preview not removed")
	}
}

// Below the cap nothing moves; above it the oldest large files first.
func TestSpillOldestFirst(t *testing.T) {
	defer func(g time.Duration) { spillGrace = g }(spillGrace)
	spillGrace = 0
	overflowSameDiskOK = true
	defer func() { overflowSameDiskOK = false }()
	cache, over := t.TempDir(), t.TempDir()
	l := &Library{opt: Options{CacheDir: cache, OverflowDir: over}}
	mk := func(name string, size int, age time.Duration) string {
		p := filepath.Join(cache, "thumbs", name[:2], name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, size), 0o644)
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	oldest := mk("aa11-m.jpg", 4000, 3*time.Hour)
	middle := mk("bb22-m.jpg", 4000, 2*time.Hour)
	video := mk("ff66-p.mp4", 400, 6*time.Hour) // a video preview stays: the grid plays them
	newest := mk("cc33-h.mp4", 4000, time.Hour)
	thumb := mk("dd44-s.jpg", 4000, 5*time.Hour)
	l.opt.MaxCache = 20000
	l.spill(context.Background())
	if !exists(oldest) {
		t.Fatal("moved below the cap")
	}
	l.opt.MaxCache = 12000 // 16000 now: down to 10800, two files go
	l.spill(context.Background())
	if exists(oldest) || exists(middle) || !exists(newest) || !exists(thumb) {
		t.Errorf("oldest %v middle %v newest %v thumb %v", exists(oldest), exists(middle), exists(newest), exists(thumb))
	}
	if !exists(filepath.Join(over, "thumbs", "aa", "aa11-m.jpg")) || !exists(filepath.Join(over, "thumbs", "bb", "bb22-m.jpg")) {
		t.Error("not in tier 2")
	}
	// with the grace time a request that has the old path still finds it
	spillGrace = 50 * time.Millisecond
	l.opt.MaxCache = 0
	l.spill(context.Background())
	if !exists(newest) {
		t.Error("removed at once")
	}
	time.Sleep(200 * time.Millisecond)
	if exists(newest) || !exists(filepath.Join(over, "thumbs", "cc", "cc33-h.mp4")) {
		t.Error("not removed after the grace time")
	}
	if !exists(video) {
		t.Error("video preview moved to tier 2")
	}
	// overflow folder gone (NAS not mounted): nothing is written there
	gone := filepath.Join(t.TempDir(), "nas", "cache")
	l.opt.OverflowDir = gone
	mk("ee55-m.jpg", 4000, time.Hour)
	if l.spill(context.Background()) || exists(gone) {
		t.Error("spilled into a missing overflow folder")
	}
	// on the same disk as the cache (a mount point without its share)
	l.opt.OverflowDir = over
	overflowSameDiskOK = false
	if l.spill(context.Background()) || exists(filepath.Join(over, "thumbs", "ee")) {
		t.Error("spilled onto the same disk")
	}
	overflowSameDiskOK = true
	l.opt.OverflowDir = over
	// a closed time window stops a copy
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l.spill(ctx) || !exists(filepath.Join(cache, "thumbs", "ee", "ee55-m.jpg")) {
		t.Error("spilled after the window closed")
	}
	if variantOf("abc-m.jpg") != "m" || variantOf("abc-h.mp4.123.tmp") != "" || variantOf("x.jpg") != "" {
		t.Error("variantOf")
	}
}

// Photos whose large preview moved to tier 2 count as having one.
func TestHavePreview(t *testing.T) {
	defer func(g time.Duration) { spillGrace = g }(spillGrace)
	spillGrace = 0
	overflowSameDiskOK = true
	defer func() { overflowSameDiskOK = false }()
	root, over := t.TempDir(), t.TempDir()
	for i := range 3 {
		saveJPEG(t, filepath.Join(root, "2020", "IMG_2020010"+string(rune('1'+i))+"_120000.jpg"), picture(int64(300+i), 800, 600, 0), 90)
	}
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, MaxCache: -1, OverflowDir: over})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	l.Scan(ctx)
	l.GenerateAll(ctx)
	items := l.Items()
	l.Ensure(ctx, items[0], VarLarge) // here
	l.Ensure(ctx, items[1], VarLarge) // moved below
	if err := l.moveToTier2(ctx, l.CachePath(items[1], VarLarge), l.overflowFile(items[1].key, VarLarge)); err != nil {
		t.Fatal(err)
	}
	have := l.havePreview(ctx)
	if !have(items[0]) || !have(items[1]) || have(items[2]) {
		t.Errorf("here %v, tier 2 %v, none %v", have(items[0]), have(items[1]), have(items[2]))
	}
}

// A share that hangs: the lookup in tier 2 gives up after tier2Wait, then
// tier 2 is not asked at all for a while; viewers get an error at once.
func TestTier2Hangs(t *testing.T) {
	defer func(g time.Duration) { spillGrace = g }(spillGrace)
	defer func(w, p time.Duration, f func(string) bool) { tier2Wait, tier2Pause, tier2Exists = w, p, f }(tier2Wait, tier2Pause, tier2Exists)
	spillGrace = 0
	overflowSameDiskOK = true
	defer func() { overflowSameDiskOK = false }()
	root, over := t.TempDir(), t.TempDir()
	saveJPEG(t, filepath.Join(root, "2020", "IMG_20200101_120000.jpg"), picture(7, 1600, 1200, 0), 90)
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, Previews: true, OverflowDir: over})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	l.GenerateAll(ctx)
	l.spill(ctx)
	it := l.Items()[0]
	if !exists(l.overflowFile(it.key, VarLarge)) {
		t.Fatal("large preview not in tier 2")
	}

	hang := make(chan struct{})
	var asked atomic.Int32
	tier2Wait, tier2Pause = 50*time.Millisecond, time.Hour
	tier2Exists = func(string) bool { asked.Add(1); <-hang; return true }
	start := time.Now()
	if _, err := l.Ensure(ctx, it, VarLarge); !errors.Is(err, ErrTier2Away) || time.Since(start) > 2*time.Second {
		t.Fatalf("first lookup: %v after %v", err, time.Since(start))
	}
	start = time.Now()
	if _, err := l.Ensure(ctx, it, VarLarge); !errors.Is(err, ErrTier2Away) || time.Since(start) > 20*time.Millisecond || asked.Load() != 1 {
		t.Errorf("while away: %v after %v, asked %d times", err, time.Since(start), asked.Load())
	}
	if !l.hasCached(it, VarLarge, false) || exists(l.CachePath(it, VarLarge)) {
		t.Error("made again in tier 1 while tier 2 is away")
	}
	// after the pause the share still hangs: many viewers at once start
	// only as many lookups as allowed, the hanging one included
	l.tiers.lookups = make(chan struct{}, 3)
	l.tiers.awayUntil.Store(0)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() { defer wg.Done(); l.Ensure(ctx, it, VarLarge) }()
	}
	wg.Wait()
	if n := asked.Load(); n > 4 || len(l.tiers.lookups) > 3 { // the first one holds no place here
		t.Errorf("hanging lookups: asked %d times, %d under way", n, len(l.tiers.lookups))
	}
	// back again: the hanging lookups end
	tier2Exists = exists
	close(hang)
	for i := 0; len(l.tiers.lookups) > 0 && i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	l.tiers.awayUntil.Store(0)
	if p, err := l.Ensure(ctx, it, VarLarge); err != nil || !strings.HasPrefix(p, over) {
		t.Errorf("after the pause: %q %v", p, err)
	}
	// many viewers at once on a share that answers: they wait their turn
	l.tiers.lookups = make(chan struct{}, 1)
	tier2Wait = 2 * time.Second
	tier2Exists = func(p string) bool { time.Sleep(5 * time.Millisecond); return exists(p) }
	var failed atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := l.Ensure(ctx, it, VarLarge); err != nil {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Errorf("%d of 8 viewers failed on a share that answers", failed.Load())
	}
}

// A file renamed or removed before it moved frees nothing here: spill
// goes on with the next one instead of counting it.
func TestSpillGoneFile(t *testing.T) {
	var l Library
	if err := l.moveToTier2(context.Background(), filepath.Join(t.TempDir(), "gone-l.jpg"), filepath.Join(t.TempDir(), "x-l.jpg")); !errors.Is(err, errSpillGone) {
		t.Errorf("got %v", err)
	}
}

// A file a viewer reads from tier 2 comes back to tier 1, as the newest.
func TestBringBack(t *testing.T) {
	cache, over := t.TempDir(), t.TempDir()
	l := &Library{opt: Options{CacheDir: cache, OverflowDir: over}}
	l.tiers.back = make(chan [2]string, 4)
	from := filepath.Join(over, "thumbs", "aa", "aa11-m.jpg")
	to := filepath.Join(cache, "thumbs", "aa", "aa11-m.jpg")
	os.MkdirAll(filepath.Dir(from), 0o755)
	os.WriteFile(from, []byte("big"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(from, old, old)
	l.bringBack(from, to)
	l.bringBack(from, to) // asked twice: copied once
	if len(l.tiers.back) != 1 {
		t.Fatalf("%d queued", len(l.tiers.back))
	}
	ft := <-l.tiers.back
	l.copyBack(context.Background(), ft[0], ft[1])
	st, err := os.Stat(to)
	if err != nil || time.Since(st.ModTime()) > time.Minute {
		t.Fatalf("not back as the newest: %v", err)
	}
	if b, _ := os.ReadFile(to); string(b) != "big" {
		t.Error("content")
	}
}
