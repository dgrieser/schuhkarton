package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/dgrieser/schuhkarton/internal/auth"
	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/config"
	"github.com/dgrieser/schuhkarton/internal/gallery"
)

func TestVisitorPriorityDuringRequest(t *testing.T) {
	for _, tt := range []struct {
		path  string
		pause bool
	}{
		{"/v/test", true},
		{"/api/items", true},
		{"/api/status", false},
		{"/api/ops/test", false},
		{"/healthz", false},
	} {
		t.Run(tt.path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &Server{cfg: config.Defaults(), lib: &gallery.Library{}, token: "test"}
				s.cfg.Access.Anonymous = true
				ctx := s.lib.Visitors.Background(t.Context())
				started, release, resumed := make(chan struct{}), make(chan struct{}), make(chan struct{})
				h := s.gate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
					close(started)
					<-release
				}))
				req := httptest.NewRequest(http.MethodGet, tt.path, nil)
				req.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
				go h.ServeHTTP(httptest.NewRecorder(), req)
				<-started
				go func() {
					background.Wait(ctx)
					close(resumed)
				}()
				synctest.Wait()
				select {
				case <-resumed:
					if tt.pause {
						t.Error("worker resumed during a visitor request")
					}
				default:
					if !tt.pause {
						t.Error("poll blocked background work")
					}
				}
				close(release)
				<-resumed
			})
		})
	}
}

type fixture struct {
	t     *testing.T
	h     http.Handler
	cfg   *config.Config
	users *auth.Store
	lib   *gallery.Library // photoFixture only
}

func newFixture(t *testing.T, token string, anonymous bool) *fixture {
	t.Helper()
	dir := t.TempDir()
	lib, err := gallery.Open(gallery.Options{Roots: []gallery.Root{{Name: "Bilder", Path: t.TempDir()}}, CacheDir: filepath.Join(dir, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lib.Close)
	users, err := auth.Open(filepath.Join(dir, "users.json"))
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(users.Create("Anna", "admin-pass", auth.RoleAdmin, false))
	must(users.Create("Ben", "user-pass", auth.RoleUser, false))
	must(users.Create("Cara", "wait-pass", auth.RoleUser, true))
	cfg := config.Defaults()
	cfg.Access.Anonymous = anonymous
	h := New(context.Background(), Options{Lib: lib, Config: cfg, Token: token, Users: users})
	return &fixture{t: t, h: h, cfg: cfg, users: users}
}

// do sends a request with an optional session cookie and returns the status.
func (f *fixture) do(method, path, body, session string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "192.168.1.5:8088" // as in a home network (httptest's example.com could be any site)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			r.Host = hdr[i+1]
			continue
		}
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f *fixture) login(name, pw string) string {
	f.t.Helper()
	w := f.do("POST", "/api/auth/login", `{"name":"`+name+`","password":"`+pw+`"}`, "")
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c.Value
		}
	}
	f.t.Fatalf("login %s failed: %s", name, w.Body.String())
	return ""
}

func TestPermissions(t *testing.T) {
	f := newFixture(t, "", true)
	ben := f.login("Ben", "user-pass")
	anna := f.login("Anna", "admin-pass")
	cases := []struct {
		method, path, body, session string
		want                        int
	}{
		{"GET", "/api/items", "", "", 200},
		{"POST", "/api/fav", `{"ids":[],"on":true}`, "", 401},
		{"POST", "/api/fav", `{"ids":[],"on":true}`, ben, 200},
		{"POST", "/api/face/x/0", `{"name":"x"}`, "", 401},
		{"POST", "/api/rescan", `{}`, "", 403},
		{"POST", "/api/rescan", `{}`, ben, 403},
		{"GET", "/api/users", "", ben, 403},
		{"GET", "/api/users", "", anna, 200},
		{"GET", "/api/trash", "", "", 401},
		{"GET", "/api/trash", "", ben, 200},
		{"GET", "/api/admin/date-check/x", "", ben, 403},
		{"POST", "/api/admin/date-check/x", "{}", ben, 403},
		{"GET", "/api/admin/date-check/x", "", anna, 404},
		{"GET", "/api/admin/history", "", ben, 403},
		{"GET", "/api/admin/history", "", anna, 200},
		{"POST", "/api/users", `{"name":"Dora","password":"dora-pass","role":"user"}`, anna, 200},
		{"GET", "/api/people/hidden", "", "", 401},
		{"GET", "/api/people/hidden", "", ben, 200},
		{"POST", "/api/people/hidden/h-x/show", `{}`, "", 401},
		{"POST", "/api/people/hidden/h-x/show", `{}`, ben, 400},
		{"GET", "/api/admin/rules", "", ben, 403},
		{"GET", "/api/admin/rules", "", anna, 200},
		{"POST", "/api/admin/rules/preview", `{"list":[]}`, ben, 403},
		{"POST", "/api/admin/rules/apply", `{}`, ben, 403},
	}
	for _, c := range cases {
		if got := f.do(c.method, c.path, c.body, c.session).Code; got != c.want {
			t.Errorf("%s %s (session %v): %d, want %d", c.method, c.path, c.session != "", got, c.want)
		}
	}
	// pending accounts cannot sign in
	w := f.do("POST", "/api/auth/login", `{"name":"Cara","password":"wait-pass"}`, "")
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	if res["ok"] == true || res["pending"] != true {
		t.Errorf("pending login: %s", w.Body.String())
	}
	// /api/me tells the role
	json.Unmarshal(f.do("GET", "/api/me", "", anna).Body.Bytes(), &res)
	if res["role"] != "admin" || res["pendingUsers"] != float64(1) {
		t.Errorf("me: %v", res)
	}
	// state changes from other sites are refused
	if got := f.do("POST", "/api/fav", `{"ids":[],"on":true}`, ben, "Origin", "https://evil.example").Code; got != 403 {
		t.Errorf("cross-origin: %d", got)
	}
}

func TestLoginRequired(t *testing.T) {
	f := newFixture(t, "", false)
	if w := f.do("GET", "/", "", ""); w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("GET / without login: %d %s", w.Code, w.Header().Get("Location"))
	}
	if got := f.do("GET", "/api/items", "", "").Code; got != 401 {
		t.Errorf("items without login: %d", got)
	}
	for _, p := range []string{"/login", "/api/me", "/assets/app.css"} {
		if got := f.do("GET", p, "", "").Code; got != 200 {
			t.Errorf("%s: %d", p, got)
		}
	}
	ben := f.login("Ben", "user-pass")
	if got := f.do("GET", "/api/items", "", ben).Code; got != 200 {
		t.Errorf("items with login: %d", got)
	}
}

func TestAccessKeyOnlyForAnonymous(t *testing.T) {
	f := newFixture(t, "geheimer-schluessel", true)
	if got := f.do("GET", "/api/items", "", "").Code; got != 401 {
		t.Errorf("without key: %d", got)
	}
	w := f.do("GET", "/?t=geheimer-schluessel", "", "")
	if w.Code != http.StatusFound {
		t.Fatalf("key link: %d", w.Code)
	}
	if loc := f.do("GET", "//evil.example/?t=geheimer-schluessel", "", "").Header().Get("Location"); loc != "/evil.example/" {
		t.Errorf("key link with a host in the path leads to %q", loc)
	}
	r := httptest.NewRequest("GET", "/api/items", nil)
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Errorf("with key cookie: %d", rec.Code)
	}
	ben := f.login("Ben", "user-pass")
	if got := f.do("GET", "/api/items", "", ben).Code; got != 200 {
		t.Errorf("account without key: %d", got)
	}
}

func TestSetupClaimsRegisteredAccount(t *testing.T) {
	dir := t.TempDir()
	users, _ := auth.Open(filepath.Join(dir, "users.json"))
	users.Create("Eva", "eva-passwort", auth.RoleUser, true) // registered at /login, no admin yet
	cfg := config.Defaults()
	cfg.SetPath(filepath.Join(dir, "config.yaml"))
	cfg.Library.Folders = []config.Folder{{Name: "B", Path: t.TempDir()}}
	applied := make(chan bool, 1)
	h := NewSetup(SetupOptions{Token: "tok", Users: users, Config: func() *config.Config { return cfg }, Listen: func() string { return "127.0.0.1:1" },
		Apply: func(ctx context.Context, p Plan, progress func(Progress)) (string, error) {
			applied <- true
			return "/", nil
		}}).Handler()
	save := func(pw string) map[string]any {
		body, _ := json.Marshal(map[string]any{"config": cfg, "tokenMode": "keep", "admin": map[string]string{"name": "eva", "password": pw}})
		r := httptest.NewRequest("POST", "/api/setup/save", strings.NewReader(string(body)))
		r.AddCookie(&http.Cookie{Name: setupCookie, Value: "tok"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var res map[string]any
		json.Unmarshal(w.Body.Bytes(), &res)
		return res
	}
	if res := save("falsch-falsch"); res["ok"] == true {
		t.Fatalf("wrong password accepted: %v", res)
	}
	if users.HasAdmin() {
		t.Fatal("admin without the right password")
	}
	if res := save("eva-passwort"); res["ok"] != true {
		t.Fatalf("claim: %v", res)
	}
	<-applied
	if u, _ := users.Get("Eva"); !u.IsAdmin() {
		t.Fatalf("Eva is not admin: %+v", u)
	}
}

// Behind a reverse proxy under a path of the public address, the start page
// is that path; reached directly, it is "/".
func TestHomePath(t *testing.T) {
	req := func(host string, hdr ...string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return r
	}
	const pub = "https://home.example.org/schuhkarton"
	for _, c := range []struct {
		pub  string
		r    *http.Request
		want string
	}{
		{"", req("pi:8088"), "/"},
		{pub, req("192.168.1.5:8088"), "/"},
		{pub, req("home.example.org"), "/schuhkarton/"},
		{pub, req("127.0.0.1:8088", "X-Forwarded-For", "203.0.113.9"), "/schuhkarton/"},
		{pub, req("127.0.0.1:8088", "X-Forwarded-Host", "home.example.org"), "/schuhkarton/"},
		{"https://fotos.example.org", req("fotos.example.org"), "/"},
	} {
		if got := homePath(c.pub, c.r); got != c.want {
			t.Errorf("homePath(%q, %s) = %q, want %q", c.pub, c.r.Host, got, c.want)
		}
	}
	if got := safeNext("", "/schuhkarton/"); got != "/schuhkarton/" {
		t.Errorf("no next: %q", got)
	}
}

// Not signed in behind the proxy: the login page leads back to the gallery
// under its path, and so does /api/me's home for the login page.
func TestLoginNextBehindProxy(t *testing.T) {
	f := newFixture(t, "", false)
	f.cfg.Server.PublicURL = "https://home.example.org/schuhkarton"
	w := f.do("GET", "/", "", "", "X-Forwarded-For", "203.0.113.9")
	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != "/login?next=%2Fschuhkarton%2F" {
		t.Errorf("proxied: %d %q", w.Code, loc)
	}
	if loc := f.do("GET", "/", "", "").Header().Get("Location"); loc != "/login?next=%2F" {
		t.Errorf("direct: %q", loc)
	}
	var me struct{ Home string }
	json.Unmarshal(f.do("GET", "/api/me", "", "", "X-Forwarded-For", "203.0.113.9").Body.Bytes(), &me)
	if me.Home != "/schuhkarton/" {
		t.Errorf("me.home %q", me.Home)
	}
}

// Without an account and without a key the gallery only answers under a
// name no other site could use (DNS rebinding).
func TestAnonymousNeedsKnownHost(t *testing.T) {
	for host, want := range map[string]bool{
		"":                               true,
		"localhost:8088":                 true,
		"127.0.0.1:8088":                 true,
		"192.168.1.5":                    true,
		"[::1]:8088":                     true,
		"[fe80::1%25eth0]:8088":          true,
		"pi:8088":                        true,
		"raspberrypi.local":              true,
		"nas.fritz.box:8088":             true,
		"fotos.example.org":              true, // public_url
		"FOTOS.example.org.:80":          true,
		"evil.example:8088":              false,
		"fotos.example.org.evil.example": false,
		"evil-local":                     true, // no dot: nobody's name on the internet
		"x.local.evil.example":           false,
	} {
		if got := hostKnown(host, "https://fotos.example.org/x"); got != want {
			t.Errorf("hostKnown(%q) = %v, want %v", host, got, want)
		}
	}
	f := newFixture(t, "", true)
	ben := f.login("Ben", "user-pass")
	for _, c := range []struct {
		path, session, host string
		want                int
	}{
		{"/api/items", "", "192.168.1.5:8088", 200},
		{"/api/items", "", "evil.example:8088", 401},
		{"/o/x", "", "evil.example:8088", 302}, // to the login page
		{"/api/items", ben, "evil.example:8088", 200},
		{"/api/me", "", "evil.example:8088", 200},
		{"/login", "", "evil.example:8088", 200},
	} {
		if got := f.do("GET", c.path, "", c.session, "Host", c.host).Code; got != c.want {
			t.Errorf("GET %s as %s (session %v): %d, want %d", c.path, c.host, c.session != "", got, c.want)
		}
	}
	var me struct{ KeyOK bool }
	json.Unmarshal(f.do("GET", "/api/me", "", "", "Host", "evil.example:8088").Body.Bytes(), &me)
	if me.KeyOK {
		t.Error("the login page would offer viewing without an account under a foreign name")
	}
	f.cfg.Server.PublicURL = "https://evil.example"
	if got := f.do("GET", "/api/items", "", "", "Host", "evil.example").Code; got != 200 {
		t.Errorf("under the public address: %d", got)
	}
	// with a key the name does not matter: the key cookie belongs to one name
	k := newFixture(t, "geheimer-schluessel", true)
	w := k.do("GET", "/?t=geheimer-schluessel", "", "", "Host", "fotos.example.net")
	r := httptest.NewRequest("GET", "/api/items", nil)
	r.Host = "fotos.example.net"
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	k.h.ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Errorf("with the key under another name: %d", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	for n, want := range map[string]string{
		"/":                    "/",
		"/#/fotos%7Cabc":       "/#/fotos%7Cabc",
		"/setup":               "/setup",
		"/?q=a%20b":            "/?q=a%20b",
		"":                     "/home/",
		"https://evil.example": "/home/",
		"//evil.example":       "/home/",
		"/\\evil.example":      "/home/",
		"/\t/evil.example":     "/home/",
		"/\n/evil.example":     "/home/",
		"/a\\b":                "/home/",
		"/login?next=/":        "/home/",
		"javascript:alert(1)":  "/home/",
	} {
		if got := safeNext(n, "/home/"); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", n, got, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	for _, c := range []struct {
		remote string
		xff    []string
		want   string
	}{
		{"192.168.1.7:5000", nil, "192.168.1.7"},
		{"192.168.1.7:5000", []string{"1.2.3.4"}, "192.168.1.7"}, // anybody can send the header
		{"127.0.0.1:5000", nil, "127.0.0.1"},
		{"127.0.0.1:5000", []string{"1.2.3.4"}, "1.2.3.4"},
		{"127.0.0.1:5000", []string{"9.9.9.9, 1.2.3.4"}, "1.2.3.4"}, // the proxy's own entry is the last
		{"[::1]:5000", []string{"9.9.9.9", "2001:db8::1"}, "2001:db8::1"},
		{"127.0.0.1:5000", []string{"nonsense"}, "127.0.0.1"},
	} {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = c.remote
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, %v) = %q, want %q", c.remote, c.xff, got, c.want)
		}
	}
}

func TestHeaders(t *testing.T) {
	f := newFixture(t, "", true)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/login", nil)
	r.Host = "127.0.0.1:8088"
	Headers(f.h).ServeHTTP(w, r)
	h := w.Header()
	if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Errorf("Content-Security-Policy %q", csp)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "SAMEORIGIN" || h.Get("Referrer-Policy") == "" {
		t.Errorf("headers: %v", h)
	}
	// the pages hold no inline scripts or handlers, which the policy would stop
	for _, page := range []string{"index.html", "login.html", "setup.html"} {
		b, err := fs.ReadFile(UIFiles(""), page)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"<script>", " onsubmit=", " onclick=", " onload=", "https://unpkg.com"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s contains %q", page, bad)
			}
		}
	}
}

func TestSettingsPrograms(t *testing.T) {
	cur := config.Defaults()
	for _, c := range []struct {
		exiftool, ffmpeg, python string
		ok                       bool
	}{
		{"", "", "", true},
		{"/usr/bin/exiftool", "/opt/ffmpeg-7/bin/ffmpeg7", "/usr/bin/python3.12", true},
		{`/opt/Image-ExifTool/exiftool(-k).exe`, "", "/opt/pypy/bin/pypy3", true},
		{"/bin/sh", "", "", false},
		{"", "/usr/bin/env", "", false},
		{"", "", "/fotos/2019/python.jpg/../evil", false},
		{"exiftool", "", "", false}, // found on the PATH when the field is empty
	} {
		next := cur.Clone()
		next.Media.ExifTool, next.Media.FFmpeg, next.Faces.Python = c.exiftool, c.ffmpeg, c.python
		if err := checkPrograms(cur, next); (err == nil) != c.ok {
			t.Errorf("checkPrograms(%q, %q, %q): %v", c.exiftool, c.ffmpeg, c.python, err)
		}
	}
	// what the configuration file names already stays
	cur.Media.FFmpeg = "/usr/local/bin/my-encoder"
	if err := checkPrograms(cur, cur.Clone()); err != nil {
		t.Errorf("unchanged: %v", err)
	}
	for name, want := range map[string]bool{"MITTWALD_LLM_API_KEY": true, "OPENAI_API_KEY": true, "my_token": true,
		"HOME": false, "DATABASE_URL": false, "": false, "A KEY": false, "KEY=x": false} {
		if got := keyVariable(name); got != want {
			t.Errorf("keyVariable(%q) = %v, want %v", name, got, want)
		}
	}
}
