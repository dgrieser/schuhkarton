package gallery

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dgrieser/schuhkarton/internal/video"
)

func TestPlaybackProfiles(t *testing.T) {
	l := &Library{}
	it := &Item{key: "abcd"}
	old := l.CachePath(it, VarH264)
	if filepath.Base(old) != "abcd-h.mp4" {
		t.Fatal(old)
	}
	l.opt.Playback = video.Profile{Codec: "hevc", Kbps: 1600}
	mp4 := l.CachePath(it, VarHEVC)
	fallback := l.CachePath(it, VarH264)
	if l.PlaybackVariant() != VarHEVC || mp4 == fallback || fallback == old || !strings.HasSuffix(mp4, "-h.mp4") {
		t.Fatal(mp4, fallback)
	}
	it.Codec = "hvc1"
	if l.prepareVariant(it) != VarH264 {
		t.Fatal("HEVC original needs a prepared H.264 fallback")
	}
	l.opt.PreferCopy = true
	if l.prepareVariant(it) != VarHEVC {
		t.Fatal("preferred HEVC copies must be prepared")
	}
	args := strings.Join(playbackArgs("test", l.playbackProfile(VarH264)), " ")
	if !strings.Contains(args, "libx264") || !strings.Contains(args, "-maxrate 1600k -bufsize 3200k") {
		t.Fatal(args)
	}
}

func TestForgetPlaybackProfiles(t *testing.T) {
	l := &Library{opt: Options{CacheDir: t.TempDir(), OverflowDir: t.TempDir()}}
	it := &Item{key: "abcd", Kind: Video}
	original := l.CachePath(it, VarH264)
	l.opt.Playback = video.Profile{Kbps: 650}
	custom := l.overflowFile(it.key, VarHEVC)
	other := l.overflowFile("abcd1", VarHEVC)
	for _, p := range []string{original, custom, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	l.opt.Playback.Kbps = 1600
	l.removeDerivatives(it.key, 0, Video)
	if exists(original) || exists(custom) || !exists(other) {
		t.Fatal("wrong playback copies removed")
	}
}

func TestVideoEncodeAndMeasurement(t *testing.T) {
	ff := FindFFmpeg("")
	if ff == "" {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	src := filepath.Join(dir, "test.avi")
	if out, err := exec.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=480x270:rate=15", "-t", "3.2", "-c:v", "mpeg4", src).CombinedOutput(); err != nil {
		t.Skipf("test source unavailable: %v %s", err, out)
	}
	st, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	encoders, _ := exec.CommandContext(ctx, ff, "-hide_banner", "-encoders").Output()
	for codec, encoder := range map[string]string{"h264": "libx264", "hevc": "libx265"} {
		t.Run(codec, func(t *testing.T) {
			if !strings.Contains(string(encoders), " "+encoder+" ") {
				t.Skip(encoder + " unavailable")
			}
			p := video.Profile{Codec: codec, Edge: 320, CRF: 28, Speed: "ultrafast", Kbps: 700}
			l := &Library{opt: Options{CacheDir: dir, Roots: []Root{{Name: "B", Path: dir}}, FFmpeg: ff, Transcode: true, Playback: p, Import: ImportOptions{Encoding: p}}}
			l.media = newMediaGen(l)
			it := &Item{RootName: "B", Rel: "test.avi", key: "abcd", Kind: Video, Codec: "mpeg4", Size: st.Size(), Duration: 3.2, W: 480, H: 270}
			l.items = []*Item{it}
			if r := l.TestVideo(ctx, p); r.Status != "ok" || r.Speed <= 0 || r.Encoded <= 0 || r.Read <= 0 || r.Source <= 0 {
				t.Fatalf("test %+v", r)
			}
			cached := l.CachePath(it, l.PlaybackVariant())
			if exists(cached) {
				t.Fatal("measurement created cache file")
			}
			dst := filepath.Join(dir, codec+".mp4")
			if err := l.encodeImport(ctx, src, dst, 480, 270, 15, 3.2, 0); err != nil {
				t.Fatal(err)
			}
			stream := l.StreamH264
			if codec == "hevc" {
				stream = l.StreamHEVC
			}
			if err := stream(ctx, it, io.Discard); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{cached, dst} {
				head, ok := l.probeHeader(ctx, path)
				size := ffSizeRe.FindStringSubmatch(head)
				if !ok || !strings.Contains(head, "Video: "+codec) || size == nil || size[1] != "320" || size[2] != "180" {
					t.Fatalf("%s: %s", path, head)
				}
			}
		})
	}
}

func TestViewerPresets(t *testing.T) {
	l := &Library{opt: Options{Presets: []string{"wifi", "adaptive", "saver", "auto", "custom"}, Adaptive: 960, Playback: video.Profile{Codec: "hevc"}}}
	it := &Item{Kind: Video, Rel: "test.mp4", Codec: "avc1", key: "abcd"}
	check := func(want ...string) {
		t.Helper()
		if got := l.prepareVariants(it); !slices.Equal(got, want) {
			t.Fatalf("variants %v, want %v", got, want)
		}
	}
	check(VarAdaptive)
	l.opt.PrepareH264 = true
	check("wifi", VarAdaptive, "saver", VarHEVC)
	l.opt.PreferCopy = true
	check("wifi", VarAdaptive, "saver", "auto", VarHEVC)
	if !l.PresetEnabled("wifi") || l.PresetEnabled("hd") || l.PresetEnabled("custom") || l.PresetEnabled("adaptive") || l.PresetEnabled(VarLarge) {
		t.Fatal("unexpected MP4 allowlist")
	}
	if l.CachePath(it, "wifi") == l.CachePath(it, "saver") || !spillable("wifi") {
		t.Fatal("cache separation")
	}
	l.opt.Playback = video.Presets["wifi"]
	if l.CachePath(it, "wifi") != l.CachePath(it, VarH264) {
		t.Fatal("same encodings should share cache")
	}
	it.LivePhoto = "still"
	check(VarH264)
}
