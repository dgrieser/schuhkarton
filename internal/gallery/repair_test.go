package gallery

import (
	"os"
	"path/filepath"
	"testing"
)

// A file moved to the repair folder leaves the library with its sidecar,
// and a scan does not bring it back.
func TestMoveToRepair(t *testing.T) {
	l, root := testLib(t, "x/a.jpg", "x/b.jpg")
	a := byRel(l, "x/a.jpg")
	if err := os.WriteFile(filepath.Join(root, "x/a.jpg.xmp"), []byte("<x/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, warn := l.MoveToRepair([]string{l.Path(a), filepath.Join(t.TempDir(), "elsewhere.jpg")})
	if n != 1 || len(warn) != 1 {
		t.Fatalf("moved %d, warnings %v", n, warn)
	}
	if l.Get(a.ID) != nil || exists(filepath.Join(root, "x/a.jpg")) {
		t.Fatal("still in the library")
	}
	for _, f := range []string{"x/a.jpg", "x/a.jpg.xmp"} {
		if !exists(filepath.Join(root, RepairDir, f)) {
			t.Errorf("%s not in the repair folder", f)
		}
	}
	if err := l.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(l.Items()) != 1 {
		t.Errorf("after a scan: %v", relsOf(l))
	}
}
