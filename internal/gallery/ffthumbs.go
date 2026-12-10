package gallery

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"strings"
	"time"
)

// JPEG thumbnails go through ffmpeg first: its decoder (libjpeg-turbo's
// kind, with NEON) and scaler make the large preview and the thumbnail of
// a 12 MP photo on a Raspberry Pi 4 in about 0.9 s, the convert child in
// about 1.5 s. The crop and the orientation are ffmpeg filters; the sizes
// are worked out here exactly like convertNow does, so both give the same
// pictures. Anything ffmpeg does not take cleanly goes to the child.

var errNoFFThumbs = errors.New("not for ffmpeg")

// ffJPEGExt are the files ffmpeg makes thumbnails of.
var ffJPEGExt = map[string]bool{".jpg": true, ".jpeg": true, ".jpe": true}

// ffmpegThumbs makes req's outputs with ffmpeg. The result is the size of
// the photo (cropped, before turning), like the child's.
func (l *Library) ffmpegThumbs(ctx context.Context, req ConvertRequest, background bool) (ConvertResult, error) {
	if l.media.ffmpeg == "" || req.Raw || len(req.Outputs) == 0 {
		return ConvertResult{}, errNoFFThumbs
	}
	w, h, err := jpegFileSizeCtx(ctx, req.Src)
	if ctx.Err() != nil {
		return ConvertResult{}, ctx.Err()
	}
	if err != nil {
		return ConvertResult{}, errNoFFThumbs
	}
	graph, sizes := ffThumbGraph(w, h, req)
	release, err := decodeSlot(ctx, background)
	if err != nil {
		return ConvertResult{}, err
	}
	defer release()
	cctx, cancel := context.WithTimeout(ctx, convertTimeout)
	defer cancel()
	// the orientation is ours to apply (newer ffmpeg turns by EXIF itself)
	args := []string{"-v", "error", "-nostdin", "-y", "-threads", "1", "-filter_complex_threads", "1",
		"-noautorotate", "-i", req.Src, "-filter_complex", graph}
	for i, o := range req.Outputs {
		args = append(args, "-map", fmt.Sprintf("[o%d]", i), "-frames:v", "1", "-q:v", fmt.Sprint(ffQuality(o.Quality)),
			"-f", "image2", o.Path+".ff.tmp")
	}
	cmd := exec.CommandContext(cctx, l.media.ffmpeg, args...)
	var out []byte
	if background {
		out, err = combinedNice(cmd)
	} else {
		out, err = cmd.CombinedOutput()
	}
	clean := func() {
		for _, o := range req.Outputs {
			os.Remove(o.Path + ".ff.tmp")
		}
	}
	if ctx.Err() != nil {
		clean()
		return ConvertResult{}, ctx.Err()
	}
	// any message (a damaged photo it covered up) leaves the photo to Go,
	// which refuses what it cannot read whole
	if err != nil || len(strings.TrimSpace(string(out))) > 0 {
		clean()
		return ConvertResult{}, fmt.Errorf("ffmpeg: %v %s", err, firstLine(out))
	}
	for _, o := range req.Outputs {
		if err := os.Rename(o.Path+".ff.tmp", o.Path); err != nil {
			clean()
			return ConvertResult{}, err
		}
	}
	return ConvertResult{W: sizes.X, H: sizes.Y}, nil
}

// jpegFileSizeCtx is jpegFileSize that gives up when ctx ends or after
// convertTimeout: a network share can hang on a read, which no context
// interrupts (the read itself goes on in the background).
func jpegFileSizeCtx(ctx context.Context, p string) (int, int, error) {
	type size struct {
		w, h int
		err  error
	}
	ch := make(chan size, 1)
	go func() {
		w, h, err := jpegFileSize(p)
		ch <- size{w, h, err}
	}()
	t := time.NewTimer(convertTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.w, r.h, r.err
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	case <-t.C:
		return 0, 0, errors.New("reading the header took too long")
	}
}

// jpegFileSize reads the size of a JPEG from its header; only YCbCr and gray
// ones (ffmpeg reads CMYK JPEGs wrong).
func jpegFileSize(p string) (int, int, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	if cfg.ColorModel != color.YCbCrModel && cfg.ColorModel != color.GrayModel {
		return 0, 0, errors.New("not YCbCr")
	}
	return cfg.Width, cfg.Height, nil
}

// ffThumbGraph is the filter graph for req on a w x h photo: output i is
// [o<i>]. It also returns the size of the cropped photo.
func ffThumbGraph(w, h int, req ConvertRequest) (string, image.Point) {
	var parts []string
	r := image.Rect(0, 0, w, h)
	base := "[0:v]"
	if req.Crop != nil && req.Crop.On() {
		r = cropRect(r, cropOf(storedBox(req.Crop.box(), req.Orient)))
		parts = append(parts, fmt.Sprintf("[0:v]crop=%d:%d:%d:%d:exact=1[c]", r.Dx(), r.Dy(), r.Min.X, r.Min.Y))
		base = "[c]"
	}
	n := len(req.Outputs)
	// where each output scales from: the photo, or the output before it
	from := make([]int, n)
	uses := map[int]int{} // -1: the photo
	for i, o := range req.Outputs {
		from[i] = -1
		if o.FromPrev && i > 0 {
			from[i] = i - 1
		}
		uses[from[i]]++
		uses[i]++ // its own file
	}
	label := map[int][]string{} // the copies of each stream still to hand out
	split := func(src string, k, key int) {
		if k == 1 {
			label[key] = []string{src}
			return
		}
		var outs []string
		for j := range k {
			outs = append(outs, fmt.Sprintf("[s%d_%d]", key+1, j))
		}
		parts = append(parts, fmt.Sprintf("%ssplit=%d%s", src, k, strings.Join(outs, "")))
		label[key] = outs
	}
	take := func(key int) string {
		s := label[key][0]
		label[key] = label[key][1:]
		return s
	}
	if uses[-1] > 0 {
		split(base, uses[-1], -1)
	}
	size := map[int]image.Point{-1: {r.Dx(), r.Dy()}}
	for i, o := range req.Outputs {
		src := size[from[i]]
		tw, th := outputSize(src.X, src.Y, o)
		size[i] = image.Pt(tw, th)
		in := take(from[i])
		scaled := fmt.Sprintf("[p%d]", i)
		if tw == src.X && th == src.Y {
			parts = append(parts, fmt.Sprintf("%snull%s", in, scaled))
		} else {
			parts = append(parts, fmt.Sprintf("%sscale=%d:%d:flags=area%s", in, tw, th, scaled))
		}
		split(scaled, uses[i], i)
		parts = append(parts, fmt.Sprintf("%s%s[o%d]", take(i), ffOrient(req.Orient), i))
	}
	return strings.Join(parts, ";"), size[-1]
}

// outputSize is the size convertNow scales a w x h picture to for o.
func outputSize(w, h int, o ConvertOutput) (int, int) {
	var s float64
	switch {
	case o.Long > 0:
		s = min(float64(o.Long)/float64(w), float64(o.Long)/float64(h))
	case o.Short > 0:
		s = float64(o.Short) / float64(min(w, h))
		s = min(s, float64(max(o.MaxLong, o.Short))/float64(max(w, h)))
	default:
		return w, h
	}
	if s >= 1 {
		return w, h
	}
	return max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
}

// ffOrient is the filter that applies EXIF orientation o (as orient does).
func ffOrient(o int) string {
	switch o {
	case 2:
		return "hflip"
	case 3:
		return "hflip,vflip"
	case 4:
		return "vflip"
	case 5:
		return "transpose=0"
	case 6:
		return "transpose=1"
	case 7:
		return "transpose=3"
	case 8:
		return "transpose=2"
	}
	return "null"
}

// ffQuality maps a JPEG quality (1..100) to ffmpeg's -q:v (2 best, 31
// worst), so the files come out about as large as Go's: 82 is 3, 86 is 2.
func ffQuality(q int) int {
	return min(31, max(2, int(float64(100-q)/6+0.5)))
}
