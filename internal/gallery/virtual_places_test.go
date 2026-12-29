package gallery

import (
	"slices"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/geo"
)

func TestVirtualPlaces(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "x/manual.jpg", "x/gps.jpg", "x/fence.jpg", "2019/06 Juni Hille/a.jpg", "x/extra.jpg")
	manual, gps, inside := byRel(l, "x/manual.jpg"), byRel(l, "x/gps.jpg"), byRel(l, "x/fence.jpg")
	extra := byRel(l, "x/extra.jpg")
	name := "Fanø"
	if _, err := l.EditItems([]string{manual.ID}, Edit{Place: &name}); err != nil {
		t.Fatal(err)
	}
	at(gps, 52.276, 8.67)
	at(inside, 55.4, 8.4)
	count := func(want int) {
		t.Helper()
		hits, _ := l.SearchGallery("ort:Fanø", "", "de")
		if n := len(l.Search("ort:Fanø", "", "de")); n != 1 {
			t.Errorf("virtual membership changed filing matches to %d", n)
		}
		if got := len(hits); got != want {
			t.Errorf("search: %d want %d", got, want)
		}
		for _, p := range l.Places() {
			if p.Name == "Hille" && !p.Virtual {
				t.Error("missing folder group")
			}
			if p.Name == name {
				if !p.Virtual || p.Count != want || p.Lat != 0 || p.Lon != 0 {
					t.Errorf("place: %+v want %d", p, want)
				}
				return
			}
		}
		t.Error("missing virtual place")
	}
	count(1)
	rule := VirtualPlace{Name: name, Sources: []string{"Hille", "Hüllhorst", "hille", "Fanø"}, Fence: &PlaceFence{55.401, 8.401, 1}}
	if err := l.SaveVirtualPlace(rule, false); err != nil {
		t.Fatal(err)
	}
	count(4)
	l.virtual.Store(nil)
	l.loadVirtualPlaces()
	if rules := l.PlaceGroups(l.Items()).Rules; len(rules) != 1 || len(rules[0].Sources) != 2 {
		t.Fatalf("rules: %+v", rules)
	}
	pins := []string{"Fanø", "fanø"}
	if _, err := l.EditItems([]string{extra.ID}, Edit{IncludedPlaces: &pins, Record: map[string]any{"fields": []string{"includedPlaces"}}}); err != nil {
		t.Fatal(err)
	}
	count(5)
	if extra.Place != "" || extra.GPS || !slices.Equal(extra.IncludedPlaces(), []string{name}) {
		t.Fatalf("pin: %+v", extra)
	}
	changes, _, _ := l.History("", 1, "", "")
	if len(changes) != 1 {
		t.Fatal("missing history")
	}
	if _, err := l.UndoChange(changes[0].ID, "me"); err != nil {
		t.Fatal(err)
	}
	count(4)
	if err := l.SaveVirtualPlace(VirtualPlace{Name: name, Fence: &PlaceFence{RadiusKM: -1}}, false); err == nil {
		t.Fatal("invalid radius")
	}
	if err := l.SaveVirtualPlace(rule, true); err != nil {
		t.Fatal(err)
	}
	count(1)
}

func TestPlaceGroupsOverlap(t *testing.T) {
	l := &Library{}
	l.virtual.Store(&[]VirtualPlace{{Name: "Fanø", Sources: []string{"Nordby"}, Fence: &PlaceFence{55.4, 8.4, 2}}, {Name: "Island", Sources: []string{"Fanø"}}})
	it := &Item{Place: "Nordby", GPS: true, Lat: 55.4, Lon: 8.4, includedPlaces: []string{"Fanø"}}
	g := l.PlaceGroups([]*Item{it})
	if got := g.Match(it, "Fanø"); !slices.Equal(got, []string{"Fanø", "Island"}) {
		t.Fatal(got)
	}
	if got := g.Match(it, "Nordby"); !slices.Equal(got, []string{"Fanø"}) {
		t.Fatal(got)
	}
}

func TestVirtualPlaceImportAndCase(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "x/auto.jpg", "x/manual.jpg", "x/folder.jpg")
	a, b, c := byRel(l, "x/auto.jpg"), byRel(l, "x/manual.jpg"), byRel(l, "x/folder.jpg")
	name, desc := "Nordby", "a description"
	edit := func(it *Item, e Edit) {
		t.Helper()
		if _, err := l.EditItems([]string{it.ID}, e); err != nil {
			t.Fatal(err)
		}
	}
	edit(a, Edit{Place: &name, By: "Import"})
	edit(a, Edit{Desc: &desc, By: "admin"})
	at(c, 52.276, 8.67)
	c.Place = "nordby"
	if groups := l.PlaceGroups(l.Items()); groups.names["nordby"] != name {
		t.Fatal("missing automatic group", groups.names)
	}
	edit(b, Edit{Place: &name, By: "admin"})
	if p := l.Places(); len(p) != 1 || p[0].Name != name || p[0].Count != 3 || !p[0].Virtual || p[0].Lat != c.Lat || p[0].Lon != c.Lon {
		t.Fatalf("places: %+v", p)
	}
	if f := l.Facets("en"); len(f.Places) != 1 || f.Places[0].Count != 3 {
		t.Fatalf("places: %+v", f.Places)
	}
}

func TestVirtualPlaceSourcesWithoutGPS(t *testing.T) {
	l := geoLib(t, geo.LevelTown, "2024/10 Oktober Fanø/a.jpg", "x/20241024_City=Nordby.jpg", "x/IMG_014.jpg", "x/IMG_015.jpg")
	tagged := byRel(l, "x/20241024_City=Nordby.jpg")
	tagged.Imported = true
	byRel(l, "x/IMG_014.jpg").MetaPlace = "Rindby"
	l.finishItem(byRel(l, "x/IMG_014.jpg"))
	gps := byRel(l, "x/IMG_015.jpg")
	at(gps, 52.276, 8.67)
	gps.Place = "Esbjerg"
	g := l.PlaceGroups(l.Items())
	if len(g.names) != 3 || g.names["fanø"] != "Fanø" || g.names["nordby"] != "Nordby" || g.names["rindby"] != "Rindby" {
		t.Fatal(g.names)
	}
	if hits, _ := l.SearchGallery("place:Nordby", "", "en"); len(hits) != 1 || tagged.Place != "" {
		t.Fatal(hits, tagged.Place)
	}
	empty := ""
	if _, err := l.EditItems([]string{tagged.ID}, Edit{Place: &empty}); err != nil {
		t.Fatal(err)
	}
	if hits, _ := l.SearchGallery("place:Nordby", "", "en"); len(hits) != 0 {
		t.Fatal("explicitly cleared place returned", hits)
	}
}
