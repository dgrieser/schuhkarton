package gallery

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestEventEditsAndNewImports(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg")
	items := l.Items()
	for i, it := range items {
		it.Taken = 1600000000 - int64(i)*300
		it.TakenSrc = "exif"
		it.Place = "Dresden"
	}
	items[3].Kind = Video
	items[4].Taken -= 100000
	items[5].Taken -= 200000
	rebuild := func() eventRecord {
		f, err := l.groupEvents(context.Background(), l.events.file)
		if err != nil || len(f.Groups) != 1 {
			t.Fatalf("events %+v %v", f, err)
		}
		if err = l.publishEvents(f); err != nil {
			t.Fatal(err)
		}
		return f.Groups[0]
	}
	g := rebuild()
	if len(g.Items) != 4 {
		t.Fatal(g)
	}
	title := "Unser Ausflug"
	if err := l.EditEvent(g.ID, EventEdit{Title: &title, Add: []string{items[5].ID}, Remove: []string{items[1].ID}}); err != nil {
		t.Fatal(err)
	}
	l.loadEvents()
	if links := l.EventLinks(items[5].ID); len(links) != 1 || links[0].ID != g.ID || links[0].Title != title || len(l.EventLinks(items[1].ID)) != 0 {
		t.Fatalf("viewer links after edit and reload: %+v", links)
	}
	items[4].Taken += 100000
	after := rebuild()
	if g.ID != after.ID || after.Title != title || len(after.Items) != 5 || slices.Contains(after.Items, items[1].ID) || !slices.Contains(after.Items, items[4].ID) || !slices.Contains(after.Items, items[5].ID) {
		t.Fatal(after)
	}
	if len(l.EventLinks(items[4].ID)) != 1 {
		t.Fatal("no viewer link for late import")
	}
	if err := l.EditEvent(g.ID, EventEdit{Delete: true}); err != nil {
		t.Fatal(err)
	}
	if len(l.EventLinks(items[4].ID)) != 0 {
		t.Fatal("viewer link after deletion")
	}
	l.loadEvents()
	f, err := l.groupEvents(context.Background(), l.events.file)
	if err != nil || len(f.Groups) != 0 || len(l.Items()) != 6 {
		t.Fatalf("deleted event came back or files lost: %+v", f)
	}
}

func TestMergeEvents(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg", "h.jpg", "i.jpg")
	var ids []string
	items := l.Items()
	for i, it := range items {
		it.Taken, it.TakenSrc = 1600000000-int64(i)*120, "exif"
		ids = append(ids, it.ID)
	}
	items[2].Kind = Video
	items[8].Taken -= 100000
	old := eventFile{Groups: []eventRecord{
		{Event: Event{"first", "First", ids[:2]}, Removed: []string{ids[2], ids[6]}},
		{Event: Event{"second", "Second", ids[1:4]}, Added: ids[1:2]},
		{Event: Event{"third", "Third", []string{ids[4], ids[5], ids[8]}}, Added: ids[8:]},
		{Event: Event{"other", "Other", ids[8:]}, Custom: true},
	}, Cuts: flags([]string{ids[2], ids[4]})}
	if err := l.publishEvents(old); err != nil {
		t.Fatal(err)
	}
	rev := l.events.revision
	for _, bad := range [][]string{{"first"}, {"first", "first"}, {"first", "missing"}} {
		if _, err := l.MergeEvents(bad, "Title"); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	selected := []string{"third", "first", "second"}
	if _, err := l.MergeEvents(selected, "  "); err == nil || rev != l.events.revision {
		t.Fatal("invalid merge accepted or published")
	}
	got, err := l.MergeEvents(selected, "  Unser  Kongress ")
	want := append(slices.Clone(ids[:6]), ids[8])
	if err != nil || got.ID != "third" || got.Title != "Unser Kongress" || !slices.Equal(got.Items, want) {
		t.Fatalf("merged %+v, %v", got, err)
	}
	l.loadEvents()
	if links := l.EventLinks(ids[2]); len(links) != 1 || links[0].ID != got.ID || len(l.EventLinks(ids[8])) != 2 {
		t.Fatalf("viewer links after merge: %v", links)
	}
	// A later import joins the merged event even with old model cuts.
	f, err := l.groupEvents(context.Background(), l.events.file)
	if err != nil || len(f.Groups) != 2 || f.Groups[1].ID != "other" {
		t.Fatalf("regrouped %+v, %v", f, err)
	}
	g := f.Groups[0]
	if !g.Custom || g.Title != got.Title || !slices.Equal(g.Added, ids[8:]) || !slices.Equal(g.Removed, ids[6:7]) ||
		!slices.Equal(g.Items, slices.Insert(want, 6, ids[7])) {
		t.Fatalf("lost membership or overrides: %+v", g)
	}
}

func TestEventBoundaries(t *testing.T) {
	a := eventPoint{place: "Zoo", at: 8000, words: []string{"elefant"}}
	b := eventPoint{place: "Zoo", at: 300}
	if belongs([]eventPoint{a}, b) {
		t.Fatal("place alone bridged a long gap")
	}
	b.words = []string{"elefant"}
	if !belongs([]eventPoint{a}, b) {
		t.Fatal("matching place and context")
	}
	b.words = nil
	a.people = []string{"a"}
	b.people = []string{"a"}
	if !belongs([]eventPoint{a}, b) {
		t.Fatal("matching faces and place")
	}
	b.place = "Bahn"
	if belongs([]eventPoint{a}, b) {
		t.Fatal("different places")
	}
}

func TestEventModelSplit(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg")
	var ids []string
	for i, it := range l.Items() {
		it.Taken = 1600000000 - int64(i)*700
		ids = append(ids, it.ID)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(`{"title":"Test","split":3}`)+`}}]}`)
	}))
	defer srv.Close()
	l.aiJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "test"})
	_, cut, err := l.reviewEvent(t.Context(), eventRecord{Event: Event{Items: ids}})
	if err != nil || cut != ids[3] {
		t.Fatal(cut, err)
	}
}

func TestStampReview(t *testing.T) {
	for raw, want := range map[string]string{"22/08/2010": "2010-08-22 12:00", "07/04/2008": "2008-04-07 12:00", "2012/02/08 15:46": "2012-02-08 15:46"} {
		s := parseStamp(raw)
		if got := time.Unix(s.Time, 0).UTC().Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: %s", raw, got)
		}
	}
	for _, raw := range []string{"31/02/2000", "1/1/99", "09/09/2099", "Invoice 2001-02-03", "2019-01-01 27:00"} {
		if parseStamp(raw).Time != 0 {
			t.Errorf("accepted %q", raw)
		}
	}
	l, _ := testLib(t, "a.jpg")
	it := l.Items()[0]
	it.TakenSrc = "folder"
	l.setOCR(it, &OCRInfo{Text: "22/08/2010"})
	list, _ := l.CleanupList(CleanDates)
	if len(list) != 1 || list[0].Taken != parseStamp("22/08/2010").Time || list[0].Clock {
		t.Fatal(list)
	}
	it.TakenSrc = "exif"
	it.MetaTaken = it.Taken
	if stampEligible(it) {
		t.Fatal("trusted camera date")
	}
	it.TakenSrc = "edit"
	it.MetaTaken = 0
	if stampEligible(it) {
		t.Fatal("overrode a manual edit")
	}
}

func TestStampDirections(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for i := range 10 {
		for x := 0; x < 4; x++ {
			for y := 0; y < 9; y++ {
				img.SetRGBA(5+i*8+x, 100+y, color.RGBA{255, 185, 40, 255})
			}
		}
	}
	for _, src := range []image.Image{img, turnCW(img)} {
		crops := stampCrops(src, stampRegions(src)...)
		if len(crops) != 2 || crops[0].Bounds().Dx() < crops[0].Bounds().Dy() {
			t.Fatal("expected upright and reversed images")
		}
	}
}

func TestPortraitChoice(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg")
	for _, it := range l.Items() {
		it.Faces = []Face{{Emb: []float32{1, 0}, W: .2, H: .2, Score: .95}}
		it.FacesDone = true
		l.people.labels[FaceRef{it.ID, 0}.key()] = "Sam"
	}
	l.recluster()
	p := l.People()[0]
	auto := p.Cover
	other := p.refs[0]
	if other == auto {
		other = p.refs[1]
	}
	if l.SetPortrait(p.ID, &FaceRef{Item: other.Item, Idx: 9}) == nil {
		t.Fatal("accepted foreign face")
	}
	if err := l.SetPortrait(p.ID, &other); err != nil {
		t.Fatal(err)
	}
	l.recluster()
	if l.Person(p.ID).Cover != other || p.Cover != auto {
		t.Fatal("choice lost or old snapshot mutated")
	}
	if err := l.SetPortrait(p.ID, nil); err != nil || l.Person(p.ID).Cover != auto {
		t.Fatal("reset failed", err)
	}
}

func TestPlausibleStamp(t *testing.T) {
	for _, bad := range []string{"2021-02-29", "2007-04-31", "2012/00/08", "2012/02/00", "2012/02/08 15:60", "2012/02/08 24:00", "2012/02/08 00:01:99", "2008/04.07", "2O12/02/08", "1899-03-04", time.Now().AddDate(0, 0, 1).Format("2006/01/02")} {
		if parseStamp(bad).Time != 0 {
			t.Errorf("accepted %q", bad)
		}
	}
	a, b := parseStamp("22/08/2010"), parseStamp("2012/02/0815:46")
	if b.Time == 0 || !b.Clock || parseStamp("29.02.2020").Time == 0 {
		t.Fatal("valid stamp missed")
	}
	it := &Item{TakenSrc: "folder", Taken: b.Time}
	if s := chooseStamp(it, a, b); s.Time != b.Time || s.Alternative != a.Time || s.Agreed {
		t.Fatalf("expected folder tiebreaker %+v", s)
	}
	if s := chooseStamp(it, parseStamp("08.02.2012"), b); !s.Agreed || s.Time != b.Time || !s.Clock {
		t.Fatal(s)
	}
}

// Exercise the same thumbnail -> vision -> independent cropped OCR -> wizard
// path with synthetic shapes and a local fake provider.
func TestStampTwoReadings(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	it := l.Items()[0]
	it.TakenSrc = "mtime"
	img := image.NewRGBA(image.Rect(0, 0, 480, 320))
	for i := range 10 {
		for x := 0; x < 6; x++ {
			for y := 0; y < 14; y++ {
				img.SetRGBA(312+i*13+x, 278+y, color.RGBA{255, 205, 20, 255})
			}
		}
	}
	path := l.CachePath(it, VarSmall)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJPEG(path, img, 96); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		answer := `{"stamp":"22/08/2010","crop":1}`
		if body.Model == "GLM-OCR" {
			answer = "22/08/2011"
		}
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(answer)+`}}]}`)
	}))
	defer srv.Close()
	l.stampJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "vision"})
	l.ocrJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "GLM-OCR"})
	if err := l.readStamp(t.Context(), it); err != nil {
		t.Fatal(err)
	}
	list, _ := l.CleanupList(CleanDates)
	if len(list) != 1 || list[0].Taken != parseStamp("22/08/2010").Time || list[0].Alternative != parseStamp("22/08/2011").Time {
		t.Fatalf("suggestions: %+v", list)
	}
	if it.TakenSrc != "mtime" {
		t.Fatal("suggestion changed date before approval")
	}
}

func TestEventSignals(t *testing.T) {
	a := eventPoint{at: 10000, place: "A", words: []string{"zirkus"}, item: &Item{GPS: true, Lat: 52, Lon: 9}}
	b := eventPoint{at: 2000, place: "A", item: &Item{GPS: true, Lat: 52, Lon: 9}}
	c := eventPoint{at: 1900, place: "A", words: []string{"zirkus"}}
	if !belongs([]eventPoint{a}, b, c) {
		t.Fatal("missed context across a short run of shots")
	}
	c.at = 500
	if belongs([]eventPoint{a}, b, c) {
		t.Fatal("context beyond the nearby shots")
	}
	b.at = 9000
	b.item.Lat = 52.1
	if belongs([]eventPoint{a}, b) {
		t.Fatal("same town hid a 10 km jump")
	}
	b.item.Lat = 52.0005
	b.place = "B"
	if !belongs([]eventPoint{a}, b) {
		t.Fatal("nearby GPS positions straddling a place boundary")
	}
}

func TestEventDatePrecisionAndFrequency(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg", "h.jpg", "i.jpg")
	for _, it := range l.Items() {
		it.Taken = time.Date(2020, 1, 1, 12, 0, 0, 0, time.UTC).Unix()
		it.TakenSrc = "name"
		it.Place = "Dresden"
		it.Desc = "Familienfotos Familienfotos"
	}
	f, err := l.groupEvents(t.Context(), eventFile{})
	if err != nil || len(f.Groups) != 0 {
		t.Fatalf("file date alone and generic description grouped a whole day: %+v %v", f, err)
	}
	for _, it := range l.Items()[:3] {
		l.setAI(it, &AIInfo{TagsDe: []string{"Zoo", "Zoo"}})
	}
	points, err := l.eventTimeline(t.Context(), nil)
	if err != nil || !points[0].approx || !slices.Equal(points[0].words, []string{"zoo"}) || len(points[0].topics) != 1 {
		t.Fatalf("signals %+v %v", points[0], err)
	}
	if got := eventTitle(points[:3], "Dresden"); got != "Im Zoo · Dresden · 01.01.2020" {
		t.Fatal(got)
	}
	if got := eventTitle(points[2:5], "Dresden"); got != "Dresden · 01.01.2020" {
		t.Fatal("one tag should not name the event", got)
	}
}

func TestEventSplitKeepsLargestAndDropsStaleTitle(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg", "h.jpg")
	var ids []string
	for i, it := range l.Items() {
		it.Taken = time.Date(2020, 1, 2, 16, 0, 0, 0, time.UTC).Unix() - int64(i*100)
		it.TakenSrc = "exif"
		it.Place = "Dresden"
		ids = append(ids, it.ID)
	}
	old := eventFile{Groups: []eventRecord{{Event: Event{ID: "link", Title: "stale", Items: ids}, Reviewed: "8-model"}}, Cuts: flags([]string{ids[1], ids[4]})}
	f, err := l.groupEvents(t.Context(), old)
	if err != nil || len(f.Groups) != 2 || f.Groups[1].ID != "link" || f.Groups[1].Reviewed != "" || f.Groups[1].Title == "stale" || f.Groups[0].Title == f.Groups[1].Title {
		t.Fatalf("split %+v %v", f, err)
	}
	f.Groups[1].Reviewed = "4-model"
	f.Groups[1].Title = "old"
	f.Groups[1].Items[0] = "different"
	again, err := l.groupEvents(t.Context(), f)
	if err != nil || again.Groups[1].Reviewed != "" || again.Groups[1].Title == "old" {
		t.Fatal("same-size replacement kept a stale review")
	}
}

func TestEventSampledSplit(t *testing.T) {
	var files []string
	for i := range 19 {
		files = append(files, string(rune('a'+i))+".jpg")
	}
	l, _ := testLib(t, files...)
	var ids []string
	for i, it := range l.Items() {
		it.Taken = 1600000000 - int64(i*30)
		if i >= 9 {
			it.Taken -= 3600
		}
		it.TakenSrc = "exif"
		ids = append(ids, it.ID)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(`{"title":"","split":10}`)+`}}]}`)
	}))
	defer srv.Close()
	l.aiJob.client = newAIClient(AIOptions{URL: srv.URL, Model: "test"})
	_, cut, err := l.reviewEvent(t.Context(), eventRecord{Event: Event{Items: ids}})
	if err != nil || cut != ids[9] {
		t.Fatalf("missed actual break between samples: %s %v", cut, err)
	}
}

func TestMemorySearch(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg")
	items := l.Items()
	items[0].Kind = Video
	a, b, c := items[0].ID, items[1].ID, items[2].ID
	if err := l.publishEvents(eventFile{Groups: []eventRecord{
		{Event: Event{"first", "Am Mühlensee", []string{a, b}}},
		{Event: Event{"second", "Mühlensee", []string{b, c}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if hits := l.Search("muehlensee", "", "de"); len(hits) != 0 {
		t.Fatal("memory titles changed rule matches", hits)
	}
	check := func(q string, n int, ids ...string) {
		t.Helper()
		hits, groups := l.SearchGallery(q, "", "de")
		if len(hits) != n || len(groups) != len(ids) {
			t.Fatalf("%q: hits %+v, memories %+v", q, hits, groups)
		}
		for i, id := range ids {
			if groups[i].Event != id {
				t.Fatal(q, groups)
			}
		}
	}
	check("MÜHLENSEE", 3, "second", "first")
	check("muehlensee am", 2, "first")
	check("typ:video muehlen", 1, "first")
	check("typ:video -muehlen", 0)
	check("typ:video", 1)
	check("ort:muehlen", 0)
	suggestions := l.Suggest("am muehl", "de")
	if len(suggestions) != 1 || suggestions[0].Event != "first" || suggestions[0].Count != 2 || suggestions[0].Cover != a {
		t.Fatal(suggestions)
	}
	same := "Mühlensee"
	if err := l.EditEvent("first", EventEdit{Title: &same}); err != nil {
		t.Fatal(err)
	}
	check("Mühlensee", 3, "first", "second")
	title := "Bootsfahrt"
	if err := l.EditEvent("first", EventEdit{Title: &title}); err != nil {
		t.Fatal(err)
	}
	check("Mühlensee", 2, "second")
	check("Boots", 2, "first")
	if _, err := l.MergeEvents([]string{"second", "first"}, "Segeltörn"); err != nil {
		t.Fatal(err)
	}
	check("Boots", 0)
	check("Mühlensee", 0)
	check("segeltoern", 3, "second")
	if err := l.EditEvent("second", EventEdit{Delete: true}); err != nil {
		t.Fatal(err)
	}
	check("Segeltörn", 0)
	if got := l.Suggest("Segeltörn", "de"); len(got) != 0 {
		t.Fatal(got)
	}
}
