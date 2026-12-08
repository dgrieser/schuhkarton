package gallery

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"strings"
	"time"
)

// Damaged videos: a recording that was cut off (the phone ran out of power,
// the app was stopped, a copy broke off) has its pictures and sound but not
// the index at the end (the "moov" box of MP4 and QuickTime). No player can
// show it. It is told by the boxes at the top level of the file: no moov,
// and the data box claiming more bytes than the file has.

// Damage reasons (Item.Damaged).
const (
	DamageTruncated = "truncated" // cut off: the data runs past the end, no index
	DamageNoIndex   = "noindex"   // no index, the file ends where its boxes end
)

// videoDamage tells what is wrong with an MP4 or QuickTime file whose length
// nobody could read: a damage reason, or "" when its boxes look whole (or it
// is another kind of file, or cannot be read: nothing is said then). A share
// that hangs on the file gets a minute; then nothing is said either.
func videoDamage(ctx context.Context, path string) string {
	res := make(chan string, 1)
	go func() { res <- videoDamageNow(path) }() // left behind on a hanging share: it ends with the read
	select {
	case d := <-res:
		return d
	case <-ctx.Done():
		return ""
	case <-time.After(time.Minute):
		return ""
	}
}

func videoDamageNow(path string) string {
	switch strings.ToLower(extOf(path)) {
	case ".mp4", ".m4v", ".mov", ".3gp", ".3g2":
	default:
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	return boxDamage(f, st.Size())
}

// boxDamage walks the top-level boxes of an MP4 (ISO base media) file of
// the given size.
func boxDamage(r io.ReaderAt, size int64) string {
	var hdr [16]byte
	var off int64
	moov, ftyp, mdat, past := false, false, false, false
	for n := 0; off+8 <= size && n < 10000; n++ {
		if _, err := r.ReadAt(hdr[:8], off); err != nil {
			return ""
		}
		box := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		if n == 0 && typ != "ftyp" && typ != "wide" && typ != "mdat" && typ != "moov" && typ != "free" && typ != "skip" {
			return "" // not an MP4 to judge
		}
		switch box {
		case 1: // the size follows as 64 bits
			if _, err := r.ReadAt(hdr[8:16], off+8); err != nil {
				return ""
			}
			box = int64(binary.BigEndian.Uint64(hdr[8:16]))
		case 0: // to the end of the file
			box = size - off
		}
		if box < 8 {
			return "" // garbage: not judged
		}
		whole := off+box <= size
		switch typ {
		case "moov":
			moov = moov || whole // an index cut off is none
		case "ftyp":
			ftyp = true
		case "mdat":
			mdat = true
		}
		if !whole {
			past = true
			break
		}
		off += box
	}
	switch {
	case moov || (!ftyp && !mdat): // older QuickTime files have no ftyp: wide, mdat, moov
		return ""
	case past:
		return DamageTruncated
	default:
		return DamageNoIndex
	}
}

func extOf(path string) string {
	if i := strings.LastIndexByte(path, '.'); i >= 0 && !strings.ContainsAny(path[i:], `/\`) {
		return path[i:]
	}
	return ""
}
