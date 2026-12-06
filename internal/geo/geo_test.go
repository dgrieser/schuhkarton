package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// a few real lines of cities1000 around Lübbecke (shortened alternate names)
const sample = "2876147\tLübbecke\tLubbecke\tLuebbecke\t52.30699\t8.61423\tP\tPPL\tDE\t\t07\t057\t05770\t05770024\t26815\t\t65\tEurope/Berlin\t2024-01-01\n" +
	"2898304\tHüllhorst\tHullhorst\t\t52.275\t8.669\tP\tPPLA4\tDE\t\t07\t057\t05770\t05770016\t13776\t\t\tEurope/Berlin\t2024-01-01\n" +
	"2905891\tHille\tHille\t\t52.33333\t8.75\tP\tPPLA4\tDE\t\t07\t057\t05770\t05770012\t16567\t\t\tEurope/Berlin\t2024-01-01\n" +
	"2952093\tBad Holzhausen\tBad Holzhausen\t\t52.28971\t8.53954\tP\tPPLX\tDE\t\t07\t\t\t\t3415\t\t\tEurope/Berlin\t2024-01-01\n" +
	"2911298\tHamburg\tHamburg\t\t53.55073\t9.99302\tP\tPPLA\tDE\t\t04\t\t\t\t1845229\t\t\tEurope/Berlin\t2024-01-01\n" +
	"9999999\tAlt-Lübbecke\tAlt-Lubbecke\t\t52.30\t8.61\tP\tPPLH\tDE\t\t07\t\t\t\t0\t\t\tEurope/Berlin\t2024-01-01\n" +
	"7777777\tLubbock\tLubbock\t\t33.57\t-101.85\tP\tPPLA2\tUS\t\tTX\t\t\t\t257141\t\t\tAmerica/Chicago\t2024-01-01\n" +
	"6666666\tMunich\tMunich\t\t48.137\t11.575\tP\tPPLA\tDE\t\t02\t\t\t\t1505005\t\t\tEurope/Berlin\t2024-01-01\n" +
	"8888888\tLübben\tLubben\t\t51.94\t13.89\tP\tPPL\tDE\t\t11\t\t\t\t13000\t\t\tEurope/Berlin\t2024-01-01\n"

func sampleOffline(t *testing.T) *Offline {
	t.Helper()
	o, err := ReadOffline(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestNearest(t *testing.T) {
	o := sampleOffline(t)
	if o.Len() != 8 { // the historical place is left out
		t.Fatalf("places: %d", o.Len())
	}
	cases := []struct {
		lat, lon float64
		level    string
		want     string
	}{
		{52.3050, 8.6200, LevelTown, "Lübbecke"},
		{52.2900, 8.5400, LevelTown, "Lübbecke"}, // Bad Holzhausen is a part: not at town level
		{52.2900, 8.5400, LevelDistrict, "Bad Holzhausen"},
		{52.2760, 8.6700, LevelTown, "Hüllhorst"},
		{53.5500, 10.0000, LevelTown, "Hamburg"},
		{55.0, 5.0, LevelTown, ""}, // the North Sea
	}
	for _, c := range cases {
		p, ok := o.Nearest(c.lat, c.lon, c.level)
		if p.Name != c.want || ok != (c.want != "") {
			t.Errorf("%v,%v %s: %q %v, want %q", c.lat, c.lon, c.level, p.Name, ok, c.want)
		}
	}
}

func TestNearestAntimeridian(t *testing.T) {
	o, err := ReadOffline(strings.NewReader("1\tEast\tEast\t\t0\t-179.99\tP\tPPL\tFJ\t\t\t\t\t\t1000\t\t\tPacific/Fiji\t2024-01-01\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := o.Nearest(0, 179.99, LevelTown); !ok || p.Name != "East" {
		t.Fatalf("across the 180th meridian: %v %v", p, ok)
	}
}

func TestSearch(t *testing.T) {
	o := sampleOffline(t)
	got := o.Search("lüb", 5)
	if len(got) != 3 || got[0].Name != "Lübbecke" || got[1].Name != "Lübben" || got[2].Name != "Lubbock" { // as written first
		t.Fatalf("lüb: %v", got)
	}
	if got := o.Search("Lubben", 5); len(got) != 1 || got[0].Name != "Lübben" {
		t.Fatalf("Lubben (exact first): %v", got)
	}
	if got := o.Search("lub", 5); len(got) != 3 || got[0].Name != "Lubbock" { // without umlaut: the biggest
		t.Fatalf("lub: %v", got)
	}
	o.Localize("de")
	if p, _ := o.Nearest(48.14, 11.57, LevelTown); p.Name != "München" {
		t.Fatalf("localized: %v", p)
	}
	if got := o.Search("munich", 5); len(got) != 1 || got[0].Name != "München" {
		t.Fatalf("munich: %v", got)
	}
	if got := o.Search("münch", 5); len(got) != 1 || got[0].Name != "München" {
		t.Fatalf("münch: %v", got)
	}
	if got := o.Search("  ", 5); got != nil {
		t.Fatalf("empty: %v", got)
	}
}

func TestOnline(t *testing.T) {
	var uas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uas = append(uas, r.Header.Get("User-Agent"))
		if r.URL.Query().Get("accept-language") != "de" || r.URL.Query().Get("format") != "jsonv2" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/reverse":
			if r.URL.Query().Get("lat") == "0.000000" {
				w.Write([]byte(`{"error":"Unable to geocode"}`))
				return
			}
			if r.URL.Query().Get("lat") == "1.000000" { // newer services: 404
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"error":"Unable to geocode"}`))
				return
			}
			w.Write([]byte(`{"name":"x","address":{"suburb":"Gehlenbeck","town":"Lübbecke","county":"Kreis Minden-Lübbecke"}}`))
		case "/search":
			w.Write([]byte(`[{"lat":"52.3","lon":"8.6","name":"Markt","display_name":"Markt, Lübbecke, Deutschland","address":{"town":"Lübbecke","country_code":"de"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	o := &Online{URL: srv.URL, Lang: "de", UserAgent: "Schuhkarton/test", Interval: time.Millisecond}
	ctx := context.Background()
	if n, err := o.Reverse(ctx, 52.31, 8.65, LevelTown); err != nil || n != "Lübbecke" {
		t.Fatalf("town: %q %v", n, err)
	}
	if n, err := o.Reverse(ctx, 52.31, 8.65, LevelDistrict); err != nil || n != "Gehlenbeck" {
		t.Fatalf("district: %q %v", n, err)
	}
	if n, err := o.Reverse(ctx, 0, 0, LevelTown); err != nil || n != "" {
		t.Fatalf("nothing there: %q %v", n, err)
	}
	if n, err := o.Reverse(ctx, 1, 1, LevelTown); err != nil || n != "" {
		t.Fatalf("nothing there (404): %q %v", n, err)
	}
	ps, err := o.Search(ctx, "Markt Lübbecke", 5, LevelTown)
	if err != nil || len(ps) != 1 || ps[0].Name != "Lübbecke" || ps[0].Country != "DE" || ps[0].Detail == "" {
		t.Fatalf("search: %+v %v", ps, err)
	}
	if uas[0] != "Schuhkarton/test" {
		t.Fatalf("user agent: %q", uas[0])
	}
	if _, err := (&Online{}).Reverse(ctx, 1, 1, LevelTown); err == nil {
		t.Fatal("no URL: want an error")
	}
}

func TestCache(t *testing.T) {
	p := filepath.Join(t.TempDir(), "geo.json")
	c := OpenCache(p)
	c.Put(52.30699, 8.61423, LevelTown, "Lübbecke")
	c.Put(0, 0, LevelTown, "")
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	c = OpenCache(p)
	if v, ok := c.Get(52.3071, 8.6139, LevelTown); !ok || v != "Lübbecke" { // the same 100 m
		t.Fatalf("get: %q %v", v, ok)
	}
	if _, ok := c.Get(52.30699, 8.61423, LevelDistrict); ok {
		t.Fatal("other level kept")
	}
	if v, ok := c.Get(0, 0, LevelTown); !ok || v != "" {
		t.Fatalf("nothing there kept: %q %v", v, ok)
	}
}

// a save that fails is tried again by the next one
func TestCacheSaveRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "later")
	c := OpenCache(filepath.Join(dir, "geo.json"))
	c.Put(1, 2, LevelTown, "X")
	if err := c.Save(); err == nil {
		t.Fatal("save into a missing folder: no error")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if v, ok := OpenCache(filepath.Join(dir, "geo.json")).Get(1, 2, LevelTown); !ok || v != "X" {
		t.Fatalf("kept: %q %v", v, ok)
	}
}
