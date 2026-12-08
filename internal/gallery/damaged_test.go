package gallery

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func box(typ string, size uint32, body int) []byte {
	b := make([]byte, 8+body)
	binary.BigEndian.PutUint32(b, size)
	copy(b[4:], typ)
	return b
}

func TestBoxDamage(t *testing.T) {
	cat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"whole":          {cat(box("ftyp", 16, 8), box("mdat", 24, 16), box("moov", 16, 8)), ""},
		"cut off":        {cat(box("ftyp", 16, 8), box("wide", 8, 0), box("mdat", 4000, 16)), DamageTruncated},
		"no index":       {cat(box("ftyp", 16, 8), box("mdat", 24, 16)), DamageNoIndex},
		"index first":    {cat(box("ftyp", 16, 8), box("moov", 16, 8), box("mdat", 4000, 16)), ""},
		"not an mp4":     {[]byte("RIFF....AVI LIST"), ""},
		"quicktime cut":  {cat(box("wide", 8, 0), box("mdat", 4000, 16)), DamageTruncated},
		"quicktime ok":   {cat(box("wide", 8, 0), box("mdat", 24, 16), box("moov", 16, 8)), ""},
		"index cut":      {cat(box("ftyp", 16, 8), box("mdat", 24, 16), box("moov", 900, 8)), DamageTruncated},
		"to the end (0)": {cat(box("ftyp", 16, 8), box("mdat", 0, 16)), DamageNoIndex},
	} {
		if got := boxDamage(bytes.NewReader(c.data), int64(len(c.data))); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// TestDamagedVideo: a recording cut off before its index was written is
// found when the library is read, and not asked for again.
func TestDamagedVideo(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	root := t.TempDir()
	whole := filepath.Join(t.TempDir(), "whole.mov")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x240:r=25:d=4", "-c:v", "mpeg4", whole).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	data, _ := os.ReadFile(whole)
	// the index at the end goes, and a part of the data with it
	i := bytes.LastIndex(data, []byte("moov"))
	if i < 4 {
		t.Fatal("no moov in the test video")
	}
	os.WriteFile(filepath.Join(root, "cut.mov"), data[:i-4-200], 0o644)
	os.WriteFile(filepath.Join(root, "ok.mov"), data, 0o644)
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, FFmpeg: ff})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	if err := l.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	cut, ok := byRel(l, "cut.mov"), byRel(l, "ok.mov")
	if cut == nil || cut.Damaged != DamageTruncated || !cut.DurProbed {
		t.Fatalf("cut: %+v", cut)
	}
	if ok == nil || ok.Damaged != "" {
		t.Fatalf("whole: %+v", ok)
	}
}
