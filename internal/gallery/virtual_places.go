package gallery

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dgrieser/schuhkarton/internal/geo"
)

// A virtual place is a view over the original place names and coordinates.
// Sources are physical names, never other groups (so rules cannot recurse).
type VirtualPlace struct {
	Name    string      `json:"name"`
	Sources []string    `json:"sources,omitempty"`
	Fence   *PlaceFence `json:"fence,omitempty"`
}

type PlaceFence struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	RadiusKM float64 `json:"radiusKm"`
}

func placeKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func cleanNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]bool{"": true}
	for _, name := range names {
		k := placeKey(name)
		if !seen[k] {
			out = append(out, strings.TrimSpace(name))
			seen[k] = true
		}
	}
	return out
}

// Files can carry an explicit city in a name like 20241024_Ort=Fanø.jpg.
// Use this hint only for grouping. A cleared city must stay cleared.
var fileCity = regexp.MustCompile(`(?i)(?:^|[\s_\[-])(?:ort|stadt|city|place)\s*[=:]\s*([^_\[\]]+)`)

func virtualSource(it *Item) string {
	if it.Place != "" || it.GPS || it.placeCleared {
		return it.Place
	}
	base := path.Base(it.Rel)
	if m := fileCity.FindStringSubmatch(strings.TrimSuffix(base, path.Ext(base))); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

const virtualFile = "virtual-places.json"

func (l *Library) loadVirtualPlaces() {
	var rules []VirtualPlace
	b, err := os.ReadFile(filepath.Join(l.opt.CacheDir, virtualFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &rules)
	}
	if err != nil {
		l.logf("%s: %v", virtualFile, err)
		return
	}
	l.virtual.Store(&rules)
}

// SaveVirtualPlace replaces one rule. Reset removes just the rule, leaving
// named photos and explicit memberships intact.
func (l *Library) SaveVirtualPlace(v VirtualPlace, reset bool) error {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		return errors.New("Ortsname fehlt")
	}
	v.Sources = slices.DeleteFunc(cleanNames(v.Sources), func(s string) bool { return placeKey(s) == placeKey(v.Name) })
	if f := v.Fence; f != nil {
		if !(math.Abs(f.Lat) <= 90 && math.Abs(f.Lon) <= 180 && f.RadiusKM > 0 && f.RadiusKM <= 20040) {
			return errors.New("Ungültiger GPS-Bereich")
		}
		cp := *f
		v.Fence = &cp
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	var rules []VirtualPlace
	if cur := l.virtual.Load(); cur != nil {
		for _, r := range *cur {
			if placeKey(r.Name) != placeKey(v.Name) {
				rules = append(rules, r)
			}
		}
	}
	if !reset {
		rules = append(rules, v)
	}
	b, err := json.MarshalIndent(rules, "", " ")
	if err != nil {
		return err
	}
	if err = writeFileAtomic(filepath.Join(l.opt.CacheDir, virtualFile), b); err != nil {
		return err
	}
	l.virtual.Store(&rules)
	l.bump()
	return nil
}

// PlaceGroups compiles the naming rules once for a whole library listing.
// Any named place without GPS, or an explicit inclusion, seeds a group even
// before anyone has configured its sources.
type PlaceGroups struct {
	Rules    []VirtualPlace
	names    map[string]string
	bySource map[string][]string
	fences   []VirtualPlace
}

func (l *Library) PlaceGroups(items []*Item) *PlaceGroups {
	g := &PlaceGroups{names: map[string]string{}, bySource: map[string][]string{}}
	add := func(name string) {
		key := placeKey(name)
		if key != "" && g.names[key] == "" {
			g.names[key] = name
			g.bySource[key] = append(g.bySource[key], name)
		}
	}
	if rules := l.virtual.Load(); rules != nil {
		g.Rules = *rules
		for _, v := range g.Rules {
			add(v.Name)
			for _, s := range v.Sources {
				k := placeKey(s)
				g.bySource[k] = append(g.bySource[k], v.Name)
			}
			if v.Fence != nil {
				g.fences = append(g.fences, v)
			}
		}
	}
	for _, it := range items {
		if it.LivePhoto != "" {
			continue
		}
		if !it.GPS {
			if name := virtualSource(it); hasPlace(name) {
				add(name)
			}
		}
		for _, s := range it.includedPlaces {
			add(s)
		}
	}
	return g
}

// Match returns each matching name once, even when several sources agree.
func (g *PlaceGroups) Match(it *Item, gpsName string) []string {
	var names []string
	add := func(s string) {
		if s != "" && !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	for _, s := range g.bySource[placeKey(virtualSource(it))] {
		add(s)
	}
	if it.GPS {
		for _, s := range g.bySource[placeKey(gpsName)] {
			add(s)
		}
		for _, v := range g.fences {
			f := v.Fence
			if geo.DistKm(f.Lat, f.Lon, it.Lat, it.Lon) <= f.RadiusKM {
				add(v.Name)
			}
		}
	}
	for _, s := range it.includedPlaces {
		add(g.names[placeKey(s)])
	}
	slices.Sort(names)
	return names
}

func (g *PlaceGroups) allNames(it *Item, gpsName string) []string {
	names := g.Match(it, gpsName)
	if it.Place != "" && g.names[placeKey(it.Place)] == "" {
		names = append(names, it.Place)
	}
	return names
}

// PlaceSources includes names resolved from GPS even without a city tag.
func (l *Library) PlaceSources() []string {
	known := map[string]bool{}
	for _, it := range l.Items() {
		if it.LivePhoto != "" {
			continue
		}
		known[virtualSource(it)] = true
		known[l.GeoPlace(it)] = true
	}
	var names []string
	for k := range known {
		if k != "" {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	return cleanNames(names)
}

func (it *Item) IncludedPlaces() []string { return slices.Clone(it.includedPlaces) }
