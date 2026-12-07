package gallery

import (
	"context"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/geo"
)

func TestNearPlace(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "x/phone.jpg", "x/cam1.jpg", "x/cam2.jpg", "x/other.jpg", "x/far.jpg", "x/day.jpg", "2019/06 Juni Hille/h.jpg")
	base := time.Date(2019, 6, 1, 14, 0, 0, 0, time.UTC).Unix()
	set := func(rel string, dt time.Duration, src, model string) *Item {
		it := byRel(l, rel)
		it.Taken, it.TakenSrc, it.Make, it.Model = base+int64(dt/time.Second), src, "X", model
		return it
	}
	phone := set("x/phone.jpg", 0, "exif", "Phone")
	at(phone, 52.276, 8.67) // Hüllhorst
	cam1 := set("x/cam1.jpg", 2*time.Hour, "exif", "Cam")
	cam2 := set("x/cam2.jpg", 20*time.Minute, "exif", "Cam")
	other := set("x/other.jpg", 2*time.Hour+30*time.Minute, "exif", "Other") // another camera, too far from the phone
	far := set("x/far.jpg", 5*time.Hour, "exif", "Cam")
	day := set("x/day.jpg", 22*time.Hour, "folder", "Cam")                            // a date only
	h := set("2019/06 Juni Hille/h.jpg", 6*time.Hour+30*time.Minute, "exif", "Hille") // 1.5 h after far, another camera
	_ = h
	nx := l.nearIndex(l.Items())
	for it, want := range map[*Item]string{cam2: "Hüllhorst", other: "", far: "", day: ""} {
		if p, _ := nx.near(it); p != want {
			t.Errorf("%s: %q, want %q", it.Rel, p, want)
		}
	}
	// cam1: the phone 2 h before is another camera (more than 1 h): only cam2 would
	// count, but cam2 has no place of its own
	if p, _ := nx.near(cam1); p != "" {
		t.Errorf("cam1: %q", p)
	}
	gs := l.GeoGroups()
	var near *GeoGroup
	for i := range gs {
		if gs[i].Near {
			near = &gs[i]
		}
	}
	if near == nil || near.Geo != "Hüllhorst" || len(near.IDs) != 1 || near.IDs[0] != cam2.ID {
		t.Fatalf("groups: %+v", gs)
	}
	// the import: by the photos of the same time
	ids := l.geoImport(context.Background(), []string{cam2.ID, far.ID})
	if it := l.Get(ids[0]); it == nil || it.Place != "Hüllhorst" {
		t.Fatalf("imported near: %+v", it)
	}
	if it := l.Get(ids[1]); it == nil || it.Place != "" {
		t.Fatalf("imported far: %+v", it)
	}
}

func TestExactTime(t *testing.T) {
	noon := time.Date(2019, 6, 1, 12, 0, 0, 0, time.UTC).Unix()
	for _, c := range []struct {
		src   string
		taken int64
		want  bool
	}{{"exif", noon, true}, {"edit", noon, true}, {"name", noon, false}, {"name", noon + 61, true}, {"name", noon - 3600 + 60, true}, {"folder", noon + 61, false}, {"mtime", noon + 61, false}} {
		if got := exactTime(&Item{TakenSrc: c.src, Taken: c.taken}); got != c.want {
			t.Errorf("%s %d: %v", c.src, c.taken, got)
		}
	}
}

// another camera within the hour counts
func TestNearOtherCamera(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "2019/06 Juni Hille/h.jpg", "x/c.jpg")
	base := time.Date(2019, 6, 1, 14, 0, 0, 0, time.UTC).Unix()
	h, c := byRel(l, "2019/06 Juni Hille/h.jpg"), byRel(l, "x/c.jpg")
	h.Taken, h.TakenSrc, h.Model = base, "exif", "A"
	c.Taken, c.TakenSrc, c.Model = base+50*60, "exif", "B"
	if p, n := l.nearIndex(l.Items()).near(c); p != "Hille" || n != h {
		t.Fatalf("%q %v", p, n)
	}
}
