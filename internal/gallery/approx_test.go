package gallery

import (
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/geo"
)

func TestCleanupPlaces(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "x/phone.jpg", "x/cam.jpg", "2019/06 Juni Hille/a.jpg", "2019/06 Juni Hille/b.jpg",
		"2019/06 Juni Hille/c.jpg", "2019/06 Juni Lübbecke/d.jpg")
	base := time.Date(2019, 6, 1, 14, 0, 0, 0, time.UTC).Unix()
	phone, cam := byRel(l, "x/phone.jpg"), byRel(l, "x/cam.jpg")
	a, b, c, d := byRel(l, "2019/06 Juni Hille/a.jpg"), byRel(l, "2019/06 Juni Hille/b.jpg"), byRel(l, "2019/06 Juni Hille/c.jpg"), byRel(l, "2019/06 Juni Lübbecke/d.jpg")
	for i, it := range []*Item{phone, cam, a, b, c, d} {
		it.Taken, it.TakenSrc, it.Make, it.Model = base+int64(i)*600, "exif", "X", "Cam"
	}
	cam.Taken = base + 60
	d.Taken += 24 * 3600    // another day: no photo of the same time
	at(phone, 52.276, 8.67) // Hüllhorst
	at(b, 52.276, 8.67)     // Hüllhorst, the folder says Hille
	at(c, 52.305, 8.62)     // Lübbecke … but c is not imported
	l.geo.ver.Add(1)
	a.Imported, b.Imported, d.Imported = true, true, true
	list, err := l.CleanupList(CleanPlace)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]CleanupItem{}
	for _, x := range list {
		got[x.ID] = x
	}
	if x := got[cam.ID]; x.From != "near" || x.Place != "Hüllhorst" || x.NearID != phone.ID || x.NearDiff != -60 || !x.NearSame {
		t.Errorf("near: %+v", x)
	}
	// imported, the folder's place: a has the place by the positions of the photos of the same time
	// besides it (not its folder's neighbours), b the one of its own position
	if x := got[a.ID]; x.From != "folder" || x.Place != "Hille" || x.Alt != "Hüllhorst" || x.AltFrom != "near" {
		t.Errorf("folder a: %+v", x)
	}
	if x := got[b.ID]; x.From != "folder" || x.Place != "Hille" || x.Alt != "Hüllhorst" || x.AltFrom != "gps" {
		t.Errorf("folder b: %+v", x)
	}
	if x := got[d.ID]; x.From != "folder" || x.Place != "Lübbecke" || x.Alt != "" {
		t.Errorf("folder d: %+v", x)
	}
	if _, ok := got[c.ID]; ok || len(got) != 4 {
		t.Errorf("list: %+v", got)
	}
	// decided: gone, also from the groups of Orte aus GPS
	if _, err := l.CleanupKeep(CleanPlace, []string{cam.ID, d.ID}, false); err != nil {
		t.Fatal(err)
	}
	list, _ = l.CleanupList(CleanPlace)
	if len(list) != 2 {
		t.Errorf("after keep: %+v", list)
	}
	for _, g := range l.GeoGroups() {
		if g.Near {
			t.Errorf("kept near file still grouped: %+v", g)
		}
	}
	// an edit of the place: not the folder's any more
	o := "Bonn"
	l.edits[l.favKey(a)] = &Override{Place: &o}
	l.finishItem(a)
	if a.placeFolder {
		t.Error("edited place counts as the folder's")
	}
}

func TestCleanupDates(t *testing.T) {
	l, _ := testLib(t, "2019/06 Juni Hille/IMG_0101.JPG")
	it := byRel(l, "2019/06 Juni Hille/IMG_0101.JPG")
	if it.TakenSrc != "folder" || it.dateBase == 0 {
		t.Fatalf("setup: %s %d", it.TakenSrc, it.dateBase)
	}
	folder := it.Taken
	num := time.Date(2019, 6, 3, 11, 0, 0, 0, time.UTC).Unix()
	it.Taken, it.TakenSrc = num, SrcNumber
	list, _ := l.CleanupList(CleanDates)
	if len(list) != 1 || list[0].Base != folder || list[0].BaseSrc != "folder" || list[0].Taken != num {
		t.Fatalf("list: %+v", list)
	}
	// the date is wrong: the folder's back, and stays so in finishItem
	if _, err := l.CleanupKeep(CleanDates, []string{it.ID}, false); err != nil {
		t.Fatal(err)
	}
	it = byRel(l, "2019/06 Juni Hille/IMG_0101.JPG")
	if it.TakenSrc != "folder" || it.Taken != folder {
		t.Errorf("kept: %s %v", it.TakenSrc, time.Unix(it.Taken, 0).UTC())
	}
	it.Taken, it.TakenSrc = num, SrcNumber
	l.finishItem(it)
	if it.TakenSrc != "folder" {
		t.Errorf("finishItem kept the number date: %s", it.TakenSrc)
	}
	if list, _ := l.CleanupList(CleanDates); len(list) != 0 {
		t.Errorf("list after keep: %+v", list)
	}
}

// confirmed, then undone: the number's date again, not an edit
func TestConfirmDateUndo(t *testing.T) {
	l, _ := testLib(t, "2019/06 Juni Hille/IMG_0100.JPG", "2019/06 Juni Hille/IMG_0101.JPG", "2019/06 Juni Hille/IMG_0102.JPG")
	a, b, c := byRel(l, "2019/06 Juni Hille/IMG_0100.JPG"), byRel(l, "2019/06 Juni Hille/IMG_0101.JPG"), byRel(l, "2019/06 Juni Hille/IMG_0102.JPG")
	t10, t12 := time.Date(2019, 6, 3, 10, 0, 0, 0, time.UTC).Unix(), time.Date(2019, 6, 3, 12, 0, 0, 0, time.UTC).Unix()
	if _, err := l.EditItems([]string{a.ID}, Edit{Taken: &t10}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.EditItems([]string{c.ID}, Edit{Taken: &t12}); err != nil {
		t.Fatal(err)
	}
	b = byRel(l, "2019/06 Juni Hille/IMG_0101.JPG")
	if b.TakenSrc != SrcNumber || b.Taken != t10+3600 {
		t.Fatalf("number date after the edits: %s %v", b.TakenSrc, time.Unix(b.Taken, 0).UTC())
	}
	tk := b.Taken
	if _, err := l.EditItems([]string{b.ID}, Edit{Taken: &tk, Record: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if b = byRel(l, "2019/06 Juni Hille/IMG_0101.JPG"); b.TakenSrc != "edit" {
		t.Fatalf("confirmed: %s", b.TakenSrc)
	}
	h, _, _ := l.History("", 1, ChEdit, "")
	if len(h) != 1 {
		t.Fatalf("history: %+v", h)
	}
	if _, err := l.UndoChange(h[0].ID, "t"); err != nil {
		t.Fatal(err)
	}
	if b = byRel(l, "2019/06 Juni Hille/IMG_0101.JPG"); b.TakenSrc != SrcNumber || b.Taken != tk {
		t.Fatalf("undone: %s %v", b.TakenSrc, time.Unix(b.Taken, 0).UTC())
	}
	if o := l.override(b); o != nil && o.Taken != nil {
		t.Fatalf("override left: %v", *o.Taken)
	}
}

// Loading an old index must restore the same review data before any scan.
func TestCachedReviewsWithoutScan(t *testing.T) {
	l, _ := testLib(t, "2019/06 Juni Hille/IMG_0101.JPG", "2019/06 Juni Hille/b.jpg", "plain.jpg")
	it := byRel(l, "2019/06 Juni Hille/IMG_0101.JPG")
	folder := it.Taken
	it.Imported = true
	it.Taken, it.TakenSrc = time.Date(2019, 6, 3, 11, 0, 0, 0, time.UTC).Unix(), SrcNumber
	b := byRel(l, "2019/06 Juni Hille/b.jpg")
	b.Imported = true
	plain := byRel(l, "plain.jpg")
	mtime := plain.Taken
	plain.Taken, plain.TakenSrc = it.Taken-60, SrcNumber
	if err := l.saveIndexErr(); err != nil {
		t.Fatal(err)
	}
	// A more recent place edit must still win over the cached folder.
	place := "Bonn"
	l.edits[l.favKey(b)] = &Override{Place: &place}
	l.loadIndex()
	dates, _ := l.CleanupList(CleanDates)
	if len(dates) != 2 || dates[0].Taken != it.Taken || dates[0].Base != folder || dates[0].BaseSrc != "folder" ||
		dates[1].Base != mtime || dates[1].BaseSrc != "mtime" {
		t.Fatalf("cached dates: %+v", dates)
	}
	places, _ := l.CleanupList(CleanPlace)
	if len(places) != 1 || places[0].ID != it.ID || places[0].From != "folder" || places[0].Place != "Hille" || l.Get(b.ID).Place != place {
		t.Fatalf("cached places: %+v", places)
	}
	if _, err := l.CleanupKeep(CleanDates, []string{it.ID}, false); err != nil || l.Get(it.ID).Taken != folder {
		t.Fatalf("reject before first scan: %v, %v", err, l.Get(it.ID).Taken)
	}
}
