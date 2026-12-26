package gallery

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// Decode the original once. Matching forced keyframes align the renditions
// even for variable-frame-rate sources. One AAC track spans all switches.
func adaptiveArgs(src string, edge, ceiling int, audio bool) ([]string, int) {
	args := []string{"-v", "error", "-nostdin", "-filter_threads", "1", "-i", src, "-map_metadata", "-1"}
	var streams []string
	group := ""
	if audio {
		group = ",agroup:sound"
	}
	for i, level := range []struct{ edge, kbps int }{{426, 300}, {640, 650}, {960, 1600}, {1280, 3200}, {1920, 6000}} {
		if level.edge > ceiling {
			break
		}
		suffix := fmt.Sprintf(":v:%d", i)
		args = append(args, "-map", "0:v:0", "-filter"+suffix, scaleLong(level.edge)+":flags=fast_bilinear,pad=ceil(iw/2)*2:ceil(ih/2)*2,format=yuv420p",
			"-b"+suffix, fmt.Sprintf("%dk", level.kbps), "-maxrate"+suffix, fmt.Sprintf("%dk", level.kbps), "-bufsize"+suffix, fmt.Sprintf("%dk", 2*level.kbps))
		streams = append(streams, fmt.Sprintf("v:%d%s", i, group))
		if edge <= level.edge {
			break
		}
	}
	if audio {
		args = append(args, "-map", "0:a:0", "-c:a", "aac", "-ac", "2", "-b:a", "96k")
		streams = append(streams, "a:0,agroup:sound,default:yes")
	}
	args = append(args, "-c:v", "libx264", "-threads:v", "1", "-preset", "ultrafast", "-crf", "23", "-sc_threshold", "0",
		"-force_key_frames", "expr:gte(t,n_forced*2)", "-f", "hls", "-hls_time", "2", "-hls_playlist_type", "vod",
		"-hls_segment_type", "fmp4", "-hls_flags", "single_file+independent_segments", "-hls_segment_filename", "s%v.mp4",
		"-master_pl_name", "master.m3u8", "-var_stream_map", strings.Join(streams, " "), "s%v.m3u8")
	return args, len(streams)
}

// A stored ZIP keeps the playlists and their byte ranges together during
// publication, eviction and tier moves. Readers seek directly into the MP4s.
func (l *Library) prepareAdaptive(ctx context.Context, it *Item) error {
	l.mu.RLock()
	src, err := filepath.Abs(l.Path(it))
	final := l.CachePath(it, VarAdaptive)
	id, key := it.ID, it.key
	l.mu.RUnlock()
	if err != nil {
		return err
	}
	head, ok := l.probeHeader(ctx, src)
	size := ffSizeRe.FindStringSubmatch(head)
	if !ok || size == nil {
		return errors.New("HLS: cannot read video dimensions")
	}
	w, _ := strconv.Atoi(size[1])
	h, _ := strconv.Atoi(size[2])
	audio := false
	for _, m := range ffStreamRe.FindAllStringSubmatch(head, -1) {
		if m[1] == "Audio" {
			audio = true
		}
	}
	args, n := adaptiveArgs(src, max(w, h), l.opt.Adaptive, audio)
	if err := os.MkdirAll(filepath.Dir(final), 0755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(final), filepath.Base(final)+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, l.media.ffmpeg, args...)
	cmd.Dir = dir
	if out, err := l.ffmpegOutput(ctx, cmd); err != nil {
		return fmt.Errorf("HLS: %w: %s", err, firstLine(out))
	}
	tmp := filepath.Join(dir, "video.tmp")
	if err := packAdaptive(ctx, dir, tmp, n); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.tiers.mu.Lock()
	defer l.tiers.mu.Unlock()
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.byID[id] != it || key != it.key {
		return errors.New("HLS: source changed")
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	l.kickSpill()
	return nil
}

func packAdaptive(ctx context.Context, dir, dst string, n int) error {
	file, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer file.Close()
	bundle := zip.NewWriter(file)
	names := []string{"master.m3u8"}
	for i := range n {
		stem := "s" + strconv.Itoa(i)
		names = append(names, stem+".m3u8", stem+".mp4")
	}
	for _, name := range names {
		if err := background.Wait(ctx); err != nil {
			return err
		}
		entry, err := bundle.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if strings.HasSuffix(name, ".m3u8") {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			want := "#EXT-X-ENDLIST"
			if name == "master.m3u8" {
				want = "#EXT-X-STREAM-INF:"
			}
			if !bytes.Contains(data, []byte(want)) {
				return errors.New("HLS: incomplete playlist")
			}
			if _, err := entry.Write(data); err != nil {
				return err
			}
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		for err == nil {
			if err = background.Wait(ctx); err != nil {
				break
			}
			_, err = io.CopyN(entry, f, 2<<20)
		}
		f.Close()
		if err != io.EOF {
			return err
		}
		os.Remove(path)
	}
	if err := bundle.Close(); err != nil {
		return err
	}
	return file.Close()
}
