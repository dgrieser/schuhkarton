package gallery

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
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
	for _, source := range []string{"stamp", "near", "faces", "exif", "mtime"} {
		if !slices.ContainsFunc(hints, func(h DateHint) bool { return h.Source == source }) {
			t.Errorf("%s missing from %+v", source, hints)
		}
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
			if h.Source != s || h.Clock != (s == "frame") || len(h.Refs) == 0 {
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
	b.MTime += 86400
	check()
	b.MTime -= 86400
	l.dupe.sigs[l.favKey(b)].Key = "stale"
	check("sequence")
	if _, err := l.CleanupKeep(CleanDates, []string{b.ID}, false); err != nil {
		t.Fatal(err)
	}
	check()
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
}
