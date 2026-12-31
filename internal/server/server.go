// Package server exposes a gallery.Library over HTTP: the web UI, a JSON API
// and the cached thumbnails, previews and originals.
package server

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/auth"
	"github.com/dgrieser/schuhkarton/internal/backup"
	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
	"github.com/dgrieser/schuhkarton/internal/version"
	"github.com/dgrieser/schuhkarton/web"
)

// Options configure the gallery server.
type Options struct {
	Lib    *gallery.Library
	Config *config.Config
	Token  string         // required from clients when set (link ?t=, then a cookie)
	WebDir string         // serve the UI from this folder instead of the embedded copy
	Setup  http.Handler   // settings page and its API (/setup, /api/setup/)
	Backup *backup.Runner // nil without a backup folder
	Users  *auth.Store    // accounts and sessions
}

// Server serves one library.
type Server struct {
	lib    *gallery.Library
	backup *backup.Runner
	cfg    *config.Config
	users  *auth.Store
	token  string
	ctx    context.Context
	list   itemCache
	files  fs.FS // UI files: embedded, or a folder during development
}

// New creates the HTTP handler.
func New(ctx context.Context, o Options) http.Handler {
	s := &Server{lib: o.Lib, backup: o.Backup, cfg: o.Config, users: o.Users, token: o.Token, ctx: ctx, files: UIFiles(o.WebDir)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", assetHandler(s.files)))
	mux.Handle("GET /favicon.ico", faviconHandler(s.files, func() config.UI { return s.cfg.UI }))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/active", func(w http.ResponseWriter, r *http.Request) {
		s.lib.Visitors.Activity(35 * time.Second)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/items", s.items)
	mux.HandleFunc("GET /api/item/{id}", s.item)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/suggest", s.suggest)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("POST /api/events/merge", s.requireUser(s.mergeEvents))
	mux.HandleFunc("GET /api/events/{id}", s.event)
	mux.HandleFunc("POST /api/events/{id}", s.requireUser(s.editEvent))
	mux.HandleFunc("GET /api/facets", s.facets)
	mux.HandleFunc("GET /api/places", s.places)
	mux.HandleFunc("GET /api/albums", s.albums)
	mux.HandleFunc("GET /api/people", s.people)
	mux.HandleFunc("POST /api/people/{id}", s.requireUser(s.namePerson))
	mux.HandleFunc("GET /api/people/{id}/portrait", s.requireUser(s.portrait))
	mux.HandleFunc("POST /api/people/{id}/portrait", s.requireUser(s.portrait))
	mux.HandleFunc("GET /api/people/hidden", s.requireUser(s.hiddenPeople))
	mux.HandleFunc("POST /api/people/hidden/{id}/show", s.requireUser(s.showHidden))
	mux.HandleFunc("POST /api/face/{id}/{idx}", s.requireUser(s.labelFace))
	mux.HandleFunc("POST /api/faces/labels", s.requireUser(s.restoreFaceLabels))
	mux.HandleFunc("GET /api/faces/quiz", s.requireUser(s.quizFaces))
	mux.HandleFunc("GET /api/faces/quiz/list", s.requireUser(s.quizReview))
	mux.HandleFunc("POST /api/faces/quiz/list", s.requireUser(s.quizReview))
	mux.HandleFunc("POST /api/faces/quiz/apply", s.requireUser(s.applyQuizSelection))
	mux.HandleFunc("POST /api/faces/hints", s.requireUser(s.restoreHints))
	mux.HandleFunc("POST /api/items/people", s.itemsPeople)
	mux.HandleFunc("POST /api/items/people/{id}", s.requireUser(s.labelPersonIn))
	mux.HandleFunc("POST /api/face/{id}/add", s.requireUser(s.addFace))
	mux.HandleFunc("POST /api/faces/{id}/check", s.requireAdmin(s.checkPhotoFaces))
	mux.HandleFunc("POST /api/faces/{id}/approve", s.requireUser(s.approveFaces))
	mux.HandleFunc("GET /api/faces/rethink", s.requireAdmin(s.rethinkCount))
	mux.HandleFunc("POST /api/faces/rethink", s.requireAdmin(s.rethinkFaces))
	mux.HandleFunc("GET /api/faces/rematch", s.requireAdmin(s.rematchCount))
	mux.HandleFunc("POST /api/faces/rematch", s.requireAdmin(s.rematchNames))
	mux.HandleFunc("POST /api/people/{id}/rematch", s.requireUser(s.rematchPerson))
	mux.HandleFunc("POST /api/face/{id}/suggest", s.requireUser(s.suggestForBox))
	mux.HandleFunc("GET /api/face/{id}/{idx}/suggest", s.requireUser(s.suggestForFace))
	mux.HandleFunc("POST /api/face/{id}/{idx}/rotate", s.requireAdmin(s.rotateFace))
	mux.HandleFunc("POST /api/fav", s.requireUser(s.fav))
	mux.HandleFunc("POST /api/rescan", s.requireAdmin(s.rescan))
	mux.HandleFunc("POST /api/zip", s.zip)
	mux.HandleFunc("GET /api/backup", s.backupStatus)
	mux.HandleFunc("POST /api/backup/run", s.requireAdmin(s.backupRun))
	mux.HandleFunc("GET /t/{id}/{variant}", s.thumb)
	mux.HandleFunc("GET /f/{id}/{idx}", s.face)
	mux.HandleFunc("GET /fr/{id}/{ms}", s.frame)
	mux.HandleFunc("GET /o/{id}", s.original)
	mux.HandleFunc("GET /print/{id}", s.print)
	mux.HandleFunc("GET /v/{id}", s.video)
	mux.HandleFunc("GET /v/{id}/hls/{version}/{file}", s.adaptiveVideo)
	s.accountRoutes(mux)
	s.socialRoutes(mux)
	s.trashRoutes(mux)
	s.adminRoutes(mux, s.requireAdmin)
	s.cleanupRoutes(mux, s.requireAdmin)
	s.geoRoutes(mux, s.requireAdmin)
	s.rulesRoutes(mux, s.requireAdmin)
	if o.Setup != nil {
		mux.Handle("/setup", o.Setup)
		mux.Handle("/api/setup/", o.Setup)
	}
	return slowLog(s.gate(mux))
}

// UIFiles returns the embedded UI, or dir during development.
func UIFiles(dir string) fs.FS {
	if dir != "" {
		return os.DirFS(dir)
	}
	return web.FS
}

// --- helpers ------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	if len(b) > 1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		zw.Write(b)
		zw.Close()
		return
	}
	w.Write(b)
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func round(f float64, n int) float64 {
	p := math.Pow10(n)
	return math.Round(f*p) / p
}

// --- static -------------------------------------------------------------------

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.files, "index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b = withLogo(withLang(b, s.cfg.UI.Language), currentLogo(s.cfg.UI, true))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

// withLang tells the page the configured default language (auto, de, en);
// a viewer's own choice in the browser wins.
func withLang(page []byte, lang string) []byte {
	if lang == "" {
		lang = "auto"
	}
	return bytes.Replace(page, []byte(`<html lang="de"`), []byte(`<html lang="de" data-lang="`+lang+`"`), 1)
}

func assetHandler(files fs.FS) http.Handler {
	fsrv := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fsrv.ServeHTTP(w, r)
	})
}

// --- API ----------------------------------------------------------------------

// config tells the UI what it needs to know about this installation.
func (s *Server) config(w http.ResponseWriter, r *http.Request) {
	c := s.cfg
	if id := identityOf(r); id.user == nil && !(c.Access.Anonymous && id.keyOK) {
		// the login page only needs the look
		writeJSON(w, r, map[string]any{"title": c.UI.Title, "theme": c.UI.Theme})
		return
	}
	writeJSON(w, r, map[string]any{
		"title": c.UI.Title, "theme": c.UI.Theme, "mapTiles": c.UI.MapTiles, "mapAttribution": c.UI.MapAttribution,
		"faces": c.Faces.Mode, "videoPreviews": c.Media.VideoPreviews, "transcode": c.Media.Transcode, "ai": c.AI.Mode, "ocr": c.AI.OCR, "speech": c.AI.Speech, "geo": c.Geo.Mode,
		"presets": c.Media.Presets, "adaptive": c.Media.Adaptive, "adaptiveFallback": c.Media.AdaptiveFallback,
		"preferCopy": c.Media.PreferCopy, "playbackHEVC": c.Media.Playback.Codec == "hevc", "playbackKey": s.lib.PlaybackKey(s.lib.PlaybackVariant()),
		"version": version.String(), "folders": len(c.Library.Folders),
		"writeFiles": c.Library.WriteFiles, "writeMetadata": c.Library.WriteMetadata, "trashDays": c.Library.TrashDays,
		"docs": s.lib.DocsOn(), "check": s.lib.CheckOn(),
	})
}

// facets lists what the filter panel offers: years, places, cameras, categories.
func (s *Server) facets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, s.lib.Facets(r.URL.Query().Get("lang")))
}

func (s *Server) backupStatus(w http.ResponseWriter, r *http.Request) {
	if s.backup == nil {
		writeJSON(w, r, backup.Status{})
		return
	}
	b := s.backup.Status()
	if !isAdmin(r) {
		// the folder and raw file errors are for admins only, as in /api/status
		b.Dir, b.Error = "", ""
	}
	writeJSON(w, r, b)
}

func (s *Server) backupRun(w http.ResponseWriter, r *http.Request) {
	if s.backup == nil {
		http.Error(w, "kein Sicherungsordner eingestellt", http.StatusBadRequest)
		return
	}
	s.backup.Trigger()
	writeJSON(w, r, map[string]any{"ok": true})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st := s.lib.Status()
	admin := isAdmin(r)
	if !admin {
		st.Import, st.Unreadable = nil, nil // folder paths and file errors are for admins
		// that something failed shows to everybody, what exactly (addresses
		// of services, paths) only to admins
		for _, e := range []*string{&st.FaceErr, &st.AIError, &st.OCRError, &st.SpeechError, &st.XMPError, &st.CheckError, &st.DateError, &st.RulesError, &st.GeoError} {
			if *e != "" {
				*e = "Fehler"
			}
		}
	}
	res := map[string]any{"status": st, "scanning": s.lib.Scanning()}
	if s.backup != nil {
		b := s.backup.Status()
		if !admin {
			b.Dir, b.Error = "", ""
		}
		res["backup"] = b
	}
	writeJSON(w, r, res)
}

type compactItem struct {
	VP     []string `json:"vp,omitempty"`
	ID     string   `json:"id"`
	K      uint8    `json:"k"`
	T      int64    `json:"t"`
	A      float64  `json:"a"`
	V      string   `json:"v"`
	La     float64  `json:"la,omitempty"`
	Lo     float64  `json:"lo,omitempty"`
	P      string   `json:"p,omitempty"`
	Al     string   `json:"al"`
	C      string   `json:"c,omitempty"`
	D      float64  `json:"d,omitempty"`
	HEVC   bool     `json:"hevc,omitempty"` // the video, or the video paired with this photo
	Cv     bool     `json:"cv,omitempty"`   // no browser plays it (Motion JPEG, WMV, AVI …): play the H.264 copy
	Lv     string   `json:"lv,omitempty"`
	Lk     string   `json:"lk,omitempty"`
	F      bool     `json:"f,omitempty"`
	X      bool     `json:"x,omitempty"`
	Pp     []string `json:"pp,omitempty"`
	Po     []string `json:"po,omitempty"` // people with a face not approved here
	Approx bool     `json:"ap,omitempty"`
	Doc    bool     `json:"dc,omitempty"`
	Notes  int      `json:"nt,omitempty"`  // number of notes
	Bad    string   `json:"bad,omitempty"` // a damaged video: why (gallery.DamageTruncated …)
}

// Keep only the last compressed list. Favorites are private to the account.
// Hash the response itself: library versions can repeat across restarts.
type itemCache struct {
	mu      sync.Mutex
	user    string
	version int64
	body    []byte
	tag     string
}

func (s *Server) items(w http.ResponseWriter, r *http.Request) {
	user := userName(r)
	w.Header().Set("Vary", "Cookie, Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, r, s.buildItems(user, s.lib.Version()))
		return
	}
	c := &s.list
	c.mu.Lock()
	version := s.lib.Version()
	if c.body == nil || c.version != version || c.user != user {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		err := json.NewEncoder(zw).Encode(s.buildItems(user, version))
		zw.Close()
		if err != nil {
			c.mu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		c.body, c.user, c.version = buf.Bytes(), user, version
		c.tag = fmt.Sprintf(`"%x"`, sha256.Sum256(c.body))
	}
	body, tag := c.body, c.tag
	c.mu.Unlock() // a slow Wi-Fi connection must never block another reader
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", tag)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, "items.json", time.Time{}, bytes.NewReader(body))
}

func (s *Server) buildItems(user string, version int64) any {
	items := s.lib.Items()
	groups := s.lib.PlaceGroups(items)
	approvalOf := s.lib.FaceApprovals()
	out := make([]compactItem, 0, len(items))
	for _, it := range items {
		if it.LivePhoto != "" {
			continue
		}
		c := compactItem{ID: it.ID, K: uint8(it.Kind), T: it.Taken, A: round(it.Aspect, 3), V: it.Key()[:8],
			VP: groups.Match(it, s.lib.GeoPlace(it)), P: it.Place, Al: s.lib.AlbumOf(it), C: it.Category, D: round(it.Duration, 1),
			F: s.lib.IsFav(user, it), X: it.Desc != "", Approx: gallery.ApproxDate(it.TakenSrc),
			Doc: s.lib.IsDocument(it), Notes: s.lib.NoteCount(it)}
		if it.GPS {
			c.La, c.Lo = round(it.Lat, 5), round(it.Lon, 5)
		}
		if it.Kind == gallery.Video {
			c.HEVC, c.Bad = it.HEVC(), it.Damaged
			c.Cv = !c.HEVC && it.NeedsPlayableCopy()
		}
		if it.LiveVideo != "" && !it.Crop.On() { // cropped: a still (the video would show all of it)
			if lv := s.lib.Get(it.LiveVideo); lv != nil {
				c.Lv, c.Lk, c.HEVC = lv.ID, lv.Key()[:8], lv.HEVC()
				c.Cv = !c.HEVC && lv.NeedsPlayableCopy()
			}
		}
		approved, whole := approvalOf(it)
		seen, open := map[string]bool{}, map[string]bool{}
		for i := range approved {
			pid, _ := s.lib.FacePerson(it.ID, i)
			if pid == "" {
				continue
			}
			if !seen[pid] {
				seen[pid] = true
				c.Pp = append(c.Pp, pid)
			}
			if !whole && !approved[i] && !open[pid] {
				open[pid] = true
				c.Po = append(c.Po, pid)
			}
		}
		out = append(out, c)
	}
	return map[string]any{"version": version, "items": out, "placeAliases": groups.Aliases}
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	// A review tab checking for a missing item needs no face crops or metadata.
	if r.Method == http.MethodHead {
		if s.lib.PendingTrash(it.ID) {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	type face struct {
		X, Y, W, H float32
		Idx        int     `json:"idx"`
		Person     string  `json:"person,omitempty"`
		Name       string  `json:"name,omitempty"`
		Manual     bool    `json:"manual,omitempty"`
		T          float32 `json:"t,omitempty"` // video: the second it was found at
		V          string  `json:"v"`           // version of the crop: changes with the box
		// OK: approved (by hand, by a name or drawn by hand); Mine: approved
		// with "Bestätigen", so it can be taken back
		OK   bool `json:"ok,omitempty"`
		Mine bool `json:"mine,omitempty"`
	}
	var faces []face
	approved, itemOK := s.lib.FaceApproval(it)
	whole, redo := s.lib.FaceFlags(it)
	for i, f := range s.lib.ItemFaces(it) {
		if s.lib.IsNoFace(it.ID, i) || f.Cut() {
			continue // marked as no face, or cut away by a crop
		}
		fc := face{X: f.X, Y: f.Y, W: f.W, H: f.H, Idx: i, Manual: f.Manual, T: f.T, Mine: f.OK}
		fc.OK = i < len(approved) && approved[i]
		var made int64 // a crop made again in the same box: another version
		if st, err := os.Stat(s.lib.FacePath(it, i)); err == nil {
			made = st.ModTime().UnixNano()
		}
		fc.V = strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(fmt.Sprint(f.X, f.Y, f.W, f.H, f.T, made)))), 36)
		fc.Person, fc.Name = s.lib.FacePerson(it.ID, i) // a name just given shows before grouping caught up
		faces = append(faces, fc)
	}
	ext := strings.ToLower(path.Ext(it.Rel))
	// where the file is on this machine is for admins; others see it inside its library folder
	where := path.Join(s.lib.RootName(it), it.Rel)
	if isAdmin(r) {
		where = s.lib.Path(it)
	}
	res := map[string]any{
		"id": it.ID, "kind": it.Kind, "name": path.Base(it.Rel), "album": s.lib.AlbumOf(it), "rel": it.Rel,
		"root": s.lib.RootName(it), "path": where, "size": it.Size, "mtime": it.MTime,
		"metaTaken": it.MetaTaken, "taken": it.Taken, "takenSrc": it.TakenSrc, "w": it.W, "h": it.H, "aspect": it.Aspect,
		"gps": it.GPS, "lat": it.Lat, "lon": it.Lon, "alt": it.Alt,
		"make": it.Make, "model": it.Model, "lens": it.Lens, "software": it.Software,
		"fnumber": it.FNumber, "exposure": it.Exposure, "iso": it.ISO, "focal": it.Focal,
		"duration": it.Duration, "codec": it.Codec, "ext": ext,
		"desc": it.Desc, "keywords": it.Keywords, "place": it.Place, "category": it.Category,
		"live": it.LiveVideo, "fav": s.lib.IsFav(userName(r), it), "faces": faces, "v": it.Key()[:8],
		"includedPlaces": it.IncludedPlaces(),
		"events":         s.lib.EventLinks(it.ID),
		"facesOK":        itemOK, "facesMine": whole, "faceRedo": redo,
	}
	if ed := s.lib.EditedFields(it); len(ed) > 0 {
		res["edited"] = ed
	}
	if it.Crop.On() {
		res["crop"] = it.Crop
	}
	res["notes"] = notesOut(s.lib.NotesOf(it))
	if g := s.lib.GeoPlace(it); g != "" {
		res["geoPlace"] = g
	}
	if a := s.lib.AIOf(it); a != nil {
		res["ai"] = map[string]any{"de": a.De, "en": a.En, "tagsDe": a.TagsDe, "tagsEn": a.TagsEn, "people": a.People, "model": a.Model}
	}
	if o := s.lib.OCROf(it); o != nil && o.Text != "" {
		res["ocr"] = o.Text
		// translations: the text in the viewer's language
		for k, v := range map[string]string{"ocrLang": o.Lang, "ocrDe": o.De, "ocrEn": o.En} {
			if v != "" {
				res[k] = v
			}
		}
	}
	if s.lib.OCRApplies(it) {
		res["ocrOn"] = true // admins can have it read again, also without text so far
	}
	if t := s.lib.SpeechText(it); t != "" {
		res["speech"] = t
	}
	if s.lib.SpeechApplies(it) {
		res["speechOn"] = true
	}
	if it.Kind == gallery.Video && s.cfg.Media.Transcode && !it.PlaysEverywhere() {
		res["mp4"] = true // can be downloaded as the MP4 made for browsers (/v/{id}?h264=1&dl=1)
	}
	if it.LiveVideo != "" {
		if lv := s.lib.Get(it.LiveVideo); lv != nil {
			res["liveV"] = lv.Key()[:8]
			res["liveCodec"] = lv.Codec
		}
	}
	writeJSON(w, r, res)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	t0 := time.Now()
	hits, events := s.lib.SearchGallery(q, userName(r), r.URL.Query().Get("lang"))
	if len(hits) > 20000 {
		hits = hits[:20000]
	}
	writeJSON(w, r, map[string]any{"q": q, "hits": hits, "events": events, "ms": time.Since(t0).Milliseconds()})
}

func (s *Server) suggest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, s.lib.Suggest(r.URL.Query().Get("q"), r.URL.Query().Get("lang")))
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	events, ready := s.lib.Events()
	writeJSON(w, r, map[string]any{"events": events, "ready": ready})
}
func (s *Server) mergeEvents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs   []string `json:"ids"`
		Title string   `json:"title"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, "Invalid event", http.StatusBadRequest)
		return
	}
	event, err := s.lib.MergeEvents(req.IDs, req.Title)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, r, event)
}

func (s *Server) event(w http.ResponseWriter, r *http.Request) {
	events, _ := s.lib.Events()
	for _, e := range events {
		if e.ID == r.PathValue("id") {
			writeJSON(w, r, e)
			return
		}
	}
	http.NotFound(w, r)
}
func (s *Server) editEvent(w http.ResponseWriter, r *http.Request) {
	var req gallery.EventEdit
	if err := readJSON(r, &req); err != nil {
		http.Error(w, "Invalid event", 400)
		return
	}
	if err := s.lib.EditEvent(r.PathValue("id"), req); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, r, map[string]bool{"ok": true})
}

func (s *Server) places(w http.ResponseWriter, r *http.Request) { writeJSON(w, r, s.lib.Places()) }
func (s *Server) albums(w http.ResponseWriter, r *http.Request) { writeJSON(w, r, s.lib.Albums()) }

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	st := s.lib.Status()
	if st.FaceErr != "" && !isAdmin(r) {
		st.FaceErr = "Fehler" // the text names the address of the face service
	}
	writeJSON(w, r, map[string]any{"people": s.lib.People(), "pending": s.lib.PendingNames(), "info": s.lib.PeopleInfo(), "mode": st.FaceMode, "detection": st.FaceOK,
		"recognition": st.FaceRec, "error": st.FaceErr, "faces": st.Faces, "faceTodo": st.FaceTodo})
}

func (s *Server) portrait(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := s.lib.Person(id)
	if p == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == "GET" {
		writeJSON(w, r, map[string]any{"faces": p.Portraits()})
		return
	}
	var req struct {
		Face *gallery.FaceRef `json:"face"`
	}
	if readJSON(r, &req) != nil || s.lib.SetPortrait(id, req.Face) != nil {
		http.Error(w, "Invalid portrait", 400)
		return
	}
	writeJSON(w, r, map[string]bool{"ok": true})
}

func (s *Server) namePerson(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	old, items := s.personBefore(id)
	if strings.TrimSpace(req.Name) == "-" { // no face: a group of misdetections
		prev, err := s.lib.NoFacePerson(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.recordFaces(r, items, map[string]any{"op": "noface", "from": old, "n": len(prev)}, prev)
		writeJSON(w, r, map[string]any{"ok": true, "undo": prev})
		return
	}
	if strings.TrimSpace(req.Name) == "~" {
		hid, err := s.lib.HidePerson(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.lib.Record(gallery.Change{By: userName(r), Kind: gallery.ChHide, Items: items, Info: map[string]any{"from": old}}, map[string]string{"hid": hid})
		writeJSON(w, r, map[string]any{"ok": true, "hidden": hid})
		return
	}
	before := s.lib.PersonLabels(id)
	if err := s.lib.NamePerson(id, req.Name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.recordFaces(r, items, map[string]any{"op": faceOp(req.Name), "from": old, "to": strings.TrimSpace(req.Name), "n": len(before)}, before)
	writeJSON(w, r, map[string]any{"ok": true})
}

// personBefore returns a person's name and some of its items, for the history.
func (s *Server) personBefore(id string) (string, []string) {
	p := s.lib.Person(id)
	if p == nil {
		return "", nil
	}
	items := p.Items
	if len(items) > 24 {
		items = items[:24]
	}
	return p.Name, append([]string(nil), items...)
}

// faceOp names what a face label does: a name, not this person, hidden, no face.
func faceOp(name string) string {
	switch strings.TrimSpace(name) {
	case "":
		return "not"
	case "-":
		return "noface"
	case "~":
		return "hide"
	}
	return "name"
}

// recordFaces keeps a change of face names with the labels before.
func (s *Server) recordFaces(r *http.Request, items []string, info map[string]any, before map[string]string) {
	if len(items) == 0 {
		seen := map[string]bool{}
		for k := range before {
			if id, _, ok := strings.Cut(k, ":"); ok && !seen[id] && len(items) < 24 {
				seen[id] = true
				items = append(items, id)
			}
		}
	}
	s.lib.Record(gallery.Change{By: userName(r), Kind: gallery.ChFaces, Items: items, Info: info}, before)
}

// hiddenPeople lists the groups hidden with "Ausblenden".
func (s *Server) hiddenPeople(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, map[string]any{"hidden": s.lib.HiddenPeople()})
}

func (s *Server) showHidden(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.ShowHidden(r.PathValue("id")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.lib.Record(gallery.Change{By: userName(r), Kind: gallery.ChShow}, nil)
	writeJSON(w, r, map[string]any{"ok": true})
}

func (s *Server) labelFace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		// Group: the rest of the face's group gets the name as a hint (a quick
		// round: one answer names the group, not approved)
		Group bool `json:"group"`
		// Not: the face is not this person (whoever it is grouped with now)
		Not string `json:"not"`
		// NoneNamed: the face is none of the people named now (with Group: its
		// group's faces too)
		NoneNamed bool `json:"noneNamed"`
	}
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil || readJSON(r, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// a quick round waits for every answer: where a slow one waited goes to the log
	sw := newStopwatch()
	defer sw.logSlow("face label", 2*time.Second)
	if it := s.lib.Get(r.PathValue("id")); it == nil || idx < 0 || idx >= len(s.lib.ItemFaces(it)) {
		http.Error(w, "unknown face", http.StatusBadRequest)
		return
	}
	sw.lap("item")
	person := s.lib.PersonOf(r.PathValue("id"), idx)
	old, _ := s.personBefore(person)
	sw.lap("person")
	if req.NoneNamed {
		prev, err := s.lib.RejectNamed(r.PathValue("id"), idx, req.Group)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.recordFaces(r, nil, map[string]any{"op": "nonenamed", "from": old, "n": len(prev)}, prev)
		writeJSON(w, r, map[string]any{"ok": true, "undo": prev, "n": len(prev)})
		return
	}
	if req.Not != "" {
		prev, err := s.lib.RejectFace(r.PathValue("id"), idx, req.Not)
		sw.lap("reject")
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		key := r.PathValue("id") + ":" + strconv.Itoa(idx)
		s.recordFaces(r, []string{r.PathValue("id")}, map[string]any{"op": faceOp(""), "from": old, "to": "", "n": 1}, map[string]string{key: prev})
		sw.lap("history")
		writeJSON(w, r, map[string]any{"ok": true, "undo": map[string]string{key: prev}})
		return
	}
	var hints map[string]string
	if req.Group && person != "" {
		// before the label: the group as it is now
		if h, err := s.lib.HintGroup(person, req.Name, gallery.FaceRef{Item: r.PathValue("id"), Idx: idx}); err == nil {
			hints = h
		}
	}
	sw.lap("hints")
	prev, err := s.lib.LabelFace(r.PathValue("id"), idx, req.Name)
	sw.lap("label")
	if err != nil {
		if hints != nil {
			s.lib.RestoreHints(hints)
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	key := r.PathValue("id") + ":" + strconv.Itoa(idx)
	before := map[string]string{key: prev}
	for k, h := range hints { // undone with it in the history
		before[gallery.HintUndoPrefix+k] = h
	}
	s.recordFaces(r, []string{r.PathValue("id")}, map[string]any{"op": faceOp(req.Name), "from": old, "to": strings.TrimSpace(req.Name), "n": 1 + len(hints)}, before)
	sw.lap("history")
	// what the face had, for undo (and the hints of its group before)
	res := map[string]any{"ok": true, "undo": map[string]string{r.PathValue("id") + ":" + strconv.Itoa(idx): prev}}
	if hints != nil {
		res["hints"] = hints
		res["group"] = len(hints)
	}
	writeJSON(w, r, res)
}

// quizFaces chooses the faces of a quick round (mode name or approve; person:
// only the faces of that person, approving).
func (s *Server) quizFaces(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("counts") == "1" {
		name, approve := s.lib.QuizCounts()
		writeJSON(w, r, map[string]int{"name": name, "approve": approve})
		return
	}
	n, _ := strconv.Atoi(q.Get("n"))
	faces, err := s.lib.QuizFaces(q.Get("mode"), n, q.Get("person"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if faces == nil {
		faces = []gallery.QuizFace{}
	}
	s.lib.WarmFrames(faces) // the frames of video faces ready when they come
	writeJSON(w, r, map[string]any{"faces": faces})
}

// quizReview lists every question, or rechecks a small filtered round.
// Only a round needs video frames prepared in advance.
func (s *Server) quizReview(w http.ResponseWriter, r *http.Request) {
	var selection []gallery.QuizFace
	if r.Method == http.MethodPost {
		if err := readJSON(r, &selection); err != nil || len(selection) == 0 {
			http.Error(w, "missing face selection", http.StatusBadRequest)
			return
		}
	}
	faces, err := s.lib.QuizReview(r.URL.Query().Get("mode"), selection)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if selection != nil {
		s.lib.WarmFrames(faces)
	}
	if faces == nil {
		faces = []gallery.QuizFace{}
	}
	writeJSON(w, r, map[string]any{"faces": faces})
}

// applyQuizSelection takes explicit faces only. No wildcard or empty
// selection can turn into an operation on the whole gallery.
func (s *Server) applyQuizSelection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode  string             `json:"mode"`
		Name  string             `json:"name"`
		Faces []gallery.QuizFace `json:"faces"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	before, err := s.lib.ApplyQuizSelection(req.Mode, req.Name, req.Faces)
	if errors.Is(err, gallery.ErrReviewChanged) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var items []string
	for _, q := range req.Faces[:min(len(req.Faces), 24)] {
		items = append(items, q.Item)
	}
	s.recordFaces(r, items, map[string]any{"op": req.Mode, "to": strings.TrimSpace(req.Name), "n": len(before)}, before)
	writeJSON(w, r, map[string]any{"ok": true, "n": len(req.Faces)})
}

// restoreHints sets hints back, as "hints" of an answer of labelFace said (undo).
func (s *Server) restoreHints(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hints map[string]string `json:"hints"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.lib.RestoreHints(req.Hints)
	writeJSON(w, r, map[string]any{"ok": true})
}

// approveFaces approves faces of an item, or takes that back: the faces
// listed, or with all every face and the item as a whole.
func (s *Server) approveFaces(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Faces []int `json:"faces"`
		All   bool  `json:"all"`
		OK    bool  `json:"ok"`
		// Undo: sets what was approved back, as "undo" of an answer said
		Undo *gallery.Approval `json:"undo"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Undo != nil {
		if err := s.lib.SetApproval(r.PathValue("id"), *req.Undo); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, r, map[string]any{"ok": true})
		return
	}
	prev, err := s.lib.ApproveFaces(r.PathValue("id"), req.Faces, req.All, req.OK)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "undo": prev})
}

func (s *Server) checkPhotoFaces(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := s.lib.Get(id)
	if it == nil || it.Kind != gallery.Photo {
		http.Error(w, "Unbekanntes Foto", http.StatusBadRequest)
		return
	}
	s.queue(w, r, gallery.OpCheckFaces, gallery.CheckFacesArgs{IDs: []string{id}})
}

// rethinkCount tells how many photos "Gesichter neu suchen" would look at.
func (s *Server) rethinkCount(w http.ResponseWriter, r *http.Request) {
	n, complete := s.lib.RethinkCount()
	writeJSON(w, r, map[string]any{"n": n, "complete": complete})
}

// rethinkFaces looks for the faces of all photos not approved again; with
// complete, also of those whose faces are all approved one by one.
func (s *Server) rethinkFaces(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Complete bool `json:"complete"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n, err := s.lib.RethinkFaces(req.Complete)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "n": n})
}

// rematchCount tells how many faces "Namen neu zuordnen" would look at.
func (s *Server) rematchCount(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, map[string]any{"n": s.lib.RematchCount()})
}

// rematchNames matches the names of all faces not approved anew.
func (s *Server) rematchNames(w http.ResponseWriter, r *http.Request) {
	n, err := s.lib.RematchNames()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "n": n})
}

// rematchPerson matches the names of a person's faces not approved anew
// (the photos "Offen" on the person's page), right away.
func (s *Server) rematchPerson(w http.ResponseWriter, r *http.Request) {
	looked, changed, err := s.lib.RematchPerson(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "n": looked, "changed": changed})
}

// addFace adds a face drawn by hand (on a video at second t).
func (s *Server) addFace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		X, Y, W, H float32
		T          float64 `json:"t"`
		Name       string  `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	idx, err := s.lib.AddFace(ctx, r.PathValue("id"), gallery.FaceBox{X: req.X, Y: req.Y, W: req.W, H: req.H}, req.T, req.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	key := r.PathValue("id") + ":" + strconv.Itoa(idx)
	s.recordFaces(r, []string{r.PathValue("id")}, map[string]any{"op": "add", "to": strings.TrimSpace(req.Name), "n": 1}, map[string]string{key: "-"})
	writeJSON(w, r, map[string]any{"ok": true, "idx": idx})
}

// suggestForBox suggests names for a box drawn by hand, before it is saved:
// the named people it looks most alike, best first. recognition false: no
// face recognition, so no suggestions.
func (s *Server) suggestForBox(w http.ResponseWriter, r *http.Request) {
	var req struct {
		X, Y, W, H float32
		T          float64 `json:"t"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	sg, err := s.lib.SuggestForBox(ctx, r.PathValue("id"), gallery.FaceBox{X: req.X, Y: req.Y, W: req.W, H: req.H}, req.T)
	writeSuggestions(w, r, sg, err)
}

// suggestForFace suggests names for a face of an item.
func (s *Server) suggestForFace(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	sg, err := s.lib.SuggestForFace(r.PathValue("id"), idx)
	writeSuggestions(w, r, sg, err)
}

// rotateFace turns the photo of a face (a quick round) and looks for its
// faces again: the face as it is now, or found false.
func (s *Server) rotateFace(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		Deg int `json:"deg"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f, found, err := s.lib.RotateFace(r.Context(), r.PathValue("id"), idx, req.Deg, userName(r))
	if err != nil {
		writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	out := map[string]any{"ok": true, "found": found, "version": s.lib.Version()}
	if found {
		out["face"] = f
	}
	writeJSON(w, r, out)
}

func writeSuggestions(w http.ResponseWriter, r *http.Request, sg []gallery.Suggestion, err error) {
	switch {
	case errors.Is(err, gallery.ErrNoRecognition):
		writeJSON(w, r, map[string]any{"recognition": false, "suggestions": []gallery.Suggestion{}})
	case err != nil:
		// the face service is busy or away: the list stays as it is
		writeJSON(w, r, map[string]any{"recognition": true, "error": err.Error(), "suggestions": []gallery.Suggestion{}})
	default:
		writeJSON(w, r, map[string]any{"recognition": true, "suggestions": sg})
	}
}

// itemsPeople lists the people in a selection of items, with the number of
// their faces and items in it.
func (s *Server) itemsPeople(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, r, map[string]any{"people": s.lib.PeopleIn(req.IDs)})
}

// labelPersonIn names the faces of one person in a selection of items at once
// (a name, "" not this person, "-" no face), with the labels before for undo.
func (s *Server) labelPersonIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs  []string `json:"ids"`
		Name string   `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	old, _ := s.personBefore(r.PathValue("id"))
	undo, err := s.lib.LabelPersonIn(req.IDs, r.PathValue("id"), req.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(undo) > 0 {
		s.recordFaces(r, nil, map[string]any{"op": faceOp(req.Name), "from": old, "to": strings.TrimSpace(req.Name), "n": len(undo)}, undo)
	}
	writeJSON(w, r, map[string]any{"ok": true, "n": len(undo), "undo": undo})
}

// restoreFaceLabels sets face labels back (undo of "no face").
func (s *Server) restoreFaceLabels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Labels map[string]string `json:"labels"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	keys := make([]string, 0, len(req.Labels))
	for k := range req.Labels {
		keys = append(keys, k)
	}
	before := s.lib.FaceLabels(keys)
	if err := s.lib.RestoreFaceLabels(req.Labels); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.recordFaces(r, nil, map[string]any{"op": "restore", "n": len(keys)}, before)
	writeJSON(w, r, map[string]any{"ok": true})
}

func (s *Server) fav(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
		On  bool     `json:"on"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	user := userName(r)
	changing := s.lib.Changing(req.IDs, req.On, func(it *gallery.Item) bool { return s.lib.IsFav(user, it) })
	if err := s.lib.SetFav(user, req.IDs, req.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(changing) > 0 {
		s.lib.Record(gallery.Change{By: user, Kind: gallery.ChFav, Items: changing, Names: s.lib.Names(changing), Info: map[string]any{"on": req.On, "n": len(changing)}},
			gallery.ToggleUndo{User: user, On: req.On})
	}
	writeJSON(w, r, map[string]any{"ok": true})
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	s.lib.Go(func() {
		if err := s.lib.Scan(s.lib.Visitors.Background(s.ctx)); err != nil {
			log.Printf("rescan: %v", err)
		}
	})
	writeJSON(w, r, map[string]any{"ok": true})
}

// zip streams the selected originals (and Live Photo videos) as one archive.
func (s *Server) zip(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var items []*gallery.Item
	for _, id := range strings.Split(r.FormValue("ids"), ",") {
		if it := s.lib.Get(strings.TrimSpace(id)); it != nil {
			items = append(items, it)
			if it.LiveVideo != "" {
				if lv := s.lib.Get(it.LiveVideo); lv != nil {
					items = append(items, lv)
				}
			}
		}
	}
	if len(items) == 0 {
		http.Error(w, "nothing selected", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="schuhkarton-%s.zip"`, time.Now().Format("2006-01-02-150405")))
	zw := zip.NewWriter(w)
	used := map[string]bool{}
	for _, it := range items {
		name := path.Base(it.Rel)
		for n := 1; used[name]; n++ {
			ext := path.Ext(it.Rel)
			name = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(path.Base(it.Rel), ext), n, ext)
		}
		used[name] = true
		if s.lib.Unreadable(it) != nil { // reading it would freeze the share
			continue
		}
		f, err := s.lib.OpenOriginal(it)
		if err != nil {
			continue
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Unix(it.MTime, 0)}
		dst, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = io.Copy(dst, f)
		}
		f.Close()
		if err != nil {
			return
		}
	}
	zw.Close()
}

// --- media --------------------------------------------------------------------

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	variant := strings.TrimSuffix(strings.TrimSuffix(r.PathValue("variant"), ".jpg"), ".mp4")
	switch variant {
	case gallery.VarSmall, gallery.VarLarge, gallery.VarPreview:
	default:
		http.NotFound(w, r)
		return
	}
	if variant == gallery.VarPreview && it.Kind != gallery.Video {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	p, err := s.lib.Ensure(ctx, it, variant)
	if errors.Is(err, gallery.ErrTier2Away) {
		w.Header().Set("Retry-After", "30")
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("v") == it.Key()[:8] {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	http.ServeFile(w, r, p)
}

// frame is a frame of a video at a moment (milliseconds): where a face was
// found in it, for the quick rounds.
func (s *Server) frame(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	ms, err := strconv.Atoi(strings.TrimSuffix(r.PathValue("ms"), ".jpg"))
	if it == nil || err != nil || it.Kind != gallery.Video {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	data, err := s.lib.FrameJPEG(ctx, it, ms)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("frame %s at %d ms: %v", it.Rel, ms, err)
		}
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	// made anew for every request: kept by the browser (the version is the video's)
	if r.URL.Query().Get("v") == it.Key()[:8] {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(data)
}

func (s *Server) face(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	idx, err := strconv.Atoi(r.PathValue("idx"))
	if it == nil || err != nil {
		http.NotFound(w, r)
		return
	}
	p := s.lib.FacePath(it, idx)
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	// a crop can change at the same address when the faces are found again:
	// kept long only under a version (?v=, the face's box)
	if r.URL.Query().Get("v") != "" {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	http.ServeFile(w, r, p)
}

func contentType(it *gallery.Item) string {
	ext := it.Ext() // by the content when the name says another format
	switch ext {
	case ".heic", ".heif":
		return "image/heic"
	case ".mov", ".m4v":
		if it.Codec == "" || it.HEVC() || strings.Contains(it.Codec, "avc") || strings.Contains(it.Codec, "h264") {
			return "video/mp4" // browser-decodable tracks in QuickTime containers
		}
		return "video/quicktime"
	case ".3gp":
		return "video/3gpp"
	case ".mts", ".m2ts":
		return "video/mp2t"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func (s *Server) original(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	s.serveOriginal(w, r, it)
}

func (s *Server) serveOriginal(w http.ResponseWriter, r *http.Request, it *gallery.Item) {
	if err := s.lib.Unreadable(it); err != nil { // reading it would freeze the share
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	f, err := s.lib.OpenOriginal(it)
	if err != nil {
		http.Error(w, "nicht gefunden", http.StatusNotFound) // not the error: it names the path
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", contentType(it))
	if r.URL.Query().Get("dl") != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(it.Rel)}))
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, path.Base(it.Rel), time.Unix(it.MTime, 0), f)
}

// print returns the picture for printing at full size, turned like in the
// viewer: the original itself when the browser shows it as it is, else a
// JPEG (browsers print neither HEIC nor RAW).
func (s *Server) print(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	if s.lib.PrintAsIs(it) && s.lib.Unreadable(it) == nil { // else the preview from the cache (PrintImage)
		s.serveOriginal(w, r, it)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	b, err := s.lib.PrintImage(ctx, it)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(b)
}

// video plays the original, or a cached / live H.264 transcode with ?h264=1.
func (s *Server) video(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil || it.Kind != gallery.Video {
		http.NotFound(w, r)
		return
	}
	variant := gallery.VarH264
	if preset := r.URL.Query().Get("preset"); preset != "" {
		if !s.lib.PresetEnabled(preset) {
			http.NotFound(w, r)
			return
		}
		variant = preset
	} else if r.URL.Query().Get("hevc") == "1" && s.lib.PlaybackVariant() == gallery.VarHEVC {
		variant = gallery.VarHEVC
	} else if r.URL.Query().Get("h264") == "" {
		s.serveOriginal(w, r, it)
		return
	}
	if !s.cfg.Media.Transcode {
		http.Error(w, "Umwandeln ist ausgeschaltet", http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("dl") != "" { // a download: named like the original, as MP4
		name := strings.TrimSuffix(path.Base(it.Rel), path.Ext(it.Rel)) + ".mp4"
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	cached, err := s.lib.CachedPath(it, variant)
	if errors.Is(err, gallery.ErrTier2Away) {
		// it may be converted already: not again while the share hangs
		w.Header().Set("Retry-After", "30")
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if cached != "" {
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, cached)
		return
	}
	if err := s.lib.Unreadable(it); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	// The cold stream has no known length. After encoding, ServeFile above
	// answers seeks against the complete file.
	stream := &videoWriter{ResponseWriter: w}
	switch variant {
	case gallery.VarHEVC:
		err = s.lib.StreamHEVC(r.Context(), it, stream)
	case gallery.VarH264:
		err = s.lib.StreamH264(r.Context(), it, stream)
	default:
		err = s.lib.StreamPreset(r.Context(), it, stream, variant)
	}
	if err == nil || r.Context().Err() != nil {
		return
	}
	log.Printf("transcode %s: %v", it.Rel, err)
	if stream.started {
		panic(http.ErrAbortHandler)
	}
	http.Error(w, "Video konnte nicht umgewandelt werden", http.StatusInternalServerError)
}

type videoWriter struct {
	http.ResponseWriter
	started bool
}

func (w *videoWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	if n > 0 && !w.started {
		w.started = true
		// Send even a small MP4 initialization fragment immediately.
		if f, ok := w.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
	}
	return n, err
}
