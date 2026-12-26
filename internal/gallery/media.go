package gallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/helper"
)

// Variants of cached derivatives.
const (
	VarSmall    = "s" // grid thumbnail (jpg)
	VarLarge    = "m" // lightbox preview (jpg)
	VarPreview  = "p" // animated video preview (mp4)
	VarAdaptive = "a" // byte-range HLS renditions in a single cache bundle
	VarHEVC     = "x" // optional HEVC playback (mp4)
	VarH264     = "h" // browser-compatible video (mp4)
)

// HEVC reports the video codec recorded by the scanner (including QuickTime tags).
func (it *Item) HEVC() bool {
	codec := strings.ToLower(it.Codec)
	return strings.Contains(codec, "hev") || strings.Contains(codec, "hvc") || strings.Contains(codec, "h265") || strings.Contains(codec, "h.265")
}

// PlaysEverywhere reports whether a video plays as it is on nearly every
// device: H.264 in an MP4 or QuickTime file. Others (WMV, AVI, MPEG,
// HEVC …) can be downloaded as the MP4 made for browsers.
func (it *Item) PlaysEverywhere() bool {
	switch strings.ToLower(path.Ext(it.Rel)) {
	case ".mp4", ".m4v", ".mov":
	default:
		return false
	}
	codec := strings.ToLower(it.Codec)
	return strings.Contains(codec, "avc") || strings.Contains(codec, "h264") || strings.Contains(codec, "h.264")
}

// NeedsPlayableCopy reports whether a video normally gets a playback copy made in
// the background: HEVC, a container browsers do not play (WMV, AVI, MPEG,
// 3GP, MKV …), or a codec they do not play (Motion JPEG, MPEG-4 Part 2 …)
// in an MP4 or QuickTime file. A codec not known keeps an MP4 as it is.
func (it *Item) NeedsPlayableCopy() bool {
	if it.HEVC() {
		return true
	}
	switch strings.ToLower(path.Ext(it.Rel)) {
	case ".mp4", ".m4v", ".mov", ".webm":
	default:
		return true
	}
	codec := strings.ToLower(it.Codec)
	if codec == "" {
		return false
	}
	for _, ok := range []string{"avc", "h264", "h.264", "vp8", "vp9", "vp08", "vp09", "av01", "av1"} {
		if strings.Contains(codec, ok) {
			return false
		}
	}
	return true
}

// thumbnail sizes from the options
func (l *Library) smallShort() int { return l.opt.ThumbSize }
func (l *Library) smallLong() int  { return l.opt.ThumbSize * 10 / 3 }
func (l *Library) largeLong() int  { return l.opt.PreviewSize }

// mediaGen produces and caches thumbnails, previews and transcodes.
type mediaGen struct {
	l          *Library
	flight     sync.Map // key -> *call
	encodes    liveEncodes
	wake       map[string]chan struct{} // per kind of media work (mediaJobs)
	bulkFFmpeg chan struct{}
	ffmpeg     string
}

type call struct {
	done chan struct{}
	err  error
}

func newMediaGen(l *Library) *mediaGen {
	wake := map[string]chan struct{}{}
	for _, job := range mediaJobs {
		wake[job] = make(chan struct{}, 1)
	}
	return &mediaGen{l: l, bulkFFmpeg: make(chan struct{}, min(4, max(1, runtime.GOMAXPROCS(0)/4))), wake: wake, ffmpeg: FindFFmpeg(l.opt.FFmpeg)}
}

// FindFFmpeg returns a usable ffmpeg or "".
func FindFFmpeg(hint string) string {
	for _, c := range []string{hint, "ffmpeg"} {
		if c == "" {
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			if absolute, err := filepath.Abs(p); err == nil {
				return absolute
			}
		}
	}
	return ""
}

// needsOrient: HEIF and AVIF carry their rotation in the container, which
// the decoder applies; EXIF orientation must not be applied again.
func needsOrient(ext string) bool {
	switch ext {
	case ".heic", ".heif", ".avif":
		return false
	}
	return true
}

// CachePath returns where a derivative of an item is stored.
func (l *Library) CachePath(it *Item, variant string) string {
	return l.cacheFile(it.key, variant)
}

// FacePath returns the cached crop of one face.
func (l *Library) FacePath(it *Item, idx int) string {
	return filepath.Join(l.opt.CacheDir, "faces", it.key[:2], fmt.Sprintf("%s_%d.jpg", it.key, idx))
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Ensure makes sure a derivative exists and returns its path. Concurrent
// requests for the same file share one generation.
func (l *Library) Ensure(ctx context.Context, it *Item, variant string) (string, error) {
	if variant == VarPreview {
		return l.ensure(ctx, ctx, it, variant, false)
	}
	// what a viewer asks for is made to the end, also when the viewer leaves;
	// but not started when the viewer left while it waited for a slot
	return l.ensure(ctx, waitFor(context.WithoutCancel(ctx), ctx), it, variant, false)
}

// ensureBG is Ensure for the background work: the making stops with ctx
// (the time window closed).
func (l *Library) ensureBG(ctx context.Context, it *Item, variant string) (string, error) {
	return l.ensure(ctx, ctx, it, variant, true)
}

// ensure waits for the file as long as ctx lives; work is the context the
// making runs in.
func (l *Library) ensure(ctx, work context.Context, it *Item, variant string, background bool) (string, error) {
	p := l.CachePath(it, variant)
	if q, err := l.cached(it, variant, background); q != "" || err != nil {
		return q, err // tier 2 does not answer: at once, not after a long wait
	}
	fk := it.key + variant
	c := &call{done: make(chan struct{})}
	if prev, loaded := l.media.flight.LoadOrStore(fk, c); loaded {
		pc := prev.(*call)
		select {
		case <-pc.done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if pc.err != nil {
			// the background, or the viewer that started it, stopped it: make it here
			if (errors.Is(pc.err, context.Canceled) || errors.Is(pc.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				return l.ensure(ctx, work, it, variant, background) // the background stopped making it: make it here
			}
			return "", pc.err
		}
		return p, nil
	}
	defer func() {
		l.media.flight.Delete(fk)
		close(c.done)
	}()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.err = err
		return "", err
	}
	if err := l.unreadable(it); err != nil { // the share hangs on it: not again
		c.err = err
		return "", err
	}
	switch {
	case work.Err() != nil: // the background stopped (one photo in hand is finished, it takes seconds)
		c.err = work.Err()
	case it.Kind == Photo && (variant == VarSmall || variant == VarLarge):
		c.err = l.makePhotoThumbs(work, it, variant, background)
	case it.Kind == Video && variant == VarSmall:
		c.err = l.makePoster(work, it)
	case it.Kind == Video && variant == VarLarge:
		c.err = l.makePosterLarge(work, it)
	case it.Kind == Video && variant == VarPreview && l.opt.VideoPreviews:
		c.err = l.makeVideoPreview(work, it)
	default:
		c.err = errors.New("unknown variant")
	}
	if c.err == nil && !exists(p) {
		c.err = errors.New("not generated")
	}
	if c.err != nil {
		switch {
		case work.Err() != nil:
			c.err = work.Err()
		case errors.Is(c.err, context.Canceled): // the viewer left before it began
		default:
			l.cnt.errors.Add(1)
		}
		return "", c.err
	}
	l.kickSpill()
	return p, nil
}

// --- photos -------------------------------------------------------------------

func (l *Library) makePhotoThumbs(ctx context.Context, it *Item, want string, background bool) error {
	src := l.Path(it)
	ext := it.Ext()
	sp, lp := l.CachePath(it, VarSmall), l.CachePath(it, VarLarge)
	if want == VarLarge && it.Rot != 0 {
		// A deferred turn left the original preview in place. Reuse it even
		// when the camera original is very large or temporarily unavailable.
		if o := l.override(it); o != nil && o.Turn != nil {
			if prev, _ := l.cached(l.beforeTurn(it), VarLarge, background); prev != "" && rotateJPEGFile(prev, lp, it.Rot) == nil {
				return nil
			}
		}
	}
	both := want == VarLarge || l.opt.Previews && !l.hasCached(it, VarLarge, background)
	q := l.opt.Quality
	// Go decodes the common formats itself, HEIC and AVIF included, in the
	// convert child (convert.go); scaling first and turning the small
	// results is the same as the other way round, and cheaper
	o := l.displayOrient(it)
	req := ConvertRequest{Src: src, Raw: rawExt[ext], Orient: o, Crop: cropFor(it)}
	if both {
		req.Outputs = append(req.Outputs, ConvertOutput{Path: lp, Long: l.largeLong(), Quality: min(q+4, 95)})
	}
	if !exists(sp) {
		req.Outputs = append(req.Outputs, ConvertOutput{Path: sp, Short: l.smallShort(), MaxLong: l.smallLong(), Quality: q, FromPrev: both})
	}
	var res ConvertResult
	err := errNoFFThumbs
	if ffJPEGExt[ext] { // ffmpeg first: faster (ffthumbs.go)
		res, err = l.ffmpegThumbs(ctx, req, background)
	}
	if err != nil && ctx.Err() == nil {
		res, err = l.convert(ctx, req, background)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err // nobody waits for it any more (the viewer left): no other decoder
	}
	if err == nil {
		w, h := res.W, res.H
		if o >= 5 && o <= 8 {
			w, h = h, w
		}
		l.setAspect(it, w, h)
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// the helper and ffmpeg do not crop: made larger by what the crop cuts away
	grow := 1.0
	if c := cropFor(it); c != nil {
		grow = min(4, 1/float64(min(c.W, c.H)))
	}
	big := func(n int) int { return int(float64(n)*grow + 0.5) }
	if l.local != nil {
		outs := []helper.ThumbSpec{{Path: sp, Short: big(l.smallShort()), MaxLong: big(l.smallLong()), Q: q}}
		if both {
			outs = append(outs, helper.ThumbSpec{Path: lp, Long: big(l.largeLong()), Q: min(q+4, 95)})
		}
		w, h, herr := l.local.Thumb(src, outs)
		if herr == nil {
			if it.Rot == 90 || it.Rot == 270 {
				w, h = h, w
			}
			if c := cropFor(it); c != nil { // cut out by turnOutputs
				w, h = int(float32(w)*c.W+0.5), int(float32(h)*c.H+0.5)
			}
			l.setAspect(it, w, h)
			if !both {
				return l.turnOutputs(it, sp)
			}
			return l.turnOutputs(it, sp, lp)
		}
		l.logf("helper %s: %v", it.Rel, herr)
	}
	if err := l.ffmpegImage(ctx, src, sp, lp, both, grow); err != nil {
		return err
	}
	if !both {
		return l.turnOutputs(it, sp)
	}
	return l.turnOutputs(it, sp, lp)
}

// turnOutputs applies an admin rotation and crop to thumbnails made by the
// helper or ffmpeg (they only know the file's own orientation).
func (l *Library) turnOutputs(it *Item, paths ...string) error {
	crop := cropFor(it)
	if it.Rot == 0 && crop == nil {
		return nil
	}
	for _, p := range paths {
		if !exists(p) {
			continue
		}
		if it.Rot != 0 {
			if err := rotateJPEGFile(p, p, it.Rot); err != nil {
				return err
			}
		}
		if crop != nil {
			if err := cropJPEGFile(p, *crop); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *Library) setAspect(it *Item, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	a := float64(w) / float64(h)
	if d := a - it.Aspect; d > 0.01 || d < -0.01 {
		it.Aspect = a
		switch c := it.Crop; {
		case c.On(): // W, H: the whole photo, w, h the part shown
			if it.W == 0 {
				it.W, it.H = int(float32(w)/c.W+0.5), int(float32(h)/c.H+0.5)
			}
		case it.W == 0 || (it.W > it.H) != (w > h):
			it.W, it.H = w, h
		}
		l.bump()
		l.markDirty()
	}
}

func (l *Library) ffmpegImage(ctx context.Context, src, sp, lp string, both bool, grow float64) error {
	if l.media.ffmpeg == "" {
		return errors.New("no decoder")
	}
	big := func(n int) int { return int(float64(n)*max(grow, 1) + 0.5) }
	targets := []struct {
		path, vf string
	}{{sp, scaleShort(big(l.smallShort()))}}
	if both {
		targets = append(targets, struct{ path, vf string }{lp, scaleLong(big(l.largeLong()))})
	}
	for _, t := range targets {
		cmd := exec.CommandContext(ctx, l.media.ffmpeg, "-v", "error", "-y", "-i", src, "-frames:v", "1", "-vf", t.vf, "-q:v", "3", t.path+".tmp.jpg")
		if out, err := l.ffmpegOutput(ctx, cmd); err != nil {
			return fmt.Errorf("ffmpeg: %v %s", err, firstLine(out))
		}
		if err := os.Rename(t.path+".tmp.jpg", t.path); err != nil {
			return err
		}
	}
	return nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	return s
}

// decodeFile decodes a picture in this process (cached JPEGs and the like;
// photos go through the convert child, see convert.go).
func decodeFile(p string) (image.Image, error) {
	img, err := decodeForConvert(p, false, heifTool())
	if errors.Is(err, errNeedSlow) {
		defer slowSlot()()
		img, err = decodeForConvert(p, true, heifTool())
	}
	return img, err
}

func writeJPEG(p string, img image.Image, q int) error {
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: q}); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// resizeFit scales so that the image fits into w x h (never upscales).
func resizeFit(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	s := min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	return scale(img, s)
}

// resizeShort scales the short edge to short, but the long edge to at most maxLong.
func resizeShort(img image.Image, short, maxLong int) image.Image {
	b := img.Bounds()
	s := float64(short) / float64(min(b.Dx(), b.Dy()))
	s = min(s, float64(maxLong)/float64(max(b.Dx(), b.Dy())))
	return scale(img, s)
}

func scale(img image.Image, s float64) image.Image {
	b := img.Bounds()
	if s >= 1 {
		return img
	}
	w, h := max(1, int(float64(b.Dx())*s+0.5)), max(1, int(float64(b.Dy())*s+0.5))
	return shrinkImage(img, w, h)
}

// orient applies an EXIF orientation (1..8). A YCbCr 4:4:4 or gray
// picture (what shrinkImage makes) is turned plane by plane and stays
// what it is; anything else becomes RGBA.
func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	r := image.Rect(0, 0, dw, dh)
	switch src := img.(type) {
	case *image.YCbCr:
		if src.SubsampleRatio != image.YCbCrSubsampleRatio444 {
			break
		}
		dst := image.NewYCbCr(r, image.YCbCrSubsampleRatio444)
		off := src.YOffset(b.Min.X, b.Min.Y)
		orientPlane(dst.Y, dst.YStride, src.Y[off:], src.YStride, w, h, 1, o)
		off = src.COffset(b.Min.X, b.Min.Y)
		orientPlane(dst.Cb, dst.CStride, src.Cb[off:], src.CStride, w, h, 1, o)
		orientPlane(dst.Cr, dst.CStride, src.Cr[off:], src.CStride, w, h, 1, o)
		return dst
	case *image.Gray:
		dst := image.NewGray(r)
		orientPlane(dst.Pix, dst.Stride, src.Pix[src.PixOffset(b.Min.X, b.Min.Y):], src.Stride, w, h, 1, o)
		return dst
	}
	src, ok := img.(*image.RGBA)
	if !ok {
		src = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	dst := image.NewRGBA(r)
	orientPlane(dst.Pix, dst.Stride, src.Pix[src.PixOffset(src.Rect.Min.X, src.Rect.Min.Y):], src.Stride, w, h, 4, o)
	return dst
}

// orientPlane writes the w x h plane src (n bytes a pixel) turned by EXIF
// orientation o into dst.
func orientPlane(dst []byte, dstride int, src []byte, sstride, w, h, n, o int) {
	// target offset of source pixel (x, y): start + x*sx + y*sy
	var start, sx, sy int
	switch o {
	case 2: // (w-1-x, y)
		start, sx, sy = (w-1)*n, -n, dstride
	case 3: // (w-1-x, h-1-y)
		start, sx, sy = (w-1)*n+(h-1)*dstride, -n, -dstride
	case 4: // (x, h-1-y)
		start, sx, sy = (h-1)*dstride, n, -dstride
	case 5: // (y, x)
		start, sx, sy = 0, dstride, n
	case 6: // (h-1-y, x)
		start, sx, sy = (h-1)*n, dstride, -n
	case 7: // (h-1-y, w-1-x)
		start, sx, sy = (h-1)*n+(w-1)*dstride, -dstride, -n
	case 8: // (y, w-1-x)
		start, sx, sy = (w-1)*dstride, -dstride, n
	default:
		return
	}
	for y := 0; y < h; y++ {
		row := src[y*sstride : y*sstride+w*n]
		d := start + y*sy
		if n == 1 {
			for _, v := range row {
				dst[d] = v
				d += sx
			}
			continue
		}
		for x := 0; x < w; x++ {
			copy(dst[d:d+n], row[x*n:x*n+n])
			d += sx
		}
	}
}

// --- videos -------------------------------------------------------------------

func scaleShort(n int) string {
	return fmt.Sprintf("scale='if(gt(iw,ih),-2,%d)':'if(gt(iw,ih),%d,-2)'", n, n)
}

func scaleLong(n int) string {
	return fmt.Sprintf("scale='if(gt(iw,ih),min(%d,iw),-2)':'if(gt(iw,ih),-2,min(%d,ih))'", n, n)
}

var ffDurationRe = regexp.MustCompile(`(?m)^\s*Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)

// probeDuration reads the length ffmpeg gives a video in its header ("N/A"
// or none: 0). ok is false when ffmpeg read no header: it did not run to its
// end, or could not open the file (an offline share).
func (l *Library) probeDuration(ctx context.Context, p string) (d float64, ok bool) {
	tctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// no output file: ffmpeg ends with an error once it read the header
	out, err := l.ffmpegOutput(tctx, exec.CommandContext(tctx, l.media.ffmpeg, "-hide_banner", "-nostdin", "-i", p))
	var exit *exec.ExitError
	if tctx.Err() != nil || (err != nil && !errors.As(err, &exit)) || !bytes.Contains(out, []byte("Input #")) {
		return 0, false
	}
	return parseFFDuration(string(out)), true
}

func parseFFDuration(out string) float64 {
	m := ffDurationRe.FindStringSubmatch(out)
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	s, _ := strconv.ParseFloat(m[3], 64)
	return float64(h*3600+mi*60) + s
}

func (l *Library) posterAt(it *Item) float64 {
	switch {
	case it.Duration <= 0:
		return 0
	case it.Duration < 4:
		return it.Duration * 0.3
	default:
		return min(it.Duration*0.12, 8)
	}
}

// Background media, face, speech and description workers share a budget.
// For example, eight description workers seeking four frames each used
// to run 32 decoders against the same share. Viewer requests bypass it.
func (l *Library) ffmpegOutput(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	if !background.Bulk(ctx) {
		return cmd.CombinedOutput()
	}
	select {
	case l.media.bulkFFmpeg <- struct{}{}:
		defer func() { <-l.media.bulkFFmpeg }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return combinedNice(cmd)
}

// runFFmpeg runs ffmpeg for at most ten minutes; it stops when ctx ends.
func (l *Library) runFFmpeg(ctx context.Context, args ...string) error {
	if l.media.ffmpeg == "" {
		return errors.New("ffmpeg not found")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(tctx, l.media.ffmpeg, append([]string{"-v", "error", "-y", "-nostdin"}, args...)...)
	if out, err := l.ffmpegOutput(ctx, cmd); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %v %s", err, firstLine(out))
	}
	return nil
}

func (l *Library) makePoster(ctx context.Context, it *Item) error {
	p := l.CachePath(it, VarSmall)
	err := l.runFFmpeg(ctx, "-ss", fmt.Sprintf("%.2f", l.posterAt(it)), "-i", l.Path(it), "-frames:v", "1",
		"-vf", scaleShort(l.smallShort()), "-q:v", "4", p+".tmp.jpg")
	if err != nil && ctx.Err() == nil {
		// some files cannot seek: take the first frame
		err = l.runFFmpeg(ctx, "-i", l.Path(it), "-frames:v", "1", "-vf", scaleShort(l.smallShort()), "-q:v", "4", p+".tmp.jpg")
	}
	if err != nil {
		return err
	}
	if img, err := decodeFile(p + ".tmp.jpg"); err == nil {
		b := img.Bounds()
		l.setAspect(it, b.Dx(), b.Dy())
	}
	return os.Rename(p+".tmp.jpg", p)
}

func (l *Library) makePosterLarge(ctx context.Context, it *Item) error {
	p := l.CachePath(it, VarLarge)
	if err := l.runFFmpeg(ctx, "-ss", fmt.Sprintf("%.2f", l.posterAt(it)), "-i", l.Path(it), "-frames:v", "1",
		"-vf", scaleLong(l.largeLong()), "-q:v", "3", p+".tmp.jpg"); err != nil {
		return err
	}
	return os.Rename(p+".tmp.jpg", p)
}

// makeVideoPreview builds a short silent loop: the whole clip for short
// videos, otherwise a few snippets spread over the video.
func (l *Library) makeVideoPreview(ctx context.Context, it *Item) error {
	p := l.CachePath(it, VarPreview)
	tmp := p + ".tmp.mp4"
	vf := scaleShort(l.opt.VideoPreviewSize) + ",fps=24,setsar=1,format=yuv420p"
	enc := []string{"-an", "-c:v", "libx264", "-preset", "veryfast", "-crf", "31", "-profile:v", "high",
		"-movflags", "+faststart", "-threads", "2", tmp}
	src := l.Path(it)
	var err error
	if it.Duration <= 0 || it.Duration <= 6 {
		args := append([]string{"-i", src, "-t", "6", "-vf", vf}, enc...)
		err = l.runFFmpeg(ctx, args...)
	} else {
		n, seg := 5, 1.2
		if it.Duration < 30 {
			n, seg = 4, 1.0
		} else if it.Duration > 300 {
			n, seg = 6, 1.2
		}
		var args []string
		var filter strings.Builder
		for i := range n {
			at := it.Duration * (float64(i) + 0.5) / float64(n)
			at = min(at, it.Duration-seg-0.1)
			args = append(args, "-ss", fmt.Sprintf("%.2f", max(at, 0)), "-t", fmt.Sprintf("%.2f", seg), "-i", src)
			fmt.Fprintf(&filter, "[%d:v]%s[v%d];", i, vf, i)
		}
		for i := range n {
			fmt.Fprintf(&filter, "[v%d]", i)
		}
		fmt.Fprintf(&filter, "concat=n=%d:v=1:a=0[out]", n)
		args = append(args, "-filter_complex", filter.String(), "-map", "[out]")
		err = l.runFFmpeg(ctx, append(args, enc...)...)
		if err != nil && ctx.Err() == nil {
			// fall back to the beginning of the video
			args := append([]string{"-i", src, "-t", "5", "-vf", vf}, enc...)
			err = l.runFFmpeg(ctx, args...)
		}
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}

// PrintAsIs reports whether the original can go to the printer unchanged:
// a format every browser shows, turned by nothing but its EXIF orientation,
// not cropped.
func (l *Library) PrintAsIs(it *Item) bool {
	if it.Kind != Photo || it.Rot != 0 || it.Crop.On() {
		return false
	}
	switch it.Ext() {
	case ".jpg", ".jpeg", ".jpe", ".png", ".gif", ".webp":
		return true
	}
	return false
}

// PrintImage returns a JPEG of a photo at full size, turned like in the
// viewer: HEIC and the like decoded, RAW files from their embedded JPEG,
// odd formats by the helper or ffmpeg. Videos give their preview frame.
func (l *Library) PrintImage(ctx context.Context, it *Item) ([]byte, error) {
	// an original the share hangs on is not read (originalJPEG and
	// decodeExternal refuse it): the preview from the cache then
	if it.Kind == Photo {
		b, err := l.originalJPEG(ctx, it, 0, 95, false)
		if err == nil {
			return b, nil
		}
		img, err := l.decodeExternal(ctx, it)
		if err == nil {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
				return nil, err
			}
			return buf.Bytes(), nil
		}
		l.logf("print %s: %v (preview instead)", it.Rel, err)
	}
	return l.renderJPEG(ctx, it, 0, false, 95, false)
}

// decodeExternal decodes a photo Go cannot read at full size with the
// helper (Pillow) or ffmpeg; they apply the file's orientation, the admin
// rotation comes on top.
func (l *Library) decodeExternal(ctx context.Context, it *Item) (image.Image, error) {
	return l.decodeExternalCrop(ctx, it, cropFor(it))
}

// decodeExternalCrop is decodeExternal with the given crop (nil: all of it).
func (l *Library) decodeExternalCrop(ctx context.Context, it *Item, crop *Crop) (image.Image, error) {
	if err := l.unreadable(it); err != nil {
		return nil, err
	}
	src := l.Path(it)
	tmp, err := os.CreateTemp(l.opt.CacheDir, "full-*.jpg")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	err = errors.New("no decoder")
	if l.local != nil {
		_, _, err = l.local.Thumb(src, []helper.ThumbSpec{{Path: tmp.Name(), Long: 1 << 30, Q: 95}})
	}
	if err != nil && l.media.ffmpeg != "" {
		cmd := exec.CommandContext(ctx, l.media.ffmpeg, "-v", "error", "-y", "-i", src, "-frames:v", "1", "-q:v", "2", "-update", "1", tmp.Name())
		if out, cerr := l.ffmpegOutput(ctx, cmd); cerr != nil {
			err = fmt.Errorf("ffmpeg: %v %s", cerr, firstLine(out))
		} else {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	img, err := decodeFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	img = orient(img, composeOrient(1, it.Rot))
	if crop != nil {
		img = cropImage(img, *crop)
	}
	return img, nil
}

// renderJPEG returns a JPEG of what the viewer shows, at most n pixels on
// the long edge (0: as it comes). original reads photos from the file even
// when a large preview exists; files Go cannot decode fall back to the
// preview.
func (l *Library) renderJPEG(ctx context.Context, it *Item, n int, original bool, quality int, background bool) ([]byte, error) {
	if it.Kind == Photo && (original || !l.hasCached(it, VarLarge, background)) {
		if b, err := l.originalJPEG(ctx, it, n, quality, background); err == nil {
			return b, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// a file Go cannot decode: from the large preview
	}
	// the large preview, oriented and rotated already; the helper or
	// ffmpeg make it for files Go cannot decode; background work stops
	// with its context
	ensure := l.Ensure
	if background {
		ensure = l.ensureBG
	}
	p, err := ensure(ctx, it, VarLarge)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return os.ReadFile(p)
	}
	tmp, err := os.CreateTemp(l.opt.CacheDir, "conv-*.jpg")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if _, err := l.convert(ctx, ConvertRequest{Src: p, Outputs: []ConvertOutput{{Path: tmp.Name(), Long: n, Quality: quality}}}, background); err != nil {
		return nil, err
	}
	return os.ReadFile(tmp.Name())
}
