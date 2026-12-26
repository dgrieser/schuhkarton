package server

import (
	"archive/zip"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
)

func TestAdaptiveRanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := gallery.Open(gallery.Options{Roots: []gallery.Root{{Name: "Test", Path: dir}}, CacheDir: t.TempDir(), Adaptive: 960, Transcode: true})
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	if err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	it := lib.Items()[0]
	s := &Server{cfg: config.Defaults(), lib: lib}
	s.cfg.Media.Adaptive = 960
	s.cfg.Media.Transcode = true
	version := it.Key()[:8] + "-960"
	get := func(version string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", it.ID)
		r.SetPathValue("version", version)
		r.SetPathValue("file", "s0.mp4")
		r.Header.Set("Range", "bytes=2-5")
		w := httptest.NewRecorder()
		s.adaptiveVideo(w, r)
		return w
	}
	if get(version).Code != 404 {
		t.Fatal("unprepared video should fall back")
	}
	path := lib.CachePath(it, gallery.VarAdaptive)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	entry, err := z.CreateHeader(&zip.FileHeader{Name: "s0.mp4", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if w := get(version); w.Code != 206 || w.Body.String() != "2345" || w.Header().Get("Content-Range") != "bytes 2-5/10" {
		t.Fatalf("bad range %d %q", w.Code, w.Body.String())
	}
	if get("stale").Code != 404 {
		t.Fatal("stale rendition")
	}
	s.cfg.Media.Transcode = false
	if get(version).Code != 404 {
		t.Fatal("disabled playback served cached rendition")
	}
}
