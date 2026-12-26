package gallery

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Two cache tiers (cache.max_size, cache.overflow_dir): everything is made
// in the cache folder (tier 1, a local disk). When it grows above the cap,
// the large files (lightbox previews, video previews, converted videos)
// move to the overflow folder (tier 2, e.g. on the NAS), oldest first, and
// are read from there. A file a viewer read from there is copied back (the
// share may take seconds to wake up; the next look is quick), as the newest.
// Thumbnails, face crops, video previews (small, the grid plays them) and
// the index always stay in tier 1.

// spillable tells which variants may move to tier 2.
func spillable(variant string) bool {
	return fixedPreset(variant) || variant == VarLarge || variant == VarH264 || variant == VarHEVC || variant == VarAdaptive
}

// inTier2Variant tells which variants may be found in tier 2: the ones
// that move there, and video previews moved by older versions.
func inTier2Variant(variant string) bool {
	return spillable(variant) || variant == VarPreview
}

// variantOf returns the variant of a cache file name ("<key>-<v>.<ext>").
func variantOf(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if i := strings.LastIndexByte(base, '-'); i > 0 && i == len(base)-2 {
		return base[i+1:]
	}
	return ""
}

type cacheTiers struct {
	localList, overflowList atomic.Pointer[cacheWalk]
	mu                      sync.Mutex // one file at a time moves (rekey, spill, removal)
	wake                    chan struct{}
	spilled                 int64          // files moved in this run, for the log
	awayUntil               atomic.Int64   // tier 2 did not answer: not asked before this time (unix ns)
	lookups                 chan struct{}  // viewers' lookups under way, those left hanging included
	back                    chan [2]string // files to copy back from tier 2 (from, to)
	backing                 sync.Map       // to -> true: queued or being copied
}

// Tier 2 is a share, and a share can hang. A viewer's lookup there waits at
// most tier2Wait; when the share did not answer, tier 2 counts as away for
// tier2Pause and is not asked at all, so requests fail at once instead of
// piling up (over HTTP/2 a few hanging requests stall the whole page). The
// lookups under way are bounded too (a hanging one counts until it ends);
// a lookup waits for its turn within the same tier2Wait.
// Background work waits for the share instead: it must not take a hang
// for a failure of the file.
var (
	tier2Wait       = 4 * time.Second
	tier2Pause      = 30 * time.Second
	maxTier2Lookups = 16
	tier2Exists     = exists
)

// ErrTier2Away: the file may be in tier 2, but the share does not answer.
var ErrTier2Away = errors.New("the cache on the network share does not answer")

// inTier2 tells whether a file is in tier 2, waiting at most tier2Wait.
func (l *Library) inTier2(p string) (bool, error) {
	if time.Now().UnixNano() < l.tiers.awayUntil.Load() {
		return false, ErrTier2Away
	}
	t := time.NewTimer(tier2Wait)
	defer t.Stop()
	away := func() (bool, error) {
		now := time.Now()
		if l.tiers.awayUntil.Swap(now.Add(tier2Pause).UnixNano()) < now.UnixNano() {
			l.logf("cache tier 2 (%s): no answer within %v, not asked for %v", l.opt.OverflowDir, tier2Wait, tier2Pause)
		}
		return false, ErrTier2Away
	}
	slots := l.tiers.lookups
	if slots != nil {
		select {
		case slots <- struct{}{}:
		case <-t.C:
			return away() // every lookup hangs
		}
	}
	res, look := make(chan bool, 1), tier2Exists
	go func() {
		ok := look(p)
		if slots != nil {
			<-slots
		}
		res <- ok
	}()
	select {
	case ok := <-res:
		return ok, nil
	case <-t.C:
		return away()
	}
}

// overflowFile is where a variant of a key lives in tier 2 ("" without one).
func (l *Library) overflowFile(key, variant string) string {
	if l.opt.OverflowDir == "" || !inTier2Variant(variant) || len(key) < 2 {
		return ""
	}
	return filepath.Join(l.opt.OverflowDir, "thumbs", key[:2], filepath.Base(l.cacheFile(key, variant)))
}

// cached returns the path of a derivative in tier 1 or tier 2 ("" when it
// does not exist yet). For a viewer (not background) it fails with
// ErrTier2Away when the derivative may be in tier 2 but the share does not
// answer; background work waits for the share.
func (l *Library) cached(it *Item, variant string, background bool) (string, error) {
	if p := l.CachePath(it, variant); exists(p) {
		return p, nil
	}
	p := l.overflowFile(it.key, variant)
	if p == "" {
		return "", nil
	}
	if background {
		if exists(p) {
			return p, nil
		}
		return "", nil
	}
	if ok, err := l.inTier2(p); !ok {
		return "", err
	}
	l.bringBack(p, l.CachePath(it, variant))
	return p, nil
}

// bringBack copies a file a viewer read from tier 2 back to tier 1, in the
// background, a few at a time (more wait for the next look).
func (l *Library) bringBack(from, to string) {
	if l.tiers.back == nil {
		return
	}
	if _, busy := l.tiers.backing.LoadOrStore(to, true); busy {
		return
	}
	select {
	case l.tiers.back <- [2]string{from, to}:
	default:
		l.tiers.backing.Delete(to)
	}
}

func (l *Library) bringBackLoop(ctx context.Context) {
	defer l.bg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case ft := <-l.tiers.back:
			if background.Wait(ctx) != nil {
				return
			}
			l.copyBack(ctx, ft[0], ft[1])
			l.tiers.backing.Delete(ft[1])
		}
	}
}

func (l *Library) copyBack(ctx context.Context, from, to string) {
	if exists(to) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return
	}
	tmp, err := copyToTemp(ctx, from, to)
	if err != nil {
		return
	}
	now := time.Now()
	os.Chtimes(tmp, now, now) // the newest: the last to move out again
	l.tiers.mu.Lock()
	defer l.tiers.mu.Unlock()
	if exists(to) || !exists(from) { // made anew or removed (rotated, deleted) meanwhile
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, to); err != nil {
		os.Remove(tmp)
		return
	}
	l.kickSpill()
}

// CachedPath is cached for the server (a viewer).
func (l *Library) CachedPath(it *Item, variant string) (string, error) {
	return l.cached(it, variant, false)
}

// hasCached tells whether a derivative exists; when tier 2 does not answer,
// what may be there counts as there (it is not made again meanwhile).
func (l *Library) hasCached(it *Item, variant string, background bool) bool {
	p, err := l.cached(it, variant, background)
	return p != "" || err != nil
}

// havePreview returns a test for photos whose large preview exists, here or
// in tier 2. Tier 2 (a network share) is listed once, folder by folder, not
// asked file by file.
func (l *Library) havePreview(ctx context.Context) func(*Item) bool {
	has := l.haveCached(ctx)
	return func(it *Item) bool { return it.Kind == Photo && has(it, VarLarge) }
}

type cacheListing struct{ names, unknown map[string]bool }

type cacheWalk struct {
	done     chan struct{}
	list     cacheListing
	canceled bool
}

// Jobs starting together share just the in-flight walk. Never keep a stale
// inventory between passes. A closing window only cancels its own job.
func sharedWalk(ctx context.Context, slot *atomic.Pointer[cacheWalk], read func() cacheListing) cacheListing {
	for {
		if other := slot.Load(); other != nil {
			select {
			case <-ctx.Done():
				return cacheListing{unknown: map[string]bool{"": true}}
			case <-other.done:
				if !other.canceled {
					return other.list
				}
				continue
			}
		}
		w := &cacheWalk{done: make(chan struct{})}
		if slot.CompareAndSwap(nil, w) {
			w.list = read()
			w.canceled = ctx.Err() != nil
			slot.Store(nil)
			close(w.done)
			return w.list
		}
	}
}

// List the two tiers by shard during bulk passes. With a large library a
// stat per variant means tens of thousands of extra filesystem lookups.
func (l *Library) haveCached(ctx context.Context) func(*Item, string) bool {
	list := func(dir string) cacheListing {
		out := cacheListing{map[string]bool{}, map[string]bool{}}
		if dir == "" {
			return out
		}
		root := filepath.Join(dir, "thumbs")
		dirs, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			out.unknown[""] = true
		}
		for _, d := range dirs {
			if background.Wait(ctx) != nil {
				out.unknown[""] = true
				break
			}
			if !d.IsDir() {
				continue
			}
			files, err := os.ReadDir(filepath.Join(root, d.Name()))
			if err != nil {
				out.unknown[d.Name()] = true
			}
			for _, f := range files {
				if !f.IsDir() {
					out.names[f.Name()] = true
				}
			}
		}
		return out
	}
	// A face pass needs no directory listing, and checking small thumbnails
	// should never wake the NAS. Only background jobs can wait for one another.
	lazy := func(dir string, slot *atomic.Pointer[cacheWalk]) func() cacheListing {
		return sync.OnceValue(func() cacheListing {
			if !background.Bulk(ctx) {
				return list(dir)
			}
			return sharedWalk(ctx, slot, func() cacheListing { return list(dir) })
		})
	}
	here := lazy(l.opt.CacheDir, &l.tiers.localList)
	there := lazy(l.opt.OverflowDir, &l.tiers.overflowList)
	return func(it *Item, variant string) bool {
		local := here()
		p := l.CachePath(it, variant)
		name, shard := filepath.Base(p), it.key[:2]
		if local.names[name] || (local.unknown[""] || local.unknown[shard]) && exists(p) {
			return true
		}
		// If the share is away, do not enqueue conversions of everything on it.
		if !inTier2Variant(variant) {
			return false
		}
		overflow := there()
		return overflow.names[name] || overflow.unknown[""] || overflow.unknown[shard]
	}
}

// kickSpill asks the spill job to look at the cache size.
func (l *Library) kickSpill() {
	if l.tiers.wake == nil {
		return
	}
	select {
	case l.tiers.wake <- struct{}{}:
	default:
	}
}

// spillLoop keeps tier 1 below the cap: at the start, then a while after
// new files came in (checking costs a walk over the cache folder).
func (l *Library) spillLoop(ctx context.Context) {
	defer l.bg.Done()
	tick := time.NewTicker(spillEvery)
	defer tick.Stop()
	for {
		wctx, cancel, ok := l.window(schedule.JobCache).Wait(ctx)
		if !ok {
			return
		}
		done := l.spill(wctx)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if done { // look again only when something was made since
			select {
			case <-ctx.Done():
				return
			case <-l.tiers.wake:
			}
		}
	}
}

// spillEvery is the least time between two looks at the cache size.
var spillEvery = 5 * time.Minute

// spill moves the oldest large files to tier 2 until tier 1 is 10 % below
// the cap. It reports false when it had to stop early (the overflow folder
// is not there, the time window closed): the loop tries again.
func (l *Library) spill(ctx context.Context) bool {
	limit := l.opt.MaxCache
	if l.opt.OverflowDir == "" || limit < 0 {
		return true
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var total int64
	var files []file
	walkErr := filepath.WalkDir(l.opt.CacheDir, func(p string, d fs.DirEntry, err error) error {
		if err := background.Wait(ctx); err != nil {
			return err
		}
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		if filepath.Base(filepath.Dir(filepath.Dir(p))) == "thumbs" && spillable(variantOf(d.Name())) {
			files = append(files, file{p, info.Size(), info.ModTime()})
		}
		return nil
	})
	if walkErr != nil {
		return false
	}
	if total <= limit {
		return true
	}
	// the folder must be there already: when the NAS is not mounted, its
	// empty mount point must not fill up the local disk instead
	if st, err := os.Stat(l.opt.OverflowDir); err != nil || !st.IsDir() || l.sameDisk(l.opt.OverflowDir, l.opt.CacheDir) {
		l.logf("Cache: Auslagerungsordner %s nicht da oder auf derselben Platte wie der Cache (Netzlaufwerk nicht eingehängt?), %d MB über der Obergrenze",
			l.opt.OverflowDir, (total-limit)>>20)
		return false
	}
	target := limit - limit/10
	sort.Slice(files, func(a, b int) bool { return files[a].mod.Before(files[b].mod) })
	var moved, bytes int64
	done := true
	for _, f := range files {
		if total <= target {
			break
		}
		if ctx.Err() != nil {
			done = false
			break
		}
		dst := filepath.Join(l.opt.OverflowDir, "thumbs", filepath.Base(filepath.Dir(f.path)), filepath.Base(f.path))
		if err := l.moveToTier2(ctx, f.path, dst); err != nil {
			if errors.Is(err, errSpillGone) {
				done = false // renamed meanwhile: look again (under its new name) next time
				continue
			}
			if ctx.Err() != nil { // the time window closed mid-copy
				done = false
				break
			}
			l.logf("Cache auslagern nach %s: %v", l.opt.OverflowDir, err)
			done = false // the overflow folder is not there (NAS offline): next time
			break
		}
		total -= f.size
		moved++
		bytes += f.size
	}
	if moved > 0 {
		l.logf("Cache: %d große Dateien (%d MB) nach %s ausgelagert, %d MB bleiben", moved, bytes>>20, l.opt.OverflowDir, total>>20)
	}
	return done
}

// errSpillGone: the file to move was renamed, removed or made again.
var errSpillGone = errors.New("cache file changed meanwhile")

// moveToTier2 copies a file over (another file system: no rename) and
// removes it here a little later: a request that has just picked the path
// here can still open it. The copy runs without the lock (the share may be
// slow, a rotation must not wait for it); a rename or removal of the file
// meanwhile shows when the copy takes its name (errSpillGone). Windows
// cannot rename or remove a file that is open: there the lock is held
// throughout.
func (l *Library) moveToTier2(ctx context.Context, src, dst string) error {
	whole := runtime.GOOS == "windows"
	if whole {
		ctx = background.WithoutVisitors(ctx) // callers may need the tier lock
		l.tiers.mu.Lock()
		defer l.tiers.mu.Unlock()
	}
	st, err := os.Stat(src)
	if err != nil {
		return errSpillGone
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := copyToTemp(ctx, src, dst)
	if err != nil {
		if _, serr := os.Stat(src); errors.Is(serr, fs.ErrNotExist) {
			return errSpillGone // removed or renamed while it was copied
		}
		return err
	}
	if !whole {
		l.tiers.mu.Lock()
		defer l.tiers.mu.Unlock()
	}
	if now, err := os.Stat(src); err != nil || !now.ModTime().Equal(st.ModTime()) || now.Size() != st.Size() {
		os.Remove(tmp)
		return errSpillGone
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	remove := func() {
		l.tiers.mu.Lock()
		defer l.tiers.mu.Unlock()
		// only the copy that went over (a new key makes a new name)
		if now, err := os.Stat(src); err == nil && now.ModTime().Equal(st.ModTime()) && now.Size() == st.Size() && exists(dst) {
			os.Remove(src)
		}
	}
	if spillGrace <= 0 {
		return os.Remove(src)
	}
	time.AfterFunc(spillGrace, remove)
	return nil
}

// spillGrace is how long a moved file stays here for requests that already
// have its path.
var spillGrace = time.Minute

// copyToTemp copies src next to dst under a temporary name and returns it.
func copyToTemp(ctx context.Context, src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, ctxReader{ctx, in}); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if st, err := in.Stat(); err == nil {
		os.Chtimes(tmp, st.ModTime(), st.ModTime())
	}
	return tmp, nil
}

// ctxReader stops a copy when ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := background.Wait(c.ctx); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// sameDisk tells whether two folders are on one file system: an overflow
// folder there frees nothing, and a mount point without its share mounted
// (or the folder inside an unmounted share) looks just like that.
func (l *Library) sameDisk(a, b string) bool {
	if overflowSameDiskOK {
		return false
	}
	da, ok1 := deviceOf(a)
	db, ok2 := deviceOf(b)
	return ok1 && ok2 && deviceOnly(da) == deviceOnly(db)
}

// overflowSameDiskOK lets tests use two folders on one disk.
var overflowSameDiskOK = false
