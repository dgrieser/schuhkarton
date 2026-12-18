package gallery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseAIAnswer(t *testing.T) {
	cases := map[string]string{
		"plain":  `{"de":"Ein Hund am Strand.","en":"A dog on the beach.","tags_de":["hund","strand"],"tags_en":["dog","beach"],"people":0}`,
		"fenced": "Hier:\n```json\n{\"de\":\"Ein Hund am Strand.\",\"en\":\"A dog on the beach.\",\"tags_de\":\"Hund, Strand\",\"tags_en\":[\"Dog\",\"beach\",\"dog\"],\"people\":\"0\"}\n```",
		"think":  "<think>looks like a dog</think>{\"de\":\"Ein Hund am Strand.\",\"en\":\"A dog on the beach.\",\"tags_de\":[\"hund\",\"strand\"],\"tags_en\":[\"dog\",\"beach\"]}",
		"cut":    "the dog …</think>\n{\"de\":\"Ein Hund am Strand.\",\"en\":\"A dog on the beach.\",\"tags_de\":[\"hund\",\"strand\"],\"tags_en\":[\"dog\",\"beach\"]}",
	}
	for name, in := range cases {
		a, err := parseAIAnswer(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if a.De != "Ein Hund am Strand." || a.En != "A dog on the beach." || strings.Join(a.TagsDe, ",") != "hund,strand" || strings.Join(a.TagsEn, ",") != "dog,beach" {
			t.Errorf("%s: %+v", name, a)
		}
	}
	for _, bad := range []string{"no json here", `{"foo":1}`, `{"de": }`} {
		if _, err := parseAIAnswer(bad); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

// fakeAI is an OpenAI-compatible server: /models and /chat/completions.
type fakeAI struct {
	status      atomic.Int32 // answer with this HTTP status when not 0
	calls       atomic.Int32
	speechCalls atomic.Int32
	trCalls     atomic.Int32 // translations of recognized text
	noKwarg     bool         // refuse chat_template_kwargs like a strict server
	noVideo     bool         // refuse video_url like a server started without video input
	mu          sync.Mutex
	lastReq     map[string]any
}

// media counts the videos and pictures of the last request and returns its prompt.
func (f *fakeAI) media() (videos, pictures int, prompt string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	msgs, _ := f.lastReq["messages"].([]any)
	for _, m := range msgs {
		parts, _ := m.(map[string]any)["content"].([]any)
		for _, p := range parts {
			switch pm := p.(map[string]any); pm["type"] {
			case "video_url":
				videos++
			case "image_url":
				pictures++
			case "text":
				prompt, _ = pm["text"].(string)
			}
		}
	}
	return
}

func (f *fakeAI) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"invalid key"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"vision-1"},{"id":"text-1"}]}`)
		case "/v1/chat/completions":
			f.calls.Add(1)
			if s := f.status.Load(); s != 0 {
				w.WriteHeader(int(s))
				io.WriteString(w, `{"error":{"message":"busy"}}`)
				return
			}
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			f.mu.Lock()
			f.lastReq = req
			f.mu.Unlock()
			if _, ok := req["chat_template_kwargs"]; ok && f.noKwarg {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"Unrecognized request argument: chat_template_kwargs"}}`)
				return
			}
			if v, _, _ := f.media(); v > 0 && f.noVideo {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"At most 0 video(s) may be provided in one prompt."}}`)
				return
			}
			if msgs, _ := req["messages"].([]any); len(msgs) == 2 {
				if p, _ := msgs[1].(map[string]any)["content"].(string); strings.Contains(p, "<<<text>>>") {
					if req["model"] != "vision-1" {
						w.WriteHeader(404)
						io.WriteString(w, `{"error":{"message":"The model does not exist."}}`)
						return
					}
					f.trCalls.Add(1) // a translation: the shopping list, or only numbers
					answer := "<<<lang>>>\nde\n<<<de>>>\nEinkaufszettel\n\nMilch\nBrot\n<<<en>>>\nShopping list\n\nMilk  \nBread\n"
					if strings.HasSuffix(p, "12345") {
						answer = "<think>numbers</think><<<lang>>>\nnone\n"
					}
					if strings.HasSuffix(p, "kaputt") { // an answer without the sections
						answer = "Hello"
					}
					b, _ := json.Marshal(map[string]any{
						"choices": []any{map[string]any{"message": map[string]any{"content": answer}}},
						"usage":   map[string]any{"total_tokens": 77},
					})
					w.Write(b)
					return
				}
			}
			if req["model"] == "GLM-OCR" { // text recognition: plain text, in a code fence like some models do
				b, _ := json.Marshal(map[string]any{
					"choices": []any{map[string]any{"message": map[string]any{"content": "```\nEinkaufszettel\n\n\nMilch  \nBrot\n```"}}},
					"usage":   map[string]any{"total_tokens": 900},
				})
				w.Write(b)
				return
			}
			if req["model"] != "vision-1" {
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"The model does not exist."}}`)
				return
			}
			answer := `{"de":"Ein Hund spielt im Schnee.","en":"A dog plays in the snow.","tags_de":["hund","schnee","winter"],"tags_en":["dog","snow","winter"],"people":1}`
			b, _ := json.Marshal(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": "```json\n" + answer + "\n```"}}},
				"usage":   map[string]any{"total_tokens": 321},
			})
			w.Write(b)
		case "/v1/audio/transcriptions":
			f.speechCalls.Add(1)
			if err := r.ParseMultipartForm(8 << 20); err != nil || r.FormValue("model") == "" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"bad form"}}`)
				return
			}
			file, h, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"no file"}}`)
				return
			}
			defer file.Close()
			want := map[string]string{"audio.mp3": "audio/mpeg", "test.wav": "audio/wav"}
			if got := h.Header.Get("Content-Type"); got != want[h.Filename] {
				t.Errorf("unexpected audio type for %s: %s", h.Filename, got)
			}
			switch r.FormValue("model") {
			case "whisper-silent": // heard nothing it was sure of
				io.WriteString(w, `{"text":" Vielen Dank.","language":"de","segments":[{"text":" Vielen Dank.","avg_logprob":-1.4}]}`)
				return
			case "cohere-x": // a second model without confidence values
				io.WriteString(w, `{"text":"Guck mal, Philip.","language":"de","segments":[{"text":"Guck mal, Philip."}]}`)
				return
			case "missing-model":
				w.WriteHeader(404)
				io.WriteString(w, `{"error":{"message":"The model does not exist."}}`)
				return
			}
			// one clear segment and one the model was unsure of (a made-up phrase)
			io.WriteString(w, `{"text":" Hallo Oma, guck mal! Vielen Dank.","language":"german","duration":1.0,
				"segments":[{"text":" Hallo Oma, guck mal!","avg_logprob":-0.3,"no_speech_prob":null},
				{"text":" Vielen Dank.","avg_logprob":-1.6,"no_speech_prob":null}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAIClientEndpoint(t *testing.T) {
	for _, address := range []string{"", " / ", "localhost:8000/v1", "https://", "http://[bad"} {
		c := newAIClient(AIOptions{URL: address})
		endpoint, err := c.getEndpoint()
		var ae *aiError
		if endpoint != nil || !errors.As(err, &ae) || !ae.fatal {
			t.Errorf("expected a configuration error for %q, got %v", address, err)
		}
	}
}

func TestAIJobErrorScope(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":false}`)
	}))
	defer srv.Close()
	c := newAIClient(AIOptions{URL: srv.URL, Model: "vision"})
	for _, img := range [][]byte{testPicture(), nil} {
		_, err := c.describe(ctx, img, "", false)
		if err == nil || jobStop(ctx, err) != nil {
			t.Errorf("one bad response or image must not stop the queue: %v", err)
		}
	}
	srv.Close()
	if _, err := c.describe(ctx, testPicture(), "", false); jobStop(ctx, err) == nil {
		t.Errorf("network failure must pause the queue: %v", err)
	}
}

func TestAIClientErrors(t *testing.T) {
	defer func(u time.Duration) { rateUnknown = u }(rateUnknown)
	rateUnknown = 5 * time.Millisecond // its 429 is sent again a few times: quickly
	f := &fakeAI{}
	srv := f.server(t)
	ctx := context.Background()
	c := newAIClient(AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "vision-1"})
	a, err := c.describe(ctx, testPicture(), "", false)
	if err != nil || a.En != "A dog plays in the snow." || a.Tokens != 321 || a.People != 1 {
		t.Fatalf("describe: %+v %v", a, err)
	}
	content := f.lastReq["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if url := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string); !strings.HasPrefix(url, "data:image/jpeg;base64,") {
		t.Errorf("image not sent as data URL: %.40s", url)
	}
	if _, ok := f.lastReq["chat_template_kwargs"]; !ok {
		t.Error("thinking should be switched off")
	}
	var ae *aiError
	// wrong key: fatal
	bad := newAIClient(AIOptions{URL: srv.URL + "/v1", Key: "nope", Model: "vision-1"})
	if _, err := bad.describe(ctx, testPicture(), "", false); !errors.As(err, &ae) || !ae.fatal {
		t.Errorf("401 should be fatal: %v", err)
	}
	// unknown model: fatal
	wrong := newAIClient(AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "nope"})
	if _, err := wrong.describe(ctx, testPicture(), "", false); !errors.As(err, &ae) || !ae.fatal {
		t.Errorf("404 model should be fatal: %v", err)
	}
	// busy: transient
	f.status.Store(429)
	if _, err := c.describe(ctx, testPicture(), "", false); !errors.As(err, &ae) || !ae.transient {
		t.Errorf("429 should be transient: %v", err)
	}
	f.status.Store(0)
	// a server without chat_template_kwargs: retried without
	f.noKwarg = true
	if _, err := c.describe(ctx, testPicture(), "", false); err != nil {
		t.Errorf("retry without chat_template_kwargs: %v", err)
	}
	// models and the setup test
	res := TestAI(ctx, AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "vision-1"}, true)
	if res.Error != "" || len(res.Models) != 2 || res.Answer == nil {
		t.Errorf("TestAI: %+v", res)
	}
	if res := TestAI(ctx, AIOptions{URL: srv.URL + "/v1", Key: "nope"}, true); !res.Fatal {
		t.Errorf("TestAI with a wrong key: %+v", res)
	}
}

func TestAIDescriptionsSearchAndMove(t *testing.T) {
	f := &fakeAI{}
	srv := f.server(t)
	root := t.TempDir()
	cache := t.TempDir()
	for _, p := range []string{"2020/01 Januar Lübbecke/a.jpg", "2020/01 Januar Lübbecke/b.jpg"} {
		writeTestJPEG(t, filepath.Join(root, p), 64, 48)
	}
	opt := Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: cache, Workers: 1,
		AI: AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "vision-1", Workers: 2}}
	l, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.describeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("calls: %d", n)
	}
	st := l.Status()
	if st.AIMode != "on" || st.AIDone != 2 || st.AITodo != 2 || st.AITokens != 642 {
		t.Fatalf("status: %+v", st)
	}
	ids := func(q, lang string) []string {
		var out []string
		for _, h := range l.Search(q, "", lang) {
			out = append(out, h.ID)
		}
		sort.Strings(out)
		return out
	}
	a := byRel(l, "2020/01 Januar Lübbecke/a.jpg")
	if got := ids("schnee", "de"); len(got) != 2 {
		t.Errorf("German tag: %v", got)
	}
	if got := ids("dog", "en"); len(got) != 2 {
		t.Errorf("English tag: %v", got)
	}
	if got := ids("ki:spielt", "de"); len(got) != 2 {
		t.Errorf("ai field: %v", got)
	}
	if hits := l.Search("plays", "", "en"); len(hits) == 0 || !strings.Contains(hits[0].Snip, "\x01plays\x02") {
		t.Errorf("snippet from the English description: %+v", hits)
	}
	// a second pass has nothing to do
	if err := l.describeAll(ctx); err != nil || f.calls.Load() != 2 {
		t.Fatalf("second pass: %v, calls %d", err, f.calls.Load())
	}
	// moving keeps the description
	res, err := l.Move([]string{a.ID}, "B", "Anderswo")
	if err != nil || res.Changed != 1 {
		t.Fatalf("move: %+v %v", res, err)
	}
	moved := byRel(l, "Anderswo/a.jpg")
	if moved == nil || l.AIOf(moved) == nil {
		t.Fatalf("description lost on move: %+v", moved)
	}
	// redescribe and persistence across a restart
	if n := l.Redescribe([]string{moved.ID}); n != 1 || l.AIOf(moved) != nil {
		t.Fatalf("redescribe: %d", n)
	}
	l.Close()
	l2, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	if err := l2.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if b := byRel(l2, "2020/01 Januar Lübbecke/b.jpg"); b == nil || l2.AIOf(b) == nil {
		t.Fatal("description not kept across a restart")
	}
	if m := byRel(l2, "Anderswo/a.jpg"); m == nil || l2.AIOf(m) != nil {
		t.Fatal("redescribed item should wait for a new description")
	}
	// a fatal error stops the pass and is reported
	l2.aiJob.client.opt.Key = "nope"
	if err := l2.describeAll(ctx); err == nil {
		t.Fatal("expected the pass to stop on a wrong key")
	}
}

func TestJobRate(t *testing.T) {
	var r jobRate
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if got := r.perHour(t0); got != 0 {
		t.Errorf("before the start: %v", got)
	}
	r.begin(t0)
	for i := range 30 {
		r.add(t0.Add(time.Duration(i+1) * 10 * time.Second))
	}
	if got := r.perHour(t0.Add(2 * time.Minute)); got != 0 {
		t.Errorf("too early to tell: %v", got)
	}
	if got := r.perHour(t0.Add(10 * time.Minute)); got != 180 {
		t.Errorf("30 in 10 minutes: %v, want 180/h", got)
	}
	// only the last hour counts
	r.add(t0.Add(90 * time.Minute))
	if got := r.perHour(t0.Add(100 * time.Minute)); got != 1 {
		t.Errorf("one in the last hour: %v", got)
	}
}

func TestAILoopPausesWhenBusy(t *testing.T) {
	defer func(u time.Duration) { rateUnknown = u }(rateUnknown)
	rateUnknown = 5 * time.Millisecond // the 429 retries of send, quickly
	f := &fakeAI{}
	srv := f.server(t)
	root := t.TempDir()
	writeTestJPEG(t, filepath.Join(root, "2020/a.jpg"), 64, 48)
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1,
		AI: AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "vision-1", Workers: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	f.status.Store(429)
	l.bg.Add(1)
	go l.aiLoop(ctx)
	defer cancel()
	l.kickAI()
	waitFor := func(what string, ok func(Status) bool) Status {
		t.Helper()
		for range 200 {
			if st := l.Status(); ok(st) {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s: %+v", what, l.Status())
		return Status{}
	}
	st := waitFor("pause", func(s Status) bool { return s.AIPaused > 0 })
	if st.AIError == "" || st.AIPaused < time.Now().Unix() || st.AIDone != 0 || st.AITodo != 1 {
		t.Errorf("paused status: %+v", st)
	}
	// the service is back; a kick (a new scan) starts the job again
	f.status.Store(0)
	l.kickAI()
	st = waitFor("done", func(s Status) bool { return s.AIDone == 1 })
	if st.AIPaused != 0 || st.AIError != "" {
		t.Errorf("after the pause: %+v", st)
	}
}

func TestAIFailuresStayCounted(t *testing.T) {
	f := &fakeAI{}
	srv := f.server(t)
	root := t.TempDir()
	writeTestJPEG(t, filepath.Join(root, "2020/a.jpg"), 64, 48)
	if err := os.WriteFile(filepath.Join(root, "2020/broken.jpg"), []byte("not a picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1,
		AI: AIOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "vision-1", Workers: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.describeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if st := l.Status(); st.AIDone != 2 || st.AITodo != 2 || st.AIFail != 1 {
		t.Fatalf("first pass: %+v", st)
	}
	// the next pass does not try it again for a week, but still reports it
	if err := l.describeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if st := l.Status(); st.AIDone != 2 || st.AIFail != 1 || f.calls.Load() != 1 {
		t.Errorf("second pass: %+v, calls %d", st, f.calls.Load())
	}
}
