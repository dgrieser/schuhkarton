package gallery

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Files of one size are told apart by their start and end; only files equal
// there are read whole, and what was hashed is kept across a restart.
func TestCopyHashes(t *testing.T) {
	dir := t.TempDir()
	body := bytes.Repeat([]byte("x"), 3*quickPart)
	mid := append([]byte(nil), body...)
	mid[len(mid)/2] = 'y' // differs only in the middle: the quick hash cannot see it
	start := append([]byte(nil), body...)
	start[0] = 'y'
	w := func(n string, b []byte) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, m, s := w("a", body), w("b", body), w("m", mid), w("s", start)
	small1, small2 := w("small1", []byte("abc")), w("small2", []byte("abd"))

	var c copyHashes
	c.open(filepath.Join(dir, "cache", "copyhash.gob.gz"), t.Logf)
	if !c.equal(a, b) || c.equal(a, m) || c.equal(a, s) || c.equal(small1, small2) || !c.equal(small1, small1) {
		t.Fatal("wrong comparison")
	}
	if h, _ := c.get(s); h.SHA != "" {
		t.Error("a file differing at its start was read whole")
	}
	if c.quick(a) != c.quick(m) {
		t.Error("quick hash should not see the middle")
	}
	os.MkdirAll(filepath.Join(dir, "cache"), 0o755)
	if err := c.close(); err != nil {
		t.Fatal(err)
	}

	var d copyHashes
	d.open(filepath.Join(dir, "cache", "copyhash.gob.gz"), t.Logf)
	if h, ok := d.get(a); !ok || h.SHA == "" || h.Quick == "" {
		t.Errorf("not kept across a restart: %+v", h)
	}
	// a changed file is hashed again
	os.WriteFile(a, start, 0o644)
	if h, _ := d.get(a); h.SHA != "" || h.Quick != "" {
		t.Errorf("old hashes of a changed file: %+v", h)
	}
	if d.equal(a, b) || !d.equal(a, s) {
		t.Error("changed file compared by its old hashes")
	}
}
