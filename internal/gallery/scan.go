package gallery

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
)

type found struct {
	root  int
	rel   string
	size  int64
	mtime int64
}

// Scan walks all roots, reads metadata for new or changed files and starts
// the background jobs (thumbnails, previews, faces).
func (l *Library) Scan(ctx context.Context) error {
	if !l.scanning.CompareAndSwap(false, true) {
		return nil
	}
	l.scans.Add(1)
	defer l.scanning.Store(false)
	// what changes the list from now on is taken over by the scan's list
	l.mu.Lock()
	l.scanDiff = newItemDiff()
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.scanDiff = nil
		l.mu.Unlock()
	}()

	l.phase.Store("Ordner werden gelesen")
	l.cnt.scanned.Store(0)
	// A folder that cannot be read (a network share that is down, a mount
	// that failed) must not empty the library: its items stay as they were.
	// So do the items below subfolders that could not be read. The library
	// folders and the mount points below them (where the device changes)
	// are remembered while they hold files; one that holds no photos or
	// videos now counts as emptied on purpose only when it is still the same
	// directory. Otherwise it is a mount point with nothing mounted (which
	// may hold lost+found, .DS_Store and the like) and keeps its files.
	oldRels := map[int][]string{}
	oldSet := map[int]map[string]fileSig{} // rel -> size and time
	for _, it := range l.Items() {
		oldRels[it.Root] = append(oldRels[it.Root], it.Rel)
		if oldSet[it.Root] == nil {
			oldSet[it.Root] = map[string]fileSig{}
		}
		oldSet[it.Root][it.Rel] = fileSig{it.Size, it.MTime}
	}
	keepAll := make([]bool, len(l.opt.Roots))       // root not read: keep everything
	keepBelow := make([][]string, len(l.opt.Roots)) // subfolders to keep ("a/b/")
	var offline []string
	var files []found
	mounts := mountPoints()
	realRoots := l.realRoots()
	outside := 0 // links to files outside the library, left out
	for ri, root := range l.opt.Roots {
		if fi, err := os.Stat(root.Path); err != nil || !fi.IsDir() {
			keepAll[ri] = true
			offline = append(offline, root.Name)
			l.logf("scan: %s nicht erreichbar, der bisherige Stand bleibt (%v)", root.Name, err)
			continue
		}
		before := len(files)
		devs := map[string]string{}                // directory -> device, to find mount points
		checks := map[string]bool{root.Path: true} // the root and mount points below it
		if id, ok := deviceOf(root.Path); ok {
			devs[root.Path] = deviceOnly(id)
		}
		for p := range l.knownDirs() { // mount points seen before, mounted or not now
			if p != root.Path && within(p, root.Path) {
				checks[p] = true
			}
		}
		realRoot := realPath(root.Path) // mountinfo has resolved paths
		for _, p := range mounts {      // bind mounts on the same disk too
			if p != realRoot && within(p, realRoot) {
				if rel, err := filepath.Rel(realRoot, p); err == nil {
					checks[filepath.Join(root.Path, rel)] = true
				}
			}
		}
		err := filepath.WalkDir(root.Path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				l.logf("scan: %v", err)
				l.cnt.errors.Add(1)
				// a file that went away is fine; a folder that went away while it
				// was being read (a share dropping out) keeps what it had
				if !errors.Is(err, fs.ErrNotExist) || d == nil || d.IsDir() { // d is nil for the folder itself
					rel, _ := filepath.Rel(root.Path, p)
					rel = filepath.ToSlash(rel)
					if rel == "." {
						keepAll[ri] = true
					} else {
						keepBelow[ri] = append(keepBelow[ri], rel+"/")
					}
					offline = append(offline, path.Join(root.Name, rel))
				}
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if err := background.Wait(ctx); err != nil {
				return err
			}
			name := d.Name()
			if p != root.Path && (l.excluded(name) || name == TrashDir || name == RepairDir) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != root.Path {
					if id, ok := deviceOf(p); ok {
						devs[p] = deviceOnly(id)
						if pd, ok := devs[filepath.Dir(p)]; ok && pd != devs[p] {
							checks[p] = true // a mount point
						}
					}
				}
				return nil
			}
			if KindOf(name) == 0 {
				return nil
			}
			// a link is shown only when it leads to a file inside the library:
			// one named like a photo could hand out any file Schuhkarton can read
			if d.Type()&fs.ModeSymlink != 0 && !linkInside(p, realRoots) {
				outside++
				return nil
			}
			info, err := d.Info()
			if err != nil {
				l.cnt.errors.Add(1)
				if !errors.Is(err, fs.ErrNotExist) { // listed but not readable now: keep it
					rel, _ := filepath.Rel(root.Path, p)
					keepBelow[ri] = append(keepBelow[ri], filepath.ToSlash(rel))
				}
				return nil
			}
			rel, _ := filepath.Rel(root.Path, p)
			files = append(files, found{ri, filepath.ToSlash(rel), info.Size(), info.ModTime().Unix()})
			l.cnt.scanned.Add(1)
			return nil
		})
		if err != nil {
			return err
		}
		for dir := range checks {
			rel, _ := filepath.Rel(root.Path, dir)
			rel = filepath.ToSlash(rel)
			below := func(r string) bool { return rel == "." || strings.HasPrefix(r, rel+"/") }
			// files below now, and how many of them are the very files indexed
			// before (same size and time)
			if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
				l.forgetDevice(dir) // the folder itself is gone: deleted, not unmounted
				continue
			}
			found := map[string]fileSig{} // files below now
			for _, f := range files[before:] {
				if below(f.rel) {
					found[f.rel] = fileSig{f.size, f.mtime}
				}
			}
			var missing []string // indexed before, not here now
			oldN := 0
			for _, r := range oldRels[ri] {
				if below(r) {
					oldN++
					if _, ok := found[r]; !ok {
						missing = append(missing, r)
					}
				}
			}
			rec, known := l.dirRecord(dir)
			switch {
			case oldN == 0, l.sameDevice(dir):
				// a new folder, or the very directory it was: what is there counts
				if len(found) > 0 || known {
					l.rememberDevice(dir)
				}
				continue
			case !known:
				// first look (an existing library before folders were
				// remembered): with files it is what it is; without, keep
				if len(found) > 0 {
					l.rememberDevice(dir)
					continue
				}
			default:
				// another identity: a remount when most of the files from
				// before are back. While offline, only the files kept then
				// count, not what was written into the empty mount point since.
				evidence := rec.Kept
				if len(evidence) == 0 {
					evidence = nil
					for _, r := range oldRels[ri] {
						if below(r) {
							evidence = append(evidence, r)
						}
					}
				}
				back := 0
				for _, r := range evidence {
					if s, ok := found[r]; ok && s == oldSet[ri][r] {
						back++
					}
				}
				if back*2 > len(evidence) {
					l.rememberDevice(dir)
					continue
				}
			}
			l.markOffline(dir, missing)
			// another directory without any file from before (a mount point
			// with nothing mounted, maybe with something written into it):
			// keep what it had, add what is new
			if rel == "." {
				keepAll[ri] = true
			} else {
				keepBelow[ri] = append(keepBelow[ri], rel+"/")
			}
			offline = append(offline, path.Join(root.Name, rel))
			l.logf("scan: %s ohne Fotos und nicht der bisherige Ordner, der bisherige Stand bleibt", path.Join(root.Name, rel))
		}
	}

	// Reuse unchanged items, create the rest
	old := map[string]*Item{}
	for _, it := range l.Items() {
		old[it.ID] = it
	}
	var items, todo []*Item
	var keptFaces [][2]*Item // items rebuilt with their faces: crops follow once the key is final
	// the import date (Item.Added) of a file that is new here: the one it had
	// under another name when it was moved outside (same name, size and time;
	// unknown stays unknown, and so does a match among several files with
	// different dates), else now
	now := time.Now().Unix()
	present := make(map[string]bool, len(files))
	for _, f := range files {
		present[itemID(l.opt.Roots[f.root].Name, f.rel)] = true
	}
	movedAdded := map[string]int64{}
	movedImported := map[string]bool{} // and whether it came in by the import folder
	for id, o := range old {
		if !present[id] {
			k := addedKey(o.Rel, o.Size, o.MTime)
			movedImported[k] = movedImported[k] || o.Imported
			if prev, ok := movedAdded[k]; ok && prev != o.Added {
				movedAdded[k] = 0 // ambiguous
			} else {
				movedAdded[k] = o.Added
			}
		}
	}
	for _, f := range files {
		rname := l.opt.Roots[f.root].Name
		id := itemID(rname, f.rel)
		if it := old[id]; it != nil && it.Size == f.size && it.MTime == f.mtime && it.MetaDone {
			it.Root = f.root
			items = append(items, it)
			continue
		}
		it := &Item{ID: id, Root: f.root, RootName: rname, Rel: f.rel, Kind: KindOf(f.rel), Size: f.size, MTime: f.mtime}
		it.key = itemKey(rname, f.rel, f.size, f.mtime)
		if o := old[id]; o != nil { // the same file, changed: it came in when it came in
			it.Added, it.Imported = o.Added, o.Imported
		} else if added, moved := movedAdded[addedKey(f.rel, f.size, f.mtime)]; moved {
			it.Added, it.Imported = added, movedImported[addedKey(f.rel, f.size, f.mtime)]
		} else {
			it.Added = now
		}
		if _, ok := l.importJob.ids.Load(id); ok {
			it.Imported = true
		}
		if o := old[id]; o != nil && o.Size == f.size && o.MTime == f.mtime && o.FacesDone {
			// the same file, read again only for its metadata (a sidecar
			// the share hung on): the faces found in it stay
			it.Faces, it.FacesDone, it.Extra, it.FaceGen = o.Faces, true, o.Extra, o.FaceGen
			it.FacesOK, it.FaceRedo = o.FacesOK, o.FaceRedo
		} else if o != nil && (hasManualFace(o.Faces) || o.FacesOK || hasApprovedFace(o.Faces)) {
			// faces marked by hand cannot be found again: they stay at their
			// index with their crops (detection runs again and fills in
			// around them)
			it.Faces, it.FacesOK = o.Faces, o.FacesOK // so do approved ones (faceapprove.go)
			keptFaces = append(keptFaces, [2]*Item{o, it})
		}
		items = append(items, it)
		todo = append(todo, it)
	}
	// keep what a folder that was not (completely) read had
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		seen[it.ID] = true
	}
	kept := 0
	for _, it := range l.Items() {
		if it.Root >= len(keepAll) || seen[it.ID] {
			continue
		}
		k := keepAll[it.Root]
		for _, dir := range keepBelow[it.Root] {
			if strings.HasSuffix(dir, "/") { // a folder: what is below it
				k = k || strings.HasPrefix(it.Rel, dir) || it.Rel+"/" == dir
			} else { // a single file
				k = k || it.Rel == dir
			}
		}
		if k {
			items = append(items, it)
			kept++
		}
	}
	if kept > 0 {
		l.logf("scan: %d files kept from folders that could not be read", kept)
	}
	l.offline.Store(offline)
	if outside > 0 {
		l.logf("scan: %d links to files outside the library folders left out", outside)
	}
	l.logf("scan: %d files, %d need metadata", len(items), len(todo))

	l.cnt.meta.Store(0)
	l.cnt.metaTodo.Store(int64(len(todo)))
	if len(todo) > 0 {
		l.phase.Store("Metadaten werden gelesen")
		if err := l.readMeta(ctx, todo); err != nil {
			return err
		}
	}
	l.probeDurations(ctx, items)
	var refresh []string
	formatsDone := l.formatsKnown.Load()
	if !formatsDone {
		refresh, formatsDone = l.checkFormats(ctx, items)
	}
	for _, it := range items {
		l.finishItem(it)
	}
	if n := l.datesFromNumbers(items); n > 0 {
		l.logf("scan: %d files dated by the numbered photos around them", n)
	}
	for _, p := range keptFaces {
		l.copyFaceCrops(p[0], p[1]) // after finishItem (a rotation changes the key)
	}
	pairLive(items)
	l.listMu.Lock()
	l.setItemsAs(items, true)
	l.listMu.Unlock()
	if formatsDone && ctx.Err() == nil && len(offline) == 0 { // files and folders not read are checked next time
		l.formatsKnown.Store(true)
	}
	l.saveIndex()
	l.recluster()
	l.phase.Store("bereit")
	l.scannedOnce.Store(true)
	l.firstOnce.Do(func() { close(l.firstScan) })
	l.media.kick()
	l.kickAI()
	l.kickCheck()
	l.stampJob.kick()
	l.ocrJob.kick()
	l.speechJob.kick()
	l.geoJob.kick()
	l.kickXMP()
	if len(refresh) > 0 {
		l.logf("scan: %d files decoded by their content now, described again", len(refresh))
		l.Redescribe(refresh)
		l.Rerecognize(refresh)
	}
	l.PurgeTrash()
	return nil
}

// checkFormats looks once at the start of every photo an older index knew,
// for those whose name does not fit their content (format.go). It returns
// the ids of those shown turned wrong before: their thumbnails and faces
// are made again, their descriptions and texts too (by the caller). all is
// false when a file could not be read: then the check runs again next scan.
func (l *Library) checkFormats(ctx context.Context, items []*Item) (refresh []string, all bool) {
	var todo []*Item
	skipped := false
	for _, it := range items {
		if it.Kind == Photo && it.Format == "" {
			if l.unreadable(it) != nil { // the share hangs on it: checked once it is tried again
				skipped = true
				continue
			}
			todo = append(todo, it)
		}
	}
	l.phase.Store("Dateiformate werden geprüft")
	found := make([]string, len(todo))
	read := make([]bool, len(todo))
	var wg sync.WaitGroup
	next := make(chan int)
	for range 8 {
		wg.Add(1)
		go func() {
			background.LowerThread()
			defer wg.Done()
			for i := range next {
				found[i], read[i] = checkFormat(l.Path(todo[i]))
			}
		}()
	}
	for i := range todo {
		if background.Wait(ctx) != nil {
			break
		}
		next <- i
	}
	close(next)
	wg.Wait()
	all = ctx.Err() == nil && !skipped
	for i, it := range todo {
		all = all && read[i]
		if found[i] == "" {
			continue
		}
		l.logf("scan: %s is %s inside", it.Rel, found[i])
		l.mu.Lock()
		before := l.displayOrient(it)
		_, sideBefore := xmpTarget(l.Path(it), it.Ext())
		it.Format = found[i]
		turned := l.displayOrient(it) != before
		if _, side := xmpTarget(l.Path(it), it.Ext()); side != sideBefore {
			it.MetaSig = "" // the metadata goes into the file now (or beside it): written again
		}
		faces := len(it.Faces)
		if turned {
			it.Faces, it.FacesDone, it.FacesOK = nil, false, false
		}
		l.mu.Unlock()
		if turned {
			l.removeDerivatives(it.key, faces, it.Kind)
			l.people.renameLabelItems(map[string]string{it.ID: ""})
			refresh = append(refresh, it.ID)
		}
	}
	return refresh, all
}

// realRoots returns the library folders with links resolved.
func (l *Library) realRoots() []string {
	out := make([]string, 0, len(l.opt.Roots))
	for _, r := range l.opt.Roots {
		out = append(out, realPath(r.Path))
	}
	return out
}

// linkInside tells whether the link p leads to a file inside one of the
// (resolved) folders. A link that leads nowhere is not inside.
func linkInside(p string, realRoots []string) bool {
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	for _, r := range realRoots {
		if within(target, r) {
			return true
		}
	}
	return false
}

// OpenOriginal opens the file of an item for reading. A file that became a
// link out of the library since the scan is refused (see Scan).
func (l *Library) OpenOriginal(it *Item) (*os.File, error) {
	p := l.Path(it)
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 && !linkInside(p, l.realRoots()) {
		return nil, fs.ErrNotExist
	}
	return os.Open(p)
}

// probeDurations asks ffmpeg how long the videos run that exiftool gave no
// length (MPEG-1/2 files of older cameras): once per file, also for the
// ones read before this was done.
func (l *Library) probeDurations(ctx context.Context, items []*Item) {
	if l.media == nil || l.media.ffmpeg == "" {
		return
	}
	var todo []*Item
	for _, it := range items {
		if it.Kind == Video && it.Duration <= 0 && (!it.DurProbed || !it.DamageChecked) && l.unreadable(it) == nil {
			todo = append(todo, it)
		}
	}
	if len(todo) == 0 {
		return
	}
	l.phase.Store("Videolängen werden gelesen")
	dur := make([]float64, len(todo))
	done := make([]bool, len(todo)) // ffmpeg read no header (stopped, timed out, offline): asked again next time
	damage := make([]string, len(todo))
	for i, it := range todo {
		if background.Wait(ctx) != nil {
			break
		}
		dur[i], done[i] = l.probeDuration(ctx, l.Path(it))
		if dur[i] <= 0 && ctx.Err() == nil {
			// no length: cut off? ffmpeg cannot even read the header of such a file (no
			// "Input #"); the boxes tell it, and it is not asked again then
			if damage[i] = videoDamage(ctx, l.Path(it)); damage[i] != "" {
				done[i] = true
			}
		}
	}
	// unchanged files are in l.items already: changed under its lock (a save copies them)
	found, asked := 0, 0
	l.mu.Lock()
	for i, it := range todo {
		if !done[i] {
			continue
		}
		asked++
		it.DurProbed, it.DamageChecked, it.Damaged = true, true, damage[i]
		if damage[i] != "" {
			l.logf("scan: %s is damaged (%s): no player can show it", it.Rel, damage[i])
		}
		if dur[i] > 0 {
			it.Duration = dur[i]
			found++
		}
	}
	l.mu.Unlock()
	if asked > 0 {
		l.logf("scan: length of %d of %d videos without one read by ffmpeg", found, asked)
		l.markDirty()
	}
}

// Scanning reports whether a scan is running.
func (l *Library) Scanning() bool { return l.scanning.Load() }

func (l *Library) excluded(name string) bool {
	for _, pat := range l.opt.Exclude {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

func (l *Library) readMeta(ctx context.Context, todo []*Item) error {
	et, err := startExifTool(l.opt.ExifTool, l.exifCfg)
	if err != nil {
		l.logf("exiftool unavailable (%v); using file names and folders only", err)
		for _, it := range todo {
			it.MetaDone = true
			l.cnt.meta.Add(1)
		}
		return nil
	}
	defer et.close()
	named := false // names of faces came back from the files
	defer func() {
		if named {
			l.recluster()
		}
	}()
	const batch = 64
	for i := 0; i < len(todo); i += batch {
		if err := background.Wait(ctx); err != nil {
			return err
		}
		chunk := todo[i:min(i+batch, len(todo))]
		// files the share hangs on are not read: read once they are tried
		// again (MetaDone stays false)
		var readable []*Item
		for _, it := range chunk {
			if l.unreadable(it) != nil {
				l.cnt.meta.Add(1)
				continue
			}
			readable = append(readable, it)
		}
		if chunk = readable; len(chunk) == 0 {
			continue
		}
		paths := make([]string, len(chunk))
		for j, it := range chunk {
			paths[j] = l.Path(it)
		}
		res, err := et.read(paths)
		if err != nil {
			l.logf("exiftool: %v", err)
			l.cnt.errors.Add(1)
		}
		// what Schuhkarton wrote into RAW files and the like lives beside them
		var sides []string
		sideOf := map[int]string{} // chunk index -> its sidecar
		moved := map[int]bool{}    // a sidecar from the time the name decided, the file takes it now
		for j, it := range chunk {
			it.MetaSig = ""
			it.Format = detectFormat(paths[j])
			if m := res[paths[j]]; m != nil {
				applyMeta(it, m)
				if _, side := xmpTarget(paths[j], it.Ext()); !side {
					l.adoptXMP(it, m)
				} else if str(m, "SkSig") != "" {
					// written into the file by an older version (videos):
					// taken over, and written again beside it; a sidecar
					// read below wins
					l.adoptXMP(it, m)
					it.MetaSig = ""
				}
			}
			p, side := xmpTarget(paths[j], it.Ext())
			if !side && it.Format != "" && it.MetaSig == "" {
				p, side = xmpTarget(paths[j], strings.ToLower(path.Ext(paths[j])))
				moved[j] = side
			}
			if side && sideUnreadable(p) {
				continue // the share hangs on its sidecar: read once it is tried again (MetaDone stays false)
			}
			if side && exists(p) {
				sides = append(sides, p)
				sideOf[j] = p
			}
			it.MetaDone = true
		}
		if len(sides) > 0 {
			sres, err := et.read(sides)
			if err != nil {
				l.logf("exiftool: %v", err)
			}
			for j, p := range sideOf {
				if m := sres[p]; m != nil {
					l.adoptXMP(chunk[j], m)
					if moved[j] {
						chunk[j].MetaSig = "" // written into the file next
					}
				}
			}
		}
		l.cnt.meta.Add(int64(len(chunk)))
		for _, it := range chunk {
			named = l.applyMetaFaces(it) || named
		}
	}
	return nil
}

// --- derived fields ---------------------------------------------------------

var (
	reYear       = regexp.MustCompile(`^(19|20)\d\d$`)
	reMonthDir   = regexp.MustCompile(`^(\d\d) (\p{L}+)(?: (.+))?$`)
	reNameFull   = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d\d)[-_.]?(\d\d)[-_.]?(\d\d)[-_ T.]?(?:at )?(\d\d)[-_.:h]?(\d\d)[-_.:m]?(\d\d)`)
	reNameDate   = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d\d)[-_.]?(\d\d)[-_.]?(\d\d)(?:[^0-9]|$)`)
	noPlace      = map[string]bool{"kamera": true, "unbekannt": true, "unknown": true}
	monthsDE     = []string{"", "Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
	weekdaysDE   = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	junkDescRe   = regexp.MustCompile(`(?i)^(olympus digital camera|sony dsc|default|image|picture|exif_jpeg_picture|\s*)$`)
	liveMaxDurat = 6.0
)

func (l *Library) folderInfo(root int, dir string) (folderYear, folderMonth int, place, category string) {
	// the root's own name counts too: a root ".../Bilder/2025" holds "11 November Ort"
	parts := []string{path.Base(filepath.ToSlash(l.opt.Roots[root].Path))}
	if dir != "" {
		parts = append(parts, strings.Split(dir, "/")...)
	}
	if l.opt.IgnoreFolders {
		parts = nil // no heuristics from folder names
	}
	// <Jahr>/<MM Monat Ort>  or  <Sammlung>/<Jahr>/<MM Monat Kategorie>
	for i := 0; i+1 < len(parts); i++ {
		if !reYear.MatchString(parts[i]) {
			continue
		}
		m := reMonthDir.FindStringSubmatch(parts[i+1])
		if m == nil {
			continue
		}
		folderYear = atoi(parts[i])
		folderMonth = atoi(m[1])
		if folderMonth < 1 || folderMonth > 12 {
			folderMonth = 0
		}
		if tail := strings.TrimSpace(m[3]); tail != "" {
			if i <= 1 {
				if !noPlace[strings.ToLower(tail)] {
					place = tail
				}
			} else {
				category = tail
			}
		}
		break
	}
	if folderYear == 0 && len(parts) > 1 {
		for _, p := range parts[1:] {
			if reYear.MatchString(p) {
				folderYear = atoi(p)
				break
			}
		}
	}
	return
}

// finishItem fills album, place, category, date and aspect from what is known.
func (l *Library) finishItem(it *Item) {
	prevT, prevSrc := it.Taken, it.TakenSrc // a date from the numbers around stays (dates.go)
	dir := path.Dir(it.Rel)
	if dir == "." {
		dir = ""
	}
	it.Album = dir
	folderYear, folderMonth, place, category := l.folderInfo(it.Root, dir)
	it.Place, it.Category = place, category

	// Capture date: metadata, then file name; the folder wins when it disagrees
	// (the library folders were sorted with care, camera clocks were not).
	name := path.Base(it.Rel)
	nameT := dateFromName(name)
	t, src := it.MetaTaken, "exif"
	if resetClock(t) { // a camera clock after a reset, not a date
		t = 0
	}
	if t == 0 {
		t, src = nameT, "name"
	}
	if folderYear != 0 {
		agrees := func(ts int64) bool {
			if ts == 0 {
				return false
			}
			d := time.Unix(ts, 0).UTC()
			return d.Year() == folderYear && (folderMonth == 0 || int(d.Month()) == folderMonth)
		}
		if !agrees(t) {
			switch {
			case agrees(nameT):
				t, src = nameT, "name"
			default:
				mon := max(folderMonth, 1)
				day := 1
				if t != 0 {
					// keep day and time when only the year or month is off by a reset clock
					d := time.Unix(t, 0).UTC()
					if folderMonth != 0 && int(d.Month()) == folderMonth {
						day = d.Day()
					}
				}
				t, src = time.Date(folderYear, time.Month(mon), day, 12, 0, 0, 0, time.UTC).Unix(), "folder"
			}
		}
	}
	if t == 0 {
		mt := time.Unix(it.MTime, 0)
		_, off := mt.Zone()
		t, src = it.MTime+int64(off), "mtime"
	}
	it.Taken, it.TakenSrc = t, src
	it.dateBase, it.dateBaseSrc, it.dateYearOnly = 0, "", folderMonth == 0
	if src == "folder" || src == "mtime" {
		it.dateBase, it.dateBaseSrc = t, src
		if prevSrc == SrcNumber && prevT != 0 && !l.kept(CleanDates, it) {
			a, b := time.Unix(prevT, 0).UTC(), time.Unix(t, 0).UTC()
			if src == "mtime" || a.Year() == b.Year() && (folderMonth == 0 || a.Month() == b.Month()) {
				it.Taken, it.TakenSrc = prevT, SrcNumber
			}
		}
	}

	if it.Aspect == 0 {
		w, h := it.W, it.H
		if w > 0 && h > 0 {
			it.Aspect = float64(w) / float64(h)
		} else if it.Kind == Video {
			it.Aspect = 16.0 / 9
		} else {
			it.Aspect = 4.0 / 3
		}
	}
	if junkDescRe.MatchString(it.Desc) {
		it.Desc = ""
	}
	// metadata fills what the folders do not say
	it.placeFolder = it.Place != ""
	if it.Place == "" {
		it.Place = it.MetaPlace
	}
	if it.Category == "" {
		it.Category = it.MetaCategory
	}
	// edits by an admin win over everything
	l.applyOverride(it)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func dateFromName(name string) int64 {
	if m := reNameFull.FindStringSubmatch(name); m != nil {
		if t := mkTime(m[1], m[2], m[3], m[4], m[5], m[6]); t != 0 {
			return t
		}
	}
	if m := reNameDate.FindStringSubmatch(name); m != nil {
		return mkTime(m[1], m[2], m[3], "12", "00", "00")
	}
	return 0
}

func mkTime(y, mo, d, h, mi, s string) int64 {
	Y, M, D, H, Mi, S := atoi(y), atoi(mo), atoi(d), atoi(h), atoi(mi), atoi(s)
	if Y < 1980 || Y > 2100 || M < 1 || M > 12 || D < 1 || D > 31 || H > 23 || Mi > 59 || S > 60 {
		return 0
	}
	return time.Date(Y, time.Month(M), D, H, Mi, S, 0, time.UTC).Unix()
}

// pairLive links Live Photo videos to their photo: same folder, same name,
// short video.
// addedKey identifies a file moved outside Schuhkarton: its name (case
// folded), size and time.
func addedKey(rel string, size, mtime int64) string {
	return fmt.Sprintf("%s\x00%d\x00%d", strings.ToLower(path.Base(rel)), size, mtime)
}

func pairLive(items []*Item) {
	photos := map[string]*Item{}
	for _, it := range items {
		it.LiveVideo, it.LivePhoto = "", ""
		if it.Kind == Photo {
			photos[strings.ToLower(strings.TrimSuffix(it.Rel, path.Ext(it.Rel)))] = it
		}
	}
	for _, it := range items {
		if it.Kind != Video || (it.Duration > liveMaxDurat) {
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(it.Rel, path.Ext(it.Rel)))
		if p := photos[stem]; p != nil && p.LiveVideo == "" {
			p.LiveVideo, it.LivePhoto = it.ID, p.ID
			it.Taken = p.Taken
		}
	}
}
