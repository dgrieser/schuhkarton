package gallery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/video"
)

// A cold compatible video has one encoder and a growing cache file. Each
// browser reads from its own offset, including a second tab or range probe.
// A slow connection cannot block FFmpeg or the other readers.
type liveEncodes struct {
	mu        sync.Mutex
	files     map[string]*liveEncode
	active    int
	available chan struct{}
}

type liveEncode struct {
	mu       sync.Mutex
	file     *os.File
	archive  string // completed MP4 with its sample index at the front
	size     int64
	changed  chan struct{}
	finished chan struct{}
	done     bool
	err      error
	cancel   context.CancelFunc
	bulk     context.Context // a speculative encoder pauses between writes
	needed   chan struct{}   // closed while a viewer is reading this encode
	viewers  int             // guarded by mu
	readers  int             // guarded by liveEncodes.mu
}

var raspberryPi = sync.OnceValue(func() bool {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "arm" && runtime.GOARCH != "arm64") {
		return false
	}
	model, _ := os.ReadFile("/proc/device-tree/model")
	return strings.HasPrefix(string(model), "Raspberry Pi")
})

// Use the original cache name for the unchanged platform defaults. Keep the
// -h.mp4 suffix for backup exclusions and tier management on all profiles.
func (l *Library) PlaybackKey(variant string) string {
	p := l.playbackProfile(variant)
	if p == (video.Profile{}).Resolve(true, raspberryPi()) {
		return ""
	}
	return fmt.Sprintf("%s.%d.%d.%s.%d", p.Codec, p.Edge, p.CRF, p.Speed, p.Kbps)
}

func (l *Library) PlaybackVariant() string {
	if l.opt.Playback.Codec == "hevc" {
		return VarHEVC
	}
	return VarH264
}

func (l *Library) playbackProfile(variant string) video.Profile {
	if p, ok := video.Presets[variant]; ok {
		return p.Resolve(true, raspberryPi())
	}
	p := l.opt.Playback.Resolve(true, raspberryPi())
	if variant == VarH264 {
		p.Codec = "h264"
	} else {
		p.Codec = "hevc"
	}
	return p
}

func softwareEncoder(p video.Profile) []string {
	args := []string{"-c:v", "libx264"}
	if p.Codec == "hevc" {
		args = []string{"-c:v", "libx265", "-tag:v", "hvc1", "-x265-params", "pools=2:log-level=error"}
	}
	args = append(args, "-preset", p.Speed, "-crf", strconv.Itoa(p.CRF))
	if p.Kbps > 0 {
		args = append(args, "-maxrate", strconv.Itoa(p.Kbps)+"k", "-bufsize", strconv.Itoa(2*p.Kbps)+"k")
	}
	return args
}

// Also used by the settings speed test, with a bounded input and null output.
func playbackArgs(src string, p video.Profile) []string {
	args := []string{"-v", "error", "-nostdin", "-i", src, "-map", "0:v:0", "-map", "0:a:0?",
		"-vf", scaleLong(p.Edge) + ":flags=fast_bilinear,pad=ceil(iw/2)*2:ceil(ih/2)*2,format=yuv420p"}
	args = append(args, softwareEncoder(p)...)
	return append(args, "-tune", "zerolatency", "-force_key_frames", "expr:gte(t,n_forced*2)", "-c:a", "aac", "-b:a", "128k", "-flags", "+global_header")
}

// Write publishes only bytes which can already be read from the cache file.
func (e *liveEncode) Write(data []byte) (int, error) {
	if e.bulk != nil {
		e.mu.Lock()
		needed := e.needed
		e.mu.Unlock()
		if err := background.WaitUnless(e.bulk, needed); err != nil {
			return 0, err
		}
	}
	n, err := e.file.Write(data)
	e.mu.Lock()
	e.size += int64(n)
	close(e.changed)
	e.changed = make(chan struct{})
	e.mu.Unlock()
	return n, err
}

func (e *liveEncode) copy(ctx context.Context, w io.Writer) error {
	var offset int64
	buf := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		e.mu.Lock()
		size, done, err, changed := e.size, e.done, e.err, e.changed
		e.mu.Unlock()
		if offset < size {
			chunk := buf[:min(int64(len(buf)), size-offset)]
			n, err := e.file.ReadAt(chunk, offset)
			if err != nil {
				return err
			}
			sent, err := w.Write(chunk[:n])
			if err != nil {
				return err
			}
			if sent != n {
				return io.ErrShortWrite
			}
			offset += int64(n)
			continue
		}
		if done {
			return err
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// StreamH264 writes the video from its start. The last departing viewer
// stops an unfinished encode. Only complete files become seekable cache hits.
func (l *Library) StreamH264(ctx context.Context, it *Item, w io.Writer) error {
	return l.streamVideo(ctx, it, w, false, VarH264)
}

func fixedPreset(id string) bool {
	_, ok := video.Presets[id]
	return ok
}

// PresetEnabled restricts request parameters to configured MP4 variants.
func (l *Library) PresetEnabled(id string) bool {
	return fixedPreset(id) && (slices.Contains(l.opt.Presets, id) || l.opt.Adaptive > 0 && id == l.opt.AdaptiveFallback)
}

func (l *Library) StreamPreset(ctx context.Context, it *Item, w io.Writer, id string) error {
	if !l.PresetEnabled(id) {
		return errors.New("unknown playback preset")
	}
	return l.streamVideo(ctx, it, w, false, id)
}

// StreamHEVC is opt-in. Unsupported browsers can still request H.264.
func (l *Library) StreamHEVC(ctx context.Context, it *Item, w io.Writer) error {
	if l.PlaybackVariant() != VarHEVC {
		return errors.New("HEVC playback disabled")
	}
	return l.streamVideo(ctx, it, w, false, VarHEVC)
}

// HEVC-capable browsers play HEVC originals directly unless copies are
// preferred. Only browsers that need H.264 request a copy in that case.
func (l *Library) prepareVariant(it *Item) string {
	if l.opt.Adaptive > 0 && it.LivePhoto == "" {
		return VarAdaptive
	}
	if !l.opt.PreferCopy && it.HEVC() {
		return VarH264
	}
	return l.PlaybackVariant()
}

// One job per video, regardless of how many copies it needs. Explicit
// quality choices must work even when the browser can play the original.
func (l *Library) prepareVariants(it *Item) []string {
	normal := l.opt.PreferCopy || it.NeedsPlayableCopy()
	if len(l.opt.Presets) == 0 || it.LivePhoto != "" {
		if l.opt.Adaptive > 0 && it.LivePhoto == "" || l.opt.PrepareH264 && normal {
			return []string{l.prepareVariant(it)}
		}
		return nil
	}
	var variants []string
	for _, id := range l.opt.Presets {
		switch {
		case id == "adaptive":
			variants = append(variants, VarAdaptive)
		case !l.opt.PrepareH264:
			continue
		case id == "custom":
			variants = append(variants, l.PlaybackVariant())
		case id != "auto" || normal:
			variants = append(variants, id)
		}
	}
	return variants
}

func allPrepared(it *Item, variants []string, has func(*Item, string) bool) bool {
	for _, v := range variants {
		if !has(it, v) {
			return false
		}
	}
	return true
}

// prepareCopy shares its growing file with a visitor who opens this clip.
// It uses a single background encoder outside the visitor slot budget.
func (l *Library) prepareCopy(ctx context.Context, it *Item, variant string) error {
	if cached, err := l.cached(it, variant, true); cached != "" || err != nil {
		return err
	}
	if variant == VarAdaptive {
		return l.prepareAdaptive(ctx, it)
	}
	return l.streamVideo(ctx, it, nil, true, variant)
}

func (l *Library) streamVideo(ctx context.Context, it *Item, w io.Writer, prepare bool, variant string) error {
	if l.media.ffmpeg == "" || !l.opt.Transcode {
		return errors.New("transcoding disabled or ffmpeg not found")
	}
	final := l.CachePath(it, variant)
	m := &l.media.encodes
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		m.mu.Lock()
		if e := m.files[final]; e != nil {
			if prepare && e.bulk == nil {
				// A visitor owns this encode. Leaving the page must still stop it.
				m.mu.Unlock()
				return nil
			}
			e.readers++
			m.mu.Unlock()
			return l.readEncode(ctx, final, e, w)
		}
		// The previous stream may have finished since the handler's cache check.
		if f, err := os.Open(final); err == nil {
			m.mu.Unlock()
			defer f.Close()
			if w == nil {
				return nil
			}
			_, err = io.Copy(w, f)
			return err
		}
		if prepare || m.active < min(2, max(1, runtime.GOMAXPROCS(0)/4)) {
			e, err := l.startEncode(ctx, it, final, prepare, variant)
			m.mu.Unlock()
			if err != nil {
				return err
			}
			return l.readEncode(ctx, final, e, w)
		}
		available := m.available
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-available:
		}
	}
}

// startEncode runs with the encoder map locked. Wake queued viewers as soon
// as CPU capacity is free, even if a slow client is still reading the file.
func (l *Library) startEncode(ctx context.Context, it *Item, final string, prepare bool, variant string) (*liveEncode, error) {
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, err
	}
	src, err := filepath.Abs(l.Path(it))
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(final), filepath.Base(final)+".tmp-*")
	if err != nil {
		return nil, err
	}
	work, cancel := context.WithCancel(context.WithoutCancel(ctx))
	e := &liveEncode{file: f, archive: f.Name() + ".mp4", cancel: cancel, changed: make(chan struct{}), finished: make(chan struct{}), readers: 1}
	if prepare {
		e.bulk = work
		e.needed = make(chan struct{})
	}
	m := &l.media.encodes
	if m.files == nil {
		m.files = make(map[string]*liveEncode)
		m.available = make(chan struct{})
	}
	m.files[final] = e
	if !prepare {
		m.active++
	} else {
		// A viewer waiting for a slot can join this encode immediately.
		close(m.available)
		m.available = make(chan struct{})
	}
	// Use only the generated basename in the tee expression. Paths supplied
	// by the user may contain tee separators or quoting characters.
	args := append(playbackArgs(src, l.playbackProfile(variant)), "-f", "tee",
		"[f=mp4:movflags=+faststart]"+filepath.Base(e.archive)+"|[f=mp4:movflags=frag_keyframe+empty_moov+default_base_moof:frag_duration=500000]pipe:1")
	cmd := exec.CommandContext(work, l.media.ffmpeg, args...)
	cmd.Dir = filepath.Dir(final)
	cmd.Stdout = e
	var stderr syncBuffer
	cmd.Stderr = &stderr
	go func() {
		if prepare {
			background.LowerThread()
		}
		err := cmd.Run()
		if err != nil && work.Err() == nil {
			if msg := strings.TrimSpace(stderr.take()); msg != "" {
				err = fmt.Errorf("%w: %s", err, firstLine([]byte(msg)))
			}
		}
		cancel()
		e.mu.Lock()
		e.done, e.err = true, err
		close(e.changed)
		close(e.finished)
		e.mu.Unlock()
		m.mu.Lock()
		if !prepare {
			m.active--
		}
		close(m.available)
		m.available = make(chan struct{})
		m.mu.Unlock()
	}()
	return e, nil
}

func (l *Library) readEncode(ctx context.Context, final string, e *liveEncode, w io.Writer) error {
	if e.bulk != nil && w != nil {
		e.mu.Lock()
		if e.viewers == 0 {
			close(e.needed)
		}
		e.viewers++
		e.mu.Unlock()
		defer func() {
			e.mu.Lock()
			e.viewers--
			if e.viewers == 0 {
				e.needed = make(chan struct{})
			}
			e.mu.Unlock()
		}()
	}
	var err error
	if w != nil {
		err = e.copy(ctx, w)
	} else {
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-e.finished:
			err = e.err
		}
	}
	m := &l.media.encodes
	m.mu.Lock()
	e.readers--
	if e.readers != 0 {
		m.mu.Unlock()
		return err
	}
	select {
	case <-e.finished:
		// Keep the map locked until publication. Arriving browsers see either
		// this stream or its complete file on disk.
		closeErr := e.file.Close()
		if e.err == nil && closeErr == nil {
			closeErr = os.Rename(e.archive, final)
			if closeErr == nil {
				l.kickSpill()
			}
		}
		delete(m.files, final)
		m.mu.Unlock()
		os.Remove(e.file.Name())
		os.Remove(e.archive)
		if err != nil {
			return err
		}
		return closeErr
	default:
		e.cancel()
		delete(m.files, final)
		m.mu.Unlock()
		<-e.finished
		e.file.Close()
		os.Remove(e.file.Name())
		os.Remove(e.archive)
		return err
	}
}

// IsPi reports whether playback uses the Pi defaults.
func IsPi() bool { return raspberryPi() }
