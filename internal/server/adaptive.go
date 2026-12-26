package server

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/dgrieser/schuhkarton/internal/gallery"
)

// Versioned relative URLs keep all HLS requests on the authenticated gallery
// origin. The requested name is only compared with entries, never a path.
func (s *Server) adaptiveVideo(w http.ResponseWriter, r *http.Request) {
	it := s.lib.Get(r.PathValue("id"))
	ceiling := s.cfg.Media.Adaptive
	if it == nil || it.Kind != gallery.Video || !s.cfg.Media.Transcode || ceiling == 0 ||
		r.PathValue("version") != fmt.Sprintf("%s-%d", it.Key()[:8], ceiling) {
		http.NotFound(w, r)
		return
	}
	path, err := s.lib.CachedPath(it, gallery.VarAdaptive)
	if err != nil || path == "" {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	archive, err := zip.NewReader(file, st.Size())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	name := r.PathValue("file")
	for _, entry := range archive.File {
		if entry.Name != name || entry.Method != zip.Store {
			continue
		}
		offset, err := entry.DataOffset()
		if err != nil || offset < 0 || offset > st.Size() || entry.UncompressedSize64 > uint64(st.Size()-offset) {
			break
		}
		typ := "video/mp4"
		if strings.HasSuffix(name, ".m3u8") {
			typ = "application/vnd.apple.mpegurl"
		}
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, name, st.ModTime(), io.NewSectionReader(file, offset, int64(entry.UncompressedSize64)))
		return
	}
	http.NotFound(w, r)
}
