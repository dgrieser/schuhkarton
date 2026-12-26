package gallery

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Crop is the part of a photo that is shown, relative to the photo as
// shown without it (after its orientation and an admin rotation). The file
// stays as it is: thumbnails, previews, face work and AI see the part only,
// the download is the whole original. A zero Crop shows everything.
type Crop struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
}

// minCrop is the smallest part (relative, per edge) a crop keeps.
const minCrop = 0.02

// On reports whether the crop cuts something away.
func (c Crop) On() bool { return c.W > 0 && c.H > 0 }

// ratio is the factor the crop puts on the aspect (1 without crop).
func (c Crop) ratio() float64 {
	if !c.On() {
		return 1
	}
	return float64(c.W) / float64(c.H)
}

func (c Crop) box() Face { return Face{X: c.X, Y: c.Y, W: c.W, H: c.H} }

func cropOf(f Face) Crop { return Crop{X: f.X, Y: f.Y, W: f.W, H: f.H} }

// turned is the crop of the photo turned by deg more clockwise.
func (c Crop) turned(deg int) Crop {
	if !c.On() {
		return Crop{}
	}
	return cropOf(rotateBox(c.box(), deg))
}

// normCrop puts a crop into the photo; nearly all of it is no crop.
func normCrop(c Crop) (Crop, error) {
	if c.W == 0 && c.H == 0 {
		return Crop{}, nil
	}
	for _, v := range []float32{c.X, c.Y, c.W, c.H} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return Crop{}, errors.New("ungültiger Ausschnitt")
		}
	}
	x0, y0 := clamp32(c.X, 0, 1), clamp32(c.Y, 0, 1)
	x1, y1 := clamp32(c.X+c.W, 0, 1), clamp32(c.Y+c.H, 0, 1)
	if x1-x0 < minCrop || y1-y0 < minCrop {
		return Crop{}, errors.New("Ausschnitt zu klein")
	}
	c = Crop{X: round32(x0), Y: round32(y0), W: round32(x1 - x0), H: round32(y1 - y0)}
	if c.X < 0.002 && c.Y < 0.002 && c.W > 0.996 && c.H > 0.996 {
		return Crop{}, nil
	}
	return c, nil
}

func clamp32(v, lo, hi float32) float32 { return max(lo, min(hi, v)) }

func round32(v float32) float32 { return float32(math.Round(float64(v)*10000) / 10000) }

// uncropBox turns a box of the cropped photo into the photo without crop c.
func uncropBox(f Face, c Crop) Face {
	if !c.On() {
		return f
	}
	f.X, f.Y = c.X+f.X*c.W, c.Y+f.Y*c.H
	f.W, f.H = f.W*c.W, f.H*c.H
	return f
}

// cropBox turns a box of the photo without crop c into the cropped photo.
func cropBox(f Face, c Crop) Face {
	if !c.On() {
		return f
	}
	f.X, f.Y = (f.X-c.X)/c.W, (f.Y-c.Y)/c.H
	f.W, f.H = f.W/c.W, f.H/c.H
	return f
}

// recutFace moves a face from crop old to crop now. A face the crop cuts
// away stays (a later crop may show it again) but is not shown (Cut).
func recutFace(f Face, old, now Crop) Face {
	b := cropBox(uncropBox(f, old), now)
	f.X, f.Y, f.W, f.H = b.X, b.Y, b.W, b.H
	return f
}

// Cut reports whether a crop cut the face away: its middle is outside.
func (f Face) Cut() bool {
	cx, cy := f.X+f.W/2, f.Y+f.H/2
	return cx < 0 || cx > 1 || cy < 0 || cy > 1
}

// cropRect is the pixel rectangle of crop c in an image of bounds b.
func cropRect(b image.Rectangle, c Crop) image.Rectangle {
	w, h := float64(b.Dx()), float64(b.Dy())
	x0 := b.Min.X + int(math.Round(float64(c.X)*w))
	y0 := b.Min.Y + int(math.Round(float64(c.Y)*h))
	x1 := b.Min.X + int(math.Round(float64(c.X+c.W)*w))
	y1 := b.Min.Y + int(math.Round(float64(c.Y+c.H)*h))
	r := image.Rect(x0, y0, max(x1, x0+1), max(y1, y0+1)).Intersect(b)
	if r.Empty() {
		return b
	}
	return r
}

// cropImage cuts crop c (relative to img as it is) out of img.
func cropImage(img image.Image, c Crop) image.Image {
	if !c.On() {
		return img
	}
	r := cropRect(img.Bounds(), c)
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}

// cropJPEGFile cuts crop c out of the JPEG at p (made by the helper or
// ffmpeg, turned like the photo is shown already).
func cropJPEGFile(p string, c Crop) error {
	img, err := decodeFile(p)
	if err != nil {
		return err
	}
	return writeJPEG(p, cropImage(img, c), 90)
}

// cropNow is the crop of an item as it is now.
func (l *Library) cropNow(it *Item) Crop {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return it.Crop
}

// cropFor is the crop of an item for a convert request (nil: none).
func cropFor(it *Item) *Crop {
	if it.Kind != Photo || !it.Crop.On() {
		return nil
	}
	c := it.Crop
	return &c
}

// --- changing it ------------------------------------------------------------------

// SetCrop shows only crop c of a photo (zero: all of it again). The file
// stays as it is; the crop is kept with the edits and written into the
// file's XMP (Camera Raw crop tags). With rec the change goes into the
// history.
func (l *Library) SetCrop(id string, c Crop, by string, rec *Change) (EditResult, error) {
	var res EditResult
	c, err := normCrop(c)
	if err != nil {
		return res, err
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	it := l.Get(id)
	if it == nil {
		return res, errors.New("unbekanntes Foto")
	}
	if it.Kind != Photo {
		return res, errors.New("Videos lassen sich nicht zuschneiden")
	}
	l.mu.RLock()
	old := it.Crop
	l.mu.RUnlock()
	if old == c {
		return res, nil
	}
	l.editMu.Lock()
	key := l.favKey(it)
	o := l.edits[key]
	if o == nil {
		o = &Override{}
		l.edits[key] = o
	}
	cc := c // zero: taken away on purpose (a crop in the file's XMP is not taken over again)
	o.Crop = &cc
	o.At, o.By = nowUnix(), by
	l.editMu.Unlock()
	oldKey := it.key
	l.mu.Lock()
	l.applyOverride(it) // sets Crop and the aspect
	// new slices: a grouping running reads the old ones without the lock
	faces := slices.Clone(it.Faces)
	for i := range faces {
		faces[i] = recutFace(faces[i], old, c)
	}
	extra := slices.Clone(it.Extra)
	for i := range extra {
		extra[i] = recutFace(extra[i], old, c)
	}
	it.Faces, it.Extra = faces, extra
	// more of the photo shown: its faces are looked for again there
	rescan := l.faces != nil && it.FacesDone && !it.FacesOK && widens(old, c)
	if rescan {
		it.FaceRedo = true
	}
	shown := shownOrient(it)
	l.mu.Unlock()
	l.recropKey(it, oldKey)
	if err := l.saveEdits(); err != nil {
		return res, err
	}
	res.Changed = 1
	l.refresh([]*Item{it})
	l.markDirty()
	l.reclusterSoon()
	l.kickXMP()
	if rescan {
		l.media.kick()
	}
	// the description and the text were of the picture before: made again
	// (kept until then only when the job is off)
	if l.aiJob.client != nil {
		l.Redescribe([]string{id})
	}
	if l.OCRApplies(it) {
		l.Rerecognize([]string{id})
	}
	// and the picture check (documents, the way it is turned)
	l.clean.mu.Lock()
	_, checked := l.clean.check[l.favKey(it)]
	delete(l.clean.check, l.favKey(it))
	l.clean.mu.Unlock()
	if checked {
		l.markCleanDirty(false)
		l.checkJob.kick()
	}
	if rec != nil {
		ch := *rec
		ch.Kind, ch.By, ch.Items, ch.Names = ChCrop, by, []string{id}, l.Names([]string{id})
		ch.Info = map[string]any{"crop": c.On()}
		l.Record(ch, cropUndo{Crop: old, Shown: shown})
	}
	return res, nil
}

// cropUndo is what undoing a crop puts back: the crop before, and how the
// photo was turned then (shownOrient), so a rotation since turns it along.
type cropUndo struct {
	Crop  Crop `json:"crop"`
	Shown int  `json:"shown,omitempty"`
}

// undoCrop puts the crop of u back on a photo, turned like it is now.
func (l *Library) undoCrop(id string, u cropUndo, by string) (EditResult, error) {
	it := l.Get(id)
	if it == nil {
		return EditResult{}, errors.New("unbekanntes Foto")
	}
	c := u.Crop
	if u.Shown >= 1 && u.Shown <= 8 {
		l.mu.RLock()
		now := shownOrient(it)
		l.mu.RUnlock()
		if orientMR[now][0] == orientMR[u.Shown][0] {
			c = c.turned(orientMR[now][1] - orientMR[u.Shown][1])
		}
	}
	return l.SetCrop(id, c, by, nil)
}

// adoptCrop takes over the crop Schuhkarton wrote into a file (SkCrop:
// left, top, right, bottom of the stored pixels) when the edits know none
// (a new cache, another machine).
func (l *Library) adoptCrop(it *Item, s string) {
	var v [4]float64
	parts := strings.Split(s, ",")
	if len(parts) != 4 || it.Kind != Photo {
		return
	}
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return
		}
		v[i] = f
	}
	l.editMu.Lock()
	key := l.favKey(it)
	o := l.edits[key]
	if o != nil && o.Crop != nil {
		l.editMu.Unlock()
		return
	}
	rot := 0
	if o != nil {
		rot = o.Rot
	}
	b := shownBox(Face{X: float32(v[0]), Y: float32(v[1]), W: float32(v[2] - v[0]), H: float32(v[3] - v[1])}, composeOrient(it.Orient, rot))
	c, err := normCrop(cropOf(b))
	if err != nil || !c.On() {
		l.editMu.Unlock()
		return
	}
	if o == nil {
		o = &Override{At: nowUnix()}
		l.edits[key] = o
	}
	o.Crop = &c
	l.editMu.Unlock()
	if err := l.saveEdits(); err != nil {
		l.logf("edits.json: %v", err)
	}
}

// widens reports whether crop now shows something crop old did not.
func widens(old, now Crop) bool {
	if !old.On() {
		return false
	}
	if !now.On() {
		return true
	}
	const e = 0.002
	return now.X < old.X-e || now.Y < old.Y-e || now.X+now.W > old.X+old.W+e || now.Y+now.H > old.Y+old.H+e
}

// recropKey gives a newly cropped photo its cache key: thumbnails and
// previews are made again, the face crops (the same faces) move along.
func (l *Library) recropKey(it *Item, oldKey string) {
	newKey := l.keyOf(it)
	l.mu.Lock()
	it.key = newKey
	l.mu.Unlock()
	if newKey == oldKey || oldKey == "" {
		return
	}
	l.removeDerivatives(oldKey, 0, Photo)
	move := func(from, to string) {
		if !exists(from) {
			return
		}
		os.MkdirAll(filepath.Dir(to), 0o755)
		if err := os.Rename(from, to); err != nil {
			os.Remove(from)
		}
	}
	for i := range len(it.Faces) {
		move(l.faceFile(oldKey, i), l.faceFile(newKey, i))
	}
	for i := range len(it.Extra) {
		move(l.extraFile(oldKey, i), l.extraFile(newKey, i))
	}
	// duplicates: another picture now, compared again (neither the
	// signature nor the group membership is carried over)
}

// UncroppedJPEG is the photo turned like in the viewer but without its
// crop, at most n pixels on the long edge: what the crop is chosen on.
func (l *Library) UncroppedJPEG(ctx context.Context, it *Item, n int) ([]byte, error) {
	if it.Kind != Photo {
		return nil, errors.New("kein Foto")
	}
	b, err := l.convertJPEG(ctx, it, n, 88, false, true, nil)
	if err == nil {
		return b, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	img, xerr := l.decodeExternalCrop(ctx, it, nil)
	if xerr != nil {
		return nil, fmt.Errorf("%v; %v", err, xerr)
	}
	tmp, err := os.CreateTemp(l.opt.CacheDir, "uncrop-*.jpg")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := writeJPEG(tmp.Name(), resizeFit(img, n, n), 88); err != nil {
		return nil, err
	}
	return os.ReadFile(tmp.Name())
}
