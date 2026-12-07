package gallery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddedSpanOf(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 6, 18, 30, 0, 0, loc)
	at := func(y int, m time.Month, d, h int) int64 { return time.Date(y, m, d, h, 0, 0, 0, loc).Unix() }
	latest := at(2026, 11, 20, 9)
	cases := []struct {
		v    string
		in   []int64
		out  []int64
		none bool
	}{
		{v: "heute", in: []int64{at(2026, 12, 6, 0), at(2026, 12, 6, 23)}, out: []int64{at(2026, 12, 5, 23), at(2026, 12, 7, 0)}},
		{v: "today", in: []int64{at(2026, 12, 6, 12)}},
		{v: "gestern", in: []int64{at(2026, 12, 5, 1)}, out: []int64{at(2026, 12, 6, 1), at(2026, 12, 4, 23)}},
		{v: "woche", in: []int64{at(2026, 12, 1, 0), at(2026, 12, 6, 18)}, out: []int64{at(2026, 11, 29, 0)}},
		{v: "30days", in: []int64{at(2026, 11, 7, 0)}, out: []int64{at(2026, 11, 6, 0)}},
		{v: "letzter", in: []int64{at(2026, 11, 20, 0), at(2026, 11, 20, 23)}, out: []int64{at(2026, 11, 21, 0), at(2026, 12, 6, 12)}},
		{v: "2026-12-06", in: []int64{at(2026, 12, 6, 5)}, out: []int64{at(2026, 12, 7, 5)}},
		{v: "6.12.2026", in: []int64{at(2026, 12, 6, 5)}, out: []int64{at(2026, 12, 5, 5)}},
		{v: "2026-11", in: []int64{at(2026, 11, 1, 0), at(2026, 11, 30, 23)}, out: []int64{at(2026, 12, 1, 0)}},
		{v: "2025", in: []int64{at(2025, 1, 1, 0)}, out: []int64{at(2026, 1, 1, 0), at(2024, 12, 31, 23)}},
		{v: "quatsch", none: true},
	}
	for _, c := range cases {
		s := addedSpanOf(c.v, now, latest)
		if c.none {
			if s.ok {
				t.Errorf("%s: matches, want nothing", c.v)
			}
			continue
		}
		for _, a := range c.in {
			if !s.has(a) {
				t.Errorf("%s: %v not in span", c.v, time.Unix(a, 0).In(loc))
			}
		}
		for _, a := range c.out {
			if s.has(a) {
				t.Errorf("%s: %v in span", c.v, time.Unix(a, 0).In(loc))
			}
		}
		if s.has(0) {
			t.Errorf("%s: an unknown import date matches", c.v)
		}
	}
	if addedSpanOf("letzter", now, 0).ok {
		t.Error("letzter without any import date matches")
	}
}

func TestAddedOnScan(t *testing.T) {
	before := time.Now().Unix()
	l, root := testLib(t, "2019/06 Juni Lübbecke/a.jpg", "2019/06 Juni Lübbecke/b.jpg")
	a := byRel(l, "2019/06 Juni Lübbecke/a.jpg")
	if a == nil || a.Added < before || a.Added > time.Now().Unix() {
		t.Fatalf("new file: Added %d, want about now", a.Added)
	}
	// pretend both came in a while ago
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local).Unix()
	for _, it := range l.Items() {
		it.Added = old
	}
	// changed in place (a metadata write): keeps its date
	p := filepath.Join(root, "2019/06 Juni Lübbecke/a.jpg")
	writeTestJPEG(t, p, 41, 30)
	// moved outside Schuhkarton: keeps its date (same name, size and time)
	if err := os.MkdirAll(filepath.Join(root, "2019/07 Juli Lübbecke"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "2019/06 Juni Lübbecke/b.jpg"), filepath.Join(root, "2019/07 Juli Lübbecke/b.jpg")); err != nil {
		t.Fatal(err)
	}
	// from before import dates were kept, moved outside: stays unknown
	writeTestJPEG(t, filepath.Join(root, "2019/06 Juni Lübbecke/d.jpg"), 40, 30)
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	byRel(l, "2019/06 Juni Lübbecke/d.jpg").Added = 0
	if err := os.Rename(filepath.Join(root, "2019/06 Juni Lübbecke/d.jpg"), filepath.Join(root, "2019/07 Juli Lübbecke/d.jpg")); err != nil {
		t.Fatal(err)
	}
	// new: now
	writeTestJPEG(t, filepath.Join(root, "2019/06 Juni Lübbecke/c.jpg"), 40, 30)
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it := byRel(l, "2019/06 Juni Lübbecke/a.jpg"); it == nil || it.Added != old {
		t.Errorf("changed file: %+v", it)
	}
	if it := byRel(l, "2019/07 Juli Lübbecke/b.jpg"); it == nil || it.Added != old {
		t.Errorf("moved file: %+v", it)
	}
	if it := byRel(l, "2019/07 Juli Lübbecke/d.jpg"); it == nil || it.Added != 0 {
		t.Errorf("moved file without import date: %+v", it)
	}
	c := byRel(l, "2019/06 Juni Lübbecke/c.jpg")
	if c == nil || c.Added < before {
		t.Fatalf("new file: %+v", c)
	}
	// search and facets
	ids := func(q string) map[string]bool {
		m := map[string]bool{}
		for _, h := range l.Search(q, "", "") {
			m[h.ID] = true
		}
		return m
	}
	if got := ids("importiert:heute"); len(got) != 1 || !got[c.ID] {
		t.Errorf("importiert:heute = %v, want only c", got)
	}
	if got := ids("imported:2026-01-02"); len(got) != 2 || got[c.ID] {
		t.Errorf("imported:2026-01-02 = %v, want a and b", got)
	}
	if got := ids("-importiert:heute"); len(got) != 3 || got[c.ID] { // a, b and d (unknown)
		t.Errorf("-importiert:heute = %v", got)
	}
	if got := ids("importiert:letzter"); len(got) != 1 || !got[c.ID] {
		t.Errorf("importiert:letzter = %v", got)
	}
	f := l.Facets("en")
	if len(f.Imports) != 2 || f.Imports[0].Count != 1 || f.Imports[1].Label != "2026-01-02" || f.Imports[1].Count != 2 ||
		f.Imports[1].Query != "imported:2026-01-02" {
		t.Errorf("import facets: %+v", f.Imports)
	}
}

func TestAddedFromImports(t *testing.T) {
	l, _ := testLib(t, "x/a.jpg", "x/b.jpg")
	a, b := byRel(l, "x/a.jpg"), byRel(l, "x/b.jpg")
	a.Added, b.Added = 0, 0
	at := time.Date(2026, 12, 6, 18, 28, 0, 0, time.Local)
	stems := map[string]stemChoice{"x\x00a": {Stem: "a", At: at, ID: a.ID}}
	buf, _ := json.Marshal(stems)
	if err := os.WriteFile(filepath.Join(l.opt.CacheDir, "import.json"), buf, 0o600); err != nil {
		t.Fatal(err)
	}
	if n := l.addedFromImports([]*Item{a, b}); n != 1 || a.Added != at.Unix() || b.Added != 0 || !a.Imported || b.Imported {
		t.Fatalf("n=%d a=%d b=%d", n, a.Added, b.Added)
	}
	// a date already known stays
	a.Added = 5
	if n := l.addedFromImports([]*Item{a}); n != 0 || a.Added != 5 {
		t.Fatalf("overwrote: n=%d a=%d", n, a.Added)
	}
}

// two vanished files with the same name, size and time but different import
// dates: the one found under a new name gets no date (unknown), not either
func TestAddedAmbiguousMove(t *testing.T) {
	l, root := testLib(t, "x/a.jpg", "y/a.jpg")
	xa, ya := byRel(l, "x/a.jpg"), byRel(l, "y/a.jpg")
	// same size and time for both
	mt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local)
	for _, r := range []string{"x/a.jpg", "y/a.jpg"} {
		if err := os.Chtimes(filepath.Join(root, r), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	xa, ya = byRel(l, "x/a.jpg"), byRel(l, "y/a.jpg")
	xa.Added, ya.Added = 100, 200
	if err := os.MkdirAll(filepath.Join(root, "z"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "x/a.jpg"), filepath.Join(root, "z/a.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "y/a.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if it := byRel(l, "z/a.jpg"); it == nil || it.Added != 0 {
		t.Fatalf("ambiguous move: %+v", it)
	}
}
