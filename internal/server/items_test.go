package server

import (
	"compress/gzip"
	"io"
	"strings"
	"testing"
)

func TestItemCachePrivateAndFresh(t *testing.T) {
	f, id := photoFixture(t)
	a, b := f.login("Anna", "admin-pass"), f.login("Ben", "user-pass")
	get := func(user, tag string, status int, fav bool) string {
		t.Helper()
		w := f.do("GET", "/api/items", "", user, "Accept-Encoding", "gzip", "If-None-Match", tag)
		if w.Code != status || w.Header().Get("ETag") == "" || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
			t.Fatalf("items %d: %v", w.Code, w.Header())
		}
		if status == 200 {
			zr, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(zr)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), `"f":true`) != fav {
				t.Fatalf("favorite from wrong snapshot: %s", raw)
			}
		}
		return w.Header().Get("ETag")
	}
	tag := get(a, "", 200, false)
	get(a, tag, 304, false)
	if err := f.lib.SetFav("Anna", []string{id}, true); err != nil {
		t.Fatal(err)
	}
	tag = get(a, tag, 200, true)
	get(b, tag, 200, false)
	get(a, tag, 304, true)
	if _, err := f.lib.ApproveFaces(id, nil, true, true); err != nil {
		t.Fatal(err)
	}
	get(a, tag, 200, true)
}
