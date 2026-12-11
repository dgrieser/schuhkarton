package gallery

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dgrieser/schuhkarton/internal/nasretry"
)

// Files the share hangs on (see nasretry): reading them freezes the whole
// share for minutes. The background work, the backup and the viewer leave
// them out until they change or an admin asks to try them again.

// UnreadableFile is a file the share hung on, for the admin.
type UnreadableFile struct {
	Path string `json:"path"`         // the full path, as the retry takes it
	Name string `json:"name"`         // the library folder's name and the path below it
	ID   string `json:"id,omitempty"` // the item, when it is in the library
	// Aside: left out until it changes or is tried again by hand; else
	// tried once more after a pause.
	Aside    bool   `json:"aside"`
	Excluded bool   `json:"excluded,omitempty"` // left out on purpose by an admin
	At       int64  `json:"at"`                 // unix time of the last hang
	Err      string `json:"err"`
}

// unreadable returns an error when the item's file is left out now.
func (l *Library) unreadable(it *Item) error {
	return nasretry.Avoided(l.Path(it), it.Size, it.MTime)
}

// unreadableSig names the files left out of the work outside DoFile (all
// with strikes, see nasretry.Avoided).
func unreadableSig() string {
	var b strings.Builder
	for _, f := range nasretry.Unreadable() {
		b.WriteString(f.Path)
		b.WriteByte(0)
	}
	return b.String()
}

// sideUnreadable tells whether a sidecar is left out (the share hangs on it).
func sideUnreadable(p string) bool { return nasretry.AvoidedPath(p) != nil }

// isUnreadable tells whether err comes from a file left out.
func isUnreadable(err error) bool { return errors.Is(err, nasretry.ErrUnreadable) }

// Unreadable returns an error when the item's file must not be read now
// (the share hangs on it).
func (l *Library) Unreadable(it *Item) error { return l.unreadable(it) }

func (l *Library) unreadableList() []UnreadableFile {
	bad := nasretry.Unreadable()
	if len(bad) == 0 {
		return nil
	}
	out := make([]UnreadableFile, 0, len(bad))
	for _, b := range bad {
		f := UnreadableFile{Path: b.Path, Name: b.Path, Aside: b.Aside(), Excluded: b.Excluded, At: b.At.Unix(), Err: b.Err}
		for _, r := range l.opt.Roots {
			rel, err := filepath.Rel(r.Path, b.Path)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			f.Name = filepath.ToSlash(filepath.Join(r.Name, rel))
			if it := l.Get(itemID(r.Name, filepath.ToSlash(rel))); it != nil {
				f.ID = it.ID
			}
			break
		}
		out = append(out, f)
	}
	return out
}

// RetryUnreadable clears the hangs of the files at paths (all when none is
// given): the background work and the backup try them again.
func (l *Library) RetryUnreadable(paths []string) {
	if len(paths) == 0 {
		for _, b := range nasretry.Unreadable() {
			paths = append(paths, b.Path)
		}
	}
	nasretry.Forget(paths...)
	// a metadata write that hung waits xmpRetryFailed otherwise
	retry := map[string]bool{}
	for _, p := range paths {
		retry[p] = true
	}
	var keys []string
	for _, it := range l.Items() {
		p := l.Path(it)
		side, _ := xmpTarget(p, it.Ext()) // the metadata may have hung on the sidecar
		if retry[p] || retry[side] {
			keys = append(keys, l.favKey(it))
		}
	}
	l.xmpMu.Lock()
	for _, k := range keys {
		delete(l.xmpFails, k)
	}
	l.xmpMu.Unlock()
	// duplicates: compared again (the fingerprint holds what is left out)
	l.dupe.mu.Lock()
	l.dupe.ver = -1
	l.dupe.mu.Unlock()
	l.kickDupes()
	l.media.kick()
	l.kickAI()
	l.ocrJob.kick()
	l.speechJob.kick()
	l.kickXMP()
}

// ExcludeUnreadable leaves the files at paths out on purpose: no longer
// shown as a problem, still left out until they change or are tried again.
func (l *Library) ExcludeUnreadable(paths []string) {
	nasretry.Exclude(paths...)
	// the jobs count again without them, each in its own loop (in the window
	// or out of it), not only on their next pass
	l.kickAI()
	l.ocrJob.kick()
	l.speechJob.kick()
	l.checkJob.kick()
	l.kickXMP()
}

// RepairDir is the folder inside each root that takes files to repair out
// of the library (unreadable ones): not scanned, not backed up. Putting a
// file back in its folder brings it back.
const RepairDir = ".schuhkarton-reparatur"

// MoveToRepair moves the files at paths (with their sidecars) into the
// repair folder of their root, under the same path, and takes them out of
// the library. Only a rename: a file the share hangs on is never read for
// a copy. It returns how many moved.
func (l *Library) MoveToRepair(paths []string) (int, []string) {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	var warn []string
	gone := map[string]bool{}
	var done []string // paths no longer there: their strikes go
	moved := 0
	for _, p := range paths {
		ri, rel := -1, ""
		for i, r := range l.opt.Roots {
			if x, err := filepath.Rel(r.Path, p); err == nil && filepath.IsLocal(x) {
				ri, rel = i, x
				break
			}
		}
		if ri < 0 || strings.HasPrefix(filepath.ToSlash(rel), TrashDir+"/") || strings.HasPrefix(filepath.ToSlash(rel), RepairDir+"/") {
			warn = append(warn, filepath.Base(p)+": nicht in der Bibliothek")
			continue
		}
		root := l.opt.Roots[ri]
		dir := filepath.Join(root.Path, RepairDir, filepath.Dir(rel))
		ext := filepath.Ext(p)
		side := sidecars(p)
		// a name free for the file and each of its sidecars: none overwrites another
		exts := []string{ext}
		for _, n := range side {
			if strings.TrimSuffix(n, filepath.Ext(n)) == filepath.Base(p) {
				exts = append(exts, ext+filepath.Ext(n))
			} else {
				exts = append(exts, filepath.Ext(n))
			}
		}
		dst := filepath.Join(dir, freeStem(dir, strings.TrimSuffix(filepath.Base(p), ext), exts)+ext)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			warn = append(warn, filepath.Base(p)+": "+err.Error())
			continue
		}
		if err := os.Rename(p, dst); err != nil {
			warn = append(warn, filepath.Base(p)+": "+err.Error())
			continue
		}
		// the sidecars renamed only, as the file: one the share hangs on is never copied
		dstem := strings.TrimSuffix(filepath.Base(dst), ext)
		for _, n := range side {
			to := ""
			switch base := strings.TrimSuffix(n, filepath.Ext(n)); base {
			case filepath.Base(p):
				to = filepath.Base(dst) + filepath.Ext(n)
			case strings.TrimSuffix(filepath.Base(p), ext):
				to = dstem + filepath.Ext(n)
			default:
				continue
			}
			if err := os.Rename(filepath.Join(filepath.Dir(p), n), filepath.Join(dir, to)); err != nil {
				warn = append(warn, n+": "+err.Error())
			}
		}
		for _, n := range side { // the sidecars that moved: no longer where they were listed
			if old := filepath.Join(filepath.Dir(p), n); !exists(old) {
				done = append(done, old)
			}
		}
		l.logf("repair: %s moved to %s", p, dst)
		moved++
		done = append(done, p)
		// only this file leaves: a Live Photo's other half stays where it is (a
		// photo of its own now, or a short video)
		if it := l.Get(itemID(root.Name, filepath.ToSlash(rel))); it != nil {
			gone[it.ID] = true
		}
	}
	if len(done) > 0 { // none: Forget would clear every file
		nasretry.Forget(done...)
	}
	if len(gone) > 0 {
		l.removeItems(gone)
	}
	return moved, warn
}

// UnreadableFiles lists the files the share hung on.
func (l *Library) UnreadableFiles() []UnreadableFile { return l.unreadableList() }
