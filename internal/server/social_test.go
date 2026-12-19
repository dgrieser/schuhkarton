package server

import (
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dgrieser/schuhkarton/internal/auth"
	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
)

// photoFixture is a server over a library with one photo.
func photoFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "photos")
	os.MkdirAll(root, 0o755)
	f, _ := os.Create(filepath.Join(root, "a.jpg"))
	jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil)
	f.Close()
	lib, err := gallery.Open(gallery.Options{Roots: []gallery.Root{{Name: "Bilder", Path: root}}, CacheDir: filepath.Join(dir, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lib.Close)
	if err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	users, _ := auth.Open(filepath.Join(dir, "users.json"))
	users.Create("Anna", "admin-pass", auth.RoleAdmin, false)
	users.Create("Ben", "user-pass", auth.RoleUser, false)
	users.Create("Cleo", "user-pass2", auth.RoleUser, false)
	cfg := config.Defaults()
	h := New(context.Background(), Options{Lib: lib, Config: cfg, Users: users})
	return &fixture{t: t, h: h, cfg: cfg, users: users, lib: lib}, lib.Items()[0].ID
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return m
}

func TestMergeEventsAPI(t *testing.T) {
	f, _ := photoFixture(t)
	const path = "/api/events/merge"
	const body = `{"ids":["first","second"],"title":"Ausflug"}`
	if got := f.do("POST", path, body, "").Code; got != 401 {
		t.Errorf("anonymous merge: %d", got)
	}
	ben := f.login("Ben", "user-pass")
	if got := f.do("POST", path, body, ben); got.Code != 400 || !strings.Contains(got.Body.String(), "Ereignis nicht gefunden") {
		t.Errorf("missing sources: %d %s", got.Code, got.Body.String())
	}
}

// Every account deletes into the trash and sees what it deleted; admins see
// all. Emptying only hides: the file stays until the days are over.
func TestTrashAPI(t *testing.T) {
	f, id := photoFixture(t)
	ben, cleo, anna := f.login("Ben", "user-pass"), f.login("Cleo", "user-pass2"), f.login("Anna", "admin-pass")
	checkItem := func(status int) {
		t.Helper()
		w := f.do("HEAD", "/api/item/"+id, "", ben)
		if w.Code != status || (status == 200 && w.Body.Len() != 0) {
			t.Fatalf("item probe returned %d (%d bytes), want %d", w.Code, w.Body.Len(), status)
		}
	}
	checkItem(200)
	if got := f.do("POST", "/api/trash/delete", `{"ids":["`+id+`"]}`, "").Code; got != 401 {
		t.Errorf("anonymous delete: %d", got)
	}
	del := decode(t, f.do("POST", "/api/trash/delete", `{"ids":["`+id+`"]}`, ben).Body.String())
	if del["ok"] != true {
		t.Fatalf("delete: %v", del)
	}
	entry := del["entries"].([]any)[0].(string)
	checkItem(404)
	count := func(session string) int {
		var res struct {
			Entries []struct {
				ID string `json:"id"`
				By string `json:"by"`
			} `json:"entries"`
		}
		json.Unmarshal(f.do("GET", "/api/trash", "", session).Body.Bytes(), &res)
		return len(res.Entries)
	}
	if count(ben) != 1 || count(cleo) != 0 || count(anna) != 1 {
		t.Fatalf("seen: ben %d cleo %d anna %d", count(ben), count(cleo), count(anna))
	}
	if got := f.do("GET", "/api/trash/"+entry+"/thumb", "", cleo).Code; got != 404 {
		t.Errorf("another account's thumbnail: %d", got)
	}
	if m := decode(t, f.do("POST", "/api/trash/restore", `{"ids":["`+entry+`"]}`, cleo).Body.String()); m["ok"] != false {
		t.Errorf("Cleo restored Ben's photo: %v", m)
	}
	// emptying hides, for that account only
	if m := decode(t, f.do("POST", "/api/trash/clear", `{}`, ben).Body.String()); m["changed"] != float64(1) {
		t.Errorf("clear: %v", m)
	}
	if count(ben) != 0 || count(anna) != 1 {
		t.Errorf("after Ben emptied: ben %d anna %d", count(ben), count(anna))
	}
	f.do("POST", "/api/trash/clear", `{}`, anna)
	if count(anna) != 0 {
		t.Error("admin still sees it after emptying")
	}
	if f.lib.TrashEntryByID(entry) == nil {
		t.Fatal("emptying deleted the file: it must stay until the days are over")
	}
	// the admin brings it back (through the history, also when hidden)
	if m := decode(t, f.do("POST", "/api/trash/restore", `{"ids":["`+entry+`"]}`, anna).Body.String()); m["ok"] != true {
		t.Errorf("admin restore: %v", m)
	}
	if len(f.lib.Items()) != 1 {
		t.Error("not restored")
	}
	checkItem(200)
}

func TestNotesAPI(t *testing.T) {
	f, id := photoFixture(t)
	ben, cleo, anna := f.login("Ben", "user-pass"), f.login("Cleo", "user-pass2"), f.login("Anna", "admin-pass")
	if got := f.do("POST", "/api/notes/"+id, `{"text":"hallo"}`, "").Code; got != 401 {
		t.Errorf("anonymous note: %d", got)
	}
	m := decode(t, f.do("POST", "/api/notes/"+id, `{"text":"Kindergeburtstag bei Tante Ilse"}`, ben).Body.String())
	if m["ok"] != true {
		t.Fatalf("add: %v", m)
	}
	nid := m["note"].(map[string]any)["id"].(string)
	// everybody reads it, also without an account
	if d := f.do("GET", "/api/item/"+id, "", "").Body.String(); !strings.Contains(d, "Tante Ilse") {
		t.Errorf("anonymous viewers do not see the note: %s", d)
	}
	if m := decode(t, f.do("PATCH", "/api/notes/"+id+"/"+nid, `{"text":"geändert"}`, cleo).Body.String()); m["ok"] == true {
		t.Error("Cleo changed Ben's note")
	}
	if m := decode(t, f.do("DELETE", "/api/notes/"+id+"/"+nid, "", cleo).Body.String()); m["ok"] == true {
		t.Error("Cleo deleted Ben's note")
	}
	if m := decode(t, f.do("PATCH", "/api/notes/"+id+"/"+nid, `{"text":"Kindergeburtstag bei Tante Ilse 1987"}`, ben).Body.String()); m["ok"] != true {
		t.Errorf("Ben edits his note: %v", m)
	}
	var hits struct {
		Hits []struct {
			ID string `json:"id"`
		} `json:"hits"`
	}
	json.Unmarshal(f.do("GET", "/api/search?q=notiz:ilse", "", "").Body.Bytes(), &hits)
	if len(hits.Hits) != 1 || hits.Hits[0].ID != id {
		t.Errorf("search notiz:ilse: %+v", hits)
	}
	if m := decode(t, f.do("DELETE", "/api/notes/"+id+"/"+nid, "", anna).Body.String()); m["ok"] != true {
		t.Errorf("admin deletes any note: %v", m)
	}
}

func TestDupesAPIForAdmins(t *testing.T) {
	f, _ := photoFixture(t)
	ben, anna := f.login("Ben", "user-pass"), f.login("Anna", "admin-pass")
	for _, p := range []string{"/api/admin/dupes", "/api/admin/dupes?summary=1"} {
		if got := f.do("GET", p, "", ben).Code; got != 403 {
			t.Errorf("%s for a user: %d", p, got)
		}
		if got := f.do("GET", p, "", anna).Code; got != 200 {
			t.Errorf("%s for an admin: %d", p, got)
		}
	}
	if got := f.do("POST", "/api/admin/dupes/resolve", `{"groups":[]}`, ben).Code; got != 403 {
		t.Errorf("resolve for a user: %d", got)
	}
}

func TestQuizCountsAPI(t *testing.T) {
	f, _ := photoFixture(t)
	const path = "/api/faces/quiz?counts=1"
	if got := f.do("GET", path, "", "").Code; got != 401 {
		t.Fatalf("anonymous counts: %d", got)
	}
	res := f.do("GET", path, "", f.login("Ben", "user-pass"))
	got := decode(t, res.Body.String())
	if res.Code != 200 || got["name"] != float64(0) || got["approve"] != float64(0) || len(got) != 2 {
		t.Fatalf("empty counts: %d %v", res.Code, got)
	}
}

func TestQuizReviewAPI(t *testing.T) {
	f, _ := photoFixture(t)
	const path = "/api/faces/quiz/list?mode="
	user := f.login("Ben", "user-pass")
	for _, tc := range []struct {
		method, mode, body string
		want               int
	}{
		{"GET", "approve", "", 200},
		{"GET", "name", "", 200},
		{"GET", "missing", "", 400},
		{"POST", "name", "[]", 400},
		{"POST", "approve", `[{"item":"gone","idx":0}]`, 200},
	} {
		if got := f.do(tc.method, path+tc.mode, tc.body, "").Code; got != 401 {
			t.Fatalf("anonymous %s: %d", tc.method, got)
		}
		res := f.do(tc.method, path+tc.mode, tc.body, user)
		if res.Code != tc.want || tc.want == 200 && len(decode(t, res.Body.String())["faces"].([]any)) != 0 {
			t.Errorf("%s %s: %d %s", tc.method, tc.mode, res.Code, res.Body.String())
		}
	}
}

func TestSinglePhotoFaceCheck(t *testing.T) {
	f, id := photoFixture(t)
	path := "/api/faces/" + id + "/check"
	if got := f.do("POST", path, "{}", f.login("Ben", "user-pass")).Code; got != 403 {
		t.Errorf("user check: %d", got)
	}
	admin := f.login("Anna", "admin-pass")
	if got := f.do("POST", "/api/faces/no-photo/check", "{}", admin).Code; got != 400 {
		t.Errorf("missing photo: %d", got)
	}
	// No backend configured in the fixture. The queue must report failure.
	got := decode(t, f.do("POST", path, "{}", admin).Body.String())
	if got["state"] != "failed" || got["ok"] != false || got["op"] == nil {
		t.Fatalf("unavailable detector: %+v", got)
	}
}

func TestApplyQuizSelectionAPI(t *testing.T) {
	f, id := photoFixture(t)
	const path = "/api/faces/quiz/apply"
	user := f.login("Ben", "user-pass")
	it := f.lib.Get(id)
	it.W, it.H = 1000, 1000
	it.Faces = []gallery.Face{{W: .4, H: .4, Score: .95}, {X: .6, W: .3, H: .4, Score: .96}}
	list := f.do("GET", "/api/faces/quiz/list?mode=name", "", user)
	faces := decode(t, list.Body.String())["faces"].([]any)
	if len(faces) != 2 {
		t.Fatalf("want two faces, got %d", len(faces))
	}
	body, _ := json.Marshal(map[string]any{"mode": "name", "faces": faces[:1], "name": "Ben"})
	if got := f.do("POST", path, string(body), "").Code; got != 401 {
		t.Fatalf("anonymous: %d", got)
	}
	if got := f.do("POST", path, `{"mode":"approve","faces":[]}`, user).Code; got != 400 {
		t.Fatalf("empty selection: %d", got)
	}
	res := f.do("POST", path, string(body), user)
	if res.Code != 200 || decode(t, res.Body.String())["n"] != float64(1) {
		t.Fatalf("bulk: %d %s", res.Code, res.Body.String())
	}
	if got := f.do("POST", path, string(body), user).Code; got != 409 {
		t.Fatalf("replayed request: %d", got)
	}
	changes, _, _ := f.lib.History("", 10, "", "")
	if len(changes) != 1 || changes[0].Kind != gallery.ChFaces || !changes[0].CanUndo {
		t.Fatalf("history: %+v", changes)
	}
	if n, _ := f.lib.QuizCounts(); n != 1 {
		t.Fatalf("unselected face affected: %d", n)
	}
}
