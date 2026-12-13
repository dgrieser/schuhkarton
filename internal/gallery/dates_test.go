package gallery

import (
	"testing"
	"time"
)

func TestResetClock(t *testing.T) {
	for _, c := range []struct {
		t    time.Time
		want bool
	}{
		{time.Date(2000, 1, 1, 0, 3, 0, 0, time.UTC), true},
		{time.Date(1980, 1, 2, 9, 0, 0, 0, time.UTC), true},
		{time.Date(2002, 1, 7, 23, 0, 0, 0, time.UTC), true},
		{time.Date(2000, 1, 8, 9, 0, 0, 0, time.UTC), false},
		{time.Date(2000, 2, 1, 9, 0, 0, 0, time.UTC), false},
		{time.Date(2003, 1, 1, 9, 0, 0, 0, time.UTC), false},
		{time.Date(2019, 1, 1, 0, 5, 0, 0, time.UTC), false},
	} {
		if got := resetClock(c.t.Unix()); got != c.want {
			t.Errorf("%v: %v", c.t, got)
		}
	}
	if resetClock(0) {
		t.Error("0 is no date")
	}
}

func TestNumberOf(t *testing.T) {
	for name, want := range map[string]struct {
		p  string
		n  int
		ok bool
	}{
		"2019/x/IMG_2284.JPG":   {"IMG_", 2284, true},
		"P1040123.jpg":          {"P", 1040123, true},
		"dsc_0042 (2).jpg":      {"DSC_", 42, true},
		"1234.JPG":              {"", 1234, true},
		"IMG_20190601_1200.jpg": {"", 0, false},
		"Urlaub 12.jpg":         {"", 0, false},
		"IMG_12.jpg":            {"", 0, false},
	} {
		p, n, ok := numberOf(name)
		if p != want.p || n != want.n || ok != want.ok {
			t.Errorf("%s: %q %d %v", name, p, n, ok)
		}
	}
}

func numLib(rels ...string) (*Library, []*Item) {
	l := &Library{opt: Options{Roots: []Root{{Name: "Bilder", Path: "/x"}}}}
	var items []*Item
	for _, r := range rels {
		items = append(items, &Item{ID: r, Rel: r, Kind: Photo, Make: "Canon", Model: "IXUS"})
	}
	return l, items
}

func TestDatesFromNumbers(t *testing.T) {
	d := func(day, h int) int64 { return time.Date(2019, 6, day, h, 0, 0, 0, time.UTC).Unix() }
	l, items := numLib(
		"2019/06 Juni Hille/IMG_0100.JPG", // exif 10:00
		"2019/06 Juni Hille/IMG_0101.JPG", // nothing: between 100 and 104
		"2019/06 Juni Hille/IMG_0104.JPG", // exif 14:00
		"2019/06 Juni Hille/IMG_0104.MOV", // the same number
		"2019/06 Juni Hille/IMG_0105.JPG", // right after 104, no number after
		"2019/06 Juni Hille/IMG_0200.JPG", // far from all
		"2019/06 Juni Hille/IMG_0300.JPG", // exif 2019-06-01
		"2019/06 Juni Hille/IMG_0301.JPG", // between 300 and 302, more than 3 days apart
		"2019/06 Juni Hille/IMG_0302.JPG", // exif 2019-06-20
		"2019/06 Juni Hille/IMG_0400.JPG", // another camera
		"2019/06 Juni Hille/IMG_0401.JPG",
		"2019/06 Juni Hille/IMG_0500.JPG", // exif in May: another month than the folder
		"2019/06 Juni Hille/IMG_0501.JPG",
	)
	meta := map[int]int64{0: d(3, 10), 2: d(3, 14), 6: d(1, 10), 8: d(20, 10), 9: d(5, 10),
		11: time.Date(2019, 5, 30, 10, 0, 0, 0, time.UTC).Unix()}
	for i, ts := range meta {
		items[i].MetaTaken = ts
	}
	items[9].Model = "EOS"
	for _, it := range items {
		l.finishItem(it)
	}
	if n := l.datesFromNumbers(items); n != 3 {
		t.Errorf("changed %d", n)
	}
	check := func(i int, src string, want int64) {
		t.Helper()
		it := items[i]
		if it.TakenSrc != src || (want != 0 && it.Taken != want) {
			t.Errorf("%s: %s %v", it.Rel, it.TakenSrc, time.Unix(it.Taken, 0).UTC())
		}
	}
	check(1, SrcNumber, d(3, 11))
	check(3, SrcNumber, d(3, 14))
	check(4, SrcNumber, d(3, 14))
	check(5, "folder", 0)
	check(7, "folder", 0)
	check(10, "folder", 0)
	check(12, "folder", 0)

	// a scan again: the same dates
	for _, it := range items {
		l.finishItem(it)
	}
	if items[1].TakenSrc != SrcNumber || items[1].Taken != d(3, 11) {
		t.Errorf("finishItem kept: %s %v", items[1].TakenSrc, time.Unix(items[1].Taken, 0).UTC())
	}
	l.datesFromNumbers(items)
	check(1, SrcNumber, d(3, 11))
	// IMG_0100.JPG is gone: one neighbour 3 numbers away is too few, back to the folder
	l.datesFromNumbers([]*Item{items[1], items[2]})
	check(1, "folder", 0)
	// another folder does not count
	other := &Item{ID: "o", Rel: "2019/06 Juni Bonn/IMG_0101.JPG", Kind: Photo, Make: "Canon", Model: "IXUS"}
	l.finishItem(other)
	l.datesFromNumbers([]*Item{items[0], items[2], other})
	if other.TakenSrc != "folder" {
		t.Errorf("other folder: %s", other.TakenSrc)
	}
	// without a camera of its own between two cameras: no date
	l2, two := numLib("2019/06 Juni Hille/IMG_0100.JPG", "2019/06 Juni Hille/IMG_0101.JPG", "2019/06 Juni Hille/IMG_0102.JPG")
	two[0].MetaTaken, two[2].MetaTaken = d(3, 10), d(5, 10)
	two[1].Model, two[2].Model = "", "EOS"
	for _, it := range two {
		l2.finishItem(it)
	}
	l2.datesFromNumbers(two)
	if two[1].TakenSrc != "folder" {
		t.Errorf("two cameras: %s", two[1].TakenSrc)
	}
	if !ApproxDate(SrcNumber) || ApproxDate("exif") {
		t.Error("ApproxDate")
	}
}

// a reset camera clock outside of date folders: the file time, not 2000
func TestFinishItemResetClock(t *testing.T) {
	l := &Library{opt: Options{Roots: []Root{{Name: "Import", Path: "/x"}}}}
	mt := time.Date(2021, 8, 14, 15, 0, 0, 0, time.UTC).Unix()
	it := &Item{Rel: "Kamera/DSC00001.JPG", Kind: Photo, MTime: mt,
		MetaTaken: time.Date(2000, 1, 1, 0, 2, 0, 0, time.UTC).Unix()}
	l.finishItem(it)
	if it.TakenSrc != "mtime" || time.Unix(it.Taken, 0).UTC().Year() != 2021 {
		t.Errorf("%s %v", it.TakenSrc, time.Unix(it.Taken, 0).UTC())
	}
	// the name has a date: that one
	it = &Item{Rel: "Kamera/IMG_20190601_101500.jpg", Kind: Photo, MTime: mt,
		MetaTaken: time.Date(2000, 1, 1, 0, 2, 0, 0, time.UTC).Unix()}
	l.finishItem(it)
	if it.TakenSrc != "name" || time.Unix(it.Taken, 0).UTC().Year() != 2019 {
		t.Errorf("%s %v", it.TakenSrc, time.Unix(it.Taken, 0).UTC())
	}
}

// without a date folder only the same camera counts
func TestDatesFromNumbersMtime(t *testing.T) {
	l, items := numLib("Import/IMG_0010.JPG", "Import/IMG_0011.JPG", "Import/IMG_0012.JPG")
	items[0].MetaTaken = time.Date(2019, 6, 3, 10, 0, 0, 0, time.UTC).Unix()
	items[1].MTime = time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC).Unix()
	items[2].MTime = items[1].MTime
	items[2].Model = ""
	for _, it := range items {
		l.finishItem(it)
	}
	l.datesFromNumbers(items)
	if items[1].TakenSrc != SrcNumber || items[1].Taken != items[0].Taken {
		t.Errorf("same camera: %s", items[1].TakenSrc)
	}
	if items[2].TakenSrc != "mtime" {
		t.Errorf("unknown camera: %s", items[2].TakenSrc)
	}
}

// a filing move keeps a date from the numbers around: they may stay behind
func TestKeepNumberDateOnMove(t *testing.T) {
	for _, ignore := range []bool{false, true} {
		l, _ := testLib(t, "2019/06 Juni Hille/IMG_0101.JPG")
		l.opt.IgnoreFolders = ignore
		it := byRel(l, "2019/06 Juni Hille/IMG_0101.JPG")
		want := time.Date(2019, 6, 3, 11, 0, 0, 0, time.UTC).Unix()
		it.Taken, it.TakenSrc = want, SrcNumber
		l.keepFolderMeta([]*Item{it}, "2019/06 Juni Bonn", "t")
		o := l.edits[l.favKey(it)]
		if o == nil || o.Taken == nil || *o.Taken != want {
			t.Fatalf("ignore folders %v: override %+v", ignore, o)
		}
	}
}

func TestDateReviewSources(t *testing.T) {
	l, _ := testLib(t, "Screenshot_20220710_001039.jpg")
	it := l.Items()[0]
	it.MTime = time.Date(2022, 7, 11, 23, 58, 42, 0, time.Local).Unix()
	l.finishItem(it)
	l.setOCR(it, &OCRInfo{Text: "12/11/2010"})
	review := func() CleanupItem {
		t.Helper()
		list, err := l.CleanupList(CleanDates)
		if err != nil || len(list) != 1 {
			t.Fatalf("date candidates: %v, %v", list, err)
		}
		return list[0]
	}
	c := review()
	if c.BaseSrc != "name" || c.Base != time.Date(2022, 7, 10, 0, 10, 39, 0, time.UTC).Unix() ||
		c.ModTime != "23:58" || c.Clock || c.Taken != time.Date(2010, 11, 12, 12, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("filename, file clock and printed date must stay distinct: %+v", c)
	}

	// Rejecting a stamp also removes any number estimate underneath it.
	it.TakenSrc = SrcNumber
	it.dateBase, it.dateBaseSrc = c.Base-86400, "folder"
	if got := review(); got.Base != it.dateBase || got.BaseSrc != "folder" || got.Stamp == 0 {
		t.Fatalf("wrong fallback behind stamp: %+v", got)
	}
	it.MTime = 0
	l.setOCR(it, &OCRInfo{})
	if got := review(); got.ModTime != "" || got.Taken != it.Taken || got.Stamp != 0 || got.Base != it.dateBase {
		t.Fatalf("estimate without file clock: %+v", got)
	}
}
