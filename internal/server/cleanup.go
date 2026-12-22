package server

import (
	"net/http"

	"github.com/dgrieser/schuhkarton/internal/gallery"
)

// cleanupRoutes registers the cleanup page (admins) and what is known about
// people besides their names (accounts).
func (s *Server) cleanupRoutes(mux *http.ServeMux, admin func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/admin/date-check/{id}", admin(s.adminDateCheck))
	mux.HandleFunc("POST /api/admin/date-check/{id}", admin(s.adminDateCheck))
	mux.HandleFunc("GET /api/admin/cleanup", admin(s.adminCleanup))
	mux.HandleFunc("GET /api/admin/cleanup/{kind}", admin(s.adminCleanupList))
	mux.HandleFunc("POST /api/admin/cleanup/{kind}/keep", admin(s.adminCleanupKeep))
	mux.HandleFunc("POST /api/admin/cleanup/docs/file", admin(s.adminFileDocs))
	mux.HandleFunc("POST /api/admin/documents/targets", admin(s.adminDocTargets))
	mux.HandleFunc("POST /api/admin/documents/recheck", admin(s.adminRecheckDocs))
	mux.HandleFunc("POST /api/people/info", s.requireUser(s.personInfo))
	mux.HandleFunc("GET /api/admin/jobs/{kind}/failures", admin(s.adminJobFailures))
	mux.HandleFunc("POST /api/admin/jobs/{kind}/retry", admin(s.adminJobRetry))
}

// adminJobFailures lists the files a background job failed on, and why
// (the newest 200; total: all of them).
func (s *Server) adminJobFailures(w http.ResponseWriter, r *http.Request) {
	list, err := s.lib.JobFailures(r.PathValue("kind"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	total := len(list)
	writeJSON(w, r, map[string]any{"items": list[:min(total, 200)], "total": total})
}

// adminJobRetry has a background job try failed files again (all without ids).
func (s *Server) adminJobRetry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n, err := s.lib.RetryJob(r.PathValue("kind"), req.IDs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "changed": n})
}

// adminCleanup answers with the counts of every kind and the picture check.
func (s *Server) adminCleanup(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, s.lib.Cleanup())
}

// adminCleanupList lists the files of one kind of cleanup.
func (s *Server) adminCleanupList(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("kind") == "speech" {
		writeJSON(w, r, map[string]any{"items": s.lib.SpeechReviews()})
		return
	}
	list, err := s.lib.CleanupList(r.PathValue("kind"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, r, map[string]any{"items": list, "version": s.lib.Version()})
}

// adminCleanupKeep remembers files that stay as they are (undo: forgets it).
func (s *Server) adminCleanupKeep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs  []string `json:"ids"`
		Undo bool     `json:"undo"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n, err := s.lib.CleanupKeep(r.PathValue("kind"), req.IDs, req.Undo)
	if err != nil {
		writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "changed": n})
}

// adminFileDocs hands photos just moved to the documents to the filing rules.
func (s *Server) adminFileDocs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "queued": s.lib.FileDocuments(req.IDs, userName(r))})
}

// adminDocTargets tells where files go to become documents, grouped by
// folder (files that are documents already are left out).
func (s *Server) adminDocTargets(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !s.lib.DocsOn() {
		writeJSON(w, r, map[string]any{"ok": false, "error": "keine Ordner für Dokumente eingestellt"})
		return
	}
	moves := s.lib.DocTargets(req.IDs)
	if moves == nil {
		moves = []gallery.DocMove{}
	}
	writeJSON(w, r, map[string]any{"ok": true, "moves": moves})
}

// adminRecheckDocs has the picture check search the photos for documents
// anew.
func (s *Server) adminRecheckDocs(w http.ResponseWriter, r *http.Request) {
	if !s.lib.CheckOn() {
		writeJSON(w, r, map[string]any{"ok": false, "error": "die Bildprüfung ist aus (KI-Beschreibungen)"})
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "changed": s.lib.RecheckDocs()})
}

// personInfo sets the nickname and the kind of a named person (a field
// left out stays); it answers with what was there before, for undo.
func (s *Server) personInfo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string  `json:"name"`
		Nick *string `json:"nick"`
		Kind *string `json:"kind"`
		// Was puts back what an earlier answer returned (undo)
		Was *gallery.PersonInfo `json:"was"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Was != nil {
		if err := s.lib.RestorePersonInfo(req.Name, *req.Was); err != nil {
			writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, r, map[string]any{"ok": true, "info": s.lib.InfoOf(req.Name)})
		return
	}
	was, err := s.lib.SetPersonInfo(req.Name, req.Nick, req.Kind)
	if err != nil {
		writeJSON(w, r, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, r, map[string]any{"ok": true, "was": was, "info": s.lib.InfoOf(req.Name)})
}

// Keep the local suggestions usable while the optional image checks run.
func (s *Server) adminDateCheck(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	if it == nil || it.Kind != gallery.Photo {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		hints, vision := s.lib.DateChecks(it)
		writeJSON(w, r, map[string]any{"hints": hints, "vision": vision})
		return
	}
	var req struct {
		Ref string `json:"ref"`
	}
	if err := readJSON(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var ref *gallery.Item
	if req.Ref != "" {
		ref = s.lib.Get(req.Ref)
		if ref != nil && (ref.Kind != gallery.Photo || ref.ID == it.ID) {
			ref = nil
		}
	}
	writeJSON(w, r, s.lib.ReadDate(r.Context(), it, ref))
}
