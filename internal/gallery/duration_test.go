//go:build unix

package gallery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseFFDuration(t *testing.T) {
	for out, want := range map[string]float64{
		"Input #0, mpeg, from 'MOV00052.MPG':\n  Duration: 00:00:08.04, start: 0.500000, bitrate: 112 kb/s\n": 8.04,
		"  Duration: 01:02:03.50, start: 0.0\n": 3723.5,
		"  Duration: N/A, start: 0.0\n":         0,
		"no such file\n":                        0,
	} {
		if got := parseFFDuration(out); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

// A video exiftool gave no length gets ffmpeg's, once: a file ffmpeg knows
// none for is not asked again, one ffmpeg could not open is.
func TestProbeDurations(t *testing.T) {
	dir := t.TempDir()
	ff := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ff, []byte(`#!/bin/sh
for arg do last="$arg"; done
echo "$last" >> "$(dirname "$0")/calls"
case "$last" in
*a.mpg) echo "Input #0, mpeg, from '$last':" >&2; echo "  Duration: 00:00:12.50, start: 0.5" >&2 ;;
*b.mpg) echo "Input #0, mpeg, from '$last':" >&2; echo "  Duration: N/A" >&2 ;;
*d.mpg) echo "$last: No such file or directory" >&2 ;;
esac
echo "At least one output file must be specified" >&2
exit 1
`), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.mpg", "b.mpg", "c.mp4", "d.mpg"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l := &Library{opt: Options{CacheDir: dir, Roots: []Root{{Name: "B", Path: dir}}, FFmpeg: ff}}
	l.media = newMediaGen(l)
	a := &Item{RootName: "B", Rel: "a.mpg", Kind: Video}
	b := &Item{RootName: "B", Rel: "b.mpg", Kind: Video}
	c := &Item{RootName: "B", Rel: "c.mp4", Kind: Video, Duration: 3} // exiftool knew it
	d := &Item{RootName: "B", Rel: "d.mpg", Kind: Video}              // the share is offline
	l.probeDurations(t.Context(), []*Item{a, b, c, d})
	if a.Duration != 12.5 || !a.DurProbed || b.Duration != 0 || !b.DurProbed || c.DurProbed || d.DurProbed {
		t.Fatalf("a %v %v, b %v %v, c %v, d %v", a.Duration, a.DurProbed, b.Duration, b.DurProbed, c.DurProbed, d.DurProbed)
	}
	l.probeDurations(t.Context(), []*Item{a, b, c, d})
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	p := func(n string) string { return filepath.Join(dir, n) + "\n" }
	if string(calls) != p("a.mpg")+p("b.mpg")+p("d.mpg")+p("d.mpg") {
		t.Fatalf("ffmpeg asked for: %q", calls)
	}
}
