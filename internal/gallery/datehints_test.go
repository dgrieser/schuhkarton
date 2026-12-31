package gallery

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

func TestFaceYearConsensus(t *testing.T) {
	face := datedFace{"A", Face{Emb: []float32{1, 0}}}
	p := &datePhoto{it: &Item{ID: "scan"}, faces: []datedFace{face}}
	idx := dateIndex{people: map[string][]*datePhoto{"A": {p}}}
	add := func(id string, year, day int) {
		q := &datePhoto{it: &Item{ID: id, Taken: time.Date(year, 4, day, 14, 0, 0, 0, time.UTC).Unix()}, faces: p.faces}
		idx.people["A"] = append(idx.people["A"], q)
	}
	for i := range 10 {
		add(fmt.Sprint(i), 2004, 5)
	}
	add("b", 2004, 6)
	if h := idx.faceYear(p); h.Year != 0 {
		t.Fatal("a burst gave a year", h)
	}
	add("c", 2004, 7)
	if h := idx.faceYear(p); h.Year != 2004 || len(h.Refs) != 3 || h.Taken != 0 {
		t.Fatal(h)
	}
	add("d", 2006, 1)
	if h := idx.faceYear(p); h.Year != 0 {
		t.Fatal("split vote", h)
	}
	add("e", 2004, 8)
	if h := idx.faceYear(p); h.Year != 2004 || len(h.Refs) != 4 {
		t.Fatal("four supporting days", h)
	}
}

func TestManualDateChecks(t *testing.T) {
	l, _ := testLib(t, "print/IMG_0005.jpg", "print/IMG_0004.jpg", "print/IMG_0006.jpg", "older/a.jpg", "older/b.jpg", "older/c.jpg")
	scan := byRel(l, "print/IMG_0005.jpg")
	scan.TakenSrc, scan.Taken = "edit", parseStamp("2023-08-03").Time
	scan.MetaTaken = scan.Taken - 86400
	l.setOCR(scan, &OCRInfo{Text: "14.05.1997"})
	for i, it := range l.Items() {
		if it != scan {
			it.TakenSrc, it.Model = "exif", "Camera"
			it.Taken = time.Date(1997, 5, i+1, 14, 0, 0, 0, time.UTC).Unix()
			if it.Album == "print" {
				it.Taken = parseStamp("1997-05-14 15:10").Time
			}
			it.MetaTaken = it.Taken
		}
		it.Faces = []Face{{Emb: []float32{1, 0}}}
		l.people.labels[FaceRef{it.ID, 0}.key()] = "A"
	}
	l.CleanupKeep(CleanDates, []string{scan.ID}, false)
	if list, _ := l.CleanupList(CleanDates); len(list) > 0 {
		t.Fatal("trusted or dismissed scan in automatic list", list)
	}
	hints, enabled := l.DateChecks(scan)
	if enabled {
		t.Fatal("vision enabled")
	}
	for _, source := range []string{"stamp", "near", "faces", "exif"} {
		if !slices.ContainsFunc(hints, func(h DateHint) bool { return h.Source == source }) {
			t.Errorf("%s missing from %+v", source, hints)
		}
	}
	if last := hints[len(hints)-1]; last.Source != "mtime" || !last.Clock || last.Taken != fileWall(scan) {
		t.Fatal("missing file timestamp after capture evidence", hints)
	}
	if scan.TakenSrc != "edit" || scan.Taken != parseStamp("2023-08-03").Time || !l.kept(CleanDates, scan) {
		t.Fatal("manual check mutated library")
	}
	l.people.labels[FaceRef{scan.ID, 0}.key()] = labelNoFace
	if len(l.dateIndex(l.Items()).photo(l, scan).faces) > 0 {
		t.Fatal("rejected face used in date estimate")
	}
}

func TestDateSceneAndSequence(t *testing.T) {
	const dir = "2019/06 Juni Hille/"
	l, _ := testLib(t, dir+"IMG_0021.jpg", dir+"IMG_0001.jpg", dir+"IMG_0041.jpg")
	a, b, c := byRel(l, dir+"IMG_0001.jpg"), byRel(l, dir+"IMG_0021.jpg"), byRel(l, dir+"IMG_0041.jpg")
	for i, it := range []*Item{a, c} {
		it.Model, it.TakenSrc = "C", "exif"
		it.Taken = parseStamp("2019-06-07 14:15").Time + int64(i*600)
		it.MetaTaken = it.Taken
	}
	b.MTime = time.Date(2019, 6, 7, 14, 16, 0, 0, time.Local).Unix()
	check := func(want ...string) {
		t.Helper()
		list, err := l.CleanupList(CleanDates)
		if err != nil || len(want) == 0 && len(list) != 0 || len(want) > 0 && (len(list) != 1 || len(list[0].Hints) != len(want)) {
			t.Fatalf("expected %v, got %+v, %v", want, list, err)
		}
		for i, s := range want {
			h := list[0].Hints[i]
			if h.Source != s || h.Clock || len(h.Refs) == 0 {
				t.Fatalf("expected %s, got %+v", s, h)
			}
		}
	}
	check("sequence")
	for _, it := range []*Item{a, b} {
		l.dupe.sigs[l.favKey(it)] = &dupeSig{Key: it.Key(), Var: 5}
	}
	check("sequence") // nearly blank frames
	for _, it := range []*Item{a, b} {
		l.dupe.sigs[l.favKey(it)].Var = 30
	}
	check("frame", "sequence")
	if b.TakenSrc != "folder" {
		t.Fatal("estimate applied automatically")
	}
	// A later copy must neither veto the match nor lend it a clock.
	b.MTime += 86400
	check("frame", "sequence")
	b.MTime = 0
	check("frame", "sequence")
	l.dupe.sigs[l.favKey(b)].Key = "stale"
	check("sequence")
	if _, err := l.CleanupKeep(CleanDates, []string{b.ID}, false); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestDateComparisonPhotos(t *testing.T) {
	l, _ := testLib(t, "scan.jpg", "a.jpg", "other/b.jpg", "c.jpg", "export.jpg")
	target := byRel(l, "scan.jpg")
	for i, it := range l.Items() {
		it.Taken = parseStamp("2011-06-07 14:15").Time + int64(i)*86400
		it.TakenSrc, it.MetaTaken = "exif", it.Taken
		if it.Rel == "export.jpg" {
			it.TakenSrc = "mtime"
		}
		l.dupe.sigs[l.favKey(it)] = &dupeSig{Key: it.Key(), Var: 30}
		it.Faces = []Face{{Emb: []float32{1, 0}}}
		l.people.labels[FaceRef{it.ID, 0}.key()] = "A"
	}
	hints, _ := l.DateChecks(target)
	for _, src := range []string{"frame", "faces"} {
		i := slices.IndexFunc(hints, func(h DateHint) bool { return h.Source == src })
		if i < 0 || len(hints[i].Photos) != 3 {
			t.Fatalf("missing %s comparisons: %+v", src, hints)
		}
		if src == "frame" && hints[i].Photos[0].ID != hints[i].Refs[0] {
			t.Fatal("first photo must be the one checked by AI")
		}
		seen := map[string]bool{}
		for _, ref := range hints[i].Photos {
			it := l.Get(ref.ID)
			if it == nil || it == target || it.TakenSrc != "exif" || it.Taken != ref.Taken || seen[ref.ID] {
				t.Fatal("invalid comparison", ref)
			}
			seen[ref.ID] = true
		}
	}
	l.people.labels[FaceRef{byRel(l, "a.jpg").ID, 0}.key()] = labelNoFace
	hints, _ = l.DateChecks(target)
	if !slices.ContainsFunc(hints, func(h DateHint) bool { return h.Source == "matches" && h.Year == 0 && len(h.Photos) == 2 }) {
		t.Fatal("expected matches without a year after rejecting a face", hints)
	}
}

func TestDateReferenceSources(t *testing.T) {
	l, _ := testLib(t, "original.jpg", "image-20220709-180428.jpg", "copy.jpg", "camera.jpg", "corrected.jpg")
	target := byRel(l, "original.jpg")
	for _, it := range l.Items() {
		it.Faces = []Face{{Emb: []float32{1, 0}}}
		l.people.labels[FaceRef{it.ID, 0}.key()] = "A"
		it.Taken = parseStamp("2022-07-09 18:04").Time
		it.TakenSrc = "mtime"
		switch it.Rel {
		case "image-20220709-180428.jpg":
			it.TakenSrc = "name"
		case "camera.jpg":
			it.TakenSrc, it.MetaTaken = "exif", it.Taken
		case "corrected.jpg":
			it.TakenSrc = "edit"
		}
	}
	idx := l.dateIndex(l.Items())
	if len(idx.people["A"]) != 2 || len(idx.folders[l.opt.Roots[0].Name]) != 2 {
		t.Fatal("unexpected face or scene references")
	}
	for _, ref := range idx.people["A"] {
		if ref.it.TakenSrc != "edit" && ref.it.TakenSrc != "exif" {
			t.Fatal("file date used as reference", ref.it.TakenSrc)
		}
	}
	// The folder has no date. A later modification cannot narrow the search to that month.
	target.Taken = parseStamp("2025-03-19").Time
	for _, it := range l.Items() {
		l.dupe.sigs[l.favKey(it)] = &dupeSig{Key: it.Key(), Var: 30}
	}
	list, _ := l.CleanupList(CleanDates)
	for _, c := range list {
		if c.ID == target.ID && c.Hints[0].Source == "frame" && !c.Hints[0].Clock && c.Taken == parseStamp("2022-07-09 18:04").Time {
			return
		}
	}
	t.Fatal("modification year filtered out valid match", list)
}

func TestDateFileFallback(t *testing.T) {
	l, _ := testLib(t, "photo.jpg")
	it := l.Items()[0]
	it.TakenSrc = "mtime"
	h, _ := l.DateChecks(it)
	if len(h) != 1 || h[0].Source != "mtime" || h[0].Taken != fileWall(it) {
		t.Fatalf("missing fallback: %+v", h)
	}
	l.clean.stamps[l.favKey(it)] = stampResult{Review: &dateReview{Key: l.reviewKey(it, nil),
		DateReading: DateReading{Hints: []DateHint{{Source: "stamp", Taken: parseStamp("2011-06-17").Time}}}}}
	h, _ = l.DateChecks(it)
	if len(h) != 2 || h[0].Source != "stamp" || h[1].Source != "mtime" {
		t.Fatalf("expected file date after cached stamp: %+v", h)
	}
}

func TestFileDateWithFolderMonth(t *testing.T) {
	l, _ := testLib(t, "2023/10 Oktober/scan.jpg")
	it := l.Items()[0]
	it.TakenSrc = "folder"
	it.MTime = time.Date(2023, 10, 3, 10, 1, 9, 0, time.Local).Unix()
	h, _ := l.DateChecks(it)
	want := time.Date(2023, 10, 3, 10, 1, 9, 0, time.UTC).Unix()
	if len(h) != 2 || h[0].Source != "folder" || h[0].Month != 10 ||
		h[1].Source != "mtime" || !h[1].Clock || h[1].Taken != want {
		t.Fatalf("expected folder month and exact local modification time: %+v", h)
	}
	if list, err := l.CleanupList(CleanDates); err != nil || len(list) != 0 {
		t.Fatalf("file date alone triggered a review: %v, %v", list, err)
	}
	it.MTime = 0
	if h, _ := l.DateChecks(it); len(h) != 1 || h[0].Source != "folder" {
		t.Fatalf("unexpected fallback without modification time: %+v", h)
	}
}

func TestManualDateVision(t *testing.T) {
	l, _ := testLib(t, "scan.jpg", "ref.jpg")
	a, b := l.Items()[0], l.Items()[1]
	a.TakenSrc = "edit"
	answer := `{"stamp":"14/05/1997","period":"morning","event":"yes"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(answer)+`}}]}`)
	}))
	defer srv.Close()
	l.stampJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "test"})
	res := l.ReadDate(t.Context(), a, b)
	if res.Partial || res.Event != "yes" || len(res.Hints) != 2 || res.Hints[0].Taken != parseStamp("14/05/1997").Time || res.Hints[1].Period != "morning" || res.Hints[1].Taken != 0 {
		t.Fatal(res)
	}
	if l.stampOf(a).Time != 0 || a.TakenSrc != "edit" {
		t.Fatal("manual suggestions persisted")
	}
	answer = `{"stamp":"31/02/2000","period":"23:59","event":"yes"}`
	if res = l.ReadDate(t.Context(), a, nil); len(res.Hints) != 0 || res.Event != "" {
		t.Fatal(res)
	}
}

func TestNightlyDateReview(t *testing.T) {
	l, _ := testLib(t, "open.jpg", "done.jpg", "other.jpg", "edit.jpg", "sequence.jpg")
	open, done, seq := byRel(l, "open.jpg"), byRel(l, "done.jpg"), byRel(l, "sequence.jpg")
	original := parseStamp("2011-06-17").Time
	for _, it := range l.Items() {
		s := stampResult{Key: it.Key(), Time: original}
		if it == seq || it.Rel == "other.jpg" {
			s.Time = 0
		}
		l.clean.stamps[l.favKey(it)] = s
	}
	byRel(l, "edit.jpg").TakenSrc = "edit"
	if _, err := l.CleanupKeep(CleanDates, []string{done.ID}, false); err != nil {
		t.Fatal(err)
	}
	seq.TakenSrc, seq.Taken = SrcNumber, original
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"period\":\"morning\",\"stamp\":\"2011-06-18\"}"}}]}`)
	}))
	defer srv.Close()
	l.stampJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "vision"})
	run := func() {
		t.Helper()
		if err := l.jobPass(t.Context(), &l.stampJob, l.stampTask()); err != nil {
			t.Fatal(err)
		}
		if err := l.saveCleanup(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if calls.Load() != 2 {
		t.Fatalf("want only pending stamp and number photos, got %d calls", calls.Load())
	}
	l.loadCleanup()
	run()
	if calls.Load() != 2 {
		t.Fatalf("repeated %d calls after reload", calls.Load())
	}
	list, _ := l.CleanupList(CleanDates)
	if len(list) != 2 {
		t.Fatalf("not just pending: %+v", list)
	}
	for _, c := range list {
		if c.Taken != original || len(c.Hints) != 3 || c.Hints[1].Taken != original+86400 || c.Hints[2].Period != "morning" {
			t.Fatalf("changed default or missing alternatives: %+v", c)
		}
	}
	hints, _ := l.DateChecks(open)
	if !slices.ContainsFunc(hints, func(h DateHint) bool { return h.Period == "morning" }) {
		t.Fatal("missing cached time in editor", hints)
	}
	if s := l.stampOf(open); s.Time != original || s.Review == nil || s.Review.Failed != 0 {
		t.Fatal("original stamp lost", s)
	}
	l.opt.AI.Model = "replacement"
	task := l.stampTask()
	task.prepare(&task)
	if _, err := l.CleanupKeep(CleanDates, []string{open.ID}, false); err != nil {
		t.Fatal(err)
	}
	if err := task.one(t.Context(), open); err != nil || calls.Load() != 2 {
		t.Fatal("sent a dismissed photo", err)
	}
}

func TestNightlyDateReviewDismissedDuringRequest(t *testing.T) {
	l, _ := testLib(t, "print.jpg")
	it := l.Items()[0]
	l.clean.stamps[l.favKey(it)] = stampResult{Key: it.Key(), Time: parseStamp("2011-06-17").Time}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := l.CleanupKeep(CleanDates, []string{it.ID}, false); err != nil {
			t.Error(err)
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"{}"}}]}`)
	}))
	defer srv.Close()
	l.stampJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "vision"})
	if err := l.jobPass(t.Context(), &l.stampJob, l.stampTask()); err != nil {
		t.Fatal(err)
	}
	if !l.kept(CleanDates, it) || l.stampOf(it).Review != nil {
		t.Fatal("published result after dismissal")
	}
	if s := l.Status(); s.DateDone != 0 || s.DateTodo != 0 {
		t.Fatal("dismissed item remains in progress", s.DateDone, s.DateTodo)
	}
}

func TestDateProgress(t *testing.T) {
	l, _ := testLib(t, "open.jpg", "cached.jpg", "failed.jpg", "strip-only.jpg")
	if l.Status().DateOn {
		t.Fatal("disabled estimator shown")
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"{}"}}]}`)
	}))
	defer srv.Close()
	l.stampJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "vision"})
	l.stampJob.todo.Store(999)
	l.stampJob.done.Store(998)
	for _, it := range l.Items() {
		s := stampResult{Key: it.Key(), Time: parseStamp("2011-06-17").Time}
		switch it.Rel {
		case "cached.jpg":
			s.Review = &dateReview{Key: l.reviewKey(it, nil)}
		case "failed.jpg":
			s.Review = &dateReview{Key: l.reviewKey(it, nil), Failed: time.Now().Unix()}
		case "strip-only.jpg":
			s.Time = 0
		}
		l.clean.stamps[l.favKey(it)] = s
	}
	check := func(done, total, fail int64) {
		t.Helper()
		s := l.Status()
		if !s.DateOn || !s.DateReady || s.DateDone != done || s.DateTodo != total || s.DateFail != fail {
			t.Fatalf("got %d/%d (%d failed), want %d/%d (%d failed)", s.DateDone, s.DateTodo, s.DateFail, done, total, fail)
		}
	}
	task := l.stampTask()
	task.prepare(&task)
	check(2, 3, 1)
	if calls.Load() != 0 {
		t.Fatal("counting sent a photo")
	}
	l.stampJob.err.Store("busy")
	l.stampJob.paused.Store(time.Now().Add(time.Minute).Unix())
	if s := l.Status(); s.DateError != "busy" || s.DatePaused == 0 {
		t.Fatal("missing service pause")
	}
	if err := task.one(t.Context(), byRel(l, "open.jpg")); err != nil {
		t.Fatal(err)
	}
	check(3, 3, 1)
	if s := l.Status(); s.DateError != "" || s.DatePaused != 0 {
		t.Fatal("stamp worker error shown on finished review")
	}
	task = l.stampTask()
	task.prepare(&task)
	check(3, 3, 1)
	if calls.Load() != 1 {
		t.Fatal("inconclusive check repeated")
	}
}

func TestDateWindow(t *testing.T) {
	for _, allowed := range []string{schedule.JobAI, schedule.JobDates} {
		t.Run(allowed, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.WriteString(w, `{"choices":[{"message":{"content":"{}"}}]}`)
			}))
			defer srv.Close()
			root := t.TempDir()
			writeTestJPEG(t, filepath.Join(root, "print.jpg"), 40, 30)
			now := time.Now()
			win := schedule.Window{
				Rules: []schedule.Rule{{Days: 127, From: 0, To: 1, Jobs: []string{schedule.JobOCR}}},
				Extra: []schedule.Span{{From: now.Add(-time.Hour), To: now.Add(time.Hour), Jobs: []string{allowed}}},
			}
			l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1,
				Window: win, AI: AIOptions{URL: srv.URL, Model: "vision"}})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if err := l.Scan(ctx); err != nil {
				t.Fatal(err)
			}
			it := l.Items()[0]
			l.clean.stamps[l.favKey(it)] = stampResult{Key: it.Key(), Time: parseStamp("2011-06-17").Time}
			l.bg.Add(1)
			go l.stampLoop(ctx)
			l.stampJob.kick()
			want := int64(0)
			if allowed == schedule.JobDates {
				want = 1
			}
			deadline := time.Now().Add(4 * time.Second)
			for {
				s := l.Status()
				_, waiting := s.WindowWait[schedule.JobDates]
				if s.DateReady && s.DateDone >= want {
					if s.DateTodo != 1 || s.DateDone != want || waiting != (want == 0) || l.window(l.stampJob.kind).Open(now) != (want == 1) || int64(calls.Load()) != want || s.DateFail != 0 {
						t.Fatalf("allowed %s: %d/%d, failed %d, waiting %v, calls %d", allowed, s.DateDone, s.DateTodo, s.DateFail, waiting, calls.Load())
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("date worker did not report progress")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func TestNeighborDatePhotos(t *testing.T) {
	const dir = "2019/05 Mai Hille/"
	l, _ := testLib(t, dir+"IMG_0580.jpg", dir+"IMG_0581.jpg", dir+"IMG_0582.jpg", dir+"IMG_0581.png")
	a, target, b := byRel(l, dir+"IMG_0580.jpg"), byRel(l, dir+"IMG_0581.jpg"), byRel(l, dir+"IMG_0582.jpg")
	a.Taken = parseStamp("2019-05-09 19:45").Time
	a.TakenSrc, a.MetaTaken = "exif", a.Taken
	b.TakenSrc, b.Taken = "edit", a.Taken+788
	target.dateBase, target.dateBaseSrc = a.Taken-86400, "folder"
	target.Taken, target.TakenSrc = target.dateBase, "folder"
	l.datesFromNumbers(l.Items())
	check := func(hints []DateHint, taken int64, want ...DateReference) {
		t.Helper()
		i := slices.IndexFunc(hints, func(h DateHint) bool { return h.Source == "near" })
		if i < 0 || !hints[i].Clock || hints[i].Taken != taken || !slices.Equal(hints[i].Photos, want) {
			t.Fatalf("want neighbors %v for %d, got %+v", want, taken, hints)
		}
	}
	wizard := func() []DateHint {
		t.Helper()
		list, err := l.CleanupList(CleanDates)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.ID == target.ID {
				return c.Hints
			}
		}
		t.Fatal("missing date review")
		return nil
	}
	left, right := DateReference{a.ID, a.Taken}, DateReference{b.ID, b.Taken}
	estimate := a.Taken + 394
	check(wizard(), estimate, left, right)
	hints, _ := l.DateChecks(target)
	check(hints, estimate, left, right)

	// A stale estimate must not be illustrated by a different calculation.
	b.TakenSrc = "mtime"
	check(wizard(), estimate)
	l.datesFromNumbers(l.Items())
	check(wizard(), a.Taken, left)
	hints, _ = l.DateChecks(target)
	check(hints, a.Taken, left)

	// A same-number copy takes precedence over the preceding photo.
	copy := byRel(l, dir+"IMG_0581.png")
	copy.Taken, copy.TakenSrc = right.Taken, "edit"
	l.datesFromNumbers(l.Items())
	check(wizard(), copy.Taken, DateReference{copy.ID, copy.Taken})
}
