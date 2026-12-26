package gallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Videos that came in by the import folder in a format that stores every
// frame on its own (Motion JPEG of older cameras and phones, DV, raw) take
// ten times the room of H.264. With ImportOptions.Reencode they are made
// into an MP4 in the background, in the import's time window: the MP4
// takes the place of the file, which is deleted, and the item keeps what
// it had (edits, faces, descriptions, favorites), as on a move.

// Reenc of an item: whether its file was looked at for re-encoding.
const (
	reencTodo   int8 = iota // not looked at yet
	reencDone               // made an MP4, or a format that needs none
	reencFailed             // ffmpeg failed: not tried again until the file changes
)

// reencodeCodecs: ffmpeg's names of the video formats that are re-encoded.
var reencodeCodecs = map[string]bool{
	"mjpeg": true, "rawvideo": true, "dvvideo": true, "huffyuv": true, "ffvhuff": true, "utvideo": true, "v210": true,
}

type reencodeJob struct {
	wake  chan struct{}
	done  atomic.Int64 // files made into an MP4 since start
	saved atomic.Int64 // bytes saved by them
	fail  atomic.Int64
	cur   atomic.Value // string: the name of the file being encoded
	twins sync.Map     // item IDs left as they are while an equal copy exists: they get a playable copy
}

// ReencodeStatus is shown with the import (sidebar, background page).
type ReencodeStatus struct {
	Todo  int    `json:"todo"` // imported videos not looked at yet
	Done  int64  `json:"done"`
	Saved int64  `json:"saved"`
	Fail  int64  `json:"fail,omitempty"`
	Cur   string `json:"cur,omitempty"`
}

func (l *Library) reencodeInfo() *ReencodeStatus {
	if !l.opt.Import.Reencode || l.opt.ExifTool == "" {
		return nil
	}
	j := &l.reencJob
	st := &ReencodeStatus{Done: j.done.Load(), Saved: j.saved.Load(), Fail: j.fail.Load()}
	st.Cur, _ = j.cur.Load().(string)
	l.mu.RLock()
	for _, it := range l.items {
		if reencodeCandidate(it) {
			st.Todo++
		}
	}
	l.mu.RUnlock()
	return st
}

// reencodeComing tells whether the re-encoding of imports will likely turn
// the video into an MP4: it runs, the file waits for it, and its codec is
// one it converts (Motion JPEG, DV, raw; the header decides in the end).
func (l *Library) reencodeComing(it *Item) bool {
	if !l.opt.Import.Reencode || l.opt.ExifTool == "" {
		return false
	}
	if _, twin := l.reencJob.twins.Load(it.ID); twin { // waits for its copy to go: may take long
		return false
	}
	l.mu.RLock()
	waiting, c := reencodeCandidate(it), strings.ToLower(it.Codec)
	l.mu.RUnlock()
	if !waiting {
		return false
	}
	for _, k := range []string{"mjp", "jpeg", "dv", "raw", "huff", "ffvh", "utvd", "ulrg", "uly", "v210"} {
		if strings.Contains(c, k) {
			return true
		}
	}
	return false
}

// reencodeCandidate: an imported video not looked at yet. The caller holds
// l.mu (read).
func reencodeCandidate(it *Item) bool {
	return it.Imported && it.Kind == Video && it.LivePhoto == "" && it.Reenc == reencTodo
}

// kickReencode looks for videos to re-encode right away (after an import).
func (l *Library) kickReencode() {
	select {
	case l.reencJob.wake <- struct{}{}:
	default:
	}
}

func (l *Library) reencodeLoop(ctx context.Context) {
	defer l.bg.Done()
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if l.scannedOnce.Load() && l.media.ffmpeg != "" {
			l.reencodeAll(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-l.reencJob.wake:
		}
	}
}

// reencodeAll works through the imported videos not looked at yet, one at a
// time, while the import's time window is open.
func (l *Library) reencodeAll(ctx context.Context) {
	// videos this round left as they were (an equal copy, nothing to gain,
	// failed) get their playable copy now instead (reencodeComing)
	defer func() {
		if l.media != nil {
			l.media.kickJob(schedule.JobVideo)
		}
	}()
	tried := map[string]bool{} // left as they were this round (moved meanwhile, share away)
	for {
		if !l.window(schedule.JobImport).Open(time.Now()) || l.waitTurn(ctx, rankOther) != nil {
			return
		}
		var it *Item
		l.mu.RLock()
		for _, c := range l.items {
			if reencodeCandidate(c) && !tried[c.ID] {
				it = c
				break
			}
		}
		l.mu.RUnlock()
		if it == nil {
			return
		}
		tried[it.ID] = true
		if l.unreadable(it) != nil {
			continue
		}
		// an equal copy in the library: the pair stays equal (duplicates page)
		// until one goes; looked at again next round
		if l.hasTwin(ctx, it) {
			l.reencJob.twins.Store(it.ID, true)
			continue
		}
		l.reencJob.twins.Delete(it.ID)
		l.reencJob.cur.Store(path.Base(it.Rel))
		err := l.reencodeItem(ctx, it)
		l.reencJob.cur.Store("")
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			l.logf("re-encode %s: %v", it.Rel, err)
		}
	}
}

var (
	ffStreamRe = regexp.MustCompile(`(?m)^\s*Stream #\d+:\d+[^:]*: (\w+): (\w+)(.*)$`)
	ffSizeRe   = regexp.MustCompile(`Video: [^\n]*?, (\d+)x(\d+)\b`)
	ffFPSRe    = regexp.MustCompile(`, (\d+(?:\.\d+)?) fps`)
)

// reencodable: what ffmpeg says of a file (probeHeader) is one video in one
// of reencodeCodecs and at most one audio track, nothing else. The MP4
// keeps those two; a file with more stays as it is.
func reencodable(head string) bool {
	video, audio := 0, 0
	for _, m := range ffStreamRe.FindAllStringSubmatch(head, -1) {
		switch m[1] {
		case "Video":
			if video++; !reencodeCodecs[m[2]] {
				return false
			}
			// interlaced (DV: "bottom first"): a progressive MP4 would keep the
			// fields woven into each other
			if strings.Contains(m[3], " first") {
				return false
			}
		case "Audio":
			audio++
		default:
			return false // subtitles, data
		}
	}
	return video == 1 && audio <= 1
}

// reencodeItem makes the file of an item into an MP4 when its format
// is one of reencodeCodecs, and puts it in place of the file.
func (l *Library) reencodeItem(ctx context.Context, it *Item) error {
	l.mu.RLock()
	src, rel, size, mtime, taken := l.Path(it), it.Rel, it.Size, it.MTime, it.MetaTaken
	w, h := it.W, it.H
	l.mu.RUnlock()
	head, ok := l.probeHeader(ctx, src)
	if !ok {
		return nil // not read (share away, stopped): looked at again next round
	}
	if !reencodable(head) {
		l.setReenc(it, rel, reencDone)
		return nil
	}
	dur := parseFFDuration(head)
	fps := 30.0
	if f := ffFPSRe.FindStringSubmatch(head); f != nil {
		fps, _ = strconv.ParseFloat(f[1], 64)
	}
	dir, base := filepath.Split(src)
	// what a stop left of an earlier try
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			if n := e.Name(); strings.HasPrefix(n, "."+base+".") && strings.HasSuffix(n, ".sk-reencode.tmp") {
				os.Remove(filepath.Join(dir, n)) // a link is removed, not what it points to
			}
		}
	}
	// a new file of its own (no photo or video: scans and imports leave it
	// alone), that only the owner reads until it has the file's permissions;
	// ffmpeg keeps those of a file it overwrites
	f, err := os.CreateTemp(dir, "."+base+".*.sk-reencode.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)
	if err := l.encodeImport(ctx, src, tmp, w, h, fps, dur, taken); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.failReenc(it, rel, src, size, mtime)
		return err
	}
	// the MP4 must be whole: as long as the file, and smaller
	st, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	nhead, ok := l.probeHeader(ctx, tmp)
	if ctx.Err() != nil {
		return ctx.Err() // stopped: tried again next time
	}
	ndur := parseFFDuration(nhead)
	codec := l.opt.Import.Encoding.Resolve(false, raspberryPi()).Codec
	if !ok || !strings.Contains(nhead, "Video: "+codec) || (dur > 0 && (ndur <= 0 || ndur < dur-max(1, dur*0.02))) {
		l.failReenc(it, rel, src, size, mtime)
		return fmt.Errorf("MP4 unvollständig (%.1f s statt %.1f s)", ndur, dur)
	}
	if st.Size() >= size {
		l.setReenc(it, rel, reencDone) // nothing to gain: the file stays
		return nil
	}
	// what the file says of the camera, the place and the time goes along, or the file stays
	if err := l.copyVideoMeta(src, tmp); err != nil {
		l.failReenc(it, rel, src, size, mtime)
		return err
	}
	if st, err := os.Stat(tmp); err != nil {
		return err
	} else if st.Size() >= size {
		l.setReenc(it, rel, reencDone) // metadata consumed the savings
		return nil
	}
	if sst, err := os.Stat(src); err != nil {
		return err
	} else if err := os.Chmod(tmp, sst.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, time.Unix(mtime, 0), time.Unix(mtime, 0)); err != nil {
		return err
	}
	// a scan reading the folder meanwhile would take the MP4 for a new file
	// and drop the item: no scan runs while the file is replaced (Scan does
	// not start while the flag is set)
	for !l.scanning.CompareAndSwap(false, true) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	defer l.scanning.Store(false)
	if match := ffSizeRe.FindStringSubmatch(nhead); match != nil {
		w, _ = strconv.Atoi(match[1])
		h, _ = strconv.Atoi(match[2])
	} else if l.opt.Import.Encoding.Edge > 0 {
		l.failReenc(it, rel, src, size, mtime)
		return errors.New("MP4: Bildgröße fehlt")
	}
	return l.replaceFile(it, rel, size, mtime, tmp, ndur, w, h)
}

// copyVideoMeta copies the tags of src into the MP4 dst with exiftool and
// checks that dst says the same of the date taken, the position and the
// camera as src.
func (l *Library) copyVideoMeta(src, dst string) error {
	if out, err := exifToolCmd(l.opt.ExifTool, "-m", "-q", "-overwrite_original", "-api", "QuickTimeUTC=1",
		"-tagsFromFile", src, "-all:all", dst).CombinedOutput(); err != nil {
		return fmt.Errorf("exiftool: %v %s", err, firstLine(out))
	}
	et, err := startExifTool(l.opt.ExifTool, "")
	if err != nil {
		return err
	}
	defer et.close()
	res, err := et.read([]string{src, dst})
	if err != nil {
		return err
	}
	var a, b Item
	a.Kind, b.Kind = Video, Video
	if m := res[src]; m != nil {
		applyMeta(&a, m)
	}
	if m := res[dst]; m != nil {
		applyMeta(&b, m)
	} else {
		return errors.New("MP4 nicht lesbar")
	}
	if a.MetaTaken != b.MetaTaken || a.GPS != b.GPS || math.Abs(a.Lat-b.Lat) > 1e-4 || math.Abs(a.Lon-b.Lon) > 1e-4 ||
		a.Make != b.Make || a.Model != b.Model {
		return fmt.Errorf("Metadaten gehen verloren (Datum %d/%d, GPS %v/%v, Kamera %q/%q)", a.MetaTaken, b.MetaTaken, a.GPS, b.GPS, a.Make+" "+a.Model, b.Make+" "+b.Model)
	}
	return nil
}

// replaceStem returns stem, or "stem (2)" …, so that the MP4 (stem+ext) and
// where its sidecars side go are free: clip.AVI.xmp becomes clip.MP4.xmp,
// clip.xmp stays (under the same stem it is its own place).
func replaceStem(dir, name, stem, ext string, side []string) string {
	cand := stem
	for n := 2; ; n++ {
		free := !exists(filepath.Join(dir, cand+ext))
		for _, sc := range side {
			if !free {
				break
			}
			to := cand + filepath.Ext(sc)
			if strings.TrimSuffix(sc, filepath.Ext(sc)) == name {
				to = cand + ext + filepath.Ext(sc)
			}
			free = to == sc || !exists(filepath.Join(dir, to))
		}
		if free {
			return cand
		}
		cand = fmt.Sprintf("%s (%d)", stem, n)
	}
}

// probeHeader returns what ffmpeg says about a file (its header); ok is
// false when ffmpeg read none: it did not run to its end, or could not open
// the file.
func (l *Library) probeHeader(ctx context.Context, p string) (string, bool) {
	tctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// no output file: ffmpeg ends with an error once it read the header
	out, err := l.ffmpegOutput(tctx, exec.CommandContext(tctx, l.media.ffmpeg, "-hide_banner", "-nostdin", "-i", p))
	var exit *exec.ExitError
	if tctx.Err() != nil || (err != nil && !errors.As(err, &exit)) || !strings.Contains(string(out), "Input #") {
		return "", false
	}
	return string(out), true
}

// encodeImport uses Pi hardware for the default H.264 profile. Explicit
// quality, speed or size settings require software encoding. Store camera
// wall time as UTC, as cameras do.
func (l *Library) encodeImport(ctx context.Context, src, dst string, w, h int, fps, dur float64, taken int64) error {
	profile := l.opt.Import.Encoding.Resolve(false, raspberryPi())
	scale := "scale=out_range=tv"
	if profile.Edge > 0 {
		scale = scaleLong(profile.Edge) + ":out_range=tv"
	}
	common := []string{"-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "0",
		"-vf", scale + ",pad=ceil(iw/2)*2:ceil(ih/2)*2,format=yuv420p", "-color_range", "tv"}
	tail := []string{"-c:a", "aac", "-b:a", "96k", "-movflags", "+faststart"}
	if taken != 0 {
		wall := time.Unix(taken, 0).UTC()
		local := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, time.Local)
		tail = append(tail, "-metadata", "creation_time="+local.UTC().Format("2006-01-02T15:04:05.000000Z"))
	}
	tail = append(tail, "-f", "mp4", dst)
	// ten times as long as the video plays, at least ten minutes
	limit := max(10*time.Minute, time.Duration(dur*10)*time.Second)
	run := func(codec []string) error {
		tctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		// -xerror, and any error ffmpeg reports: a frame it could not decode
		// would be dropped or repeated, and the original is deleted after
		args := append(append(append([]string{"-v", "error", "-xerror", "-y", "-nostdin"}, common...), codec...), tail...)
		out, err := l.ffmpegOutput(tctx, exec.CommandContext(tctx, l.media.ffmpeg, args...))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || len(bytes.TrimSpace(out)) > 0 {
			return fmt.Errorf("ffmpeg: %v %s", err, firstLine(out))
		}
		return nil
	}
	if raw := l.opt.Import.Encoding; raspberryPi() && profile.Codec == "h264" && raw.CRF == 0 && raw.Speed == "" && raw.Edge == 0 && raw.Kbps == 0 {
		if w <= 0 || h <= 0 {
			w, h = 1280, 720
		}
		rate := min(max(float64(w*h)*min(max(fps, 10), 60)*0.14, 1e6), 12e6)
		if err := run([]string{"-c:v", "h264_v4l2m2m", "-b:v", strconv.Itoa(int(rate))}); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return run(softwareEncoder(profile))
}

// failReenc marks the file of an item as failed, when it is still there as
// it was: a file moved, deleted or changed meanwhile (filing, the
// duplicates page, a share away) is looked at again next round.
func (l *Library) failReenc(it *Item, rel, src string, size, mtime int64) {
	if st, err := os.Stat(src); err != nil || st.Size() != size || st.ModTime().Unix() != mtime {
		return
	}
	l.mu.RLock()
	same := it.Rel == rel
	l.mu.RUnlock()
	if !same {
		return
	}
	l.setReenc(it, rel, reencFailed)
	l.reencJob.fail.Add(1)
}

// setReenc keeps what came of an item's file, when it is still the same.
func (l *Library) setReenc(it *Item, rel string, v int8) {
	l.mu.Lock()
	if it.Rel == rel {
		it.Reenc = v
	}
	l.mu.Unlock()
	l.markDirty()
}

// replaceFile puts the MP4 tmp in place of the file of an item, under the
// same name with the extension .MP4 (.mp4 when it was lower case), and
// carries everything of the item along to its new id. The caller keeps
// scans out (Library.scanning).
func (l *Library) replaceFile(it *Item, rel string, size, mtime int64, tmp string, dur float64, w, h int) error {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if l.Get(it.ID) != it || it.Rel != rel || it.Size != size || it.MTime != mtime {
		return nil // moved or changed meanwhile: looked at again next round
	}
	// an equal file came meanwhile (imported, restored): the pair stays
	// equal (importdupes.go); the copies under opMu cannot change now
	if l.hasTwin(context.Background(), it) {
		return nil
	}
	src := l.Path(it)
	if st, err := os.Stat(src); err != nil || st.Size() != size || st.ModTime().Unix() != mtime {
		return errors.New("Datei hat sich geändert")
	}
	ext := ".MP4"
	if path.Ext(rel) == strings.ToLower(path.Ext(rel)) {
		ext = ".mp4"
	}
	dir := filepath.Dir(src)
	stem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	side := sidecars(src)
	stem = replaceStem(dir, filepath.Base(src), stem, ext, side)
	dst := filepath.Join(dir, stem+ext)
	if err := moveFile(tmp, dst); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		os.Remove(dst)
		return err
	}
	sideErr := moveSidecars(src, dst, side)
	st, err := os.Stat(dst)
	if err != nil {
		return err // gone right away: the next scan finds what is there
	}
	l.mu.Lock()
	it.W, it.H = w, h
	it.Size, it.MTime, it.Codec, it.Reenc = st.Size(), st.ModTime().Unix(), "avc1", reencDone
	if l.opt.Import.Encoding.Codec == "hevc" {
		it.Codec = "hvc1"
	}
	if dur > 0 {
		it.Duration = dur
	}
	l.mu.Unlock()
	nrel := stem + ext
	if d := path.Dir(rel); d != "." {
		nrel = d + "/" + nrel
	}
	favs, idMap := map[string]string{}, map[string]string{}
	l.relocate(it, it.Root, nrel, favs, idMap)
	l.finishMoves(favs, idMap, []*Item{it})
	l.reencJob.done.Add(1)
	l.reencJob.saved.Add(size - st.Size())
	l.logf("re-encode %s: %s, %d MB saved", rel, path.Base(nrel), (size-st.Size())>>20)
	if sideErr != nil {
		l.logf("re-encode %s: %v", rel, sideErr)
	}
	return nil
}
