package gallery

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
)

// The two descriptors change smoothly across years. Neither side of the
// gap wins the five-day vote, and the missing year has no training sample.
func trendFace(year int) Face {
	x := float64(year-2011) / 10
	y := math.Sqrt(1 - x*x)
	return Face{Score: 1, W: .2, H: .2, Emb: []float32{float32(x), float32(y)}, Emb2: []int8{int8(math.Round(100 * x)), int8(math.Round(100 * y))}}
}

func trendPhotos() []*datePhoto {
	var photos []*datePhoto
	for year := 2006; year <= 2016; year++ {
		if year == 2011 {
			continue
		}
		for day := 1; day <= 5; day++ {
			// Spread days on either side of the gap so that the five
			// closest faces are split across different years.
			tm := time.Date(year, 7, day, 10, 0, 0, 0, time.UTC).Unix()
			it := &Item{ID: fmt.Sprintf("%d-%d", day, year), W: 640, H: 480, TakenSrc: "exif", Taken: tm, MetaTaken: tm, Make: "Camera"}
			face := trendFace(year)
			if (year == 2010 || year == 2012) && day > 3 {
				face = trendFace(year + (year - 2011))
			}
			photos = append(photos, &datePhoto{it: it, faces: []datedFace{{"A", face}}})
		}
	}
	return photos
}

func TestFaceYearTrend(t *testing.T) {
	photos := trendPhotos()
	idx := dateIndex{people: map[string][]*datePhoto{"A": photos}}
	target := &datePhoto{it: &Item{ID: "scan", TakenSrc: "mtime", Taken: parseStamp("2022-07-01").Time}, faces: []datedFace{{"A", trendFace(2011)}}}
	h := idx.faceYear(target)
	if h.Year != 2011 || h.YearError != 3 || h.Source != "faces" || h.Taken != 0 || h.Clock {
		t.Fatalf("missing year not estimated: %+v", h)
	}
	target.it.TakenSrc = "folder"
	target.it.Taken = 0
	if h2 := idx.faceYear(target); h2.Year != h.Year || h2.YearError != h.YearError {
		t.Fatal("file date influenced estimate", h2)
	}
	target.faces[0].face.Emb2 = nil
	if h := idx.estimateFaceYear(target); h.Year != 0 {
		t.Fatal("missing second descriptor", h)
	}
	target.faces = []datedFace{{"A", trendFace(2011)}, {"B", trendFace(2016)}}
	idx.trends["B"] = idx.trends["A"]
	if h := idx.estimateFaceYear(target); h.Year != 0 {
		t.Fatal("conflicting estimates", h)
	}
	target.faces = []datedFace{{"A", trendFace(2015)}}
	if h := idx.faceYear(target); h.Year != 2015 || h.YearError != 0 || len(h.Refs) != 5 {
		t.Fatal("overrode a direct match", h)
	}
}

func TestYearTrendTraining(t *testing.T) {
	photos := trendPhotos()
	for i, src := range []string{"name", "folder", "mtime", "edit", SrcNumber} {
		photos[i].it.TakenSrc = src
	}
	photos[5].it.Make = ""
	photos[6].it.MetaTaken = 0
	photos[7].faces[0].face.Emb = nil
	photos[8].faces[0].face.Emb2 = nil
	if s := yearSamples(append(photos, photos...), "A", photos[9].it.ID); len(s) != 40 || int(s[0].date) != 2008 {
		t.Fatalf("training days: %d", len(s))
	}
	if fitYearTrend(photos, "A", photos[9].it.ID) == nil {
		t.Fatal("expected 40 usable days")
	}
	photos[10].faces = nil
	if fitYearTrend(photos, "A", photos[9].it.ID) != nil {
		t.Fatal("insufficient camera days")
	}
	photos = trendPhotos()
	for _, p := range photos {
		p.faces[0].face = trendFace(2011)
	}
	if fitYearTrend(photos, "A", "") != nil {
		t.Fatal("no predictive signal")
	}
}

func TestYearTrendReview(t *testing.T) {
	photos := trendPhotos()
	names := []string{"scan.jpg"}
	for _, p := range photos {
		names = append(names, p.it.ID+".jpg")
	}
	l, _ := testLib(t, names...)
	for i, n := range names {
		it := byRel(l, n)
		l.people.labels[FaceRef{it.ID, 0}.key()] = "A"
		if i == 0 {
			it.TakenSrc = "mtime"
			it.Faces = []Face{trendFace(2011)}
			l.setOCR(it, &OCRInfo{Text: "14.05.1997"})
			continue
		}
		p := photos[i-1]
		it.W, it.H = p.it.W, p.it.H
		it.TakenSrc, it.Taken, it.MetaTaken, it.Make = "exif", p.it.Taken, p.it.Taken, p.it.Make
		it.Faces = []Face{p.faces[0].face}
	}
	scan := byRel(l, "scan.jpg")
	before := scan.Taken
	hints, _ := l.DateChecks(scan)
	estimate := func(h DateHint) bool { return h.Source == "faces" && h.Year == 2011 && h.YearError == 3 }
	i := slices.IndexFunc(hints, estimate)
	if i < 0 || len(hints[i].Photos) != maxDateRefs {
		t.Fatal("missing comparison photos for estimated year", hints)
	}
	days := map[int64]bool{}
	for _, ref := range hints[i].Photos {
		it := l.Get(ref.ID)
		if it == nil || it == scan || it.Taken != ref.Taken || days[ref.Taken/86400] {
			t.Fatal("invalid or duplicate reference", ref)
		}
		days[ref.Taken/86400] = true
	}
	list, err := l.CleanupList(CleanDates)
	if err != nil || len(list) != 1 || list[0].Taken != parseStamp("14.05.1997").Time || !slices.ContainsFunc(list[0].Hints, estimate) {
		t.Fatalf("review: %+v %v", list, err)
	}
	if scan.Taken != before || scan.TakenSrc != "mtime" {
		t.Fatal("changed the original date")
	}
}
