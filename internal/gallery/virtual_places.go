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
	Name    string       `json:"name"`
	Sources []string     `json:"sources,omitempty"`
	Aliases []string     `json:"aliases,omitempty"`
	Renamed bool         `json:"renamed,omitempty"` // preserve even a casing-only rename on reset
	Fences  []PlaceFence `json:"fences,omitempty"`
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
	var stored []struct {
		VirtualPlace
		Fence *PlaceFence `json:"fence"` // v1.2.60 had one optional circle
	}
	b, err := os.ReadFile(filepath.Join(l.opt.CacheDir, virtualFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, &stored)
	}
	if err != nil {
		l.logf("%s: %v", virtualFile, err)
		return
	}
	rules := make([]VirtualPlace, 0, len(stored))
	for _, v := range stored {
		if v.Fence != nil {
			v.Fences = append(v.Fences, *v.Fence)
		}
		rules = append(rules, v.VirtualPlace)
	}
	l.virtual.Store(&rules)
}

// SaveVirtualPlace edits the additional matches. Former names belong to
// the place itself and survive both ordinary edits and a reset.
func (l *Library) SaveVirtualPlace(v VirtualPlace, reset bool) error {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		return errors.New("Ortsname fehlt")
	}
	v.Fences = slices.Clone(v.Fences)
	for _, f := range v.Fences {
		if !(math.Abs(f.Lat) <= 90 && math.Abs(f.Lon) <= 180 && f.RadiusKM > 0 && f.RadiusKM <= 20040) {
			return errors.New("Ungültiger GPS-Bereich")
		}
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	v.Renamed = false
	var aliases []string
	var rules []VirtualPlace
	if cur := l.virtual.Load(); cur != nil {
		for _, r := range *cur {
			if placeKey(r.Name) == placeKey(v.Name) {
				aliases, v.Renamed = r.Aliases, r.Renamed
				continue
			}
			if slices.ContainsFunc(r.Aliases, func(a string) bool { return placeKey(a) == placeKey(v.Name) }) {
				return errors.New("Dieser Name gehört bereits zu einem anderen virtuellen Ort.")
			}
			rules = append(rules, r)
		}
	}
	// A dialog opened before a merge must not discard the newly
	// inherited circles or sources when saving the surviving place.
	if !slices.Equal(v.Aliases, aliases) {
		return errors.New("Ort wurde geändert. Bitte neu laden.")
	}
	v.Aliases = aliases
	if reset {
		v.Sources, v.Fences = nil, nil
	}
	if !reset || v.Renamed || len(v.Aliases) > 0 {
		rules = append(rules, normalizePlace(v))
	}
	return l.writeVirtualPlaces(rules)
}

// The first spelling wins. A name already matched by an alias does not
// also need a user-selectable source.
func normalizePlace(v VirtualPlace) VirtualPlace {
	names := cleanNames(append([]string{v.Name}, v.Aliases...))
	v.Aliases = names[1:]
	v.Sources = cleanNames(append(names, v.Sources...))[len(names):]
	return v
}

// RenamePlaces moves one or more virtual places to a single name. Resolve
// old names at read time so imports, history, trash and queued edits all
// follow the same mapping. No individual files or overrides need rewriting.
func (l *Library) RenamePlaces(from []string, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("Ortsname fehlt")
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	g := l.PlaceGroups(l.Items())
	selected := map[string]bool{}
	v := VirtualPlace{Name: name, Renamed: true}
	for _, old := range cleanNames(from) {
		key := placeKey(old)
		if placeKey(g.names[key]) != key {
			return errors.New("Ort nicht mehr verfügbar. Bitte neu laden.")
		}
		selected[key] = true
		v.Aliases = append(v.Aliases, g.names[key])
	}
	if len(selected) == 0 {
		return errors.New("Ortsname fehlt")
	}
	if other := g.names[placeKey(name)]; other != "" && !selected[placeKey(other)] {
		return errors.New("Dieser Name gehört bereits zu einem anderen virtuellen Ort.")
	}
	var rules []VirtualPlace
	for _, r := range g.Rules {
		if !selected[placeKey(r.Name)] {
			rules = append(rules, r)
			continue
		}
		v.Aliases = append(v.Aliases, r.Aliases...)
		v.Sources = append(v.Sources, r.Sources...)
		for _, f := range r.Fences {
			if !slices.Contains(v.Fences, f) {
				v.Fences = append(v.Fences, f)
			}
		}
	}
	return l.writeVirtualPlaces(append(rules, normalizePlace(v)))
}

func (l *Library) writeVirtualPlaces(rules []VirtualPlace) error {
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
	Aliases  map[string]string
	names    map[string]string
	bySource map[string][]string
	fences   []VirtualPlace
}

func (l *Library) PlaceGroups(items []*Item) *PlaceGroups {
	g := &PlaceGroups{Aliases: map[string]string{}, names: map[string]string{}, bySource: map[string][]string{}}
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
			// Include the preferred spelling for case-only renames.
			g.Aliases[placeKey(v.Name)] = v.Name
			for _, alias := range v.Aliases {
				k := placeKey(alias)
				g.names[k], g.Aliases[k] = v.Name, v.Name
				g.bySource[k] = append(g.bySource[k], v.Name)
			}
			for _, s := range v.Sources {
				k := placeKey(s)
				g.bySource[k] = append(g.bySource[k], v.Name)
			}
			if len(v.Fences) > 0 {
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
			for _, f := range v.Fences {
				if geo.DistKm(f.Lat, f.Lon, it.Lat, it.Lon) <= f.RadiusKM {
					add(v.Name)
					break
				}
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
