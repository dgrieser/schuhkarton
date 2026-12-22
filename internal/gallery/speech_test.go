package gallery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSpeechLevels(t *testing.T) {
	pcm := make([]byte, pcmPerSecond)
	if m, p := speechLevels(pcm); !math.IsInf(m, -1) || !math.IsInf(p, -1) {
		t.Fatal("silence", m, p)
	}
	binary.LittleEndian.PutUint16(pcm, 32768)
	if m, p := speechLevels(pcm); m >= speechLoud || p != 0 {
		t.Fatal("brief peak", m, p)
	}
	for i := range len(pcm) / 2 {
		binary.LittleEndian.PutUint16(pcm[i*2:], 16384)
	}
	if m, p := speechLevels(pcm); math.Abs(m+6.02) > .01 || m != p {
		t.Fatal("half amplitude", m, p)
	}
}

func TestCleanSpeech(t *testing.T) {
	for in, want := range map[string]string{
		" Guten Morgen, Mama. ":               "Guten Morgen, Mama.",
		" Vielen Dank.":                       "",
		"Tschüss!":                            "",
		" * Musik *":                          "",
		"*Motor*  *Motor*  *Motor*":           "",
		"[Lachen] Da ist der Hund!":           "Da ist der Hund!",
		"Untertitel im Auftrag des ZDF, 2017": "",
		"Hä, hä, hä, hä, hä, hä, hä, hä, hä, hä.":            "",
		"Untertitel der Amara.org-Community":                 "",
		"Das ist die Nummer 76. Untertitelung des ZDF, 2020": "Das ist die Nummer 76.",
		"Nein, mach das nicht, Lilly. Ist das ewig? Ja.":     "Nein, mach das nicht, Lilly. Ist das ewig? Ja.",
	} {
		if got := cleanSpeech(in); got != want {
			t.Errorf("cleanSpeech(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestTranscribeVideos sends the sound of a video to the model and skips a
// silent one; needs ffmpeg for the test videos.
func TestTranscribeVideos(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	root := t.TempDir()
	mk := func(name, audio string) {
		t.Helper()
		out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x48:d=1", "-f", "lavfi", "-i", audio,
			"-t", "1", "-shortest", "-c:v", "mpeg4", "-c:a", "aac", filepath.Join(root, name)).CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	mk("talk.mp4", "sine=frequency=440:sample_rate=16000:duration=1")
	mk("quiet.mp4", "anullsrc=r=16000:cl=mono")
	if out, err := exec.Command(ff, "-v", "error", "-i", filepath.Join(root, "talk.mp4"), "-an", "-c:v", "copy", filepath.Join(root, "mute.mp4")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	writeTestJPEG(t, filepath.Join(root, "photo.jpg"), 40, 30)
	f := &fakeAI{}
	srv := f.server(t)
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, FFmpeg: ff,
		Speech: SpeechOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "whisper-large-v3-turbo", Workers: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.transcribeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.speechCalls.Load(); n != 1 {
		t.Errorf("only the video with sound goes to the model: %d calls", n)
	}
	talk := byRel(l, "talk.mp4")
	s := l.speechOf(talk)
	if s == nil || s.Text != "Hallo Oma, guck mal!" || s.Lang != "de" {
		t.Fatalf("speech: %+v", s)
	}
	for _, name := range []string{"quiet.mp4", "mute.mp4"} {
		if q := l.speechOf(byRel(l, name)); q == nil || q.Text != "" {
			t.Errorf("%s: %+v", name, q)
		}
	}
	if files, err := filepath.Glob(filepath.Join(l.opt.CacheDir, "speech-*.pcm")); err != nil || len(files) != 0 {
		t.Errorf("temporary audio left behind: %v, %v", files, err)
	}
	if l.SpeechApplies(byRel(l, "photo.jpg")) {
		t.Error("a photo without Live Photo video has no sound")
	}
	hits := l.Search("oma", "", "de")
	if len(hits) != 1 || hits[0].ID != talk.ID {
		t.Errorf("search: %+v", hits)
	}
	if res := TestSpeech(ctx, SpeechOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "whisper-large-v3-turbo"}); !res.OK {
		t.Errorf("test: %+v", res)
	}
}

// TestSpeechFallback: when the first model hears nothing in loud sound, the
// second one listens; a second model the service lacks changes nothing.
func TestSpeechFallback(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	f := &fakeAI{}
	srv := f.server(t)
	for fallback, want := range map[string]string{"cohere-x": "Guck mal, Philip.", "missing-model": ""} {
		root := t.TempDir()
		out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x48:d=1", "-f", "lavfi",
			"-i", "sine=frequency=440:sample_rate=16000:duration=1", "-t", "1", "-shortest", "-c:v", "mpeg4", "-c:a", "aac",
			filepath.Join(root, "talk.mp4")).CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, FFmpeg: ff,
			Speech: SpeechOptions{URL: srv.URL + "/v1", Key: "test-key", Model: "whisper-silent", Fallback: fallback, Workers: 1}})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if err := l.Scan(ctx); err != nil {
			t.Fatal(err)
		}
		if err := l.transcribeAll(ctx); err != nil {
			t.Fatal(err)
		}
		s := l.speechOf(byRel(l, "talk.mp4"))
		if s == nil || s.Text != want {
			t.Errorf("%s: %+v", fallback, s)
		} else if want != "" && s.Model != fallback {
			t.Errorf("%s: model %q", fallback, s.Model)
		}
		l.Close()
	}
}

func TestSparseSpeech(t *testing.T) {
	for _, tc := range []struct {
		name               string
		seconds            int
		mean               float64
		primary, alternate string
		ask, replace       bool
	}{
		{"truncated", 19, -19, "Okay.", "Hello everyone, we all wish you a lovely weekend.", true, true},
		{"brief response", 20, -21, "Okay.", "Yes, all right.", true, false},
		{"empty fallback", 20, -21, "Okay.", "[Noise]", true, false},
		{"short video", 4, -16, "Okay.", "", false, false},
		{"quiet", 20, -42, "Okay.", "", false, false},
		{"ordinary", 20, -20, "Look at the blue car!", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				text := tc.primary
				if r.FormValue("model") == "second" {
					asked.Store(true)
					text = tc.alternate
				}
				json.NewEncoder(w).Encode(map[string]string{"text": text})
			}))
			defer srv.Close()
			l := &Library{}
			l.speechJob.client = newAIClient(AIOptions{URL: srv.URL, Key: "test", Model: "first"})
			l.opt.Speech.Fallback = "second"
			got, err := l.transcribePart(t.Context(), make([]byte, tc.seconds*pcmPerSecond), tc.mean)
			want, model := tc.primary, "first"
			if tc.replace {
				want, model = tc.alternate, "second"
			}
			if err != nil || got.Text != want || got.Model != model || asked.Load() != tc.ask {
				t.Fatalf("result %+v, fallback %v, error %v", got, asked.Load(), err)
			}
		})
	}
}

func TestSpeechParts(t *testing.T) {
	// A gap just before the request limit should be chosen over a
	// mid-word cut. Concatenating the WAV payloads must recover every sample.
	pcm := bytes.Repeat([]byte{0, 32}, 100*pcmPerSecond)
	gap := 176 * pcmPerSecond
	clear(pcm[gap : gap+pcmPerSecond/5])
	wantCut := gap + pcmPerSecond/10
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		part := calls.Add(1)
		file, h, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || h.Filename != "audio.wav" || h.Header.Get("Content-Type") != "audio/wav" || len(data) < 44 ||
			string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" ||
			binary.LittleEndian.Uint32(data[24:]) != speechRate ||
			int(binary.LittleEndian.Uint32(data[40:])) != len(data)-44 {
			t.Errorf("invalid WAV: %d bytes, %v", len(data), err)
			w.WriteHeader(400)
			return
		}
		want, text := pcm[:wantCut], "First."
		if part == 2 {
			want, text = pcm[wantCut:], "Second."
		}
		if !bytes.Equal(data[44:], want) {
			t.Errorf("part %d: wrong samples (%d bytes, expected %d)", part, len(data)-44, len(want))
		}
		json.NewEncoder(w).Encode(map[string]string{"text": text, "language": "en"})
	}))
	defer srv.Close()
	l := &Library{}
	l.speechJob.client = newAIClient(AIOptions{URL: srv.URL, Key: "test", Model: "first"})
	got, err := l.transcribePCM(t.Context(), bytes.NewReader(pcm), int64(len(pcm)))
	if err != nil || calls.Load() != 2 || got.Text != "First. Second." || got.Lang != "en" {
		t.Fatalf("result %+v, calls %d, error %v", got, calls.Load(), err)
	}
	if partial, err := l.transcribePCM(t.Context(), bytes.NewReader(pcm), int64(len(pcm))+2); err == nil || partial != nil {
		t.Fatal("accepted a partial recording")
	}
	clear(pcm[:speechPart])
	if text, err := l.transcribePCM(t.Context(), bytes.NewReader(pcm), speechPart); err != nil || text.Text != "" || calls.Load() != 3 {
		t.Fatal("silent recording triggered a request", text, err, calls.Load())
	}
}

func TestSpeechReviews(t *testing.T) {
	l := &Library{opt: Options{Roots: []Root{{Name: "B"}}}, items: []*Item{
		{ID: "still", Kind: Photo},
		{ID: "photo", Kind: Photo, Rel: "album/live.jpg", LiveVideo: "motion"},
		{ID: "motion", Kind: Video, LivePhoto: "photo"},
		{ID: "silent", Kind: Video, Rel: "silent.mov"},
		{ID: "error", Kind: Video, Rel: "bad.mov"},
		{ID: "waiting", Kind: Video, Rel: "new.mov"},
		{ID: "queued", Kind: Video, Rel: "again.mov"},
	}}
	if len(l.SpeechReviews()) != 0 {
		t.Fatal("speech disabled")
	}
	l.speechJob.client = &aiClient{}
	l.speechJob.urgent.ids = map[string]bool{"queued": true}
	l.speech.items = map[string]*SpeechInfo{
		"B/album/live.jpg": {At: 123, Model: "a + b", Text: strings.Repeat("ü ", 60)},
		"B/silent.mov":     {At: 456},
		"B/bad.mov":        {At: 789, Model: "a", Err: "private details"},
	}
	got := l.SpeechReviews()
	want := []SpeechReview{
		{ID: "photo", Name: "live.jpg", State: "text", At: 123, Model: "a + b", Words: 60, Preview: strings.Repeat("ü ", 50) + "…"},
		{ID: "silent", Name: "silent.mov", State: "empty", At: 456},
		{ID: "error", Name: "bad.mov", State: "failed", At: 789, Model: "a"},
		{ID: "waiting", Name: "new.mov", State: "waiting"},
		{ID: "queued", Name: "again.mov", State: "queued"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
