package gallery

import (
	"archive/zip"
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAdaptivePlayback(t *testing.T) {
	ff := FindFFmpeg("")
	if ff == "" {
		t.Skip("requires ffmpeg")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	enc, _ := exec.CommandContext(ctx, ff, "-hide_banner", "-encoders").Output()
	if !strings.Contains(string(enc), " libx264 ") {
		t.Skip("requires libx264")
	}
	for _, tc := range []struct {
		name, size string
		audio      bool
		levels     int
	}{{"silent", "320x240", false, 1}, {"sound", "960x540", true, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			it := &Item{ID: "test", Kind: Video, RootName: "Test", Rel: "input.mp4", Codec: "avc1", key: "abcd1234"}
			l := &Library{opt: Options{CacheDir: dir, Roots: []Root{{Name: "Test", Path: dir}}, Adaptive: 960, FFmpeg: ff, Transcode: true}, byID: map[string]*Item{it.ID: it}}
			l.media = newMediaGen(l)
			args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=" + tc.size + ":rate=15"}
			if tc.audio {
				args = append(args, "-f", "lavfi", "-i", "anullsrc", "-c:a", "aac")
			}
			args = append(args, "-t", "5", "-c:v", "libx264", "-preset", "ultrafast", filepath.Join(dir, it.Rel))
			if out, err := exec.CommandContext(ctx, ff, args...).CombinedOutput(); err != nil {
				t.Skipf("test source unavailable: %v %s", err, out)
			}
			if l.prepareVariant(it) != VarAdaptive {
				t.Fatal("directly playable video skipped")
			}
			if err := l.prepareCopy(ctx, it, l.prepareVariant(it)); err != nil {
				t.Fatal(err)
			}
			path := l.CachePath(it, VarAdaptive)
			archive, err := zip.OpenReader(path)
			if err != nil {
				t.Fatal(err)
			}
			defer archive.Close()
			read := func(name string) string {
				f, err := archive.Open(name)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				data, err := io.ReadAll(f)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			master := read("master.m3u8")
			if strings.Count(master, "#EXT-X-STREAM-INF") != tc.levels || strings.Contains(master, "TYPE=AUDIO") != tc.audio {
				t.Fatal(master)
			}
			if !tc.audio && !strings.Contains(master, "RESOLUTION=320x240") {
				t.Fatalf("upscaled: %s", master)
			}
			var timing string
			for _, line := range strings.Split(master, "\n") {
				if !strings.HasSuffix(line, ".m3u8") {
					continue
				}
				data := read(line)
				if !strings.Contains(data, "#EXT-X-BYTERANGE:") || strings.Count(data, "#EXTINF:") != 3 {
					t.Fatal(data)
				}
				var times string
				for _, v := range strings.Split(data, "\n") {
					if strings.HasPrefix(v, "#EXTINF:") {
						times += v
					}
				}
				if timing != "" && timing != times {
					t.Fatalf("segments do not align: %s vs %s", timing, times)
				}
				timing = times
			}
			l.opt.Adaptive = 1280
			if path == l.CachePath(it, VarAdaptive) {
				t.Fatal("different quality caps reused a cache key")
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			if err := l.prepareAdaptive(canceled, it); err == nil || exists(l.CachePath(it, VarAdaptive)) {
				t.Fatal("published incomplete rendition")
			}
		})
	}
}
