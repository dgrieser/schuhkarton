package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"time"

	"github.com/dgrieser/schuhkarton/internal/gallery"
	"github.com/dgrieser/schuhkarton/internal/video"
)

// Measure the actual browser route, including any reverse proxy. Reuse an
// incompressible block, with no gallery access or multi-megabyte allocation.
func (s *Setup) videoNetwork(w http.ResponseWriter, r *http.Request) {
	data := make([]byte, 64<<10)
	rand.Read(data)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	w.Header().Set("Content-Length", "2097152")
	for range 32 {
		if _, err := w.Write(data); err != nil {
			return
		}
	}
}

func (s *Setup) videoTest(w http.ResponseWriter, r *http.Request) {
	var p video.Profile
	if readJSON(r, &p) != nil || p.Validate() != nil {
		http.Error(w, "Invalid video profile", http.StatusBadRequest)
		return
	}
	if s.o.Lib == nil {
		writeJSON(w, r, gallery.VideoTest{Status: "empty"})
		return
	}
	if !s.testingVideo.TryLock() {
		http.Error(w, "Busy", http.StatusConflict)
		return
	}
	// Keep the lock if a stalled network filesystem outlives the request.
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	done := make(chan gallery.VideoTest, 1)
	go func() {
		defer s.testingVideo.Unlock()
		done <- s.o.Lib.TestVideo(ctx, p)
	}()
	select {
	case result := <-done:
		writeJSON(w, r, result)
	case <-ctx.Done():
		writeJSON(w, r, gallery.VideoTest{Status: "timeout"})
	}
}
