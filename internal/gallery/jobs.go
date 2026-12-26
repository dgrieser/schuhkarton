package gallery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Start runs the background generation of thumbnails, previews and faces
// until ctx ends. Scan kicks it after every pass.
func (l *Library) Start(ctx context.Context) {
	ctx, l.stopBG = context.WithCancel(l.Visitors.Background(ctx))
	l.bgCtx = ctx
	start := func(loop func(context.Context)) {
		l.bg.Add(1)
		go func() {
			background.LowerThread()
			loop(ctx)
		}()
	}
	// The journal stays usable through a restart, even if a pending
	// compaction never ran. Only rewrite it between visits.
	l.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-l.hist.wake:
			}
			if background.Wait(ctx) != nil {
				return
			}
			if err := l.hist.compact(); err != nil {
				l.logf("history: %v", err)
			}
		}
	})
	// the first quick round need not wait for the ranking either
	l.bg.Add(1)
	go func() {
		background.LowerThread()
		defer l.bg.Done()
		select {
		case <-ctx.Done():
		case <-time.After(quizWarm):
			if l.people.count() > 0 {
				l.rankQuizSoon()
			}
		}
	}()
	// thumbnails, videos and faces: each in its own background window
	for _, job := range mediaJobs {
		l.bg.Add(1)
		go func() {
			background.LowerThread()
			defer l.bg.Done()
			l.mediaLoop(ctx, job)
		}()
	}
	l.media.kick()
	start(l.eventLoop)
	if l.aiJob.client != nil {
		start(l.aiLoop)
	}
	if l.ocrJob.client != nil {
		start(l.ocrLoop)
	}
	if l.checkJob.client != nil {
		start(l.checkLoop)
		start(l.stampLoop)
		start(l.kindLoop)
	}
	if l.speechJob.client != nil {
		start(l.speechLoop)
	}
	if l.xmpJob.on {
		start(l.xmpLoop)
	}
	if l.geoJob.on {
		start(l.geoLoop)
	}
	if l.opt.Geo.offline() { // the place list, once (a few seconds)
		l.bg.Add(1)
		go func() {
			background.LowerThread()
			defer l.bg.Done()
			l.geoOffline()
		}()
	}
	if !l.opt.Dupes.Off {
		start(l.dupeLoop)
	}
	if l.opt.OverflowDir != "" && l.opt.MaxCache >= 0 {
		start(l.spillLoop)
	}
	if l.tiers.back != nil {
		start(l.bringBackLoop)
	}
	if l.opt.Import.Dir != "" {
		start(l.importLoop)
	}
	if l.opt.Import.Reencode && l.opt.ExifTool != "" { // exiftool carries the tags along
		start(l.reencodeLoop) // also for the files imported before it was on
	}
	// also without a face service: it makes the crops of hand-marked faces again once
	start(l.manualEmbLoop)
	// what accounts asked for: right away, also what was left when Schuhkarton stopped
	l.opsOn.Store(true)
	start(l.opLoop)
	if l.opt.WriteFiles && l.opt.ExifTool != "" {
		start(l.turnLoop)
	}
	// filing a stop interrupted goes on, once the folders are read again
	l.bg.Add(1)
	go func() {
		background.LowerThread()
		defer l.bg.Done()
		if l.waitFirstScan(ctx) {
			l.resumeRules(ctx)
		}
	}()
}

// yieldBetweenEdits runs outside edit locks. On shutdown the current
// queued operation still commits its progress under its usual rules.
func (l *Library) yieldBetweenEdits() {
	if l.bgCtx != nil {
		background.Wait(background.Interactive(l.bgCtx))
	}
}

// waitFirstScan waits until the first scan is through; false: ctx ended.
func (l *Library) waitFirstScan(ctx context.Context) bool {
	select {
	case <-l.firstScan:
		return true
	case <-ctx.Done():
		return false
	}
}

// kick wakes the media work of every kind.
func (m *mediaGen) kick() {
	for _, job := range mediaJobs {
		m.kickJob(job)
	}
}

// kickJob wakes the media work of one kind.
func (m *mediaGen) kickJob(job string) {
	select {
	case m.wakeOf(job) <- struct{}{}:
	default:
	}
}

// wakeOf is the wake channel of one kind of media work.
func (m *mediaGen) wakeOf(job string) chan struct{} { return m.wake[job] }

// mediaJobs are the kinds of media work, each with a background window of
// its own (thumbnails, videos, faces).
var mediaJobs = []string{schedule.JobThumbs, schedule.JobVideo, schedule.JobFaces}

// mediaLoop makes the media of one kind (schedule.JobThumbs …) whenever it
// is kicked, inside its background window. A pass the window cut short goes
// on in the next one.
func (l *Library) mediaLoop(ctx context.Context, job string) {
	wake := l.media.wakeOf(job)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		if background.Wait(ctx) != nil {
			return
		}
		win := l.window(job)
		if !win.Open(time.Now()) {
			l.mediaTodo(ctx, job) // the counts for the UI meanwhile
		}
		wctx, cancel, ok := win.Wait(ctx) // polls the wall clock: also after a suspend
		if !ok {
			return
		}
		l.generate(wctx, job)
		if schedule.Closed(ctx, wctx) {
			l.media.kickJob(job) // goes on in the next window
		}
		cancel()
	}
}

// generate creates whatever is missing of the given kinds of media work
// (none: all of them), newest items first.
func (l *Library) generate(ctx context.Context, jobs ...string) {
	if background.Wait(ctx) != nil {
		return
	}
	want := func(job string) bool { return len(jobs) == 0 || slices.Contains(jobs, job) }
	if want(schedule.JobFaces) {
		l.sweepFrames(ctx)
	}
	thumbs, previews, faces, compatible := l.mediaTodo(ctx, jobs...)
	if len(thumbs)+len(previews)+len(faces)+len(compatible) == 0 {
		l.kickDupes()
		l.kickCheck()
		return
	}
	l.logf("background: %d thumbnails, %d video previews, %d face scans, %d compatible videos", len(thumbs), len(previews), len(faces), len(compatible))
	if !wasmCompiled {
		// HEIC/AVIF that the native tool cannot read take minutes each here:
		// last, so they do not hold up everything else
		heifLast(thumbs)
		heifLast(faces)
	}

	var wg sync.WaitGroup
	// run works through list with workers at rank: each item waits for its
	// turn (priority.go); a list of rank thumbnails or videos holds back the
	// ranks below it until its workers are done.
	run := func(list []*Item, workers, rank int, fn func(*Item)) {
		if len(list) == 0 {
			return
		}
		release := func() {}
		if rank < rankOther {
			release = l.prio.hold(rank)
		}
		var mine sync.WaitGroup
		ch := make(chan *Item)
		for range min(workers, len(list)) {
			wg.Add(1)
			mine.Add(1)
			go func() {
				background.LowerThread()
				defer wg.Done()
				defer mine.Done()
				for it := range ch {
					if l.waitTurn(ctx, rank) != nil {
						return
					}
					fn(it)
				}
			}()
		}
		go func() {
			mine.Wait()
			release()
		}()
		go func() {
			defer close(ch)
			for _, it := range list {
				select {
				case ch <- it:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	// One serial preparation worker can make progress in each media window,
	// even when thumbnails or face scans have several nights of work queued.
	// Finish and publish those jobs independently of the video backlog.
	var preparation sync.WaitGroup
	if len(compatible) != 0 {
		release := l.prio.hold(rankVideo)
		preparation.Go(func() {
			background.LowerThread()
			defer release()
			for _, it := range compatible {
				variants := l.prepareVariants(it)
				failed := false
				for _, v := range variants {
					if l.waitTurn(ctx, rankVideo) != nil {
						return
					}
					if err := l.prepareCopy(ctx, it, v); err != nil {
						if ctx.Err() != nil {
							return
						}
						failed = true
						l.logf("prepare video %s (%s): %v", it.Rel, v, err)
					}
				}
				if failed {
					l.cnt.prepareFailed.Add(1)
				} else if allPrepared(it, variants, func(it *Item, v string) bool { return l.hasCached(it, v, true) }) {
					l.cnt.preparedVideos.Add(1)
				}
			}
		})
	}
	w := l.opt.Workers
	run(thumbs, w, rankThumbs, func(it *Item) {
		if _, err := l.ensureBG(ctx, it, VarSmall); err != nil {
			if ctx.Err() != nil {
				return // the window closed or Schuhkarton stops
			}
			l.logf("thumbnail %s: %v", it.Rel, err)
			l.cnt.thumbFail.Add(1)
			return
		}
		if l.opt.Previews && it.Kind == Photo {
			l.ensureBG(ctx, it, VarLarge)
		}
		if it.Kind == Photo {
			l.cnt.thumbs.Add(1)
		} else {
			l.cnt.posters.Add(1)
		}
	})
	run(previews, max(1, w/3), rankVideo, func(it *Item) {
		if _, err := l.ensureBG(ctx, it, VarPreview); err != nil {
			if ctx.Err() != nil {
				return
			}
			l.logf("preview %s: %v", it.Rel, err)
			l.cnt.previewFail.Add(1)
			return
		}
		l.cnt.previews.Add(1)
	})
	var faceMu sync.Mutex
	lastCluster := time.Now()
	run(faces, l.opt.Faces.Workers, rankOther, func(it *Item) {
		if !l.scanFaces(ctx, it) {
			return // the window closed or Schuhkarton stops
		}
		l.cnt.faces.Add(1)
		faceMu.Lock()
		if time.Since(lastCluster) > 45*time.Second {
			lastCluster = time.Now()
			faceMu.Unlock()
			l.recluster()
			l.bump()
			return
		}
		faceMu.Unlock()
	})
	wg.Wait()
	if len(faces) > 0 {
		if l.extrasNew.Swap(false) {
			l.promoteNow.Store(true) // the extra faces found in this pass are looked at now
		}
		l.recluster()
		l.bump()
	}
	if len(thumbs)+len(faces) > 0 {
		l.saveIndex()
	}
	l.kickDupes() // the new thumbnails can be compared now
	l.kickCheck() // and checked: their faces are known
	preparation.Wait()
	l.logf("background: done")
}

// mediaTodo returns what is missing and stores the counts for the UI.
// It stores the counts of the given kinds of media work only (none: all of
// them): each kind's loop counts its own progress meanwhile.
func (l *Library) mediaTodo(ctx context.Context, jobs ...string) (thumbs, previews, faces, compatible []*Item) {
	items := l.Items()
	var nThumb, nPoster, nPrev, nFace, nThumbFail, nPrevFail int64
	var prepared, prepareFailed int64
	want := func(job string) bool { return len(jobs) == 0 || slices.Contains(jobs, job) }
	checkThumbs, checkVideo := want(schedule.JobThumbs), want(schedule.JobVideo)
	fs := l.FaceStatus()
	faceOK, recog := want(schedule.JobFaces) && fs.Detection, fs.Recognition
	haveBad := unreadableSig() != ""
	has := l.haveCached(ctx) // listed lazily: face-only passes need neither tier
	for _, it := range items {
		if background.Wait(ctx) != nil {
			return nil, nil, nil, nil
		}
		// a file the share hangs on is left out: what is missing counts as failed
		off := haveBad && l.unreadable(it) != nil
		if checkThumbs {
			if !has(it, VarSmall) || (l.opt.Previews && it.Kind == Photo && !has(it, VarLarge)) {
				if off {
					nThumbFail++
				} else {
					thumbs = append(thumbs, it)
				}
			} else if it.Kind == Photo {
				nThumb++
			} else {
				nPoster++
			}
		}
		// Adaptive playback includes directly playable videos. Live Photo
		// companions keep the existing single-copy policy.
		if checkVideo && l.opt.Transcode && it.Kind == Video && l.media.ffmpeg != "" &&
			!l.reencodeComing(it) {
			variants := l.prepareVariants(it)
			switch {
			case len(variants) == 0:
			case allPrepared(it, variants, has):
				prepared++
			case off:
				prepareFailed++
			default:
				compatible = append(compatible, it)
			}
		}
		if checkVideo && it.Kind == Video && l.opt.VideoPreviews {
			if has(it, VarPreview) {
				nPrev++
			} else if off {
				nPrevFail++
			} else {
				previews = append(previews, it)
			}
		}
		if faceOK && (it.Kind == Photo || (it.Kind == Video && it.LivePhoto == "" && l.media.ffmpeg != "")) {
			l.mu.RLock() // the face loop writes these meanwhile
			want := faceGenWant(fs, it)
			done := it.FacesDone && !it.FaceRedo && (!recog || !needsEmbedding(it.Faces)) && it.FaceGen&want == want
			l.mu.RUnlock()
			if done || off {
				nFace++
			} else {
				faces = append(faces, it)
			}
		}
	}
	if checkThumbs {
		l.cnt.thumbs.Store(nThumb)
		l.cnt.thumbFail.Store(nThumbFail)
		l.cnt.posters.Store(nPoster)
	}
	if want(schedule.JobVideo) {
		l.cnt.previewFail.Store(nPrevFail)
		l.cnt.previews.Store(nPrev)
		l.cnt.preparedVideos.Store(prepared)
		l.cnt.prepareFailed.Store(prepareFailed)
		l.cnt.prepareTotal.Store(prepared + prepareFailed + int64(len(compatible)))
	}
	if want(schedule.JobFaces) {
		l.cnt.faces.Store(nFace)
		l.cnt.faceTodo.Store(nFace + int64(len(faces))) // total, shown as faces/faceTodo
	}
	return thumbs, previews, faces, compatible
}

// scanFaces finds the faces of one photo or video; false when ctx ended
// first (it is scanned again later).
func (l *Library) scanFaces(ctx context.Context, it *Item) bool {
	_ = l.runFaceScan(ctx, it, false)
	return ctx.Err() == nil
}

// An explicit check reports errors to the queue and keeps the previous
// detections on failure, even for an image with no prior background scan.
func (l *Library) runFaceScan(ctx context.Context, it *Item, explicit bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := l.unreadable(it); err != nil {
		return err
	}
	// one search per photo at a time (the media job, and turning a photo in a
	// quick round): both write the same crop files
	l.mu.RLock()
	id := it.ID
	l.mu.RUnlock()
	sem, _ := l.faceScans.LoadOrStore(id, make(chan struct{}, 1))
	select {
	case sem.(chan struct{}) <- struct{}{}:
		defer func() { <-sem.(chan struct{}) }()
	case <-ctx.Done():
		return ctx.Err()
	}
	l.mu.RLock()
	key := it.key
	l.mu.RUnlock()
	prefix := filepath.Join(l.opt.CacheDir, "faces", key[:2], key)
	os.MkdirAll(filepath.Dir(prefix), 0o755)
	// crops first under a name of their own: faces marked by hand or
	// labeled keep their index and crop, found ones move to where they end up
	tmp := prefix + "-new"
	labeled := l.people.labeled(id, false)
	twinsCleared := false
	want := faceGenWant(l.FaceStatus(), it)
	l.mu.RLock()
	redo := explicit || it.FaceRedo // looked at again (RethinkFaces); approving meanwhile calls it off
	l.mu.RUnlock()
	var faces []Face
	var err error
	if it.Kind == Video {
		faces, err = l.detectVideo(ctx, it, tmp, l.ItemFaces(it), labeled)
	} else {
		faces, err = l.faces.detect(ctx, l, it, tmp, want&genExtra != 0)
	}
	if err != nil {
		if explicit {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if l.unreadable(it) != nil {
			return err // the share hangs on it: scanned once it is tried again
		}
		l.logf("faces %s: %v", it.Rel, err)
		if isTransient(err) {
			return err // container unreachable: try again on the next pass
		}
		if redo { // looked at again: what was found before stays
			l.mu.Lock()
			it.FaceRedo = false
			l.mu.Unlock()
			if crops, _ := filepath.Glob(tmp + "_*.jpg"); len(crops) > 0 {
				for _, c := range crops {
					os.Remove(c)
				}
			}
			l.markDirty()
			return err
		}
		faces = nil
	}
	// the faces of the second search go aside, under crops of their own
	var main, extra []Face
	var extraAt []int
	for i, f := range faces {
		if f.Src != "" {
			extra, extraAt = append(extra, f), append(extraAt, i)
			continue
		}
		main = append(main, f)
	}
	if len(extra) > 0 {
		faces = main
		k := 0
		for i := range len(main) + len(extra) {
			from := fmt.Sprintf("%s_%d.jpg", tmp, i)
			if k < len(extraAt) && extraAt[k] == i {
				os.Rename(from, fmt.Sprintf("%s_e%d.jpg", prefix, k))
				k++
				continue
			}
			if j := i - k; j != i {
				os.Rename(from, fmt.Sprintf("%s_%d.jpg", tmp, j)) // the main ones close up
			}
		}
	}
	l.mu.Lock()
	if it.key != key || it.ID != id || l.byID[id] != it {
		// turned or cropped while it ran: the boxes are of the picture before;
		// looked for again on the next pass
		l.mu.Unlock()
		if crops, _ := filepath.Glob(tmp + "_*.jpg"); len(crops) > 0 {
			for _, c := range crops {
				os.Remove(c)
			}
		}
		return fmt.Errorf("Foto wurde inzwischen geändert")
	}
	approved := it.FacesOK
	labeled = l.people.labeled(it.ID, false) // under l.mu: names given (or faces put aside) while the search ran count too
	if !approved && onlyTwinsKept(it.Faces, labeled, func(i int) bool { return l.people.labelOf(FaceRef{it.ID, i}.key()) == labelNoFace }) {
		// nothing kept but faces put aside as found twice: the faces are found
		// afresh (those twins' no face would keep the old ones), grouping decides again
		var idx []int
		for i, f := range it.Faces {
			if f.Twin {
				idx = append(idx, i)
				delete(labeled, i)
			}
		}
		l.people.clearNoFace(it.ID, idx)
		twinsCleared = true
	}
	if approved {
		// approved as a whole (also before or while the search ran): no face comes or
		// goes, those found only lend their embeddings to the faces there
		labeled = make(map[int]bool, len(it.Faces))
		for i := range it.Faces {
			labeled[i] = true
		}
	}
	if it.Kind == Photo {
		// faces a crop cuts away are not in the picture searched: they stay
		// as they are (a larger crop shows them again)
		for i, f := range it.Faces {
			if f.Cut() {
				if labeled == nil {
					labeled = map[int]bool{}
				}
				labeled[i] = true
			}
		}
	}
	// A rejection belongs to the region, including when a different
	// model sees it or several results overlap it. Preserve crop indices.
	var skip map[int]bool
	if len(labeled) > 0 {
		skip = make(map[int]bool)
		for i, f := range faces {
			if l.rejectedDetection(it, f) {
				skip[i] = true
			}
		}
		for i, f := range extra {
			if l.rejectedDetection(it, f) {
				extra[i].Emb, extra[i].Emb2 = nil, nil
			}
		}
	}
	merged, place, cover := mergeFacesOpt(it.Faces, faces, labeled, l.people.threshNew, it.Kind == Photo, skip)
	if approved {
		n := len(it.Faces)
		merged = merged[:n:n]
		for i, to := range place {
			if to >= n {
				place[i] = -1
			}
		}
		extra = nil
	}
	// an old face left at its place (not taken by a found face) that the second
	// search found again stays as it is: it is not missing, and the found one is
	// not taken in a second time (marked taken, the list keeps its order)
	var again []int
	if len(extra) > 0 && len(it.Faces) > 0 {
		taken := make(map[int]bool, len(place))
		for _, to := range place {
			taken[to] = true
		}
		extra = append([]Face(nil), extra...)
		// faces of the second search and old faces in pairs, those fitting best
		// first, each once
		type pair struct {
			k, i int
			iou  float32
		}
		var pairs []pair
		for k := range extra {
			if extra[k].Emb == nil && extra[k].Emb2 == nil {
				continue
			}
			for i, f := range it.Faces {
				if i >= len(merged) || taken[i] || !sameBox(merged[i], f) || !sameFrame(extra[k], f) {
					continue
				}
				if v := boxIoU(extra[k], f); v > 0.4 && !twoPeople(extra[k], f, l.people.threshNew) {
					pairs = append(pairs, pair{k, i, v})
				}
			}
		}
		sort.Slice(pairs, func(a, b int) bool { return pairs[a].iou > pairs[b].iou })
		usedK, usedI := map[int]bool{}, map[int]bool{}
		for _, p := range pairs {
			if usedK[p.k] || usedI[p.i] {
				continue
			}
			usedK[p.k], usedI[p.i] = true, true
			extra[p.k].Emb, extra[p.k].Emb2 = nil, nil
			again = append(again, p.i)
		}
	}
	var gone []int
	if redo && !approved {
		// looked at again: an old face not found any more and not approved goes
		// aside as no face (removing it would move the indexes after it)
		gone = leftover(it.Faces, labeled, append(place[:len(place):len(place)], again...))
		if len(gone) > 0 {
			// under l.mu: no approval comes in between
			l.people.setNoFace(it.ID, gone)
			for _, i := range gone {
				if i < len(merged) {
					merged[i].Missing = true // not found again: no twin's partner any more
				}
			}
		}
	}
	// a twin put aside whose face is not there any more (not found again, or
	// another face at its place now) comes back; grouping decides afresh
	var back []int
	missing := map[int]bool{} // not found again by this search: no twin's partner any more
	for _, i := range gone {
		missing[i] = true
	}
	if !approved { // approved as a whole: no face comes or goes
		back = lonelyTwins(merged, missing, func(i int) bool { // found again by this search
			for _, j := range again {
				if j == i {
					return true
				}
			}
			for _, j := range cover { // taken in by it in the merge
				if j == i {
					return true
				}
			}
			return false
		})
	}
	if len(back) > 0 {
		l.people.clearNoFace(it.ID, back)
		for _, i := range back {
			merged[i].Twin, merged[i].TwinID = false, ""
		}
	}
	it.Faces, it.FacesDone, it.FaceGen, it.FaceRedo = merged, true, want, false
	if it.Kind == Photo && want&genExtra != 0 && err == nil {
		it.Extra = extra
		if len(extra) > 0 {
			l.extrasNew.Store(true)
		}
	}
	l.mu.Unlock()
	for i, to := range place {
		from := fmt.Sprintf("%s_%d.jpg", tmp, i)
		if to < 0 {
			os.Remove(from)
		} else {
			os.Rename(from, fmt.Sprintf("%s_%d.jpg", prefix, to))
		}
	}
	if len(gone) > 0 || len(back) > 0 || twinsCleared {
		if err := l.people.save(); err != nil {
			l.logf("faces %s: %v", it.Rel, err)
		}
	}
	l.applyMetaFaces(it) // names from the file's metadata (a new cache)
	l.markDirty()
	return nil
}

// ItemFaces returns a copy of the faces of an item.
func (l *Library) ItemFaces(it *Item) []Face {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]Face(nil), it.Faces...)
}

// Go runs fn in the background; Close waits for it.
func (l *Library) Go(fn func()) {
	l.bg.Add(1)
	go func() {
		background.LowerThread()
		defer l.bg.Done()
		fn()
	}()
}

// GenerateAll creates every missing derivative and returns when done.
func (l *Library) GenerateAll(ctx context.Context) { l.generate(ctx) }

// heifLast moves HEIC/AVIF photos to the end, keeping the order otherwise.
func heifLast(list []*Item) {
	slices.SortStableFunc(list, func(a, b *Item) int {
		ha, hb := heifItem(a), heifItem(b)
		switch {
		case ha == hb:
			return 0
		case hb:
			return -1
		}
		return 1
	})
}

func heifItem(it *Item) bool {
	switch it.Ext() {
	case ".heic", ".heif", ".avif", ".hif":
		return true
	}
	return false
}
