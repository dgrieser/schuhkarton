package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"math"
	"testing"
)

func TestNormCrop(t *testing.T) {
	if c, err := normCrop(Crop{X: -0.1, Y: 0.2, W: 0.6, H: 2}); err != nil || c != (Crop{X: 0, Y: 0.2, W: 0.5, H: 0.8}) {
		t.Errorf("clamped: %+v %v", c, err)
	}
	if c, err := normCrop(Crop{X: 0.001, Y: 0, W: 0.999, H: 1}); err != nil || c.On() {
		t.Errorf("nearly all is no crop: %+v %v", c, err)
	}
	if _, err := normCrop(Crop{X: 0.5, Y: 0.5, W: 0.001, H: 0.3}); err == nil {
		t.Error("too small taken")
	}
	if _, err := normCrop(Crop{X: float32(math.NaN()), W: 0.5, H: 0.5}); err == nil {
		t.Error("NaN taken")
	}
}

func TestRecutFace(t *testing.T) {
	f := Face{X: 0.4, Y: 0.4, W: 0.1, H: 0.1}
	a := Crop{X: 0.25, Y: 0.25, W: 0.5, H: 0.5}
	g := recutFace(f, Crop{}, a)
	if !near(g.X, 0.3) || !near(g.W, 0.2) || g.Cut() {
		t.Errorf("into the crop: %+v", g)
	}
	b := Crop{X: 0.6, Y: 0, W: 0.4, H: 1}
	h := recutFace(g, a, b)
	if !h.Cut() {
		t.Errorf("not cut away: %+v", h)
	}
	back := recutFace(h, b, Crop{})
	if !near(back.X, 0.4) || !near(back.Y, 0.4) || !near(back.W, 0.1) || back.Cut() {
		t.Errorf("back without crop: %+v", back)
	}
}

func TestCropTurnsAlong(t *testing.T) {
	c := Crop{X: 0.1, Y: 0.2, W: 0.3, H: 0.4}
	r := c.turned(90)
	if !near(r.X, 0.4) || !near(r.Y, 0.1) || !near(r.W, 0.4) || !near(r.H, 0.3) {
		t.Errorf("turned: %+v", r)
	}
	if back := r.turned(270); !near(back.X, c.X) || !near(back.Y, c.Y) {
		t.Errorf("turned back: %+v", back)
	}
	if (Crop{}).turned(90).On() {
		t.Error("no crop turned into one")
	}
}

func TestConvertCrop(t *testing.T) {
	dir := t.TempDir()
	src, out := dir+"/a.jpg", dir+"/b.jpg"
	writeTestJPEG(t, src, 400, 200)
	// orientation 6 (shown turned 90°): the left half as shown is the top half stored
	res := convertNow(ConvertRequest{Src: src, Orient: 6, Crop: &Crop{X: 0, Y: 0, W: 0.5, H: 1},
		Outputs: []ConvertOutput{{Path: out, Quality: 80}}})
	if res.Err != "" {
		t.Fatal(res.Err)
	}
	if res.W != 400 || res.H != 100 {
		t.Errorf("stored part %dx%d, want 400x100", res.W, res.H)
	}
	img, err := decodeFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 400 {
		t.Errorf("shown part %v, want 100x400", b)
	}
}

func TestSetCrop(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	it := byRel(l, "a.jpg")
	ctx := context.Background()
	if _, err := l.Ensure(ctx, it, VarSmall); err != nil {
		t.Fatal(err)
	}
	it.Faces = []Face{{X: 0.1, Y: 0.1, W: 0.1, H: 0.1}, {X: 0.8, Y: 0.4, W: 0.1, H: 0.1}}
	oldKey, aspect := it.Key(), it.Aspect
	if _, err := l.SetCrop(it.ID, Crop{X: 0, Y: 0, W: 0.5, H: 1}, "test", &Change{}); err != nil {
		t.Fatal(err)
	}
	it = byRel(l, "a.jpg")
	if !it.Crop.On() || it.Key() == oldKey {
		t.Fatalf("crop=%+v key changed=%v", it.Crop, it.Key() != oldKey)
	}
	if !near(float32(it.Aspect), float32(aspect/2)) {
		t.Errorf("aspect %v, want %v", it.Aspect, aspect/2)
	}
	if !near(it.Faces[0].X, 0.2) || it.Faces[0].Cut() || !it.Faces[1].Cut() {
		t.Errorf("faces: %+v", it.Faces)
	}
	// a rescan keeps it, without cutting the aspect again
	l.finishItem(it)
	if !near(float32(it.Aspect), float32(aspect/2)) {
		t.Errorf("rescan: aspect %v", it.Aspect)
	}
	p, err := l.Ensure(ctx, it, VarSmall)
	if err != nil {
		t.Fatal(err)
	}
	img, err := decodeFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() >= b.Dy() {
		t.Errorf("thumbnail not cut to the left half: %v", b)
	}
	// turning turns the crop along: still the same part of the photo
	if _, err := l.Rotate([]string{it.ID}, 90, "test"); err != nil {
		t.Fatal(err)
	}
	if c := it.Crop; !near(c.X, 0) || !near(c.Y, 0) || !near(c.W, 1) || !near(c.H, 0.5) {
		t.Errorf("turned crop: %+v", c)
	}
	if !near(float32(it.Aspect), float32(2/aspect)) {
		t.Errorf("turned aspect %v, want %v", it.Aspect, 2/aspect)
	}
	if _, err := l.Rotate([]string{it.ID}, 270, "test"); err != nil {
		t.Fatal(err)
	}
	b, err := l.UncroppedJPEG(ctx, it, 100)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 40 || cfg.Height != 30 {
		t.Errorf("uncropped: %+v %v", cfg, err)
	}
	// undone through the history: all of it again
	var id string
	for _, c := range l.hist.list {
		if c.Kind == ChCrop {
			id = c.ID
		}
	}
	if id == "" {
		t.Fatal("not in the history")
	}
	if _, err := l.UndoChange(id, "test"); err != nil {
		t.Fatal(err)
	}
	if it = byRel(l, "a.jpg"); it.Crop.On() || it.Key() != oldKey || !near(float32(it.Aspect), float32(aspect)) {
		t.Errorf("undo: crop=%+v aspect=%v", it.Crop, it.Aspect)
	}
	if !near(it.Faces[1].X, 0.8) || it.Faces[1].Cut() {
		t.Errorf("faces after undo: %+v", it.Faces)
	}
}

func TestXMPCropArgs(t *testing.T) {
	p := xmpPlan{Crop: &[4]float64{0.1, 0.2, 0.9, 0.8}}
	args := xmpArgs(&p, p.sig(), map[string]any{}, false)
	if !hasArg(args, "-XMP-crs:CropLeft=0.1") || !hasArg(args, "-XMP-crs:HasCrop=True") || !hasArg(args, "-XMP-schuhkarton:SkCrop=0.1,0.2,0.9,0.8") {
		t.Errorf("crop not written: %v", args)
	}
	// gone again: removed only when Schuhkarton wrote it
	none := xmpPlan{}
	if args := xmpArgs(&none, "", map[string]any{"SkCrop": "0.1,0.2,0.9,0.8"}, false); !hasArg(args, "-XMP-crs:CropLeft=") {
		t.Errorf("crop not removed: %v", args)
	}
	if args := xmpArgs(&none, "", map[string]any{}, false); hasArg(args, "-XMP-crs:CropLeft=") {
		t.Errorf("someone else's crop removed: %v", args)
	}
	b, _ := json.Marshal(xmpPlan{})
	if string(b) != `{"Regions":null}` {
		t.Errorf("an empty plan changed its signature: %s", b)
	}
}

func hasArg(args []string, a string) bool {
	for _, x := range args {
		if x == a {
			return true
		}
	}
	return false
}

func TestUndoCropAfterRotate(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	it := byRel(l, "a.jpg")
	a := Crop{X: 0, Y: 0, W: 0.5, H: 1}
	if _, err := l.SetCrop(it.ID, a, "test", &Change{}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetCrop(it.ID, Crop{X: 0.5, Y: 0.5, W: 0.5, H: 0.5}, "test", &Change{}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Rotate([]string{it.ID}, 90, "test"); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, c := range l.hist.list {
		if c.Kind == ChCrop {
			id = c.ID // the newest
		}
	}
	if _, err := l.UndoChange(id, "test"); err != nil {
		t.Fatal(err)
	}
	want := a.turned(90)
	if c := byRel(l, "a.jpg").Crop; !near(c.X, want.X) || !near(c.Y, want.Y) || !near(c.W, want.W) || !near(c.H, want.H) {
		t.Errorf("undo after a turn: %+v, want %+v", c, want)
	}
}

func TestWidens(t *testing.T) {
	a := Crop{X: 0.2, Y: 0.2, W: 0.5, H: 0.5}
	if widens(Crop{}, a) || !widens(a, Crop{}) || widens(a, Crop{X: 0.3, Y: 0.3, W: 0.2, H: 0.2}) || !widens(a, Crop{X: 0.1, Y: 0.2, W: 0.5, H: 0.5}) {
		t.Error("widens")
	}
}

func TestAdoptCrop(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg")
	it := byRel(l, "a.jpg")
	l.adoptCrop(it, "0.25,0,0.75,1")
	if o := l.override(it); o == nil || o.Crop == nil || !near(o.Crop.X, 0.25) || !near(o.Crop.W, 0.5) {
		t.Fatalf("not taken over: %+v", o)
	}
	// taken away on purpose: the file's crop does not come back
	b := byRel(l, "b.jpg")
	if _, err := l.SetCrop(b.ID, Crop{X: 0, Y: 0, W: 0.5, H: 0.5}, "test", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetCrop(b.ID, Crop{}, "test", nil); err != nil {
		t.Fatal(err)
	}
	l.adoptCrop(b, "0,0,0.5,0.5")
	if o := l.override(b); o == nil || o.Crop == nil || o.Crop.On() {
		t.Errorf("removed crop came back: %+v", o.Crop)
	}
}
