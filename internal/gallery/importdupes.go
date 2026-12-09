package gallery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/nasretry"
)

// Files put into the import folder a second time (a memory card copied
// again, a folder imported twice under another name) would land in the
// library beside their first copy, and come back after one of them was
// deleted. A photo or video equal to a file of the library or of the trash
// (same size and SHA-256) is not imported: it goes into the trash of the
// library folder imports go to, with its sidecars and the reason (the equal
// file), or with ImportOptions.DeleteCopies it is deleted.
//
// Equal files are also not re-encoded while their twin is in the library:
// the MP4 would no longer be equal to it, and the pair would leave the
// duplicates page.

// Of equal files put in at once, the first (by path) is imported; the others
// wait for it and then are copies of it.

// TrashImport is the reason of trash entries the import put there: files
// already in the library.
const TrashImport = "import"

// copyHashes keeps the SHA-256 of files compared for equal copies, by path,
// as long as their size and time stay.
type copyHashes struct {
	mu sync.Mutex
	m  map[string]copyHash
}

type copyHash struct {
	size, mtime int64
	sha         string
}

// sha returns the SHA-256 of the file at p ("" when it cannot be read).
func (c *copyHashes) sha(p string) string {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	size, mtime := st.Size(), st.ModTime().UnixNano()
	c.mu.Lock()
	h, ok := c.m[p]
	c.mu.Unlock()
	if ok && h.size == size && h.mtime == mtime {
		return h.sha
	}
	s, err := fileSHA(p)
	if err != nil {
		return ""
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) > 100000 {
		c.m = map[string]copyHash{}
	}
	c.m[p] = copyHash{size, mtime, s}
	c.mu.Unlock()
	return s
}

// copiesBySize returns, for each of the given sizes, the paths of the
// library's files (all but skip) and, with trash, of the files in the trash
// that have it: one pass over both.
func (l *Library) copiesBySize(sizes map[int64]bool, skip *Item, trash bool) map[int64][]string {
	out := map[int64][]string{}
	l.mu.RLock()
	for _, it := range l.items {
		// a file the share hangs on is not read (nasretry)
		if sizes[it.Size] && it != skip && l.unreadable(it) == nil {
			out[it.Size] = append(out[it.Size], l.Path(it))
		}
	}
	l.mu.RUnlock()
	if !trash {
		return out
	}
	l.trashMu.Lock()
	for _, e := range l.trash {
		for _, m := range e.members() {
			size, mtime := m.Size, int64(-1) // a copy the import put there: no item
			if m.Item != nil {
				size, mtime = m.Item.Size, m.Item.MTime
			}
			if !sizes[size] {
				continue
			}
			if r := l.rootIndex(m.Root); r >= 0 {
				tp := filepath.Join(l.opt.Roots[r].Path, filepath.FromSlash(m.TrashRel))
				if nasretry.Avoided(tp, size, mtime) == nil {
					out[size] = append(out[size], tp)
				}
			}
		}
	}
	l.trashMu.Unlock()
	return out
}

// equalCopy returns the path of a file equal to the one at p among cands
// ("" for none).
func (l *Library) equalCopy(ctx context.Context, p string, cands []string) string {
	if len(cands) == 0 {
		return ""
	}
	sha := l.copyHash.sha(p)
	if sha == "" {
		return ""
	}
	for _, c := range cands {
		if background.Wait(ctx) != nil {
			return ""
		}
		if c != p && l.copyHash.sha(c) == sha {
			return c
		}
	}
	return ""
}

// hasTwin reports whether the library holds another file equal to the one of it.
func (l *Library) hasTwin(ctx context.Context, it *Item) bool {
	l.mu.RLock()
	size, p := it.Size, l.Path(it)
	l.mu.RUnlock()
	// equal to a file waiting in the import folder
	if w, _ := l.importWaiting.Load().(map[int64]map[string]bool); w[size] != nil {
		if sha := l.copyHash.sha(p); sha != "" && w[size][sha] {
			return true
		}
	}
	return l.equalCopy(ctx, p, l.copiesBySize(map[int64]bool{size: true}, it, false)[size]) != ""
}

// dropImportCopies puts the files of ready (and the sidecars of sides with
// them) that are already in the library or the trash into the trash, or
// deletes them (DeleteCopies). A group of files of one name (Live Photo,
// sidecars) goes only when all its photos and videos are copies. It returns
// the files left to import, the sidecars left, and the first error (those
// files stay in the import folder, not imported, and come again next round).
func (l *Library) dropImportCopies(ctx context.Context, base string, ready, sides []string, key func(string) string) ([]string, []string, error) {
	copies := map[string]int{} // key: photos and videos of the group that are copies
	all := map[string]int{}
	same := map[string]string{}
	sizeOf := map[string]int64{}
	sizes := map[int64]bool{}
	for _, p := range ready {
		if st, err := os.Stat(p); err == nil {
			sizeOf[p] = st.Size()
			sizes[st.Size()] = true
		}
	}
	known := l.copiesBySize(sizes, nil, true)
	batch := map[int64][]string{} // files of this round met before, by size: one of equal ones imports
	// the files of batch by size and SHA-256, hashed once when a second file
	// of their size comes
	bySHA := map[int64]map[string][]string{}
	hashed := map[int64]int{}
	batchEqual := func(p string, size int64) []string {
		if len(batch[size]) == 0 {
			return nil
		}
		if bySHA[size] == nil {
			bySHA[size] = map[string][]string{}
		}
		for ; hashed[size] < len(batch[size]); hashed[size]++ {
			q := batch[size][hashed[size]]
			if sha := l.copyHash.sha(q); sha != "" {
				bySHA[size][sha] = append(bySHA[size][sha], q)
			}
		}
		sha := l.copyHash.sha(p)
		if sha == "" {
			return nil
		}
		return bySHA[size][sha]
	}
	// equal only to a file of this round: waits until that one is in the
	// library (next round it is a copy of it), so that one of them gets there
	// also when the import of the other fails
	wait := map[string]bool{}
	// groups in order of their key: a group waits only for one before it, so
	// the first one always imports (no group waits for one waiting for it)
	order := append([]string(nil), ready...)
	sort.SliceStable(order, func(a, b int) bool { return key(order[a]) < key(order[b]) })
	for _, p := range order {
		k := key(p)
		size, ok := sizeOf[p]
		if !ok {
			continue
		}
		if c := l.equalCopy(ctx, p, known[size]); c != "" {
			copies[k]++
			same[p] = c
		} else {
			// equal files of one group (A.jpg, a.jpg: names differing only in
			// case) are imported as before, below
			var earlier []string
			for _, q := range batchEqual(p, size) {
				if key(q) != k {
					earlier = append(earlier, q)
				}
			}
			if len(earlier) > 0 {
				wait[k] = true
			} else {
				batch[size] = append(batch[size], p)
			}
		}
		if ctx.Err() != nil {
			return ready, sides, nil
		}
	}
	var firstErr error
	for _, p := range ready {
		all[key(p)]++
	}
	// the other half of a Live Photo imported before (a photo now, its
	// video then): the group joins it as on any import
	kinds := map[string]map[int]bool{}
	for _, p := range ready {
		k := key(p)
		if kinds[k] == nil {
			kinds[k] = map[int]bool{}
		}
		kinds[k][int(KindOf(p))] = true
	}
	// names that differ only in case (A.jpg, a.jpg) make groups of their own
	// on import (importFiles): such a folder is imported as before
	mixed := map[string]bool{}
	lower := map[string]string{}
	for _, p := range append(append([]string(nil), ready...), sides...) {
		n := filepath.Base(p)
		lk := filepath.Dir(p) + "\x00" + strings.ToLower(n)
		if o, ok := lower[lk]; ok && o != n {
			mixed[key(p)] = true
		}
		lower[lk] = n
	}
	partner := map[string]bool{}
	for k := range mixed {
		partner[k] = true // kept like a missing half
	}
	for _, p := range ready {
		if k := key(p); copies[k] > 0 && copies[k] == all[k] && !mixed[k] {
			partner[k] = l.importedPartner(base, p, kinds[k])
		}
	}
	// the other half of a group put into the trash before (the photo of a
	// Live Photo, whose video comes now and is new): it comes back, and the
	// group imports whole next round
	hold := map[string]bool{}
	for _, p := range ready {
		if k := key(p); !(copies[k] > 0 && copies[k] == all[k]) && !hold[k] {
			hold[k] = l.returnImportCopy(base, p, kinds[k])
		}
	}
	for k := range wait {
		hold[k] = true
	}
	// files waiting for an equal one of this round: that one is not
	// re-encoded meanwhile (it would no longer be equal)
	pending := map[int64]map[string]bool{}
	for _, p := range ready {
		if wait[key(p)] {
			if sha := l.copyHash.sha(p); sha != "" {
				if pending[sizeOf[p]] == nil {
					pending[sizeOf[p]] = map[string]bool{}
				}
				pending[sizeOf[p]][sha] = true
			}
		}
	}
	l.importWaiting.Store(pending)
	groups := map[string][]string{} // key: files to move
	for _, p := range append(append([]string(nil), ready...), sides...) {
		if k := key(p); copies[k] > 0 && copies[k] == all[k] && !partner[k] && !hold[k] {
			groups[k] = append(groups[k], p)
		}
	}
	moved := map[string]bool{}
	held := map[string]bool{} // copies that could not go: not imported either
	del := l.opt.Import.DeleteCopies
	for _, files := range groups {
		var ids []string
		var err error
		if del {
			err = l.deleteImportCopies(files, same)
		} else {
			ids, err = l.trashImportCopies(base, files, same)
		}
		if errors.Is(err, errCopyGone) {
			// the equal file went meanwhile: compared again next round
			for _, p := range files {
				held[p] = true
			}
			continue
		}
		if err != nil {
			l.logf("import: %v", err)
			if firstErr == nil {
				firstErr = err
			}
			for _, p := range files {
				held[p] = true
			}
			continue // stay in the import folder; they come again next round
		}
		// none for deleted ones: their sidecars coming later are deleted too
		l.recordImportCopy(base, files[0], ids)
		to := "moved to the trash"
		if del {
			to = "deleted"
		}
		for _, p := range files {
			moved[p] = true
			if c := same[p]; c != "" {
				l.importJob.copies.Add(1)
				what, _, inTrash := l.copyOf(c)
				if inTrash {
					what += " in the trash"
				}
				l.logf("import: %s is already in the library (%s): %s", relTo(base, p), what, to)
			}
		}
	}
	keep := func(ps []string) []string {
		var out []string
		for _, p := range ps {
			if !moved[p] && !held[p] && !hold[key(p)] {
				out = append(out, p)
			}
		}
		return out
	}
	var gone []string
	for p := range moved {
		gone = append(gone, p)
	}
	l.pruneImportDirs(gone)
	return keep(ready), keep(sides), firstErr
}

// trashImportCopies moves the files of one group of the import folder (one
// folder, one name: a photo, its video, their sidecars) into the trash of the
// library folder imports go to, as where the import would have put them,
// with the equal files (same) as reason. A photo with one video is one entry
// (a Live Photo), other files each one of their own. It returns the ids of
// the entries; on an error nothing moved.
func (l *Library) trashImportCopies(base string, files []string, same map[string]string) ([]string, error) {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if !l.stillCopies(files, same) {
		return nil, errCopyGone
	}
	ri := l.opt.Import.Root
	if ri < 0 || ri >= len(l.opt.Roots) {
		return nil, errors.New("no library folder to import into")
	}
	root := l.opt.Roots[ri]
	rel, err := filepath.Rel(base, filepath.Dir(files[0]))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s: not in the import folder", files[0])
	}
	dir := filepath.ToSlash(rel)
	if dir == "." {
		dir = ""
	}
	dir = cleanImportDir(dir)
	tdir := filepath.Join(root.Path, TrashDir, filepath.FromSlash(dir))
	var media, sides []string
	for _, p := range files {
		if KindOf(p) != 0 {
			media = append(media, p)
		} else {
			sides = append(sides, p)
		}
	}
	if len(media) == 0 {
		return nil, nil
	}
	sort.SliceStable(media, func(a, b int) bool { return KindOf(media[a]) == Photo && KindOf(media[b]) != Photo })
	// one free name for the group, its sidecars' names too: the trash folder
	// holds the files of other entries, and a sidecar of the same name
	// would go along with this one
	lead := filepath.Base(media[0])
	gstem := lead[:groupStemLen(lead)]
	var want []string
	for _, p := range append(append([]string(nil), media...), sides...) {
		n := filepath.Base(p)
		if sl := groupStemLen(n); strings.EqualFold(n[:sl], gstem) {
			want = append(want, n[sl:])
		}
	}
	for _, x := range []string{".xmp", ".XMP", ".aae", ".AAE"} {
		want = append(want, x)
		for _, p := range media {
			want = append(want, filepath.Ext(p)+x)
		}
	}
	// a link on the way could lead out of the library, and emptying the trash
	// would delete there: the folder must resolve to itself, before
	// creating anything and after
	linked := func() bool {
		return realPath(tdir) != filepath.Join(realPath(root.Path), TrashDir, filepath.FromSlash(dir))
	}
	if linked() {
		return nil, errors.New("Papierkorb führt über einen Link: " + path.Join(TrashDir, dir))
	}
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return nil, err
	}
	if linked() {
		return nil, errors.New("Papierkorb führt über einen Link: " + path.Join(TrashDir, dir))
	}
	stem := freeStem(tdir, gstem, want)
	type done struct{ from, to string }
	var moved []done
	undo := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			moveWithSidecars(moved[i].to, moved[i].from)
		}
		pruneTrashDirs(tdir)
	}
	now := nowUnix()
	var entries []*TrashEntry
	for _, p := range media {
		n := filepath.Base(p)
		to := filepath.Join(tdir, stem+n[groupStemLen(n):])
		size := int64(0)
		if st, err := os.Stat(p); err == nil {
			size = st.Size()
		}
		// sidecars of other names (a.JPG.xmp of A.JPG) move below, with the group
		if _, err := moveWithSidecarsErr(p, to); err != nil {
			undo()
			return nil, err
		}
		moved = append(moved, done{p, to})
		trel, _ := filepath.Rel(root.Path, to)
		e := &TrashEntry{ID: randomID(), Root: root.Name, Rel: path.Join(dir, n), TrashRel: filepath.ToSlash(trel),
			Deleted: now, Reason: TrashImport, Size: size}
		if c := same[p]; c != "" {
			e.Copy, e.CopyID, e.CopyTrash = l.copyOf(c)
		}
		entries = append(entries, e)
	}
	// the sidecars left (another case: a.xmp of A.JPG) take the group's name
	for _, p := range sides {
		if !exists(p) {
			continue
		}
		n := filepath.Base(p)
		if err := moveFile(p, filepath.Join(tdir, stem+n[groupStemLen(n):])); err != nil {
			l.logf("import: %s: %v", relTo(base, p), err) // comes again: routed after the photo
		}
	}
	// a photo and its video: one entry, as a Live Photo in the library
	if len(entries) == 2 && KindOf(media[0]) == Photo && KindOf(media[1]) == Video {
		entries[0].Live = entries[1]
		entries = entries[:1]
	}
	l.trashMu.Lock()
	l.trash = append(l.trash, entries...)
	err = l.saveTrash()
	l.trashMu.Unlock()
	if err != nil {
		l.logf("import: trash: %v", err)
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	return ids, nil
}

// errCopyGone: the equal file of a copy is no longer there (or no longer
// equal) when the copy is about to go.
var errCopyGone = errors.New("equal file gone")

// stillCopies reports whether the photos and videos of files are still equal
// to the files they were found equal to (same). The caller holds opMu, so
// that the trash and the library keep those until the copies went.
func (l *Library) stillCopies(files []string, same map[string]string) bool {
	for _, p := range files {
		if KindOf(p) == 0 {
			continue
		}
		c := same[p]
		if c == "" {
			return false
		}
		sha := l.copyHash.sha(p)
		if sha == "" || l.copyHash.sha(c) != sha {
			return false
		}
	}
	return true
}

// deleteImportCopies deletes the files of one group of the import folder,
// with their sidecars, when they are still copies.
func (l *Library) deleteImportCopies(files []string, same map[string]string) error {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if !l.stillCopies(files, same) {
		return errCopyGone
	}
	var firstErr error
	for _, p := range files {
		if KindOf(p) != 0 {
			dir := filepath.Dir(p)
			for _, s := range sidecars(p) {
				os.Remove(filepath.Join(dir, s))
			}
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// copyOf names the file at p of the library or its trash (folder name and
// path, the trash folder left out), with its id when in the library.
func (l *Library) copyOf(p string) (name, id string, inTrash bool) {
	for _, r := range l.opt.Roots {
		rel, err := filepath.Rel(r.Path, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		rel = filepath.ToSlash(rel)
		if t := TrashDir + "/"; strings.HasPrefix(rel, t) {
			return r.Name + "/" + rel[len(t):], "", true
		}
		return r.Name + "/" + rel, itemID(r.Name, rel), false
	}
	return p, "", false
}

// groupStemLen is the length of the name a file shares with its group: IMG_1
// of IMG_1.JPG, IMG_1.xmp and IMG_1.JPG.xmp.
func groupStemLen(n string) int {
	b := strings.TrimSuffix(n, filepath.Ext(n))
	if x := strings.ToLower(filepath.Ext(n)); (x == ".xmp" || x == ".aae") && KindOf(b) != 0 {
		b = strings.TrimSuffix(b, filepath.Ext(b))
	}
	return len(b)
}

// copyRecord is the prefix of the records in import.json of groups that were
// copies (Stem: the id of their trash entry, "" when deleted), for the
// sidecars and Live Photo halves that come later.
const copyRecord = "copy\x00"

// importKey is the record key of a file of the import folder (as importFiles
// and importSidecars build it).
func importKey(base, p string) string {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return ""
	}
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		dir = ""
	}
	n := filepath.Base(p)
	stem := strings.TrimSuffix(n, filepath.Ext(n))
	if KindOf(stem) != 0 { // IMG_1.JPG.xmp
		stem = strings.TrimSuffix(stem, filepath.Ext(stem))
	}
	return cleanImportDir(dir) + "\x00" + strings.ToLower(stem)
}

// importedPartner reports whether the group of the file p of the import
// folder (its kinds) is the missing half of a Live Photo imported before: a
// photo for a video alone, a video for a photo alone, still in the library.
func (l *Library) importedPartner(base, p string, kinds map[int]bool) bool {
	l.opMu.Lock()
	prev, ok := l.importJob.stems[importKey(base, p)]
	l.opMu.Unlock()
	if !ok {
		return false
	}
	it := l.Get(prev.ID)
	if it == nil || kinds[int(it.Kind)] {
		return false
	}
	// a pair already (the video names its photo): the group is a copy of it
	l.mu.RLock()
	defer l.mu.RUnlock()
	if it.LivePhoto != "" {
		return false
	}
	for _, o := range l.items {
		if o.LivePhoto == it.ID {
			return false
		}
	}
	return true
}

// importEntries returns the trash entries of a copy record (its Stem: their
// ids) that are still there. The caller holds opMu.
func (l *Library) importEntries(rec string) []*TrashEntry {
	want := map[string]bool{}
	for _, id := range strings.Fields(rec) {
		want[id] = true
	}
	var out []*TrashEntry
	l.trashMu.Lock()
	defer l.trashMu.Unlock()
	for _, e := range l.trash {
		if want[e.ID] && e.Reason == TrashImport && l.rootIndex(e.Root) >= 0 {
			out = append(out, e)
		}
	}
	return out
}

// returnImportCopy brings the files of a group the import put into the trash
// back beside p, when they are the missing half of p's group (its kinds): a
// photo for a new video, a video for a new photo. It reports whether it did.
func (l *Library) returnImportCopy(base, p string, kinds map[int]bool) bool {
	rk := copyRecord + importKey(base, p)
	l.opMu.Lock()
	defer l.opMu.Unlock()
	c, ok := l.importJob.stems[rk]
	prev, imported := l.importJob.stems[importKey(base, p)]
	if !ok || c.Stem == "" { // deleted: nothing comes back
		return false
	}
	// a file of that name imported since: the new half joins that one
	if imported && prev.At.After(c.At) && l.Get(prev.ID) != nil {
		return false
	}
	entries := l.importEntries(c.Stem)
	if len(entries) == 0 {
		return false // restored or emptied meanwhile
	}
	for _, e := range entries {
		for _, m := range e.members() {
			if kinds[int(KindOf(m.Rel))] {
				return false // a copy of this half: not the missing one
			}
		}
	}
	own := filepath.Base(p)
	own = strings.TrimSuffix(own, filepath.Ext(own))
	// every file (photo, video, their sidecars) and where it goes; all names
	// must be free there (the new half may bring a sidecar of that name)
	type move struct{ from, to string }
	var plan []move
	var ids []string
	for _, e := range entries {
		root := l.opt.Roots[l.rootIndex(e.Root)].Path
		for _, m := range e.members() {
			from := filepath.Join(root, filepath.FromSlash(m.TrashRel))
			to := filepath.Join(filepath.Dir(p), own+path.Ext(m.Rel))
			plan = append(plan, move{from, to})
			fdir, fname := filepath.Split(from)
			fstem := strings.TrimSuffix(fname, filepath.Ext(fname))
			tname := filepath.Base(to)
			for _, n := range sidecars(from) {
				dst := own + filepath.Ext(n)
				if strings.TrimSuffix(n, filepath.Ext(n)) == fname {
					dst = tname + filepath.Ext(n)
				} else if strings.TrimSuffix(n, filepath.Ext(n)) != fstem {
					continue
				}
				plan = append(plan, move{filepath.Join(fdir, n), filepath.Join(filepath.Dir(p), dst)})
			}
		}
		ids = append(ids, e.ID)
	}
	for _, m := range plan {
		if exists(m.to) {
			l.logf("import: %s comes not back from the trash: %s is there", entries[0].Rel, filepath.Base(m.to))
			return false
		}
	}
	var back []move
	for _, m := range plan {
		if err := moveFile(m.from, m.to); err != nil {
			// all or none: the entries stay in the trash whole
			for i := len(back) - 1; i >= 0; i-- {
				moveFile(back[i].to, back[i].from)
			}
			l.logf("import: %s: %v", entries[0].Rel, err)
			return false
		}
		back = append(back, m)
	}
	for _, b := range back {
		pruneTrashDirs(filepath.Dir(b.from))
	}
	l.takeTrash(ids, nil)
	l.trashMu.Lock()
	l.saveTrash()
	l.trashMu.Unlock()
	l.logf("import: %s comes back from the trash: the other half of %s", entries[0].Rel, relTo(base, p))
	delete(l.importJob.stems, rk)
	l.importJob.dirty.Store(true)
	return true
}

// importRestored: a copy the import put into the trash (entry) is in the
// library now, as id with the name stem: sidecars and Live Photo halves
// coming later join it as on any import. The caller holds opMu.
func (l *Library) importRestored(entry, id, stem string) {
	j := &l.importJob
	for k, c := range j.stems {
		if !strings.HasPrefix(k, copyRecord) || !slices.Contains(strings.Fields(c.Stem), entry) {
			continue
		}
		// the other files of the group stay in the trash, with their record
		rest := slices.DeleteFunc(strings.Fields(c.Stem), func(s string) bool { return s == entry })
		if len(rest) == 0 {
			delete(j.stems, k)
		} else {
			c.Stem = strings.Join(rest, " ")
			j.stems[k] = c
		}
		j.stems[strings.TrimPrefix(k, copyRecord)] = stemChoice{stem, time.Now(), id}
		j.ids.Store(id, true)
		j.dirty.Store(true)
	}
}

// recordImportCopy keeps where a group of the import folder went: the ids of
// its trash entries, none when deleted.
func (l *Library) recordImportCopy(base, p string, entries []string) {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	j := &l.importJob
	if j.stems == nil {
		j.stems = map[string]stemChoice{}
	}
	j.stems[copyRecord+importKey(base, p)] = stemChoice{Stem: strings.Join(entries, " "), At: time.Now()}
	j.dirty.Store(true)
}

// importCopySidecar takes a sidecar that came after its photo went into the
// trash as a copy (rec: the record's entries) along to it, or deletes it when
// the photo was deleted. mediaExt: the photo's extension in its name
// (IMG_1.JPG.xmp), else "". ok is false when no such photo is there
// (restored, emptied): the sidecar is then handled as without. The caller
// holds opMu.
func (l *Library) importCopySidecar(p, rec, mediaExt string) (ok bool, err error) {
	if rec == "" {
		return true, os.Remove(p)
	}
	entries := l.importEntries(rec)
	if len(entries) == 0 {
		return false, nil
	}
	m := entries[0]
	if mediaExt != "" { // the file of this extension
		m = nil
		for _, e := range entries {
			for _, x := range e.members() {
				if strings.EqualFold(path.Ext(x.Rel), mediaExt) {
					m = x
				}
			}
		}
		if m == nil {
			return false, nil
		}
	}
	tp := filepath.Join(l.opt.Roots[l.rootIndex(m.Root)].Path, filepath.FromSlash(m.TrashRel))
	tn := filepath.Base(tp)
	name := strings.TrimSuffix(tn, filepath.Ext(tn))
	if mediaExt != "" {
		name = tn // IMG_1.JPG.xmp
	}
	return true, moveFile(p, filepath.Join(filepath.Dir(tp), name+filepath.Ext(p)))
}

func relTo(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil {
		return filepath.ToSlash(r)
	}
	return p
}
