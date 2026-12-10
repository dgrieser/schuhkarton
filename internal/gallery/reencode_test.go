//go:build unix

package gallery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// An imported Motion JPEG video becomes an MP4 that keeps what the item had;
// a video in another format stays as it is.
func TestReencodeImported(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	et := FindExifTool("")
	if err != nil || et == "" {
		t.Skip("no ffmpeg or exiftool")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "2017/05 Mai Lübbecke")
	os.MkdirAll(dir, 0o755)
	mk := func(name, codec string, more ...string) {
		args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25", "-f", "lavfi", "-i", "sine"}
		args = append(append(args, more...), "-t", "3", "-c:v", codec, "-q:v", "2", "-c:a", "pcm_s16le", filepath.Join(dir, name))
		out, err := exec.Command(ff, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}
	mk("VID_20170512_184615.AVI", "mjpeg")
	mk("other.avi", "mpeg4")
	mk("two.avi", "mjpeg", "-map", "0:v", "-map", "1:a", "-map", "1:a") // two audio tracks: the MP4 would lose one
	mk("cam.mov", "mjpeg")                                              // a camera's MOV: its tags go along
	if out, err := exifToolCmd(et, "-q", "-overwrite_original", "-api", "QuickTimeUTC=1", "-Keys:Make=Canon", "-Keys:Model=PowerShot A95",
		"-Keys:GPSCoordinates=52.3, 8.6", "-QuickTime:CreateDate=2017:05:12 18:00:00", filepath.Join(dir, "cam.mov")).CombinedOutput(); err != nil {
		t.Fatalf("exiftool: %v %s", err, out)
	}
	old := time.Date(2017, 5, 12, 18, 46, 15, 0, time.Local)
	os.Chtimes(filepath.Join(dir, "VID_20170512_184615.AVI"), old, old)
	os.WriteFile(filepath.Join(dir, "VID_20170512_184615.AVI.xmp"), []byte("x"), 0o644)
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, FFmpeg: ff, ExifTool: et,
		Import: ImportOptions{Reencode: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	it, other, two := byRel(l, "2017/05 Mai Lübbecke/VID_20170512_184615.AVI"), byRel(l, "2017/05 Mai Lübbecke/other.avi"), byRel(l, "2017/05 Mai Lübbecke/two.avi")
	if it == nil || other == nil || two == nil {
		t.Fatalf("items: %v", relsOf(l))
	}
	cam := byRel(l, "2017/05 Mai Lübbecke/cam.mov")
	if cam == nil || cam.Model != "PowerShot A95" || !cam.GPS || cam.MetaTaken == 0 {
		t.Fatalf("camera MOV: %+v", cam)
	}
	it.Imported, other.Imported, two.Imported, cam.Imported = true, true, true, true
	oldID, oldSize := it.ID, it.Size
	if err := l.SetFav("anna", []string{it.ID}, true); err != nil {
		t.Fatal(err)
	}
	desc := "Hallo"
	l.EditItems([]string{it.ID}, Edit{Desc: &desc})
	if st := l.reencodeInfo(); st == nil || st.Todo != 4 {
		t.Fatalf("status before: %+v", st)
	}

	l.reencodeAll(context.Background())

	mp4 := byRel(l, "2017/05 Mai Lübbecke/VID_20170512_184615.MP4")
	if mp4 == nil || l.Get(oldID) != nil {
		t.Fatalf("not replaced; items: %v", relsOf(l))
	}
	if exists(filepath.Join(dir, "VID_20170512_184615.AVI")) || !exists(filepath.Join(dir, "VID_20170512_184615.MP4.xmp")) {
		t.Error("old file left, or its sidecar not along")
	}
	st, err := os.Stat(filepath.Join(dir, "VID_20170512_184615.MP4"))
	if err != nil || !st.ModTime().Equal(old) || st.Size() >= oldSize || mp4.Size != st.Size() {
		t.Errorf("mp4: %v %v, %d of %d bytes", err, st.ModTime(), st.Size(), oldSize)
	}
	if !l.IsFav("anna", mp4) || mp4.Desc != "Hallo" || !mp4.Imported || mp4.Reenc != reencDone || mp4.Codec != "avc1" || mp4.Duration < 2.9 {
		t.Errorf("item: fav %v desc %q imported %v reenc %d codec %q dur %v", l.IsFav("anna", mp4), mp4.Desc, mp4.Imported, mp4.Reenc, mp4.Codec, mp4.Duration)
	}
	for _, o := range []*Item{other, two} {
		if n := byRel(l, o.Rel); n == nil || n.Reenc != reencDone || !exists(l.Path(n)) {
			t.Errorf("%s: %+v", o.Rel, n)
		}
	}
	if l.scanning.Load() {
		t.Error("scans still kept out")
	}
	camMP4 := byRel(l, "2017/05 Mai Lübbecke/cam.mp4")
	if camMP4 == nil {
		t.Fatalf("camera MOV not replaced: %v", relsOf(l))
	}
	e, _ := startExifTool(et, "")
	res, _ := e.read([]string{l.Path(camMP4)})
	e.close()
	var back Item
	back.Kind = Video
	applyMeta(&back, res[l.Path(camMP4)])
	if back.Model != "PowerShot A95" || !back.GPS || back.MetaTaken != cam.MetaTaken {
		t.Errorf("tags of the camera MOV lost: model %q gps %v taken %d (was %d)", back.Model, back.GPS, back.MetaTaken, cam.MetaTaken)
	}
	if st := l.reencodeInfo(); st.Todo != 0 || st.Done != 2 || st.Saved <= 0 {
		t.Errorf("status after: %+v", st)
	}
	// a scan keeps the new file as it is
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := byRel(l, "2017/05 Mai Lübbecke/VID_20170512_184615.MP4"); again == nil || again.Desc != "Hallo" || again.Reenc != reencDone {
		t.Errorf("after a scan: %+v", again)
	}
}

func TestReencodable(t *testing.T) {
	for head, want := range map[string]bool{
		"  Stream #0:0: Video: mjpeg (Baseline) (MJPG / 0x47504A4D), yuvj420p(pc, bt470bg/unknown/unknown), 1280x720, 30 fps\n  Stream #0:1: Audio: pcm_s16le, 8000 Hz, mono\n": true,
		"  Stream #0:0: Video: dvvideo (dvsd / 0x64737664), yuv420p(bottom first), 720x576 [SAR 16:15 DAR 4:3], 25 fps\n":                                                       false, // interlaced
		"  Stream #0:0: Video: h264 (High), yuv420p, 1920x1080, 30 fps\n":                                                                                                       false,
		"  Stream #0:0: Video: mjpeg, yuvj420p, 640x480\n  Stream #0:1: Video: mjpeg, yuvj420p, 640x480\n":                                                                      false, // two videos
		"  Stream #0:0: Video: mjpeg, yuvj420p, 640x480\n  Stream #0:1: Data: none\n":                                                                                           false,
	} {
		if got := reencodable(head); got != want {
			t.Errorf("%q: %v, want %v", head, got, want)
		}
	}
}

func TestReplaceStem(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"clip.AVI", "clip.AVI.xmp", "clip.xmp", "clip.MP4.xmp"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	// clip.MP4.xmp is taken: the MP4 and its sidecars go to "clip (2)"
	if got := replaceStem(dir, "clip.AVI", "clip", ".MP4", []string{"clip.AVI.xmp", "clip.xmp"}); got != "clip (2)" {
		t.Errorf("taken sidecar name: %q", got)
	}
	os.Remove(filepath.Join(dir, "clip.MP4.xmp"))
	// clip.xmp is the file's own: it stays where it is
	if got := replaceStem(dir, "clip.AVI", "clip", ".MP4", []string{"clip.AVI.xmp", "clip.xmp"}); got != "clip" {
		t.Errorf("own sidecar: %q", got)
	}
}

// A file gone or changed while it was encoded is not marked as failed: it
// is looked at again next round.
func TestFailReencOnlyWhenUnchanged(t *testing.T) {
	l, root := testLib(t, "a.jpg")
	it := byRel(l, "a.jpg")
	p := filepath.Join(root, "a.jpg")
	os.Remove(p)
	l.failReenc(it, it.Rel, p, it.Size, it.MTime)
	if it.Reenc != reencTodo || l.reencJob.fail.Load() != 0 {
		t.Fatalf("gone file marked: %d", it.Reenc)
	}
	writeTestJPEG(t, p, 40, 30)
	st, _ := os.Stat(p)
	l.failReenc(it, it.Rel, p, st.Size(), st.ModTime().Unix())
	if it.Reenc != reencFailed || l.reencJob.fail.Load() != 1 {
		t.Fatalf("unchanged file not marked: %d", it.Reenc)
	}
}

// Only a Motion JPEG (or similar) import still waiting for the re-encoding
// skips the playable copy; DivX and Xvid AVIs get one.
func TestReencodeComing(t *testing.T) {
	l := &Library{opt: Options{ExifTool: "exiftool"}}
	l.opt.Import.Reencode = true
	mjpg := &Item{ID: "m", Rel: "a.avi", Kind: Video, Imported: true, Codec: "mjpg"}
	for _, c := range []struct {
		it   *Item
		want bool
	}{
		{mjpg, true},
		{&Item{Rel: "b.avi", Kind: Video, Imported: true, Codec: "divx"}, false},
		{&Item{Rel: "c.avi", Kind: Video, Imported: true, Codec: "xvid"}, false},
		{&Item{Rel: "d.avi", Kind: Video, Codec: "mjpg"}, false}, // not imported
		{&Item{Rel: "e.avi", Kind: Video, Imported: true, Codec: "mjpg", Reenc: reencDone}, false},
	} {
		if got := l.reencodeComing(c.it); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.it.Rel, c.it.Codec, got, c.want)
		}
	}
	l.reencJob.twins.Store(mjpg.ID, true) // left as it is: an equal copy exists
	if l.reencodeComing(mjpg) {
		t.Error("an import with an equal copy waits for the re-encoding")
	}
	l.reencJob.twins.Delete(mjpg.ID)
	l.opt.ExifTool = "" // the re-encoding does not run
	if l.reencodeComing(mjpg) {
		t.Error("without exiftool: still waits for the re-encoding")
	}
}
