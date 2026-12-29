package server

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dgrieser/schuhkarton/internal/gallery"
)

// adminRoutes registers the admin tools: editing metadata, rotating, moving,
// duplicates and the history of changes (the trash is for everybody: trash.go).
func (s *Server) adminRoutes(mux *http.ServeMux, admin func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/admin/edit", admin(s.adminEdit))
	mux.HandleFunc("POST /api/admin/edit/{op}/undo", admin(func(w http.ResponseWriter, r *http.Request) {
		op, err := s.lib.UndoEditOp(r.PathValue("op"), userName(r))
		if err != nil {
			writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.opResult(w, r, op)
	}))
	mux.HandleFunc("GET /api/admin/virtual-places", admin(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, r, map[string]any{"rules": s.lib.PlaceGroups(s.lib.Items()).Rules, "sources": s.lib.PlaceSources(), "places": s.lib.Places()})
	}))
	mux.HandleFunc("POST /api/admin/virtual-places", admin(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			gallery.VirtualPlace
			Reset bool                `json:"reset"`
			From  []string            `json:"from"`
			Fence *gallery.PlaceFence `json:"fence"`
		}
		if err := readJSON(r, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var err error
		if req.From != nil {
			err = s.lib.RenamePlaces(req.From, req.Name)
		} else {
			if req.Fence != nil {
				req.Fences = append(req.Fences, *req.Fence)
			}
			err = s.lib.SaveVirtualPlace(req.VirtualPlace, req.Reset)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, r, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("POST /api/admin/unreadable/retry", admin(s.adminRetryUnreadable))
	mux.HandleFunc("POST /api/admin/unreadable/exclude", admin(s.adminExcludeUnreadable))
	mux.HandleFunc("POST /api/admin/unreadable/repair", admin(s.adminRepairUnreadable))
	mux.HandleFunc("POST /api/admin/rotate", admin(s.adminRotate))
	mux.HandleFunc("POST /api/admin/crop", admin(s.adminCrop))
	mux.HandleFunc("GET /api/admin/crop/{id}", admin(s.adminCropImage))
	mux.HandleFunc("GET /api/admin/folders", admin(s.adminFolders))
	mux.HandleFunc("POST /api/admin/folders", admin(s.adminMkdir))
	mux.HandleFunc("POST /api/admin/move", admin(s.adminMove))
	mux.HandleFunc("POST /api/admin/describe", admin(s.adminDescribe))
	mux.HandleFunc("POST /api/admin/ocr", admin(s.adminOCR))
	mux.HandleFunc("POST /api/admin/speech", admin(s.adminSpeech))
	mux.HandleFunc("GET /api/admin/dupes", admin(s.adminDupes))
	mux.HandleFunc("POST /api/admin/dupes/resolve", admin(s.adminResolveDupes))
	mux.HandleFunc("POST /api/admin/dupes/ignore", admin(s.adminIgnoreDupes))
	mux.HandleFunc("POST /api/admin/dupes/rescan", admin(s.adminRescanDupes))
	mux.HandleFunc("GET /api/admin/history", admin(s.adminHistory))
	mux.HandleFunc("POST /api/admin/history/{id}/undo", admin(s.adminUndo))
}

// adminHistory lists the changes kept, newest first (before: those after the
// change with this id; kind: comma separated kinds; by: an account, "-" for Schuhkarton).
func (s *Server) adminHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, days, more := s.lib.History(q.Get("before"), limit, q.Get("kind"), q.Get("by"))
	if list == nil {
		list = []gallery.ChangeView{}
	}
	writeJSON(w, r, map[string]any{"changes": list, "days": days, "more": more})
}

// adminUndo undoes one change.
func (s *Server) adminUndo(w http.ResponseWriter, r *http.Request) {
	res, err := s.lib.UndoChange(r.PathValue("id"), userName(r))
	s.adminResult(w, r, res, err)
}

// adminDescribe drops the AI descriptions of ids so they are made again.
func (s *Server) adminDescribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.cfg.AI.Mode != "on" {
		writeJSON(w, r, map[string]any{"ok": false, "error": "Bildbeschreibungen sind ausgeschaltet"})
		return
	}
	n := s.lib.RecognizeAgain(gallery.ChAI, req.IDs, userName(r))
	writeJSON(w, r, map[string]any{"ok": true, "changed": n})
}

// adminOCR drops the recognized texts of ids so they are recognized again.
func (s *Server) adminOCR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.cfg.AI.OCR == "off" {
		writeJSON(w, r, map[string]any{"ok": false, "error": "Texterkennung ist ausgeschaltet"})
		return
	}
	n := s.lib.RecognizeAgain(gallery.ChOCR, req.IDs, userName(r))
	writeJSON(w, r, map[string]any{"ok": true, "changed": n})
}

// adminSpeech drops what was heard in ids so it is recognized again.
func (s *Server) adminSpeech(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.cfg.AI.Speech != "on" {
		writeJSON(w, r, map[string]any{"ok": false, "error": "Spracherkennung ist ausgeschaltet"})
		return
	}
	n := s.lib.RecognizeAgain(gallery.ChSpeech, req.IDs, userName(r))
	writeJSON(w, r, map[string]any{"ok": true, "changed": n})
}

// adminResult answers with what an operation did and the new library version.
func (s *Server) adminResult(w http.ResponseWriter, r *http.Request, res gallery.EditResult, err error) {
	if err != nil {
		writeJSON(w, r, map[string]any{"ok": false, "error": err.Error(), "warnings": res.Warnings})
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "changed": res.Changed, "written": res.Written,
		"warnings": res.Warnings, "ids": res.IDs, "entries": res.Entries, "moved": res.Moved, "queued": res.Queued,
		"version": s.lib.Version()})
}

// parseWallClock reads "2006-01-02T15:04[:05]" (a datetime-local value) as
// the wall-clock time that Item.Taken stores as UTC.
func parseWallClock(v string) (int64, bool) {
	v = strings.TrimSpace(strings.Replace(v, " ", "T", 1))
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return t.Unix(), true
		}
	}
	return 0, false
}

func (s *Server) adminEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs            []string  `json:"ids"`
		Taken          *string   `json:"taken"`
		Shift          int64     `json:"shift"` // seconds
		Place          *string   `json:"place"`
		IncludedPlaces *[]string `json:"includedPlaces"`
		Category       *string   `json:"category"`
		Desc           *string   `json:"desc"`
		Lat            *float64  `json:"lat"`
		Lon            *float64  `json:"lon"`
		ClearGPS       bool      `json:"clearGps"`
		// NoPlaceOnly: only files still without a place name
		NoPlaceOnly bool `json:"noPlaceOnly"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	e := gallery.Edit{IncludedPlaces: req.IncludedPlaces, Shift: req.Shift, Place: req.Place, Category: req.Category, Desc: req.Desc, By: userName(r), NoPlaceOnly: req.NoPlaceOnly}
	if req.Taken != nil && *req.Taken != "" {
		t, ok := parseWallClock(*req.Taken)
		if !ok {
			http.Error(w, "ungültiges Datum", http.StatusBadRequest)
			return
		}
		e.Taken = &t
	}
	switch {
	case req.ClearGPS:
		e.GPS = &gallery.GPSEdit{Clear: true}
	case req.Lat != nil && req.Lon != nil:
		e.GPS = &gallery.GPSEdit{Lat: *req.Lat, Lon: *req.Lon}
	}
	s.queue(w, r, gallery.OpEdit, gallery.EditArgs{IDs: req.IDs, Edit: e, Info: editInfo(req.Taken, req.Shift, e)})
}

// editInfo describes an edit for the history: which fields, and to what.
func editInfo(taken *string, shift int64, e gallery.Edit) map[string]any {
	info := map[string]any{}
	var fields []string
	if e.Taken != nil {
		fields = append(fields, "taken")
		info["taken"] = *taken
	}
	if shift != 0 {
		fields = append(fields, "taken")
		info["shift"] = shift
	}
	if e.IncludedPlaces != nil {
		fields = append(fields, "includedPlaces")
	}
	if e.Place != nil {
		fields = append(fields, "place")
		info["place"] = *e.Place
	}
	if e.Category != nil {
		fields = append(fields, "category")
		info["category"] = *e.Category
	}
	if e.Desc != nil {
		fields = append(fields, "desc")
		info["desc"] = clip(*e.Desc, 120)
	}
	if e.GPS != nil {
		fields = append(fields, "gps")
		info["gpsClear"] = e.GPS.Clear
	}
	info["fields"] = fields
	return info
}

// clip shortens a text for the history.
func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func (s *Server) adminRotate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
		Deg int      `json:"deg"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if d := ((req.Deg % 360) + 360) % 360; d == 0 || d%90 != 0 {
		writeJSON(w, r, map[string]any{"ok": false, "error": "nur 90, 180 oder 270 Grad"})
		return
	}
	s.queue(w, r, gallery.OpRotate, gallery.RotateArgs{IDs: req.IDs, Deg: req.Deg})
}

// adminCrop shows only a part of a photo (crop null or zero: all of it).
func (s *Server) adminCrop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string        `json:"id"`
		Crop *gallery.Crop `json:"crop"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var c gallery.Crop
	if req.Crop != nil {
		c = *req.Crop
	}
	res, err := s.lib.SetCrop(req.ID, c, userName(r), &gallery.Change{})
	s.adminResult(w, r, res, err)
}

// adminCropImage is the photo without its crop, for choosing the crop.
func (s *Server) adminCropImage(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	b, err := s.lib.UncroppedJPEG(ctx, it, 1600)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(b)
}

func (s *Server) adminFolders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, s.lib.Folders())
}

func (s *Server) adminMkdir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Dir  string `json:"dir"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.lib.MakeFolder(req.Root, req.Dir); err != nil {
		writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, r, map[string]any{"ok": true})
}

func (s *Server) adminMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs  []string `json:"ids"`
		Root string   `json:"root"`
		Dir  string   `json:"dir"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.queue(w, r, gallery.OpMove, gallery.MoveArgs{IDs: req.IDs, Root: req.Root, Dir: req.Dir})
}

// adminRetryUnreadable tries files the share hung on again (all of them
// without paths).
func (s *Server) adminRetryUnreadable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.lib.RetryUnreadable(req.Paths)
	if s.backup != nil {
		s.backup.Trigger() // their copies too
	}
	go func() { // what a scan left out of them is read now
		if err := s.lib.Scan(s.ctx); err != nil {
			log.Printf("rescan: %v", err)
		}
	}()
	writeJSON(w, r, map[string]any{"ok": true})
}

// adminExcludeUnreadable leaves unreadable files out on purpose: no longer
// listed as a problem.
func (s *Server) adminExcludeUnreadable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		http.Error(w, "keine Dateien", http.StatusBadRequest)
		return
	}
	s.lib.ExcludeUnreadable(req.Paths)
	writeJSON(w, r, map[string]any{"ok": true})
}

// adminRepairUnreadable moves unreadable files into the repair folder of
// their library folder, out of the library.
func (s *Server) adminRepairUnreadable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Paths) == 0 {
		http.Error(w, "keine Dateien", http.StatusBadRequest)
		return
	}
	// only files that are listed: no other file of the library moves this way
	listed := map[string]bool{}
	for _, f := range s.lib.UnreadableFiles() {
		listed[f.Path] = true
	}
	var paths []string
	for _, p := range req.Paths {
		if listed[p] {
			paths = append(paths, p)
		}
	}
	n, warn := s.lib.MoveToRepair(paths)
	if n == 0 && len(warn) > 0 {
		http.Error(w, warn[0], http.StatusConflict)
		return
	}
	writeJSON(w, r, map[string]any{"moved": n, "warnings": warn, "dir": gallery.RepairDir})
}
