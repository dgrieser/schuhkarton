package gallery

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ffmpeg's thumbnails match the child's: size, crop and orientation.
func TestFFmpegThumbsMatchConvert(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "p.jpg")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, testYCbCr(1203, 801, image.YCbCrSubsampleRatio420), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	l := &Library{media: &mediaGen{ffmpeg: ff}}
	// the second crop starts and ends on odd pixels (no chroma boundary)
	for _, crop := range []*Crop{nil, {X: 0.1, Y: 0.2, W: 0.5, H: 0.6}, {X: 0.3001, Y: 0.1011, W: 0.0035, H: 0.1011}} {
		for o := 1; o <= 8; o++ {
			req := func(tag string) ConvertRequest {
				return ConvertRequest{Src: src, Orient: o, Crop: crop, Outputs: []ConvertOutput{
					{Path: filepath.Join(dir, tag+"-l.jpg"), Long: 600, Quality: 90},
					{Path: filepath.Join(dir, tag+"-s.jpg"), Short: 120, MaxLong: 360, Quality: 90, FromPrev: true},
				}}
			}
			got, err := l.ffmpegThumbs(context.Background(), req("ff"), false)
			if err != nil {
				t.Fatalf("crop %v o=%d: %v", crop, o, err)
			}
			want := convertNow(req("go"))
			if got.W != want.W || got.H != want.H {
				t.Errorf("crop %v o=%d: size %dx%d, want %dx%d", crop, o, got.W, got.H, want.W, want.H)
			}
			for _, k := range []string{"-l.jpg", "-s.jpg"} {
				a, b := readJPEG(t, filepath.Join(dir, "ff"+k)), readJPEG(t, filepath.Join(dir, "go"+k))
				if p := psnr(t, a, b); p < 30 {
					t.Errorf("crop %v o=%d %s: PSNR %.1f", crop, o, k, p)
				}
			}
		}
	}
}

// A CMYK JPEG (ffmpeg reads them wrong) is left to the child.
func TestFFmpegThumbsLeavesCMYK(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	src := filepath.Join("testdata", "cmyk.jpg")
	if _, err := os.Stat(src); err != nil {
		t.Skip("no CMYK sample")
	}
	l := &Library{media: &mediaGen{ffmpeg: ff}}
	_, err = l.ffmpegThumbs(context.Background(), ConvertRequest{Src: src, Outputs: []ConvertOutput{{Path: filepath.Join(t.TempDir(), "o.jpg"), Long: 20, Quality: 80}}}, false)
	if err != errNoFFThumbs {
		t.Errorf("CMYK: %v, want it left to the child", err)
	}
}

// A cut-off JPEG: ffmpeg complains, so the photo goes to the child (which
// refuses it) instead of getting a half grey thumbnail.
func TestFFmpegThumbsRefusesDamaged(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "cut.jpg")
	f, _ := os.Create(src)
	jpeg.Encode(f, testYCbCr(400, 300, image.YCbCrSubsampleRatio420), &jpeg.Options{Quality: 90})
	f.Close()
	b, _ := os.ReadFile(src)
	os.WriteFile(src, b[:len(b)/2], 0o644)
	out := filepath.Join(dir, "o.jpg")
	l := &Library{media: &mediaGen{ffmpeg: ff}}
	if _, err := l.ffmpegThumbs(context.Background(), ConvertRequest{Src: src, Outputs: []ConvertOutput{{Path: out, Long: 200, Quality: 80}}}, false); err == nil {
		t.Fatal("no error for a cut-off JPEG")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("output left behind")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func readJPEG(t *testing.T, p string) image.Image {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}
