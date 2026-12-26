package gallery

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/dgrieser/schuhkarton/internal/video"
)

// VideoTest reports rates only. No path, pictures or audio leave the server.
type VideoTest struct {
	Read    float64 `json:"read"`    // Mbit/s, subject to OS and network caches
	Source  float64 `json:"source"`  // average original Mbit/s
	Encoded float64 `json:"encoded"` // measured playback Mbit/s
	Speed   float64 `json:"speed"`   // multiple of real time
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Status  string  `json:"status"`
}

// Test a real library file, never a path or FFmpeg command from the client.
// Prefer an HD video over a Live Photo or a very short low-resolution clip.
func (l *Library) TestVideo(ctx context.Context, p video.Profile) VideoTest {
	result := VideoTest{Status: "empty"}
	l.mu.RLock()
	var sample *Item
	for _, it := range l.items {
		if it.Kind != Video || it.LivePhoto != "" || it.Duration < 3 || it.Size <= 0 {
			continue
		}
		if sample == nil || max(it.W, it.H) > max(sample.W, sample.H) {
			sample = it
		}
		if max(it.W, it.H) >= 1280 {
			break
		}
	}
	if sample == nil {
		l.mu.RUnlock()
		return result
	}
	src, size := l.Path(sample), sample.Size
	result.Width, result.Height = sample.W, sample.H
	result.Source = float64(size) * 8 / 1e6 / sample.Duration
	l.mu.RUnlock()

	// Sample the middle so the read doesn't warm the start for FFmpeg.
	result.Status = "read"
	start := time.Now()
	f, err := os.Open(src)
	if err != nil {
		return result
	}
	n := min(int64(8<<20), size)
	got, err := io.Copy(io.Discard, io.NewSectionReader(f, (size-n)/2, n))
	f.Close()
	if err != nil || got != n {
		return result
	}
	result.Read = float64(got) * 8 / 1e6 / max(time.Since(start).Seconds(), 0.000001)
	result.Status = "ffmpeg"
	if l.media.ffmpeg == "" || p.Validate() != nil {
		return result
	}
	args := append(playbackArgs(src, p.Resolve(true, raspberryPi())), "-t", "3", "-progress", "pipe:2", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
	cmd := exec.CommandContext(ctx, l.media.ffmpeg, args...)
	cmd.Stdout = io.Discard
	var progress strings.Builder
	cmd.Stderr = &progress
	start = time.Now()
	err = cmd.Run()
	elapsed := time.Since(start).Seconds()
	if ctx.Err() != nil {
		result.Status = "timeout"
		return result
	}
	if err != nil {
		return result
	}
	var seconds, bytes float64
	for _, line := range strings.Split(progress.String(), "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "out_time_us":
			us, _ := strconv.ParseFloat(value, 64)
			seconds = min(us/1e6, 3)
		case "total_size":
			bytes, _ = strconv.ParseFloat(value, 64)
		}
	}
	if seconds > 0 && bytes > 0 && elapsed > 0 {
		result.Speed = seconds / elapsed
		result.Encoded = bytes * 8 / 1e6 / seconds
		result.Status = "ok"
	}
	return result
}
