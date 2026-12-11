package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/auth"
	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
)

// A video few devices play (WMV) is offered as the MP4 made for browsers,
// downloaded under the original's name with .mp4.
func TestVideoDownloadAsMP4(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "photos")
	os.MkdirAll(root, 0o755)
	os.WriteFile(filepath.Join(root, "Feier 2009.wmv"), []byte("not really a video"), 0o644)
	lib, err := gallery.Open(gallery.Options{Roots: []gallery.Root{{Name: "Bilder", Path: root}}, CacheDir: filepath.Join(dir, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lib.Close)
	if err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	users, _ := auth.Open(filepath.Join(dir, "users.json"))
	cfg := config.Defaults()
	f := &fixture{t: t, h: New(context.Background(), Options{Lib: lib, Config: cfg, Users: users}), cfg: cfg, users: users, lib: lib}
	it := lib.Items()[0]
	if it.Kind != gallery.Video {
		t.Fatalf("kind %v", it.Kind)
	}
	if m := decode(t, f.do("GET", "/api/item/"+it.ID, "", "").Body.String()); m["mp4"] != true {
		t.Errorf("item: mp4 = %v, want true", m["mp4"])
	}
	// the player goes to the MP4 at once: phones play such files as sound only
	if body := f.do("GET", "/api/items", "", "").Body.String(); !strings.Contains(body, `"cv":true`) {
		t.Errorf("items: no cv flag in %s", body)
	}
	mp4 := lib.CachePath(it, gallery.VarH264)
	os.MkdirAll(filepath.Dir(mp4), 0o755)
	if err := os.WriteFile(mp4, []byte("the converted video"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := f.do("GET", "/v/"+it.ID+"?h264=1&dl=1", "", "")
	if res.Code != 200 || res.Body.String() != "the converted video" {
		t.Fatalf("download: %d %q", res.Code, res.Body.String())
	}
	if got, want := res.Header().Get("Content-Disposition"), `attachment; filename="Feier 2009.mp4"`; got != want {
		t.Errorf("Content-Disposition %q, want %q", got, want)
	}
	if ct := res.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("Content-Type %q", ct)
	}
	// playing it is no download
	if cd := f.do("GET", "/v/"+it.ID+"?h264=1", "", "").Header().Get("Content-Disposition"); cd != "" {
		t.Errorf("playback: Content-Disposition %q", cd)
	}
}

func TestPlaysEverywhere(t *testing.T) {
	for _, c := range []struct {
		rel, codec string
		want       bool
	}{
		{"a.mp4", "avc1", true}, {"a.MOV", "avc1", true}, {"a.mov", "hvc1", false},
		{"a.wmv", "wmv3", false}, {"a.avi", "avc1", false}, {"a.mp4", "", false}, {"a.mkv", "h264", false},
	} {
		if got := (&gallery.Item{Rel: c.rel, Codec: c.codec}).PlaysEverywhere(); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.rel, c.codec, got, c.want)
		}
	}
}

func TestNeedsPlayableCopy(t *testing.T) {
	for _, c := range []struct {
		rel, codec string
		want       bool
	}{
		{"a.mp4", "avc1", false}, {"a.mov", "hvc1", true}, {"a.mp4", "", false}, {"a.webm", "vp9", false},
		{"a.wmv", "", true}, {"a.avi", "xvid", true}, {"a.MPG", "", true}, {"a.3gp", "s263", true},
		{"a.mov", "jpeg", true}, {"a.mp4", "mp4v", true},
	} {
		if got := (&gallery.Item{Rel: c.rel, Codec: c.codec}).NeedsPlayableCopy(); got != c.want {
			t.Errorf("%s %q: %v, want %v", c.rel, c.codec, got, c.want)
		}
	}
}
