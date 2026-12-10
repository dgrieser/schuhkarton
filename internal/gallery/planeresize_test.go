package gallery

import (
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"
)

func testYCbCr(w, h int, r image.YCbCrSubsampleRatio) *image.YCbCr {
	img := image.NewYCbCr(image.Rect(0, 0, w, h), r)
	rnd := rand.New(rand.NewSource(int64(w*h) + int64(r)))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := 128 + 90*math.Sin(float64(x)/31)*math.Cos(float64(y)/19)
			img.Y[img.YOffset(x, y)] = uint8(int(v) + rnd.Intn(7) - 3)
			c := img.COffset(x, y)
			img.Cb[c] = uint8(80 + x*90/w)
			img.Cr[c] = uint8(170 - y*80/h)
		}
	}
	return img
}

// psnr compares two pictures of the same size in RGB.
func psnr(t *testing.T, a, b image.Image) float64 {
	t.Helper()
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		t.Fatalf("sizes %v and %v", ab, bb)
	}
	var se float64
	for y := 0; y < ab.Dy(); y++ {
		for x := 0; x < ab.Dx(); x++ {
			p := color.RGBAModel.Convert(a.At(ab.Min.X+x, ab.Min.Y+y)).(color.RGBA)
			q := color.RGBAModel.Convert(b.At(bb.Min.X+x, bb.Min.Y+y)).(color.RGBA)
			for _, d := range []float64{float64(p.R) - float64(q.R), float64(p.G) - float64(q.G), float64(p.B) - float64(q.B)} {
				se += d * d
			}
		}
	}
	if se == 0 {
		return 99
	}
	return 10 * math.Log10(255*255/(se/float64(3*ab.Dx()*ab.Dy())))
}

// The planes give the same picture as averaging in RGB, for every
// subsampling, odd sizes, a cut-out part and a chroma plane that has to grow.
func TestShrinkImageMatchesAreaResize(t *testing.T) {
	for _, c := range []struct {
		sw, sh, w, h int
		r            image.YCbCrSubsampleRatio
		crop         image.Rectangle
	}{
		{1200, 900, 400, 300, image.YCbCrSubsampleRatio420, image.Rectangle{}},
		{1201, 899, 577, 431, image.YCbCrSubsampleRatio420, image.Rectangle{}},
		{1200, 900, 1000, 750, image.YCbCrSubsampleRatio420, image.Rectangle{}}, // chroma grows
		{1200, 900, 360, 270, image.YCbCrSubsampleRatio422, image.Rectangle{}},
		{1200, 900, 360, 270, image.YCbCrSubsampleRatio444, image.Rectangle{}},
		{1200, 900, 360, 270, image.YCbCrSubsampleRatio440, image.Rectangle{}},
		{1200, 900, 360, 270, image.YCbCrSubsampleRatio411, image.Rectangle{}},
		{1200, 900, 360, 270, image.YCbCrSubsampleRatio410, image.Rectangle{}},
		{1200, 900, 200, 150, image.YCbCrSubsampleRatio420, image.Rect(301, 177, 901, 627)},
		{7, 5, 3, 2, image.YCbCrSubsampleRatio420, image.Rectangle{}},
	} {
		var src image.Image = testYCbCr(c.sw, c.sh, c.r)
		if !c.crop.Empty() {
			src = src.(*image.YCbCr).SubImage(c.crop)
		}
		got := shrinkImage(src, c.w, c.h)
		if _, ok := got.(*image.YCbCr); !ok {
			t.Fatalf("%v: %T, want the plane path", c, got)
		}
		ref := areaResize(src, c.w, c.h)
		if p := psnr(t, got, ref); p < 38 {
			t.Errorf("%v: PSNR against areaResize %.1f dB", c, p)
		}
	}
}

// A part cut out down to the bottom edge keeps its colours: its chroma
// planes end with a row shorter than the stride.
func TestShrinkImageBottomCrop(t *testing.T) {
	src := image.NewYCbCr(image.Rect(0, 0, 8, 4), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = 128
	}
	for i := range src.Cb {
		src.Cb[i], src.Cr[i] = 128, 128
	}
	part := src.SubImage(image.Rect(2, 2, 8, 4)).(*image.YCbCr)
	got := shrinkImage(part, 3, 1).(*image.YCbCr)
	for i := range got.Cb {
		if got.Cb[i] != 128 || got.Cr[i] != 128 {
			t.Fatalf("chroma %v %v, want 128", got.Cb, got.Cr)
		}
	}
}

func TestShrinkImageGrayAndOthers(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 300, 200))
	for y := range 200 {
		for x := range 300 {
			g.Pix[y*300+x] = uint8(128 + 100*math.Sin(float64(x)/9)*math.Cos(float64(y)/7))
		}
	}
	got := shrinkImage(g, 100, 67)
	if _, ok := got.(*image.Gray); !ok {
		t.Fatalf("gray: %T", got)
	}
	if p := psnr(t, got, areaResize(g, 100, 67)); p < 38 {
		t.Errorf("gray: PSNR %.1f dB", p)
	}
	// growing and other models go to areaResize
	if _, ok := shrinkImage(g, 600, 400).(*image.RGBA); !ok {
		t.Error("growing: not areaResize")
	}
	if _, ok := shrinkImage(image.NewNRGBA(image.Rect(0, 0, 10, 10)), 5, 5).(*image.RGBA); !ok {
		t.Error("NRGBA: not areaResize")
	}
}

// Turning the planes gives the same picture as turning RGBA.
func TestOrientPlanes(t *testing.T) {
	y := shrinkImage(testYCbCr(90, 60, image.YCbCrSubsampleRatio420), 45, 31)
	g := image.NewGray(image.Rect(0, 0, 45, 31))
	for i := range g.Pix {
		g.Pix[i] = uint8(i)
	}
	for _, src := range []image.Image{y, g} {
		rgba := image.NewRGBA(src.Bounds())
		for py := range 31 {
			for px := range 45 {
				rgba.Set(px, py, src.At(px, py))
			}
		}
		for o := 2; o <= 8; o++ {
			got, want := orient(src, o), orient(rgba, o)
			if got.ColorModel() == rgba.ColorModel() {
				t.Errorf("%T o=%d: became RGBA", src, o)
			}
			if p := psnr(t, got, want); p < 99 {
				t.Errorf("%T o=%d: differs (PSNR %.1f)", src, o, p)
			}
		}
	}
}
