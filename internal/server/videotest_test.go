package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/video"
)

func TestVideoSettings(t *testing.T) {
	in := config.Defaults()
	in.Media.Playback = video.Profile{Edge: 960, Kbps: 1600, CRF: 26, Speed: "ultrafast"}
	in.Media.PreferCopy = true
	in.Media.Adaptive = 960
	in.Library.Import.Encoding = video.Profile{Codec: "hevc", CRF: 20}
	got := merge(config.Defaults(), in)
	if got.Media.Adaptive != 960 || got.Media.Playback != in.Media.Playback || !got.Media.PreferCopy || got.Library.Import.Encoding != in.Library.Import.Encoding {
		t.Fatal("video settings lost")
	}
	cur := config.Defaults()
	cur.Lock("media.playback.edge", "env")
	cur.Lock("library.import.encoding.codec", "env")
	got = merge(cur, in)
	if got.Media.Playback.Edge != 0 || got.Media.Playback.Kbps != 1600 || got.Library.Import.Encoding.Codec != "" || got.Library.Import.Encoding.CRF != 20 {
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
