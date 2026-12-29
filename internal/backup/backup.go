// Package backup copies the photo folders, the cache (thumbnails, previews,
// faces, index, people, favorites) and the settings into a backup folder,
// in the background and at an interval. It only adds and updates files;
// nothing is ever deleted from the backup.
//
// Layout of the backup folder:
//
//	originals/<folder name>/...   the photos and videos
//	cache/...                     index.gob.gz, people.json, favorites.json, edits.json, virtual-places.json, trash.json, ai.json, marks.json, notes.json, cleanup.json, dupes.json, dupesigs.gob, import.json, roots.json, thumbs/, faces/
//	config/config.yaml            the settings (with tokens: keep the backup private)
//	config/users.json             accounts (password hashes)
//	schuhkarton-backup.json       the last run
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/nasretry"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Source is one photo folder.
type Source struct {
	Name, Path string
}

// Options configure a backup.
type Options struct {
	Dir        string
	Sources    []Source
	Exclude    []string // glob patterns for names (as in the library)
	CacheDir   string
	ConfigPath string
	Originals  bool
	Cache      bool
	Config     bool
	Every      time.Duration
	// Window: regular backups run only inside it and stop at its end (they
	// go on in the next one); one started by hand runs at once.
	Window schedule.Window
}

// Status describes the current or last run.
type Status struct {
	Enabled  bool      `json:"enabled"`
	Dir      string    `json:"dir"`
	Running  bool      `json:"running"`
	Phase    string    `json:"phase,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	Next     time.Time `json:"next,omitzero"`
	Copied   int       `json:"copied"`
	Bytes    int64     `json:"bytes"`
	Checked  int       `json:"checked"`
	Failed   int       `json:"failed"`
	Error    string    `json:"error,omitempty"`
	// Complete: the last run went through; a cancelled or failed one is
	// picked up again soon after the next start.
	Complete bool `json:"complete"`
}

// retryFailed is how soon a failed run is tried again (at most the interval).
const retryFailed = time.Hour

// Runner runs backups.
type Runner struct {
	opt Options
	now chan struct{}
	mu  sync.Mutex
	st  Status
	// copied remembers size and exact time of each source as last copied
	// (schuhkarton-copied.json), so a backup that keeps whole seconds only
	// still notices every change; only during a run.
	copied map[string]fileSig
}

type fileSig struct {
	Size  int64 `json:"s"`
	MTime int64 `json:"t"` // source time, unix nanoseconds
	Copy  int64 `json:"c"` // the copy's time as the backup keeps it
	// Change is the source's inode change time (0: unknown): a write that
	// keeps size and modification time (metadata of the same length,
	// exiftool -P) still moves it.
	Change int64 `json:"x,omitempty"`
}

const copiedFile = "schuhkarton-copied.json"

// New prepares a runner; Loop starts it.
func New(opt Options) *Runner {
	r := &Runner{opt: opt, now: make(chan struct{}, 1)}
	r.st = Status{Enabled: opt.Dir != "", Dir: opt.Dir}
	if b, err := os.ReadFile(filepath.Join(opt.Dir, "schuhkarton-backup.json")); err == nil {
		var last Status
		if json.Unmarshal(b, &last) == nil {
			r.st.Finished, r.st.Copied, r.st.Bytes, r.st.Checked, r.st.Failed, r.st.Error, r.st.Complete =
				last.Finished, last.Copied, last.Bytes, last.Checked, last.Failed, last.Error, last.Complete
		}
	}
	return r
}

// Status returns the current state.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// Trigger starts a backup soon (if none is running).
func (r *Runner) Trigger() {
	select {
	case r.now <- struct{}{}:
	default:
	}
}

// Loop runs a first backup after a short delay, then at the interval or
// when triggered, until ctx ends.
func (r *Runner) Loop(ctx context.Context) {
	if r.opt.Dir == "" {
		return
	}
	// a run that was cancelled (Schuhkarton stopped) or failed goes on
	// shortly after the start; only a complete one waits for the interval
	next := time.Now().Add(2 * time.Minute)
	if r.opt.Every <= 0 {
		next = time.Now().Add(100 * 365 * 24 * time.Hour) // only on demand: waits for Trigger
	} else if !r.st.Finished.IsZero() && r.st.Complete {
		next = r.st.Finished.Add(r.opt.Every)
		if time.Until(next) < 2*time.Minute {
			next = time.Now().Add(2 * time.Minute)
		}
	}
	for {
		// a regular run waits for the window; from now on when the laptop slept past it
		at := r.opt.Window.Next(later(next, time.Now()))
		r.mu.Lock()
		r.st.Next = at
		r.mu.Unlock()
		// the wall clock decides: a long timer oversleeps a suspended laptop;
		// no window ahead that allows backups (at is zero): look again in a
		// minute, a backup by hand still runs at once
		d := time.Minute
		if !at.IsZero() {
			d = min(time.Until(at), d)
		}
		t := time.NewTimer(d)
		manual := false
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-r.now:
			t.Stop()
			manual = true
		}
		rctx, cancel := ctx, context.CancelFunc(func() {})
		if !manual {
			if now := time.Now(); now.Before(next) || !r.opt.Window.Open(now) {
				continue
			}
			var ok bool
			if rctx, cancel, ok = r.opt.Window.Wait(ctx); !ok { // open: at once, ends with the window
				return
			}
		}
		r.run(rctx)
		closed := schedule.Closed(ctx, rctx)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case closed:
			r.set(func(s *Status) { s.Error = "Zeitfenster zu Ende, geht im nächsten weiter" })
			r.saveStatus()
			next = time.Now() // waits for the next window
		case r.opt.Every <= 0:
			next = time.Now().Add(100 * 365 * 24 * time.Hour) // only on demand
		case !r.Status().Complete:
			next = time.Now().Add(min(r.opt.Every, retryFailed)) // failed: try again sooner
		default:
			next = time.Now().Add(r.opt.Every)
		}
	}
}

func (r *Runner) set(fn func(*Status)) {
	r.mu.Lock()
	fn(&r.st)
	r.mu.Unlock()
}

// saveStatus writes the state into the backup folder (schuhkarton-backup.json).
func (r *Runner) saveStatus() {
	if b, err := json.MarshalIndent(r.Status(), "", " "); err == nil {
		os.WriteFile(filepath.Join(r.opt.Dir, "schuhkarton-backup.json"), b, 0o600)
	}
}

func (r *Runner) run(ctx context.Context) {
	r.set(func(s *Status) {
		*s = Status{Enabled: true, Dir: r.opt.Dir, Running: true, Started: time.Now(), Phase: "Vorbereiten"}
	})
	r.saveStatus() // not complete until it is: a run cut short is picked up after the next start
	err := r.backup(ctx)
	r.set(func(s *Status) {
		s.Running, s.Phase, s.Finished = false, "", time.Now()
		s.Complete = err == nil && s.Failed == 0 // files that could not be copied are tried again soon
		if err != nil {
			s.Error = err.Error()
		}
	})
	r.saveStatus()
	st := r.Status()
	log.Printf("Sicherung nach %s: %d Dateien kopiert (%d MB), %d geprüft, %d Fehler %s",
		r.opt.Dir, st.Copied, st.Bytes>>20, st.Checked, st.Failed, st.Error)
}

func (r *Runner) backup(ctx context.Context) error {
	if err := background.Wait(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(r.opt.Dir, 0o700); err != nil {
		return fmt.Errorf("Sicherungsordner: %w", err)
	}
	r.copied = map[string]fileSig{}
	if b, err := os.ReadFile(filepath.Join(r.opt.Dir, copiedFile)); err == nil {
		json.Unmarshal(b, &r.copied)
	}
	defer func() { // also after a cancelled run: what was copied is known
		if b, err := json.Marshal(r.copied); err == nil {
			os.WriteFile(filepath.Join(r.opt.Dir, copiedFile), b, 0o600)
		}
		r.copied = nil
	}()
	if r.opt.Config && r.opt.ConfigPath != "" {
		r.set(func(s *Status) { s.Phase = "Einstellungen" })
		if _, err := os.Stat(r.opt.ConfigPath); err == nil {
			r.copyIfChanged(ctx, filepath.Dir(r.opt.ConfigPath), r.opt.ConfigPath, filepath.Join(r.opt.Dir, "config", "config.yaml"))
		}
		// accounts (password hashes) live next to the settings
		if users := filepath.Join(filepath.Dir(r.opt.ConfigPath), "users.json"); fileExists(users) {
			r.copyIfChanged(ctx, filepath.Dir(users), users, filepath.Join(r.opt.Dir, "config", "users.json"))
		}
	}
	if r.opt.Cache && r.opt.CacheDir != "" {
		r.set(func(s *Status) { s.Phase = "Cache" })
		names := []string{"index.gob.gz", "people.json", "favorites.json", "edits.json", "virtual-places.json", "trash.json", "ai.json", "ocr.json", "speech.json", "marks.json", "notes.json", "events.json", "cleanup.json", "dupes.json", "dupesigs.gob", "import.json", "roots.json", "cities1000.zip"}
		if geo, _ := filepath.Glob(filepath.Join(r.opt.CacheDir, "geo-*.json")); len(geo) > 0 { // place names asked online
			for _, g := range geo {
				names = append(names, filepath.Base(g))
			}
		}
		for _, f := range names {
			if _, err := os.Stat(filepath.Join(r.opt.CacheDir, f)); err == nil {
				r.copyIfChanged(ctx, r.opt.CacheDir, filepath.Join(r.opt.CacheDir, f), filepath.Join(r.opt.Dir, "cache", f))
			}
		}
		for _, sub := range []string{"thumbs", "faces"} {
			err := r.mirror(ctx, filepath.Join(r.opt.CacheDir, sub), filepath.Join(r.opt.Dir, "cache", sub), func(name string) bool {
				// browser transcodes are big and can be made again
				return strings.HasSuffix(name, "-h.mp4") || strings.HasSuffix(name, "-a.zip") || strings.Contains(name, ".tmp")
			})
			if err != nil {
				return err
			}
		}
	}
	if r.opt.Originals {
		for _, src := range r.opt.Sources {
			r.set(func(s *Status) { s.Phase = "Fotos: " + src.Name })
			// a photo folder that cannot be read (share not mounted) is a
			// failure, not an empty folder: the run stays incomplete and is
			// tried again soon; the other folders are still copied
			if _, err := os.Stat(src.Path); err != nil {
				log.Printf("Sicherung: Fotos %s: %v", src.Name, err)
				r.set(func(s *Status) {
					s.Failed++
					s.Error = fmt.Sprintf("Fotos %s nicht lesbar: %v", src.Name, err)
				})
				continue
			}
			if err := r.mirror(ctx, src.Path, filepath.Join(r.opt.Dir, "originals", src.Name), r.excluded); err != nil {
				return err
			}
		}
	}
	return ctx.Err() // a copy cut short at the end leaves the run incomplete
}

func (r *Runner) excluded(name string) bool {
	// files taken out to be repaired (gallery.RepairDir): the share hangs on them
	if transient(name) || name == ".schuhkarton-reparatur" {
		return true
	}
	for _, pat := range r.opt.Exclude {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

// transient tells whether name is a file that exists only while one is
// written: exiftool's temp file next to the photo, a sidecar's temp copy
// (.xmp_) and the gallery's own copies in progress.
func transient(name string) bool {
	return strings.HasSuffix(name, "_exiftool_tmp") || strings.HasSuffix(name, ".xmp_") || strings.HasSuffix(name, ".sk-tmp")
}

// mirror copies new and changed files from src into dst. A missing src
// (a cache folder not made yet) is nothing to copy; callers check folders
// that must exist first.
func (r *Runner) mirror(ctx context.Context, src, dst string, skip func(string) bool) error {
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err := background.Wait(ctx); err != nil {
			return err
		}
		if err != nil {
			r.set(func(s *Status) { s.Failed++ })
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p != src && skip(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		r.copyIfChanged(ctx, src, p, filepath.Join(dst, rel))
		return nil
	})
}

// mtimeWindow is how far a copy's time may move after it was written and
// still count as untouched: shares keep whole seconds only (SMB on a
// Fritz!Box) or even ones (FAT), like rsync's --modify-window.
const mtimeWindow = 2 * time.Second

// copyIfChanged copies when the target is missing or differs in size or
// modification time. root is the folder src is in or below (the folder
// backed up).
func (r *Runner) copyIfChanged(ctx context.Context, root, src, dst string) {
	// both sides may be on a share that goes away for minutes: wait for it
	// (the target's folders may not be there yet, or half made: ask the
	// backup folder itself)
	dirs := []nasretry.Place{nasretry.In(filepath.Dir(src), root), nasretry.In(r.opt.Dir, r.opt.Dir)}
	var si os.FileInfo
	err := nasretry.Do(ctx, "Sicherung "+src, func() (err error) { si, err = os.Stat(src); return err }, dirs...)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		r.set(func(s *Status) { s.Failed++ })
		return
	}
	r.set(func(s *Status) { s.Checked++ })
	key, _ := filepath.Rel(r.opt.Dir, dst)
	key = filepath.ToSlash(key)
	if di, err := os.Stat(dst); err == nil && di.Size() == si.Size() {
		now := fileSig{si.Size(), si.ModTime().UnixNano(), di.ModTime().UnixNano(), changeTime(si)}
		last, known := r.copied[key]
		// exactly the source copied last time onto a copy nobody touched;
		// without that record (an older backup) only an exactly equal time
		// counts, so a share that keeps whole seconds gets one more copy
		untouched := known && last.Size == now.Size && last.MTime == now.MTime &&
			(last.Change == 0 || now.Change == 0 || last.Change == now.Change) &&
			(now.Copy == last.Copy || // a share may round the copy's time later, to whole seconds
				(now.Copy%int64(time.Second) == 0 && time.Duration(now.Copy-last.Copy).Abs() < mtimeWindow))
		if untouched || (!known && si.ModTime().Equal(di.ModTime())) {
			r.copied[key] = now
			return
		}
	}
	// a file the share hangs on is left out (see nasretry.DoFile)
	sig := func() (int64, int64) { return si.Size(), si.ModTime().Unix() } // the version copied (see below)
	if err := nasretry.DoFile(ctx, "Sicherung "+src, src, sig, func() error {
		// the source as it is now (it may have changed while the share was away)
		cur, err := os.Stat(src)
		if err != nil {
			return err
		}
		si = cur
		return copyFile(ctx, src, dst, si)
	}, dirs...); err != nil {
		if ctx.Err() != nil {
			return // cut short (stopped, or the time window closed): copied next time
		}
		if !errors.Is(err, nasretry.ErrUnreadable) { // logged once when it hung
			log.Printf("Sicherung %s: %v", src, err)
		}
		r.set(func(s *Status) { s.Failed++ })
		return
	}
	if di, err := os.Stat(dst); err == nil { // the copy's time as the backup keeps it
		r.copied[key] = fileSig{si.Size(), si.ModTime().UnixNano(), di.ModTime().UnixNano(), changeTime(si)}
	}
	r.set(func(s *Status) { s.Copied++; s.Bytes += si.Size() })
}

// copyFile copies src to dst. Its errors tell (nasretry.Blame) whether
// reading src hung: a source the share hangs on is left out from then on,
// a target that hung is not the source's fault.
func copyFile(ctx context.Context, src, dst string, si os.FileInfo) (err error) {
	var slow time.Duration // the longest open or read of src
	defer func() { err = nasretry.Blame(err, slow >= nasretry.HangTime) }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	start := time.Now()
	in, err := os.Open(src)
	slow = time.Since(start)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".sk-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, ctxReader{ctx, timedReader{in, &slow}}); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chtimes(tmp, si.ModTime(), si.ModTime()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// timedReader keeps the longest read in slow.
type timedReader struct {
	r    io.Reader
	slow *time.Duration
}

func (t timedReader) Read(p []byte) (int, error) {
	start := time.Now()
	n, err := t.r.Read(p)
	*t.slow = max(*t.slow, time.Since(start))
	return n, err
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

// Inside reports whether path is inside (or equal to) dir.
func Inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
