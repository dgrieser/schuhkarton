package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
	"github.com/dgrieser/schuhkarton/internal/video"
)

func TestVideoSettings(t *testing.T) {
	in := config.Defaults()
	in.Media.Playback = video.Profile{Edge: 960, Kbps: 1600, CRF: 26, Speed: "ultrafast"}
	in.Media.PreferCopy = true
	in.Media.Adaptive = 960
	in.Media.AdaptiveFallback = "saver"
	in.Media.Presets = []string{"wifi", "adaptive"}
	in.Library.Import.Encoding = video.Profile{Codec: "hevc", CRF: 20}
	got := merge(config.Defaults(), in)
	if got.Media.AdaptiveFallback != "saver" {
		t.Fatal("fallback lost")
	}
	if !slices.Equal(got.Media.Presets, in.Media.Presets) || got.Media.Adaptive != 960 || got.Media.Playback != in.Media.Playback || !got.Media.PreferCopy || got.Library.Import.Encoding != in.Library.Import.Encoding {
		t.Fatal("video settings lost")
	}
	cur := config.Defaults()
	cur.Lock("media.adaptive_fallback", "env")
	cur.Lock("media.playback.edge", "env")
	cur.Lock("library.import.encoding.codec", "env")
	got = merge(cur, in)
	if got.Media.AdaptiveFallback != "" || got.Media.Playback.Edge != 0 || got.Media.Playback.Kbps != 1600 || got.Library.Import.Encoding.Codec != "" || got.Library.Import.Encoding.CRF != 20 {
		t.Fatal("video profile field locks ignored")
	}
	h := NewSetup(SetupOptions{Install: true, Token: "secret"}).Handler()
	for _, tc := range []struct {
		url, body string
		status    int
	}{
		{"network", "", 401}, {"test", "{}", 401}, {"test?token=secret", `{"speed":"invalid"}`, 400},
		{"test?token=secret", "{}", 200}, {"network?token=secret", "", 200},
	} {
		r := httptest.NewRequest("POST", "/api/setup/video/"+tc.url, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: got %d", tc.url, w.Code)
		}
		if tc.url == "network?token=secret" && (w.Body.Len() != 2<<20 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store")) {
			t.Fatal("invalid download probe")
		}
	}
}

func TestVideoPresetRanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	c := config.Defaults()
	c.Media.Transcode = true
	c.Media.Presets = []string{"wifi", "adaptive"}
	c.Media.Adaptive = 960
	c.Media.AdaptiveFallback = "saver"
	lib, err := gallery.Open(gallery.Options{Roots: []gallery.Root{{Name: "Test", Path: dir}}, CacheDir: t.TempDir(), Transcode: true, Presets: c.Media.Presets, Adaptive: c.Media.Adaptive, AdaptiveFallback: c.Media.AdaptiveFallback})
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	if err := lib.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	it := lib.Items()[0]
	s := &Server{cfg: c, lib: lib}
	request := func(method, id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/?preset="+id, nil)
		r.SetPathValue("id", it.ID)
		if method == "GET" {
			r.Header.Set("Range", "bytes=1-2")
		}
		w := httptest.NewRecorder()
		s.video(w, r)
		return w
	}
	for _, id := range []string{"hd", "custom", "adaptive", "h", "../"} {
		if w := request("HEAD", id); w.Code != 404 {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
	if w := request("HEAD", "wifi"); w.Code != 200 || w.Header().Get("Accept-Ranges") != "" {
		t.Fatalf("cold: %v", w)
	}
	for _, id := range []string{"wifi", "saver"} {
		path := lib.CachePath(it, id)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"wifi", "saver"} {
		if w := request("HEAD", id); w.Header().Get("Accept-Ranges") != "bytes" {
			t.Fatal("prepared copy does not allow seeking")
		}
		if w := request("GET", id); w.Code != 206 || w.Body.String() != id[1:3] {
			t.Fatalf("%s: %v", id, w)
		}
	}
}
