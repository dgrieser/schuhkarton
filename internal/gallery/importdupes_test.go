package gallery

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func copyImportFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// importTrash returns the trash entries the import put there, by Rel.
func importTrash(l *Library) map[string]*TrashEntry {
	out := map[string]*TrashEntry{}
	for _, e := range l.TrashList() {
		if e.Reason == TrashImport {
			out[e.Rel] = e
		}
	}
	return out
}

// Files equal to one of the library or of the trash are not imported: they
// go into the trash, with their sidecars and the equal file as reason.
func TestImportCopies(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg", "Mai/gone.jpg")
	gone := byRel(l, "Mai/gone.jpg")
	// make gone.jpg a file of its own, then delete it
	f, _ := os.OpenFile(filepath.Join(root, "Mai/gone.jpg"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("gone")
	f.Close()
	l.Scan(context.Background())
	gone = byRel(l, "Mai/gone.jpg")
	goneCopy := filepath.Join(dir, "karte", "gone.jpg")
	copyImportFile(t, filepath.Join(root, "Mai/gone.jpg"), goneCopy)
	if _, err := l.Trash([]string{gone.ID}, "t"); err != nil {
		t.Fatal(err)
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "karte", "a.jpg"))
	put(t, dir, "karte/a.jpg.xmp")
	// a Live Photo whose photo is a copy but its video not: imported whole
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "IMG_2.JPG"))
	put(t, dir, "IMG_2.MOV")
	put(t, dir, "neu.jpg")
	ctx := context.Background()
	twice := func() {
		t.Helper()
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	twice()
	trash := filepath.Join(root, TrashDir)
	for _, rel := range []string{"karte/a.jpg", "karte/a.jpg.xmp", "karte/gone.jpg"} {
		if _, err := os.Stat(filepath.Join(trash, rel)); err != nil {
			t.Errorf("%s not in the trash: %v", rel, err)
		}
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("%s imported", rel)
		}
	}
	got := importTrash(l)
	if e := got["karte/a.jpg"]; e == nil || e.Copy != "B/Mai/a.jpg" || e.CopyID != byRel(l, "Mai/a.jpg").ID || e.CopyTrash || e.Item != nil || e.By != "" {
		t.Errorf("entry of a.jpg: %+v", e)
	}
	if e := got["karte/gone.jpg"]; e == nil || e.Copy != "B/Mai/gone.jpg" || !e.CopyTrash {
		t.Errorf("entry of gone.jpg: %+v", e)
	}
	thumb := l.cacheFile(byRel(l, "Mai/a.jpg").Key(), VarSmall)
	os.MkdirAll(filepath.Dir(thumb), 0o755)
	os.WriteFile(thumb, []byte("x"), 0o644)
	if l.TrashThumb(got["karte/a.jpg"].ID) != thumb {
		t.Error("no thumbnail: the equal file's expected")
	}
	for _, rel := range []string{"IMG_2.JPG", "IMG_2.MOV", "neu.jpg"} {
		if byRel(l, rel) == nil {
			t.Errorf("%s not imported: %v", rel, rels(l))
		}
	}
	if st := l.ImportInfo(); st.Copies != 2 || st.Done != 3 || st.CopiesDeleted {
		t.Errorf("status %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "karte")); !os.IsNotExist(err) {
		t.Errorf("emptied folder left: %v", err)
	}
	// a copy put again gets a name of its own in the trash, its sidecar along
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "karte", "a.jpg"))
	put(t, dir, "karte/a.xmp")
	twice()
	for _, n := range []string{"a (2).jpg", "a (2).xmp"} {
		if _, err := os.Stat(filepath.Join(trash, "karte", n)); err != nil {
			t.Errorf("second copy: %v", err)
		}
	}
	// restored, a copy goes where the import would have put it
	var id, second string
	for _, e := range l.TrashList() {
		switch e.TrashRel {
		case TrashDir + "/karte/a.jpg":
			id = e.ID
		case TrashDir + "/karte/a (2).jpg":
			second = e.ID
		}
	}
	if id == "" || second == "" {
		t.Fatalf("entries: %v", l.TrashList())
	}
	// the latest copy (its record): sidecars coming later follow it
	res, err := l.Restore([]string{second})
	if err != nil || res.Changed != 1 || res.IDs[second] != itemID("B", "karte/a.jpg") {
		t.Fatalf("restore: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(root, "karte", "a.xmp")); err != nil {
		t.Errorf("sidecar not restored: %v", err)
	}
	l.Scan(ctx)
	if byRel(l, "karte/a.jpg") == nil {
		t.Errorf("restored copy not in the library: %v", rels(l))
	}
	// a sidecar coming later joins the restored copy
	put(t, dir, "karte/a.JPG.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(root, "karte", "a.jpg.xmp")); err != nil {
		t.Errorf("late sidecar of the restored copy: %v", err)
	}
	// emptied, the trash keeps nothing of it, and the file is gone
	l.EmptyTrash([]string{id})
	for _, n := range []string{"a.jpg", "a.jpg.xmp"} {
		if _, err := os.Stat(filepath.Join(trash, "karte", n)); !os.IsNotExist(err) {
			t.Errorf("%s left after emptying: %v", n, err)
		}
	}
	if byRel(l, "karte/a.jpg") == nil {
		t.Error("emptying the copy took the restored file")
	}
	// a link in the trash folder: nothing moves through it, the import says so
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(trash, "link")); err != nil {
		t.Skip(err)
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "link", "a.jpg"))
	l.importOnce(ctx)
	if err := l.importOnce(ctx); err == nil {
		t.Error("no error with a link in the trash folder")
	}
	if es, _ := os.ReadDir(elsewhere); len(es) > 0 {
		t.Errorf("moved through the link: %v", es)
	}
	os.Remove(filepath.Join(dir, "link", "a.jpg"))
	// deleted instead: gone, no entry; a sidecar coming later follows it
	l.opt.Import.DeleteCopies = true
	n := len(l.TrashList())
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "neu", "b.jpg"))
	twice()
	if _, err := os.Stat(filepath.Join(dir, "neu", "b.jpg")); !os.IsNotExist(err) {
		t.Errorf("copy not deleted: %v", err)
	}
	put(t, dir, "neu/b.jpg.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(dir, "neu", "b.jpg.xmp")); !os.IsNotExist(err) {
		t.Errorf("late sidecar of a deleted copy left: %v", err)
	}
	if len(l.TrashList()) != n {
		t.Error("deleted copy in the trash")
	}
	if st := l.ImportInfo(); !st.CopiesDeleted {
		t.Errorf("status %+v", st)
	}
}

func TestHasTwin(t *testing.T) {
	l, root := testLib(t, "a.jpg", "b.jpg", "c.jpg")
	f, _ := os.OpenFile(filepath.Join(root, "c.jpg"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("c")
	f.Close()
	l.Scan(context.Background())
	ctx := context.Background()
	if !l.hasTwin(ctx, byRel(l, "a.jpg")) || !l.hasTwin(ctx, byRel(l, "b.jpg")) {
		t.Error("equal files a and b: no twin")
	}
	if l.hasTwin(ctx, byRel(l, "c.jpg")) {
		t.Error("c has a twin")
	}
}

// A sidecar that comes after its photo went into the trash follows it; the
// photo of a Live Photo whose video was imported before joins the video,
// also when the photo is a copy.
func TestImportCopiesLater(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg")
	ctx := context.Background()
	twice := func() {
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	// a name taken in the trash: the photo goes there as a (2)
	put(t, filepath.Join(root, TrashDir), "karte/a.jpg")
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "karte", "a.jpg"))
	twice()
	if _, err := os.Stat(filepath.Join(root, TrashDir, "karte", "a (2).jpg")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "karte/a.JPG.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(root, TrashDir, "karte", "a (2).jpg.xmp")); err != nil {
		t.Errorf("late sidecar did not follow: %v", err)
	}
	// Live Photo: the video first, the photo (a copy of a.jpg) later
	put(t, dir, "IMG_5.MOV")
	twice()
	if byRel(l, "IMG_5.MOV") == nil {
		t.Fatalf("video not imported: %v", rels(l))
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "IMG_5.JPG"))
	twice()
	if byRel(l, "IMG_5.JPG") == nil {
		t.Errorf("photo did not join its video: %v", rels(l))
	}
}

// A Live Photo pair imported again is a copy: both halves go into the trash,
// one entry.
func TestImportCopiedPair(t *testing.T) {
	l, root, dir := importLib(t)
	ctx := context.Background()
	twice := func() {
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(t, dir, "IMG_7.JPG")
	put(t, dir, "IMG_7.MOV")
	twice()
	if byRel(l, "IMG_7.JPG") == nil || byRel(l, "IMG_7.MOV") == nil {
		t.Fatalf("pair not imported: %v", rels(l))
	}
	copyImportFile(t, filepath.Join(root, "IMG_7.JPG"), filepath.Join(dir, "IMG_7.JPG"))
	copyImportFile(t, filepath.Join(root, "IMG_7.MOV"), filepath.Join(dir, "IMG_7.MOV"))
	twice()
	if n := len(l.Items()); n != 2 {
		t.Errorf("pair imported again: %v", rels(l))
	}
	for _, n := range []string{"IMG_7.JPG", "IMG_7.MOV"} {
		if _, err := os.Stat(filepath.Join(root, TrashDir, n)); err != nil {
			t.Error(err)
		}
	}
	if e := importTrash(l)["IMG_7.JPG"]; e == nil || e.Live == nil || e.Live.Rel != "IMG_7.MOV" {
		t.Errorf("pair not one entry: %+v", e)
	}
	// its video alone again: a copy as well
	copyImportFile(t, filepath.Join(root, "IMG_7.MOV"), filepath.Join(dir, "IMG_7.MOV"))
	twice()
	if n := len(l.Items()); n != 2 {
		t.Errorf("video of the pair imported again: %v", rels(l))
	}
}

// A photo put into the trash comes back when its Live Photo video comes
// later and is new: the pair imports whole.
func TestImportCopyReturns(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg")
	ctx := context.Background()
	twice := func() {
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "IMG_9.jpg"))
	twice()
	if importTrash(l)["IMG_9.jpg"] == nil {
		t.Fatalf("not in the trash: %v", l.TrashList())
	}
	put(t, dir, "IMG_9.MOV")
	twice()
	twice()
	if byRel(l, "IMG_9.jpg") == nil || byRel(l, "IMG_9.MOV") == nil {
		t.Errorf("pair not imported whole: %v", rels(l))
	}
	if len(importTrash(l)) != 0 {
		t.Errorf("entry left in the trash: %v", importTrash(l))
	}
}

func TestGroupStemLen(t *testing.T) {
	for n, want := range map[string]string{"IMG_1.JPG": "IMG_1", "IMG_1.JPG.xmp": "IMG_1", "IMG_1.xmp": "IMG_1", "a.b.MOV": "a.b", "\u212a\u212a.jpg": "\u212a\u212a"} {
		if got := n[:groupStemLen(n)]; got != want {
			t.Errorf("%s: %q, want %q", n, got, want)
		}
	}
}

// Of two equal files put in at once, one is imported.
func TestImportCopiesInOneGo(t *testing.T) {
	l, _, dir := importLib(t)
	put(t, dir, "first/a.jpg")
	copyImportFile(t, filepath.Join(dir, "first", "a.jpg"), filepath.Join(dir, "second", "a.jpg"))
	for i := 0; i < 2; i++ {
		if err := l.importOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(l.Items()); n != 1 {
		t.Errorf("both imported: %v", rels(l))
	}
	l.importOnce(context.Background()) // the second waited for the first one
	if importTrash(l)["second/a.jpg"] == nil {
		t.Errorf("second not in the trash: %v", l.TrashList())
	}
}

// Equal Live Photo pairs put in at once: one imports, the other follows it
// into the trash (no group waits for another one waiting for it).
func TestImportEqualPairsInOneGo(t *testing.T) {
	l, _, dir := importLib(t)
	put(t, dir, "A.JPG")
	put(t, dir, "A.MOV")
	copyImportFile(t, filepath.Join(dir, "A.JPG"), filepath.Join(dir, "A.K.JPG"))
	copyImportFile(t, filepath.Join(dir, "A.MOV"), filepath.Join(dir, "A.K.MOV"))
	for i := 0; i < 4; i++ {
		if err := l.importOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(l.Items()); n != 2 {
		t.Errorf("items %v", rels(l))
	}
	if st := l.ImportInfo(); st.Copies != 2 {
		t.Errorf("status %+v", st)
	}
}

// Names that differ only in case are imported as before (not into the trash).
func TestImportCopiesMixedCase(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg")
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "A.jpg"))
	if _, err := os.Stat(filepath.Join(dir, "a.jpg")); err == nil {
		t.Skip("file system ignores case")
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "a.jpg"))
	put(t, dir, "a.jpg.xmp")
	for i := 0; i < 2; i++ {
		if err := l.importOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(importTrash(l)) != 0 {
		t.Errorf("mixed case put into the trash: %v", l.TrashList())
	}
}

// Copies of one name with other extensions are entries of their own; a
// sidecar coming later goes to the one of its extension.
func TestImportCopiesSidecarByExt(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg", "Mai/b.png")
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "x.jpg"))
	copyImportFile(t, filepath.Join(root, "Mai/b.png"), filepath.Join(dir, "x.png"))
	ctx := context.Background()
	twice := func() {
		t.Helper()
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	twice()
	if got := importTrash(l); got["x.jpg"] == nil || got["x.png"] == nil {
		t.Fatalf("entries %v", l.TrashList())
	}
	// the jpg emptied, the png restored: sidecars coming later find each one
	got := importTrash(l)
	l.EmptyTrash([]string{got["x.jpg"].ID})
	put(t, dir, "x.png.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(root, TrashDir, "x.png.xmp")); err != nil {
		t.Errorf("sidecar not beside x.png: %v", err)
	}
	if _, err := l.Restore([]string{got["x.png"].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "x.png.xmp")); err != nil {
		t.Errorf("sidecar not restored with x.png: %v", err)
	}
	l.Scan(ctx)
	put(t, dir, "x.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(root, "x.xmp")); err != nil {
		t.Errorf("late sidecar of the restored x.png: %v", err)
	}
}

// A photo in the trash whose sidecar name the new video brings too stays
// there whole, the sidecar with it.
func TestImportCopyReturnsSidecarTaken(t *testing.T) {
	l, root, dir := importLib(t, "Mai/a.jpg")
	ctx := context.Background()
	twice := func() {
		t.Helper()
		for i := 0; i < 2; i++ {
			if err := l.importOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	copyImportFile(t, filepath.Join(root, "Mai/a.jpg"), filepath.Join(dir, "IMG_9.jpg"))
	put(t, dir, "IMG_9.xmp")
	twice()
	if _, err := os.Stat(filepath.Join(root, TrashDir, "IMG_9.xmp")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "IMG_9.MOV")
	put(t, dir, "IMG_9.xmp")
	twice()
	if importTrash(l)["IMG_9.jpg"] == nil {
		t.Error("entry left the trash")
	}
	if _, err := os.Stat(filepath.Join(root, TrashDir, "IMG_9.xmp")); err != nil {
		t.Errorf("its sidecar left the trash: %v", err)
	}
}
