package gallery

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dgrieser/schuhkarton/internal/geo"
	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// GeoOptions configure place names from positions (geo.go).
type GeoOptions struct {
	Mode      string // "", "off", "offline" (GeoNames list) or "online" (Nominatim)
	URL       string // Nominatim base for online
	Level     string // geo.LevelTown or geo.LevelDistrict
	UserAgent string // sent to the online service and the download
	Lang      string // language of the online names, e.g. de
}

func (o GeoOptions) offline() bool { return o.Mode == "offline" }
func (o GeoOptions) online() bool  { return o.Mode == "online" && o.URL != "" }
func (o GeoOptions) level() string {
	if o.Level == geo.LevelDistrict {
		return geo.LevelDistrict
	}
	return geo.LevelTown
}

// geoStore holds what names positions: the offline list (loaded once, in
// the background) or the answers of the online service.
type geoStore struct {
	loadMu    sync.Mutex // one load at a time
	off       atomic.Pointer[geo.Offline]
	loadErr   atomic.Value // string
	loading   atomic.Bool
	memoMu    sync.Mutex
	memo      map[string]string // offline answers by spot (cheap search index rebuilds)
	online    *geo.Online
	cache     *geo.Cache   // online answers
	saved     atomic.Int64 // unix time of the last save of the answers
	flyMu     sync.Mutex
	flying    map[string]*geoCall // spots asked of the service right now
	ver       atomic.Int64        // changes with new names (search index)
	published atomic.Int64        // online names included in the gallery version
}

// geoCall is a question to the online service in flight.
type geoCall struct {
	done chan struct{}
	v    string
	err  error
}

// GeoDataPath is where the offline list is kept.
func GeoDataPath(cacheDir string) string { return filepath.Join(cacheDir, geo.DataFile) }

// initGeo sets up the online service and its job (Open).
func (l *Library) initGeo() {
	o := l.opt.Geo
	if !o.online() {
		return
	}
	l.geo.online = &geo.Online{URL: o.URL, UserAgent: o.UserAgent, Lang: o.Lang}
	// the answers of one service in one language (another starts anew)
	h := fnv.New32a()
	h.Write([]byte(o.URL + "\x00" + o.Lang))
	l.geo.cache = geo.OpenCache(filepath.Join(l.opt.CacheDir, fmt.Sprintf("geo-%08x.json", h.Sum32())))
	l.geoJob.on = true
	l.geoJob.wake = make(chan struct{}, 1)
	l.geoJob.urgentWake = make(chan struct{}, 1)
	l.geoJob.name, l.geoJob.kind = "place names", schedule.JobGeo
}

// geoOffline returns the offline list, loading it when it is there and not
// loaded yet (nil: not there, or broken).
func (l *Library) geoOffline() *geo.Offline {
	if o := l.geo.off.Load(); o != nil {
		return o
	}
	l.geo.loadMu.Lock()
	defer l.geo.loadMu.Unlock()
	if o := l.geo.off.Load(); o != nil {
		return o
	}
	p := GeoDataPath(l.opt.CacheDir)
	if !geo.Exists(p) {
		return nil
	}
	l.geo.loading.Store(true)
	defer l.geo.loading.Store(false)
	start := time.Now()
	o, err := geo.LoadOffline(p)
	if err != nil {
		l.geo.loadErr.Store(err.Error())
		l.logf("place list: %v", err)
		return nil
	}
	o.Localize(l.opt.Geo.Lang)
	l.geo.loadErr.Store("")
	l.geo.memoMu.Lock()
	l.geo.memo = map[string]string{}
	l.geo.memoMu.Unlock()
	l.geo.off.Store(o)
	l.geo.ver.Add(1)
	l.bump()
	l.logf("place list: %d places in %s", o.Len(), time.Since(start).Round(time.Millisecond))
	return o
}

// GeoReload loads the offline list again (after a download).
func (l *Library) GeoReload() {
	if !l.opt.Geo.offline() {
		return
	}
	l.geo.loadMu.Lock()
	l.geo.off.Store(nil)
	l.geo.loadMu.Unlock()
	go l.geoOffline()
}

// GeoPlace is the name of the place where a file was taken, by its
// position ("" without a position or a name for it). Offline it comes from
// the list once that is loaded, online from the answers so far.
func (l *Library) GeoPlace(it *Item) string {
	if it == nil || !it.GPS || (it.Lat == 0 && it.Lon == 0) {
		return ""
	}
	o := l.opt.Geo
	lv := o.level()
	switch {
	case o.offline():
		off := l.geo.off.Load()
		if off == nil {
			return ""
		}
		k := geo.CacheKey(it.Lat, it.Lon, lv)
		l.geo.memoMu.Lock()
		v, ok := l.geo.memo[k]
		l.geo.memoMu.Unlock()
		if ok {
			return v
		}
		if p, found := off.Nearest(it.Lat, it.Lon, lv); found {
			v = p.Name
		}
		l.geo.memoMu.Lock()
		if l.geo.memo == nil {
			l.geo.memo = map[string]string{}
		}
		l.geo.memo[k] = v
		l.geo.memoMu.Unlock()
		return v
	case o.online():
		v, _ := l.geo.cache.Get(it.Lat, it.Lon, lv)
		return v
	}
	return ""
}

// geoResolve is GeoPlace, asking the online service when it has no answer
// for the spot yet.
func (l *Library) geoResolve(ctx context.Context, it *Item) (string, error) {
	o := l.opt.Geo
	if !o.online() || !it.GPS || (it.Lat == 0 && it.Lon == 0) {
		return l.GeoPlace(it), nil
	}
	lv := o.level()
	if v, ok := l.geo.cache.Get(it.Lat, it.Lon, lv); ok {
		return v, nil
	}
	// one question per spot: the import and the background job may ask together
	k := geo.CacheKey(it.Lat, it.Lon, lv)
	l.geo.flyMu.Lock()
	if c := l.geo.flying[k]; c != nil {
		l.geo.flyMu.Unlock()
		select {
		case <-c.done:
			return c.v, c.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if v, ok := l.geo.cache.Get(it.Lat, it.Lon, lv); ok { // answered meanwhile
		l.geo.flyMu.Unlock()
		return v, nil
	}
	c := &geoCall{done: make(chan struct{})}
	if l.geo.flying == nil {
		l.geo.flying = map[string]*geoCall{}
	}
	l.geo.flying[k] = c
	l.geo.flyMu.Unlock()
	v, err := l.geo.online.Reverse(ctx, it.Lat, it.Lon, lv)
	if err == nil {
		l.geo.cache.Put(it.Lat, it.Lon, lv, v)
	}
	c.v, c.err = v, err
	l.geo.flyMu.Lock()
	delete(l.geo.flying, k)
	l.geo.flyMu.Unlock()
	close(c.done)
	if err != nil {
		return "", err
	}
	l.geo.ver.Add(1)
	// a first pass takes hours: what was asked is kept now and then
	if now := time.Now().Unix(); now-l.geo.saved.Load() >= 60 {
		l.geo.saved.Store(now)
		if err := l.saveGeoNames(); err != nil {
			l.logf("place names: %v", err)
		}
	}
	return v, nil
}

// --- online job -----------------------------------------------------------------

// Group membership can change as new GPS names arrive. Publish in batches
// and at the end of the pass, rather than invalidating /api/items per spot.
func (l *Library) saveGeoNames() error {
	if v := l.geo.ver.Load(); l.geo.published.Swap(v) != v {
		l.bump()
	}
	return l.geo.cache.Save()
}

func geoEligible(it *Item) bool {
	return it.GPS && !(it.Lat == 0 && it.Lon == 0) && it.LivePhoto == ""
}

func (l *Library) geoTask() jobTask {
	lv := l.opt.Geo.level()
	return jobTask{
		workers:  1, // the public service allows one request per second
		eligible: geoEligible,
		state: func(it *Item, _ time.Time) (bool, bool) {
			_, ok := l.geo.cache.Get(it.Lat, it.Lon, lv)
			return ok, false
		},
		one: func(ctx context.Context, it *Item) error {
			if _, err := l.geoResolve(ctx, it); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// the service, not the file: the pass pauses
				return &aiError{msg: err.Error(), transient: true}
			}
			l.geoJob.handled(false, 0)
			return nil
		},
		save:  l.saveGeoNames,
		avoid: func(*Item) bool { return false }, // reads no file
	}
}

func (l *Library) geoLoop(ctx context.Context) { l.jobLoop(ctx, &l.geoJob, l.geoTask()) }

// --- status ---------------------------------------------------------------------

// GeoStatus tells the settings page about place names.
type GeoStatus struct {
	Mode        string `json:"mode"`
	Level       string `json:"level"`
	Data        bool   `json:"data"` // the offline list is there
	DataSize    int64  `json:"dataSize,omitempty"`
	DataTime    int64  `json:"dataTime,omitempty"` // when it was downloaded
	Places      int    `json:"places,omitempty"`   // loaded
	Loading     bool   `json:"loading,omitempty"`
	Error       string `json:"error,omitempty"`
	Cached      int    `json:"cached,omitempty"` // online answers kept
	Attribution string `json:"attribution"`
}

// GeoStatus reports the state of place names.
func (l *Library) GeoStatus() GeoStatus {
	o := l.opt.Geo
	s := GeoStatus{Mode: cmpOr(o.Mode, "off"), Level: o.level(), Attribution: geo.Attribution}
	if st, err := os.Stat(GeoDataPath(l.opt.CacheDir)); err == nil && st.Size() > 0 {
		s.Data, s.DataSize, s.DataTime = true, st.Size(), st.ModTime().Unix()
	}
	if off := l.geo.off.Load(); off != nil {
		s.Places = off.Len()
	}
	s.Loading = l.geo.loading.Load()
	s.Error, _ = l.geo.loadErr.Load().(string)
	if l.geo.cache != nil {
		s.Cached = l.geo.cache.Len()
	}
	return s
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// --- search for places and addresses ------------------------------------------------

// ErrNoGeo: place names are off, or the offline list is missing.
var ErrNoGeo = errors.New("Ortsnamen sind aus oder die Ortsliste fehlt")

// GeoSearch finds positions for a place name or (online) an address.
func (l *Library) GeoSearch(ctx context.Context, q string, n int) ([]geo.Place, error) {
	o := l.opt.Geo
	if strings.TrimSpace(q) == "" {
		return nil, nil
	}
	switch {
	case o.online():
		return l.geo.online.Search(ctx, q, n, o.level())
	case o.offline():
		if off := l.geoOffline(); off != nil {
			return off.Search(q, n), nil
		}
	}
	return nil, ErrNoGeo
}

// GeoName is the place name of a position (the edit dialog); online it
// asks the service when the spot is new.
func (l *Library) GeoName(ctx context.Context, lat, lon float64) (string, error) {
	o := l.opt.Geo
	if !o.offline() && !o.online() {
		return "", ErrNoGeo
	}
	if o.offline() && l.geoOffline() == nil {
		return "", ErrNoGeo
	}
	return l.geoResolve(ctx, &Item{GPS: true, Lat: lat, Lon: lon})
}

// --- places from positions: the preview -------------------------------------------

// GeoGroup is files whose place name differs from the one their position
// gives, by both names.
type GeoGroup struct {
	Place string `json:"place"` // the place name now ("" none, or Kamera …)
	None  bool   `json:"none"`  // no real place name now
	Geo   string `json:"geo"`   // the one of the position
	// Near: no position; Geo is the place of the photos taken at the same
	// time (approximate)
	Near bool     `json:"near,omitempty"`
	IDs  []string `json:"ids"`
}

// hasPlace tells whether a place name is a real one (not Kamera, unknown …).
func hasPlace(p string) bool {
	p = strings.TrimSpace(p)
	return p != "" && !noPlace[strings.ToLower(p)]
}

// GeoGroups lists the files whose place name differs from their position's:
// those without a place name first, then the most files first.
func (l *Library) GeoGroups() []GeoGroup {
	type key struct {
		place, geo string
		near       bool
	}
	idx := map[key]int{}
	var out []GeoGroup
	items := l.Items()
	var nx *nearIndex // made when needed
	for _, it := range items {
		if it.LivePhoto != "" { // goes with its photo
			continue
		}
		g, near := l.GeoPlace(it), false
		if g == "" && l.nearCandidate(it) {
			if l.kept(CleanPlace, it) { // left without a place (Aufräumen)
				continue
			}
			if nx == nil {
				nx = l.nearIndex(items)
			}
			g, _ = nx.near(it)
			near = true
		}
		if g == "" || fold(g) == fold(it.Place) {
			continue
		}
		k := key{it.Place, g, near}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, GeoGroup{Place: it.Place, None: !hasPlace(it.Place), Geo: g, Near: near})
		}
		out[i].IDs = append(out[i].IDs, it.ID)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].None != out[b].None {
			return out[a].None
		}
		if out[a].Near != out[b].Near { // by position first, then by time
			return !out[a].Near
		}
		if len(out[a].IDs) != len(out[b].IDs) {
			return len(out[a].IDs) > len(out[b].IDs)
		}
		return out[a].Geo < out[b].Geo
	})
	return out
}

// --- imports --------------------------------------------------------------------

// geoImport gives imported files without a place name the one of their
// position (an edit, in the history like one by hand), before they are
// filed. It returns the ids after that (the edit may have filed them).
func (l *Library) geoImport(ctx context.Context, ids []string) []string {
	o := l.opt.Geo
	if !o.offline() && !o.online() {
		return ids
	}
	if o.offline() {
		l.geoOffline()
	}
	// outside the window of place names the service is not asked: only
	// what it answered before (the others wait for the preview page)
	win := l.window(schedule.JobGeo)
	failed := false // the service failed: the rest waits for the background job
	type target struct {
		name string
		near bool // by the photos of the same time
	}
	byPlace := map[target][]string{}
	var order []target
	add := func(tg target, id string) {
		if _, ok := byPlace[tg]; !ok {
			order = append(order, tg)
		}
		byPlace[tg] = append(byPlace[tg], id)
	}
	var rest []*Item // without a position: the place of the photos of the same time
	for _, id := range ids {
		it := l.Get(id)
		if it == nil || it.LivePhoto != "" || hasPlace(it.Place) {
			continue
		}
		name, err := l.GeoPlace(it), error(nil)
		if o.online() && !failed && win.Open(time.Now()) { // looked at each time: a long import may outlast it
			name, err = l.geoResolve(ctx, it)
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			failed = true
			l.logf("import: place name of %s: %v", it.Rel, err)
			continue
		}
		if name == "" {
			if !it.GPS && !l.IsDocument(it) {
				rest = append(rest, it)
			}
			continue
		}
		add(target{name, false}, id)
	}
	if l.geo.cache != nil {
		l.saveGeoNames()
	}
	if len(rest) > 0 { // the imported ones with a position count already
		nx := l.nearIndex(l.Items())
		for _, it := range rest {
			if p, _ := nx.near(it); p != "" {
				add(target{p, true}, it.ID)
			}
		}
	}
	if len(order) == 0 {
		return ids
	}
	moved := map[string]string{}
	for _, tg := range order {
		name := tg.name
		e := Edit{Place: &name, By: "Import", NoPlaceOnly: true}
		info := map[string]any{"fields": []string{"place"}, "place": name, "geo": true}
		how := "by their position"
		if tg.near {
			info["near"] = true
			how = "by the photos of the same time"
		}
		op, err := l.Enqueue(OpEdit, "Import", true, EditArgs{IDs: byPlace[tg], Edit: e, Info: info})
		if err != nil {
			l.logf("import: place %s: %v", name, err)
			continue
		}
		l.logf("import: %d files at %s (%s)", len(byPlace[tg]), name, how)
		if op = l.WaitOp(ctx, op.ID, 30*time.Minute); op != nil && op.Res != nil {
			for a, b := range op.Res.IDs {
				moved[a] = b
			}
		}
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := moved[id]; ok {
			id = n
		}
		out = append(out, id)
	}
	return out
}

// placeText is the place name and, when it differs, the one of the
// position: both are searched.
func placeText(place, geo string) string {
	if geo == "" || fold(geo) == fold(place) {
		return place
	}
	return place + " " + geo
}
