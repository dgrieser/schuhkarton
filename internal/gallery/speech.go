package gallery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/mittwald/cli-kit/ai"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// SpeechOptions configure speech recognition for videos and Live Photos by
// a transcription model (whisper-large-v3-turbo at mittwald AI hosting, or
// any OpenAI-compatible /audio/transcriptions). An empty Model is off.
type SpeechOptions struct {
	URL, Key string
	Model    string
	// Fallback is asked when Model hears little or nothing in sound loud enough for
	// speech (e.g. cohere-transcribe-03-2026 after whisper); "" none.
	Fallback string
	Workers  int
	// MaxSeconds limits how much of a long video is sent (0: 30 minutes).
	MaxSeconds int
}

// SpeechInfo is what was said in a video or Live Photo. It lives in
// speech.json, keyed like favorites (a Live Photo under its photo).
type SpeechInfo struct {
	Text  string `json:"text,omitempty"` // empty: nothing understood
	Lang  string `json:"lang,omitempty"`
	Model string `json:"model,omitempty"`
	At    int64  `json:"at"`
	// Err is the last failure for this file; it is tried again after ai.retry_failed.
	Err string `json:"err,omitempty"`
}

func (s *SpeechInfo) ok() bool { return s != nil && s.Err == "" }

const speechMaxSeconds = 30 * 60

// Audio quieter than speechQuiet on average (dB) and never louder than
// speechPeak holds no speech; models invent phrases for it. The peak keeps a
// few loud words in a long quiet video.
const (
	speechQuiet = -45.0
	speechPeak  = -25.0
	// The fallback model writes fluent sentences into quiet noise.
	speechLoud = -40.0
)

// --- storage ------------------------------------------------------------------

type speechStore struct {
	mu     sync.Mutex
	items  map[string]*SpeechInfo
	dirty  atomic.Bool
	saveMu sync.Mutex // one save at a time: a second one waits for the one writing
	ver    atomic.Int64
}

func (l *Library) loadSpeech() {
	l.speech.items = map[string]*SpeechInfo{}
	b, err := os.ReadFile(filepath.Join(l.opt.CacheDir, "speech.json"))
	if err != nil {
		return
	}
	var f struct {
		Items map[string]*SpeechInfo `json:"items"`
	}
	if json.Unmarshal(b, &f) == nil && f.Items != nil {
		l.speech.items = f.Items
	}
}

func (l *Library) saveSpeech() error {
	l.speech.saveMu.Lock()
	defer l.speech.saveMu.Unlock()
	if !l.speech.dirty.Swap(false) {
		return nil
	}
	l.speech.mu.Lock()
	b, err := json.Marshal(map[string]any{"version": 1, "items": l.speech.items})
	l.speech.mu.Unlock()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(l.opt.CacheDir, "speech.json"), b); err != nil {
		l.speech.dirty.Store(true) // tried again at the next save
		return fmt.Errorf("speech.json: %w", err)
	}
	return nil
}

func (l *Library) markSpeechDirty() {
	if l.speech.dirty.Swap(true) {
		return
	}
	background.AfterFunc(resultsEvery, func() {
		if err := l.saveSpeech(); err != nil {
			l.logf("%v", err)
		}
	})
}

// SpeechText returns what was said in a video or Live Photo ("" without).
func (l *Library) SpeechText(it *Item) string {
	if s := l.speechOf(it); s != nil {
		return s.Text
	}
	return ""
}

func (l *Library) speechOf(it *Item) *SpeechInfo {
	l.speech.mu.Lock()
	defer l.speech.mu.Unlock()
	s := l.speech.items[l.favKey(it)]
	if !s.ok() {
		return nil
	}
	cp := *s
	return &cp
}

func (l *Library) setSpeech(it *Item, s *SpeechInfo) bool { return l.storeSpeech(it, s, false) }

// storeSpeech keeps a result (false: dropped); force: also over one an undo put back (which
// a job that was running meanwhile does not replace: checked under the same lock).
func (l *Library) storeSpeech(it *Item, s *SpeechInfo, force bool) bool {
	l.speech.mu.Lock()
	if !force && l.recognizedPinned(ChSpeech, it) {
		l.speech.mu.Unlock()
		return false
	}
	l.speech.items[l.favKey(it)] = s
	l.speech.mu.Unlock()
	l.speech.ver.Add(1)
	l.markSpeechDirty()
	if it.Kind == Video {
		l.kickAISoon() // its description may wait for the words
	}
	return true
}

// SpeechReview summarizes a recording for the admin cleanup list. A Live
// Photo appears once under the same ID as its transcript and face labels.
type SpeechReview struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	State   string `json:"state"`
	At      int64  `json:"at,omitempty"`
	Model   string `json:"model,omitempty"`
	Words   int    `json:"words"`
	Preview string `json:"preview,omitempty"`
}

// SpeechReviews includes silent recordings, failed attempts and items still
// waiting for recognition. Avoid sending entire transcripts or service errors.
func (l *Library) SpeechReviews() []SpeechReview {
	out := []SpeechReview{}
	for _, it := range l.reviewItems() {
		if !l.SpeechApplies(it) {
			continue
		}
		c := SpeechReview{ID: it.ID, Name: filepath.Base(it.Rel), State: "waiting"}
		l.speech.mu.Lock()
		s := l.speech.items[l.favKey(it)]
		l.speech.mu.Unlock()
		if s != nil {
			c.At, c.Model = s.At, s.Model
			switch {
			case s.Err != "":
				c.State = "failed"
			case s.Text == "":
				c.State = "empty"
			default:
				c.State = "text"
				c.Words = len(strings.Fields(s.Text))
				c.Preview = s.Text
				n := 0
				for i := range s.Text {
					if n == 100 {
						c.Preview = s.Text[:i] + "…"
						break
					}
					n++
				}
			}
		} else if l.speechJob.isUrgent(it.ID) {
			c.State = "queued"
		}
		out = append(out, c)
	}
	return out
}

// renameSpeech moves texts to new keys ("" drops them).
func (l *Library) renameSpeech(pairs map[string]string) {
	l.speech.mu.Lock()
	changed := false
	for from, to := range pairs {
		if s, ok := l.speech.items[from]; ok {
			delete(l.speech.items, from)
			if to != "" {
				l.speech.items[to] = s
			}
			changed = true
		}
	}
	l.speech.mu.Unlock()
	if changed {
		l.speech.ver.Add(1)
		l.markSpeechDirty()
	}
}

// Retranscribe forgets what was heard in ids, so it is recognized again.
func (l *Library) Retranscribe(ids []string) int {
	l.unpinRecognized(ChSpeech, ids)
	n := 0
	var videos []*Item
	l.speech.mu.Lock()
	for _, id := range ids {
		if it := l.Get(id); it != nil && l.SpeechApplies(it) {
			delete(l.speech.items, l.favKey(it))
			n++
			if it.Kind == Video {
				videos = append(videos, it)
			}
		}
	}
	l.speech.mu.Unlock()
	l.speech.ver.Add(1)
	l.markSpeechDirty()
	// a video's description used the old words: made again with the new
	// ones (video.go), the old one stays until then
	for _, it := range videos {
		l.ai.mu.Lock()
		if a := l.ai.items[l.favKey(it)]; a.ok() && a.From != "" {
			cp := *a
			cp.From = ""
			l.ai.items[l.favKey(it)] = &cp
			l.markAIDirty()
		}
		l.ai.mu.Unlock()
	}
	l.speechJob.kick()
	l.kickXMP() // the old result leaves the files too
	return n
}

// --- background job -----------------------------------------------------------

// SpeechApplies reports whether speech recognition is on and listens to it.
func (l *Library) SpeechApplies(it *Item) bool {
	return l.speechJob.client != nil && speechEligible(it)
}

// speechEligible: videos of their own and Live Photos (the photo stands for
// its video).
func speechEligible(it *Item) bool {
	return (it.Kind == Video && it.LivePhoto == "") || (it.Kind == Photo && it.LiveVideo != "")
}

// speechReads returns the item with the sound (a Live Photo's video).
func (l *Library) speechReads(it *Item) []*Item {
	if it.Kind == Photo {
		if v := l.Get(it.LiveVideo); v != nil {
			return []*Item{v}
		}
	}
	return []*Item{it}
}

// speechSource returns the file with the sound.
func (l *Library) speechSource(it *Item) (string, error) {
	if it.Kind == Video {
		return l.Path(it), nil
	}
	v := l.Get(it.LiveVideo)
	if v == nil {
		return "", errors.New("Live-Photo-Video fehlt")
	}
	return l.Path(v), nil
}

func (l *Library) speechTask() jobTask {
	return jobTask{
		workers:  l.opt.Speech.Workers,
		eligible: speechEligible,
		reads:    l.speechReads,
		state: func(it *Item, now time.Time) (handled, failed bool) {
			l.speech.mu.Lock()
			s := l.speech.items[l.favKey(it)]
			l.speech.mu.Unlock()
			switch {
			case s.ok():
				return true, false
			case s != nil && now.Sub(time.Unix(s.At, 0)) < l.retryFailed():
				return true, true
			}
			return false, false
		},
		one:  l.transcribeOne,
		save: l.saveSpeech,
	}
}

func (l *Library) speechLoop(ctx context.Context) { l.jobLoop(ctx, &l.speechJob, l.speechTask()) }

func (l *Library) transcribeAll(ctx context.Context) error {
	return l.jobPass(ctx, &l.speechJob, l.speechTask())
}

func (l *Library) transcribeOne(ctx context.Context, it *Item) error {
	j := &l.speechJob
	fail := func(err error) error {
		if isUnreadable(err) { // not a failure of its own: tried once the share reads it
			j.handled(true, 0)
			return nil
		}
		l.logf("speech %s: %v", it.Rel, err)
		l.setSpeech(it, &SpeechInfo{Err: err.Error(), At: time.Now().Unix(), Model: j.client.opt.Model})
		j.handled(true, 0)
		return nil
	}
	src, err := l.speechSource(it)
	if err != nil {
		return fail(err)
	}
	for _, r := range l.speechReads(it) {
		if err := l.unreadable(r); err != nil {
			return fail(err)
		}
	}
	s, err := l.transcribeAudio(ctx, src)
	if err != nil {
		if stop := jobStop(ctx, err); stop != nil {
			return stop
		}
		return fail(err)
	}
	l.recogPub.Lock()       // stored and searched together, not torn apart by an undo
	if l.setSpeech(it, s) { // not over one an undo put back
		l.search.updateText(it.ID, it.Desc, l.ocrSearchText(it), s.Text)
	}
	l.recogPub.Unlock()
	j.handled(false, 0)
	l.kickXMP()
	return nil
}

// Keep a short recording together. Long recordings use bounded WAV
// requests (under 6 MB) so one missed passage need not sink the whole file.
const (
	speechRate   = 16000
	pcmPerSecond = speechRate * 2 // signed 16-bit mono
	speechPart   = 180 * pcmPerSecond
)

// Decode once to a private, temporary PCM file. Re-encoding as low-bitrate
// MP3 can turn an entire conversation into a single word for Whisper.
func (l *Library) transcribeAudio(ctx context.Context, src string) (*SpeechInfo, error) {
	if l.media.ffmpeg == "" {
		return nil, errors.New("ffmpeg fehlt")
	}
	tmp, err := os.CreateTemp(l.opt.CacheDir, "speech-*.pcm")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	maxSec := cmpInt(l.opt.Speech.MaxSeconds, speechMaxSeconds)
	cmd := exec.CommandContext(ctx, l.media.ffmpeg, "-v", "error", "-nostdin", "-y", "-i", src, "-vn", "-sn", "-dn",
		"-t", strconv.Itoa(maxSec), "-ac", "1", "-ar", strconv.Itoa(speechRate), "-c:a", "pcm_s16le", "-f", "s16le", tmp.Name())
	out, err := l.ffmpegOutput(ctx, cmd)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		text := string(out)
		if strings.Contains(text, "does not contain any stream") || strings.Contains(text, "matches no streams") ||
			strings.Contains(text, "Output file is empty") {
			return &SpeechInfo{Model: l.speechJob.client.opt.Model, At: time.Now().Unix()}, nil
		}
		return nil, fmt.Errorf("ffmpeg: %v %s", err, lastLine(text))
	}
	f, err := os.Open(tmp.Name())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return l.transcribePCM(ctx, f, st.Size())
}

// Pick the quietest 200 ms near the boundary and split at its midpoint.
// Leave at least ten seconds of context for the next request.
func speechCut(pcm []byte, remaining int64) int {
	if int64(len(pcm)) == remaining {
		return len(pcm)
	}
	const window = pcmPerSecond / 5
	limit := min(int64(len(pcm)), remaining-10*pcmPerSecond)
	cut, best := 0, math.Inf(1)
	for end := int(limit); end > int(limit)-10*pcmPerSecond; end -= window {
		rms, _ := speechLevels(pcm[end-window : end])
		if cut == 0 || rms < best {
			cut, best = end-window/2, rms
		}
	}
	return cut
}

// Measure each part in dBFS before deciding whether to send it.
func speechLevels(pcm []byte) (mean, peak float64) {
	n := len(pcm) / 2
	var sum float64
	var maxAmp int
	for len(pcm) >= 2 {
		v := int(int16(binary.LittleEndian.Uint16(pcm)))
		maxAmp = max(maxAmp, v, -v)
		sum += float64(v * v)
		pcm = pcm[2:]
	}
	return 10 * math.Log10(sum/float64(n)/(32768*32768)), 20 * math.Log10(float64(maxAmp)/32768)
}

func (l *Library) transcribePCM(ctx context.Context, f io.ReaderAt, size int64) (*SpeechInfo, error) {
	if size%2 != 0 {
		return nil, io.ErrUnexpectedEOF
	}
	result := &SpeechInfo{Model: l.speechJob.client.opt.Model}
	var parts, models []string
	longest := 0
	buf := make([]byte, min(size, speechPart))
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pcm := buf[:min(int64(len(buf)), size-offset)]
		if _, err := f.ReadAt(pcm, offset); err != nil {
			return nil, err
		}
		pcm = pcm[:speechCut(pcm, size-offset)]
		offset += int64(len(pcm))
		mean, peak := speechLevels(pcm)
		if mean < speechQuiet && peak < speechPeak {
			continue
		}
		s, err := l.transcribePart(ctx, pcm, mean)
		if err != nil {
			return nil, err
		}
		if s.Text == "" {
			continue
		}
		parts = append(parts, s.Text)
		if !slices.Contains(models, s.Model) {
			models = append(models, s.Model)
		}
		if s.Lang != "" && len(s.Text) > longest {
			longest, result.Lang = len(s.Text), s.Lang
		}
	}
	result.Text = strings.Join(parts, " ")
	if len(models) > 0 {
		result.Model = strings.Join(models, " + ")
	}
	result.At = time.Now().Unix()
	return result, nil
}

func (l *Library) transcribePart(ctx context.Context, pcm []byte, mean float64) (*SpeechInfo, error) {
	c := l.speechJob.client
	audio := speechWAV(pcm)
	s, err := c.transcribe(ctx, audio, "audio.wav", c.opt.Model)
	fb := l.opt.Speech.Fallback
	if err != nil || fb == "" || fb == c.opt.Model || mean < speechLoud {
		return s, err
	}
	// A single "Okay." can be a clipped answer. Give the second model
	// a chance on substantial recordings with very little recognized text.
	words := len(strings.Fields(s.Text))
	seconds := len(pcm) / pcmPerSecond
	if words > 0 && (seconds < 10 || words > max(3, seconds/10)) {
		return s, nil
	}
	other, err := c.transcribe(ctx, audio, "audio.wav", fb)
	if err != nil {
		var ae *aiError
		if ctx.Err() != nil || (errors.As(err, &ae) && ae.transient) {
			return nil, err
		}
		l.logf("speech fallback %s: %v", fb, err)
		return s, nil
	}
	// Keep brief, plausible answers unless the second pass recovered
	// substantially more speech. Both passes already filter boilerplate.
	if (words == 0 && other.Text != "") || len(strings.Fields(other.Text)) >= max(words+4, 2*words) {
		return other, nil
	}
	return s, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// --- client -------------------------------------------------------------------

// transcribe sends audio to /audio/transcriptions.
func (c *aiClient) transcribe(ctx context.Context, audio []byte, name, model string) (*SpeechInfo, error) {
	endpoint, err := c.getEndpoint()
	if err != nil {
		return nil, err
	}
	resp, err := endpoint.Transcribe(ctx, ai.AudioRequest{
		Data: audio, Filename: name, ContentType: "audio/wav", Model: model, Temperature: new(0.0),
	})
	if err != nil {
		return nil, galleryError(ctx, err)
	}
	text := resp.Text
	if len(resp.Segments) > 0 {
		// drop segments the model was unsure of: sounds it turned into words
		var keep []string
		for _, s := range resp.Segments {
			if s.NoSpeech != nil && *s.NoSpeech > 0.6 {
				continue
			}
			if s.AvgLogprob != nil && *s.AvgLogprob < -1.0 {
				continue
			}
			keep = append(keep, strings.TrimSpace(s.Text))
		}
		text = strings.Join(keep, " ")
	}
	return &SpeechInfo{Text: cleanSpeech(text), Lang: langCode(resp.Language), Model: model, At: time.Now().Unix()}, nil
}

var (
	// sounds the models write down: *Musik*, [Lachen], (Applaus), ♪
	speechNoiseRe = regexp.MustCompile(`\*[^*]{0,40}\*|\[[^\]]{0,40}\]|\([^)]{0,40}\)|[♪♫]+`)
	// what the models invent for silence or noise
	speechPhantoms = map[string]bool{
		"vielen dank": true, "danke": true, "danke schön": true, "dankeschön": true, "tschüss": true,
		"vielen dank fürs zuschauen": true, "vielen dank für ihre aufmerksamkeit": true, "bis zum nächsten mal": true,
		"untertitel im auftrag des zdf": true, "untertitel im auftrag des zdf für funk": true,
		"untertitelung des zdf": true, "untertitel von stephanie geiges": true, "copyright wdr": true,
		"thank you": true, "thanks for watching": true, "thank you for watching": true, "bye": true, "you": true,
		"amen": true, "untertitel der amara.org-community": true, "untertitelung aufgrund der amara.org-community": true,
	}
	phantomTrimRe = regexp.MustCompile(`[\s.,!?…"'„“]+`)
	phantomYearRe = regexp.MustCompile(`[,\s]*\d{4}$`)
	// credits of subtitled TV the models learned from, wherever they appear
	phantomCreditRe = regexp.MustCompile(`(?i)[^.!?]*(untertitel|amara\.org|copyright)[^.!?]*[.!?]?`)
)

// cleanSpeech removes sound annotations, phrases models make up for
// silence, and endless repetitions.
func cleanSpeech(s string) string {
	s = speechNoiseRe.ReplaceAllString(s, " ")
	s = phantomCreditRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	norm := strings.ToLower(strings.Trim(phantomTrimRe.ReplaceAllString(s, " "), " "))
	norm = strings.TrimSpace(phantomYearRe.ReplaceAllString(norm, ""))
	if norm == "" || speechPhantoms[norm] || strings.Contains(norm, "amara.org") || strings.HasPrefix(norm, "untertitel") {
		return ""
	}
	words := strings.FieldsFunc(norm, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) >= 6 {
		uniq := map[string]bool{}
		for _, w := range words {
			uniq[w] = true
		}
		if float64(len(uniq))/float64(len(words)) < 0.3 {
			return "" // "hä, hä, hä, …"
		}
	}
	return s
}

// langCode turns "german" or "de" into "de".
func langCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "german", "deutsch":
		return "de"
	case "english":
		return "en"
	}
	if len(s) > 3 {
		return ""
	}
	return s
}

// SpeechTest is the result of the connection test on the settings page.
type SpeechTest struct {
	OK    bool   `json:"ok,omitempty"`
	Ms    int64  `json:"ms,omitempty"`
	Error string `json:"error,omitempty"`
	Fatal bool   `json:"fatal,omitempty"`
}

// TestSpeech sends a second of silence: the model answers without text.
func TestSpeech(ctx context.Context, o SpeechOptions) SpeechTest {
	c := newAIClient(AIOptions{URL: o.URL, Key: o.Key, Model: o.Model})
	t0 := time.Now()
	if _, err := c.transcribe(ctx, silentWAV(), "test.wav", o.Model); err != nil {
		var ae *aiError
		return SpeechTest{Error: err.Error(), Fatal: errors.As(err, &ae) && ae.fatal}
	}
	return SpeechTest{OK: true, Ms: time.Since(t0).Milliseconds()}
}

// silentWAV is one second of silence, 16 kHz mono.
func silentWAV() []byte {
	return speechWAV(make([]byte, pcmPerSecond))
}

func speechWAV(pcm []byte) []byte {
	var b bytes.Buffer
	b.Grow(44 + len(pcm))
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(speechRate), uint32(pcmPerSecond), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}
