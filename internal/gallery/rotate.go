package gallery

import (
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// EXIF orientation as (mirror horizontally first, then rotate clockwise).
var orientMR = [9][2]int{{0, 0}, {0, 0}, {1, 0}, {0, 180}, {1, 180}, {1, 270}, {0, 90}, {1, 90}, {0, 270}}

// composeOrient returns the orientation that shows an image stored with
// orientation o turned by deg more degrees clockwise.
func composeOrient(o, deg int) int {
	if o < 1 || o > 8 {
		o = 1
	}
	m, r := orientMR[o][0], ((orientMR[o][1]+deg)%360+360)%360
	for i := 1; i <= 8; i++ {
		if orientMR[i][0] == m && orientMR[i][1] == r {
			return i
		}
	}
	return 1
}

// displayOrient is the orientation to apply to the decoded pixels of an
// item: EXIF (unless the decoder already applied the container rotation)
// plus an admin rotation.
func (l *Library) displayOrient(it *Item) int {
	o := it.Orient
	if !needsOrient(it.Ext()) {
		o = 1
	}
	return composeOrient(o, it.Rot)
}

// rotateBox turns a relative face box by deg clockwise.
func rotateBox(f Face, deg int) Face {
	switch ((deg % 360) + 360) % 360 {
	case 90:
		f.X, f.Y, f.W, f.H = 1-(f.Y+f.H), f.X, f.H, f.W
	case 180:
		f.X, f.Y = 1-(f.X+f.W), 1-(f.Y+f.H)
	case 270:
		f.X, f.Y, f.W, f.H = f.Y, 1-(f.X+f.W), f.H, f.W
	}
	return f
}

// rotateJPEGFile writes src turned by deg clockwise to dst.
func rotateJPEGFile(src, dst string, deg int) error {
	img, err := decodeFile(src)
	if err != nil {
		return err
	}
	return writeJPEG(dst, orient(img, composeOrient(1, deg)), 90)
}

// orientWritable reports whether the rotation can go into the file as an
// EXIF orientation that every viewer honours.
func orientWritable(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".tif", ".tiff":
		return true
	}
	return false
}

// Rotate turns photos by deg clockwise (90, 180, 270; -90 counts as 270).
// JPEG and TIFF get a new EXIF orientation when files may be written;
// everything else keeps the rotation in Schuhkarton (thumbnails and
// previews are turned, the original stays as it is).
func (l *Library) Rotate(ids []string, deg int, by string) (EditResult, error) {
	return l.RotateAs(ids, deg, by, nil)
}

// RotateAs rotates like Rotate; with rec the rotation is kept in the history
// (rec gives what for) in the same locked step. Undone by turning back, which
// it offers only when every file turned.
func (l *Library) RotateAs(ids []string, deg int, by string, rec *Change) (EditResult, error) {
	var res EditResult
	deg = ((deg % 360) + 360) % 360
	if deg == 0 || deg%90 != 0 {
		return res, errors.New("nur 90, 180 oder 270 Grad")
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	return l.rotateLocked(ids, deg, by, rec)
}

// rotateLocked rotates like RotateAs (deg is 90, 180 or 270); the caller
// holds opMu.
func (l *Library) rotateLocked(ids []string, deg int, by string, rec *Change) (EditResult, error) {
	var res EditResult
	for _, id := range ids {
		it := l.Get(id)
		if it == nil {
			continue
		}
		if it.Kind != Photo {
			res.warn("%s: Videos lassen sich nicht drehen", path.Base(it.Rel))
			continue
		}
		oldKey := it.key
		written := false
		deferWrite := l.deferTurn(it)
		if !deferWrite && l.opt.WriteFiles && l.opt.ExifTool != "" && it.Rot == 0 && orientWritable(it.Ext()) {
			no := composeOrient(it.Orient, deg)
			if err := l.writeTags(it, []string{fmt.Sprintf("-Orientation#=%d", no)}); err != nil {
				res.warn("%s: %v", path.Base(it.Rel), err)
			} else {
				written = true
				res.Written++
				st, serr := l.statTurned(it)
				l.turnCropEdit(it, deg) // the crop turns along
				l.mu.Lock()
				it.Orient = no
				if serr == nil {
					it.Size, it.MTime = st.Size(), st.ModTime().Unix()
				}
				if deg != 180 {
					it.W, it.H = it.H, it.W
					if it.Aspect > 0 {
						it.Aspect = 1 / it.Aspect
					}
				}
				it.Crop = it.Crop.turned(deg)
				l.mu.Unlock()
			}
		}
		if !written {
			l.editMu.Lock()
			key := l.favKey(it)
			o := l.edits[key]
			if o == nil {
				o = &Override{}
				l.edits[key] = o
			}
			o.Rot = (it.Rot + deg) % 360
			if deferWrite {
				if o.Rot == 0 {
					o.Turn = nil // undo before the window: no original to write
				} else {
					o.Turn = &pendingTurn{Target: composeOrient(it.Orient, o.Rot), Size: it.Size, MTime: it.MTime}
					res.Queued++
				}
			}
			if o.Crop != nil {
				c := o.Crop.turned(deg)
				o.Crop = &c
			}
			o.At, o.By = nowUnix(), by
			l.editMu.Unlock()
			l.mu.Lock()
			l.applyOverride(it) // sets Rot, swaps W/H, turns the crop
			l.mu.Unlock()
		}
		l.mu.Lock()
		turnFaces(it, deg)
		l.mu.Unlock()
		l.rekey(it, oldKey, deg)
		res.Changed++
		// a Live Photo's video turns along, or it would play sideways over the photo
		if it.LiveVideo != "" {
			if lv := l.Get(it.LiveVideo); lv != nil {
				if !written { // the photo's turn kept first: a kill in between turns the video once
					if err := l.saveEdits(); err != nil {
						res.warn("%s: %v", path.Base(it.Rel), err)
						continue
					}
				}
				if err := l.rotateVideo(lv, deg); err != nil {
					res.warn("%s: %v", path.Base(lv.Rel), err)
				}
			}
		}
	}
	if err := l.saveEdits(); err != nil {
		return res, err
	}
	// A turn cannot change sorting, inferred dates or Live Photo pairs.
	// Rebuilding and hashing the entire library here stalled every answer.
	if res.Changed > 0 {
		l.bump()
		l.saveSoon()
	}
	if rec != nil && res.Changed > 0 {
		c := *rec
		c.Kind, c.By, c.Items, c.Names = ChRotate, by, ids, l.Names(ids)
		c.Info = map[string]any{"deg": deg}
		var undo any
		if len(res.Warnings) == 0 {
			undo = map[string]int{"deg": deg}
		}
		l.Record(c, undo)
	}
	return res, nil
}

func turnFaces(it *Item, deg int) {
	// Grouping can still be reading a snapshot of the old slices.
	it.Faces, it.Extra = slices.Clone(it.Faces), slices.Clone(it.Extra)
	for i := range it.Faces {
		it.Faces[i] = rotateBox(it.Faces[i], deg)
	}
	for i := range it.Extra {
		it.Extra[i] = rotateBox(it.Extra[i], deg)
	}
}

func nowUnix() int64 { return time.Now().Unix() }

// turnCropEdit turns the crop kept for an item by deg clockwise (its
// rotation went into the file).
func (l *Library) turnCropEdit(it *Item, deg int) {
	l.editMu.Lock()
	defer l.editMu.Unlock()
	if o := l.edits[l.favKey(it)]; o != nil && o.Crop != nil {
		c := o.Crop.turned(deg)
		o.Crop = &c
	}
}

// Even a same-size edit within one second needs a new thumbnail URL.
func (l *Library) statTurned(it *Item) (os.FileInfo, error) {
	p := l.Path(it)
	st, err := os.Stat(p)
	if err != nil || st.Size() != it.Size || st.ModTime().Unix() != it.MTime {
		return st, err
	}
	t := st.ModTime().Add(time.Second)
	if err := os.Chtimes(p, t, t); err != nil {
		return nil, err
	}
	return os.Stat(p)
}

// rotateVideo turns a video by deg clockwise through the rotation of its
// QuickTime track header, which browsers and ffmpeg honour. Thumbnails,
// previews and transcodes are made again from the turned file.
func (l *Library) rotateVideo(it *Item, deg int) error {
	if !l.opt.WriteFiles || l.opt.ExifTool == "" {
		return errors.New("Live-Video bleibt ungedreht: Änderungen werden nicht in Dateien geschrieben")
	}
	out, err := exifToolCmd(l.opt.ExifTool, "-s3", "-n", "-Rotation", l.Path(it)).Output()
	if err != nil {
		return fmt.Errorf("Drehung nicht lesbar: %v", err)
	}
	cur := atoi(strings.TrimSpace(string(out)))
	next := ((cur+deg)%360 + 360) % 360
	if err := l.writeTags(it, []string{fmt.Sprintf("-Rotation=%d", next)}); err != nil {
		return err
	}
	oldKey := it.key
	st, serr := l.statTurned(it)
	l.mu.Lock()
	if serr == nil {
		it.Size, it.MTime = st.Size(), st.ModTime().Unix()
	}
	if deg != 180 {
		it.W, it.H = it.H, it.W
		if it.Aspect > 0 {
			it.Aspect = 1 / it.Aspect
		}
	}
	it.key = l.keyOf(it)
	l.mu.Unlock()
	if it.key != oldKey {
		l.removeDerivatives(oldKey, 0, Video) // the poster and previews show the old turn
	}
	return nil
}
