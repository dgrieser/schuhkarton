package gallery

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"io"
	"os"
	"sync"
	"time"
)

// copyHashes keeps what is known of files compared for equal copies (the
// import, re-encoding), by path, as long as their size and time stay: a
// quick hash of their start and end, and their SHA-256. Files of one size
// are told apart by the quick hash; only files whose quick hashes are equal
// are read whole. Videos of one camera often have the same size (a minute
// of Motion JPEG: 123,750,000 bytes); reading all of them over a share took
// hours. The hashes are kept in the cache folder, so a restart does not
// read the files again.
type copyHashes struct {
	mu   sync.Mutex
	m    map[string]copyHash
	path string     // copyhash.gob.gz in the cache folder ("": not kept)
	lazy *lazyWrite // writes m to path
}

type copyHash struct {
	Size, MTime int64
	Quick, SHA  string // "" until known
}

// quickPart is how much of the start and of the end the quick hash reads.
const quickPart = 64 << 10

// copyHashMax: beyond this many files the oldest knowledge goes (all of it).
const copyHashMax = 200000

func (c *copyHashes) open(path string, logf func(string, ...any)) {
	c.path = path
	c.lazy = newLazyWrite("copyhash", 5*time.Minute, c.write, logf)
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	var m map[string]copyHash
	if gob.NewDecoder(zr).Decode(&m) == nil {
		c.mu.Lock()
		c.m = m
		c.mu.Unlock()
	}
}

func (c *copyHashes) write() error {
	c.mu.Lock()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	err := gob.NewEncoder(zw).Encode(c.m)
	c.mu.Unlock()
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		return err
	}
	return writeFileAtomic(c.path, b.Bytes())
}

// close writes what is not written yet.
func (c *copyHashes) close() error {
	if c.lazy == nil {
		return nil
	}
	return c.lazy.flushStop()
}

// get returns what is known of the file at p, with its size and time now
// (ok false when it cannot be read).
func (c *copyHashes) get(p string) (h copyHash, ok bool) {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		return h, false
	}
	size, mtime := st.Size(), st.ModTime().UnixNano()
	c.mu.Lock()
	h, known := c.m[p]
	c.mu.Unlock()
	if !known || h.Size != size || h.MTime != mtime {
		h = copyHash{Size: size, MTime: mtime}
	}
	return h, true
}

func (c *copyHashes) put(p string, h copyHash) {
	c.mu.Lock()
	if c.m == nil || len(c.m) > copyHashMax {
		c.m = map[string]copyHash{}
	}
	c.m[p] = h
	c.mu.Unlock()
	if c.lazy != nil {
		c.lazy.mark()
	}
}

// quick returns the hash of the size, the start and the end of the file at
// p ("" when it cannot be read).
func (c *copyHashes) quick(p string) string {
	h, ok := c.get(p)
	if !ok {
		return ""
	}
	if h.Quick != "" {
		return h.Quick
	}
	q, err := quickSHA(p, h.Size)
	if err != nil {
		return ""
	}
	h.Quick = q
	c.put(p, h)
	return q
}

// sha returns the SHA-256 of the file at p ("" when it cannot be read).
func (c *copyHashes) sha(p string) string {
	h, ok := c.get(p)
	if !ok {
		return ""
	}
	if h.SHA != "" {
		return h.SHA
	}
	s, err := fileSHA(p)
	if err != nil {
		return ""
	}
	h.SHA = s
	c.put(p, h)
	return s
}

// equal reports whether the files at a and b are equal: their quick hashes
// first, read whole only when those are equal.
func (c *copyHashes) equal(a, b string) bool {
	qa := c.quick(a)
	if qa == "" || qa != c.quick(b) {
		return false
	}
	sa := c.sha(a)
	return sa != "" && sa == c.sha(b)
}

func quickSHA(p string, size int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	var n [8]byte
	for i := range n {
		n[i] = byte(size >> (8 * i))
	}
	h.Write(n[:])
	if _, err := io.CopyN(h, f, min(size, quickPart)); err != nil {
		return "", err
	}
	if size > quickPart {
		if _, err := f.Seek(max(quickPart, size-quickPart), io.SeekStart); err != nil {
			return "", err
		}
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}
