package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
	"github.com/dgrieser/schuhkarton/internal/geo"
)

// geoRoutes: finding positions for place names and addresses, and the
// preview of place names from positions.
func (s *Server) geoRoutes(mux *http.ServeMux, admin func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/admin/geo/search", admin(s.geoSearch))
	mux.HandleFunc("GET /api/admin/geo/groups", admin(s.geoGroups))
	mux.HandleFunc("GET /api/admin/geo/name", admin(s.geoName))
}

func (s *Server) geoName(w http.ResponseWriter, r *http.Request) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		http.Error(w, "lat und lon erwartet", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	name, err := s.lib.GeoName(ctx, lat, lon)
	if err != nil {
		writeJSON(w, r, map[string]any{"name": "", "error": err.Error()})
		return
	}
	writeJSON(w, r, map[string]any{"name": name})
}

func (s *Server) geoSearch(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > 20 {
		n = 8
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	ps, err := s.lib.GeoSearch(ctx, r.URL.Query().Get("q"), n)
	if err != nil {
		writeJSON(w, r, map[string]any{"places": []geo.Place{}, "error": err.Error(), "off": errors.Is(err, gallery.ErrNoGeo)})
		return
	}
	if ps == nil {
		ps = []geo.Place{}
	}
	writeJSON(w, r, map[string]any{"places": ps})
}

func (s *Server) geoGroups(w http.ResponseWriter, r *http.Request) {
	g := s.lib.GeoGroups()
	if g == nil {
		g = []gallery.GeoGroup{}
	}
	writeJSON(w, r, map[string]any{"groups": g, "status": s.lib.GeoStatus(), "version": s.lib.Version()})
}

// geoDownload is the download of the offline place list from the settings
// page.
type geoDownload struct {
	mu          sync.Mutex
	running     bool
	done, total int64
	err         string
	finished    int64 // unix time of the last end
}

// geoDir is the cache folder the page names (the one chosen, maybe not
// saved yet), else the one of the settings.
func (s *Setup) geoDir(dir string) (string, error) {
	if dir == "" {
		return s.o.Config().Cache.Dir, nil
	}
	dir = config.ExpandHome(dir)
	if !filepath.IsAbs(dir) {
		return "", errors.New("Cache-Ordner: Pfad muss absolut sein")
	}
	return filepath.Clean(dir), nil
}

func (s *Setup) geoState(w http.ResponseWriter, r *http.Request) {
	dir, err := s.geoDir(r.URL.Query().Get("dir"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	d := &s.geoDL
	d.mu.Lock()
	res := map[string]any{"running": d.running, "done": d.done, "total": d.total, "error": d.err, "finished": d.finished,
		"attribution": geo.Attribution, "url": geo.DataURL}
	d.mu.Unlock()
	if st, err := os.Stat(gallery.GeoDataPath(dir)); err == nil && st.Size() > 0 {
		res["data"], res["size"], res["time"] = true, st.Size(), st.ModTime().Unix()
	}
	writeJSON(w, r, res)
}

func (s *Setup) geoFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dir string `json:"dir"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dir, err := s.geoDir(req.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	d := &s.geoDL
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		writeJSON(w, r, map[string]any{"ok": true})
		return
	}
	d.running, d.done, d.total, d.err = true, 0, -1, ""
	d.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		err := geo.Download(ctx, dir, s.o.GeoUserAgent, func(done, total int64) {
			d.mu.Lock()
			d.done, d.total = done, total
			d.mu.Unlock()
		})
		d.mu.Lock()
		d.running, d.finished = false, time.Now().Unix()
		if err != nil {
			d.err = err.Error()
		}
		d.mu.Unlock()
		if err == nil && s.o.GeoReload != nil && filepath.Clean(dir) == filepath.Clean(s.o.Config().Cache.Dir) {
			s.o.GeoReload()
		}
	}()
	writeJSON(w, r, map[string]any{"ok": true})
}
