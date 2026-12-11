package gallery

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A file deleted while a scan runs stays deleted: the scan, which read the
// folder before, does not bring it back without its file. One restored
// meanwhile stays.
func TestScanKeepsChangesMadeMeanwhile(t *testing.T) {
	l, _ := testLib(t, "x/a.mov", "x/b.jpg", "x/c.jpg")
	a, c := byRel(l, "x/a.mov"), byRel(l, "x/c.jpg")
	before := append([]*Item(nil), l.Items()...) // what the scan read

	// a scan starts …
	l.mu.Lock()
	l.scanDiff = newItemDiff()
	l.mu.Unlock()
	// … meanwhile a is deleted, c deleted and restored
	if _, err := l.Trash([]string{a.ID}, "admin"); err != nil {
		t.Fatal(err)
	}
	tr, err := l.Trash([]string{c.ID}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Restore(tr.Entries); err != nil {
		t.Fatal(err)
	}
	// … and ends with its list
	l.listMu.Lock()
	l.setItemsAs(before, true)
	l.listMu.Unlock()

	if l.Get(a.ID) != nil {
		t.Error("the deleted video came back")
	}
	if l.Get(c.ID) == nil {
		t.Error("the restored photo is missing")
	}
	if l.Get(byRel(l, "x/b.jpg").ID) == nil {
		t.Error("b is missing")
	}
	if l.scanDiff != nil {
		t.Error("still recording after the scan")
	}
	if len(l.Items()) != 2 {
		t.Errorf("%d items, want 2: %v", len(l.Items()), relsOf(l))
	}
}

func TestItemDiffApply(t *testing.T) {
	a, b, c := &Item{ID: "a", Rel: "a", Taken: 3}, &Item{ID: "b", Rel: "b", Taken: 2}, &Item{ID: "c", Rel: "c", Taken: 1}
	b2 := &Item{ID: "b", Rel: "b", Taken: 2}
	d := newItemDiff()
	old := map[string]*Item{"a": a, "b": b}
	// b replaced by b2, c added, then a removed
	d.record(old, []*Item{a, b2, c}, map[string]*Item{"a": a, "b": b2, "c": c})
	d.record(map[string]*Item{"a": a, "b": b2, "c": c}, []*Item{b2, c}, map[string]*Item{"b": b2, "c": c})
	scan := []*Item{a, b}
	m := map[string]*Item{"a": a, "b": b}
	got, changed := d.apply(scan, m)
	if !changed || len(got) != 2 || got[0] != b2 || got[1] != c || m["a"] != nil || m["c"] != c {
		t.Fatalf("got %v changed %v", got, changed)
	}
}

// A video gone from its folder (put in the trash, moved) gets no sidecar
// of its own next to nothing.
func TestXMPNoSidecarForMissingVideo(t *testing.T) {
	et := FindExifTool("")
	if et == "" {
		t.Skip("exiftool not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.avi"), []byte("RIFF....AVI "), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := Open(Options{Roots: []Root{{Name: "B", Path: root}}, CacheDir: t.TempDir(), Workers: 1, ExifTool: et, WriteMetadata: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := l.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	b := byRel(l, "b.avi")
	l.setAI(b, &AIInfo{De: "Ein Film.", En: "A film.", Model: "vision-1", At: 1700000002})
	os.Remove(filepath.Join(root, "b.avi"))
	if err := l.writeXMPOne(ctx, b); err != nil {
		t.Fatal(err)
	}
	l.closeXMPTools()
	if exists(filepath.Join(root, "b.avi.xmp")) {
		t.Error("sidecar written for a missing video")
	}
}

// A Live Photo's picture restored while the scan finds its video: paired.
func TestItemDiffPairsLive(t *testing.T) {
	photo := &Item{ID: "p", Rel: "x/IMG_1.HEIC", Kind: Photo, Taken: 2}
	video := &Item{ID: "v", Rel: "x/IMG_1.MOV", Kind: Video, Duration: 2, Taken: 2}
	d := newItemDiff()
	d.record(map[string]*Item{}, []*Item{photo}, map[string]*Item{"p": photo})
	scan := []*Item{video}
	m := map[string]*Item{"v": video}
	got, changed := d.apply(scan, m)
	if !changed || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	pairLive(got)
	if photo.LiveVideo != "v" || video.LivePhoto != "p" {
		t.Errorf("not paired: %q %q", photo.LiveVideo, video.LivePhoto)
	}
}

// An item moved twice during a scan (id B, then C) ends up once, as C.
func TestItemDiffMovedTwice(t *testing.T) {
	a := &Item{ID: "a", Rel: "a", Taken: 2}
	it := &Item{ID: "b", Rel: "b", Taken: 1}
	d := newItemDiff()
	d.record(map[string]*Item{"a": a}, []*Item{it}, map[string]*Item{"b": it}) // a moved to b
	it.ID, it.Rel = "c", "c"                                                   // moved again, not yet published
	scan := []*Item{a}
	m := map[string]*Item{"a": a}
	got, _ := d.apply(scan, m)
	if len(got) != 1 || got[0] != it || m["c"] != it || m["b"] != nil || m["a"] != nil || len(m) != 1 {
		t.Fatalf("got %v, m %v", got, m)
	}
}
