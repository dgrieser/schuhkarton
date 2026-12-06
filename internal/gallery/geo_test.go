package gallery

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/geo"
)

const geoSample = "2876147\tLübbecke\tLubbecke\t\t52.30699\t8.61423\tP\tPPL\tDE\t\t07\t\t\t\t26815\t\t\tEurope/Berlin\t2024-01-01\n" +
	"2898304\tHüllhorst\tHullhorst\t\t52.275\t8.669\tP\tPPLA4\tDE\t\t07\t\t\t\t13776\t\t\tEurope/Berlin\t2024-01-01\n" +
	"2952093\tBad Holzhausen\tBad Holzhausen\t\t52.28971\t8.53954\tP\tPPLX\tDE\t\t07\t\t\t\t3415\t\t\tEurope/Berlin\t2024-01-01\n"

// geoLib is a library with place names offline from a small list.
func geoLib(t *testing.T, level string, files ...string) *Library {
	t.Helper()
	root, cache := t.TempDir(), t.TempDir()
	for _, f := range files {
		writeTestJPEG(t, filepath.Join(root, f), 40, 30)
	}
	f, err := os.Create(GeoDataPath(cache))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("cities1000.txt")
	w.Write([]byte(geoSample))
	zw.Close()
	f.Close()
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: cache, Workers: 1,
		Geo: GeoOptions{Mode: "offline", Level: level}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l.geoOffline() == nil {
		t.Fatal("place list not loaded")
	}
	return l
}

func at(it *Item, lat, lon float64) { it.GPS, it.Lat, it.Lon = true, lat, lon }

func TestGeoPlace(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "2019/06 Juni Lübbecke/a.jpg", "2019/06 Juni Lübbecke/b.jpg", "2019/07 Juli Kamera/c.jpg", "x/d.jpg")
	a, b := byRel(l, "2019/06 Juni Lübbecke/a.jpg"), byRel(l, "2019/06 Juni Lübbecke/b.jpg")
	c, d := byRel(l, "2019/07 Juli Kamera/c.jpg"), byRel(l, "x/d.jpg")
	at(a, 52.305, 8.62)  // Lübbecke: as the folder says
	at(b, 52.276, 8.67)  // Hüllhorst
	at(c, 52.276, 8.67)  // Hüllhorst, no place name
	at(d, 52.2900, 8.54) // Bad Holzhausen is part of Lübbecke
	l.geo.ver.Add(1)
	for it, want := range map[*Item]string{a: "Lübbecke", b: "Hüllhorst", c: "Hüllhorst", d: "Lübbecke"} {
		if g := l.GeoPlace(it); g != want {
			t.Errorf("%s: %q, want %q", it.Rel, g, want)
		}
	}
	if l.GeoPlace(&Item{}) != "" {
		t.Error("no position: a name")
	}
	gs := l.GeoGroups()
	if len(gs) != 3 || !gs[0].None || gs[0].Geo != "Hüllhorst" || gs[0].IDs[0] != c.ID || gs[0].Place != "" {
		t.Fatalf("groups: %+v", gs)
	}
	// both a group without place (d, x/) and one that differs (b)
	if gs[1].None != true || gs[1].IDs[0] != d.ID || gs[2].Place != "Lübbecke" || gs[2].IDs[0] != b.ID {
		t.Fatalf("groups: %+v", gs)
	}
	// the search finds the name of the position
	hits := l.Search("ort:hüllhorst", "", "")
	if len(hits) != 2 {
		t.Fatalf("ort:hüllhorst: %d hits", len(hits))
	}
	ps, err := l.GeoSearch(context.Background(), "hull", 5)
	if err != nil || len(ps) != 1 || ps[0].Name != "Hüllhorst" {
		t.Fatalf("search: %v %v", ps, err)
	}
}

func TestGeoPlaceDistrict(t *testing.T) {
	l := geoLib(t, geo.LevelDistrict, "x/d.jpg")
	d := byRel(l, "x/d.jpg")
	at(d, 52.2900, 8.54)
	if g := l.GeoPlace(d); g != "Bad Holzhausen" {
		t.Fatalf("district: %q", g)
	}
}

func TestGeoImport(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "2019/07 Juli Kamera/c.jpg", "2019/06 Juni Lübbecke/a.jpg", "x/e.jpg")
	c, a, e := byRel(l, "2019/07 Juli Kamera/c.jpg"), byRel(l, "2019/06 Juni Lübbecke/a.jpg"), byRel(l, "x/e.jpg")
	at(c, 52.276, 8.67)
	at(a, 52.276, 8.67) // has a place name: stays
	ids := l.geoImport(context.Background(), []string{c.ID, a.ID, e.ID})
	if len(ids) != 3 {
		t.Fatalf("ids: %v", ids)
	}
	if it := l.Get(ids[0]); it == nil || it.Place != "Hüllhorst" {
		t.Fatalf("imported without place: %+v", it)
	}
	if it := l.Get(ids[1]); it == nil || it.Place != "Lübbecke" {
		t.Fatalf("imported with place: %+v", it)
	}
	if it := l.Get(ids[2]); it == nil || it.Place != "" {
		t.Fatalf("imported without position: %+v", it)
	}
}

func TestPlaceText(t *testing.T) {
	if placeText("Lübbecke", "lübbecke") != "Lübbecke" || placeText("", "Hille") != " Hille" || placeText("A", "") != "A" {
		t.Fatal(placeText("Lübbecke", "lübbecke"), placeText("", "Hille"))
	}
}

// a place given meanwhile stays: the import edit only fills empty ones
func TestNoPlaceOnly(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "x/a.jpg")
	a := byRel(l, "x/a.jpg")
	p := "Hille"
	if _, err := l.EditItems([]string{a.ID}, Edit{Place: &p}); err != nil {
		t.Fatal(err)
	}
	q := "Hüllhorst"
	if _, err := l.EditItems([]string{a.ID}, Edit{Place: &q, NoPlaceOnly: true}); err != nil {
		t.Fatal(err)
	}
	if it := byRel(l, "x/a.jpg"); it == nil || it.Place != "Hille" {
		t.Fatalf("overwritten: %+v", it)
	}
}

// online: one question per spot, also when two ask at once
func TestGeoOnlineOnce(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte(`{"address":{"town":"Hille"}}`))
	}))
	defer srv.Close()
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: t.TempDir()}}, CacheDir: t.TempDir(), Workers: 1,
		Geo: GeoOptions{Mode: "online", URL: srv.URL, Level: geo.LevelTown}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	it := &Item{GPS: true, Lat: 52.33, Lon: 8.75}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := l.geoResolve(context.Background(), it); err != nil || v != "Hille" {
				t.Errorf("%q %v", v, err)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 || l.GeoPlace(it) != "Hille" {
		t.Fatalf("requests: %d, place %q", n.Load(), l.GeoPlace(it))
	}
}
