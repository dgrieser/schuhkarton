package gallery

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Keep the absolute EXIF target together with the display override. A retry
// after a crash writes the same orientation, never an additional quarter turn.
// Overrides follow renames, moves and trash restores with the other edits.
type pendingTurn struct {
	Target      int
	Size, MTime int64
}

func (l *Library) deferTurn(it *Item) bool {
	// Live Photos use the existing journal for paired photo + track changes.
	w := l.window(schedule.JobMetadata)
	return l.opsOn.Load() && l.opt.WriteFiles && l.opt.ExifTool != "" &&
		it.LiveVideo == "" && orientWritable(it.Ext()) && !w.Any() && !w.Next(time.Now()).IsZero()
}

func (l *Library) pendingTurns() []string {
	l.editMu.Lock()
	defer l.editMu.Unlock()
	var ids []string
	for k, o := range l.edits {
		if o != nil && o.Turn != nil {
			root, rel, _ := strings.Cut(k, "/")
			ids = append(ids, itemID(root, rel))
		}
	}
	return ids
}

func (l *Library) turnLoop(ctx context.Context) {
	defer l.bg.Done()
	if !l.waitFirstScan(ctx) {
		return
	}
	w := l.window(schedule.JobMetadata)
	for {
		work, cancel, ok := w.Wait(ctx)
		if !ok {
			return
		}
		for _, id := range l.pendingTurns() {
			if background.Wait(work) != nil {
				break
			}
			if err := l.flushTurn(work, id); err != nil {
				l.logf("orientation %s: %v", id, err)
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}

// beforeTurn finds the original cached preview without reading the original.
func (l *Library) beforeTurn(it *Item) *Item {
	l.mu.RLock()
	before := *it
	l.mu.RUnlock()
	before.Crop, before.Rot = before.Crop.turned(360-before.Rot), 0
	before.key = l.keyOf(&before)
	return &before
}

// flushTurn operates on one file at a time, outside scan and interactive
// work. Once a write starts, finish bookkeeping even if the window closes.
func (l *Library) flushTurn(ctx context.Context, id string) error {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	it := l.Get(id)
	if it == nil || ctx.Err() != nil || l.Scanning() || !l.opt.WriteFiles || !orientWritable(it.Ext()) {
		return nil
	}
	o := l.override(it)
	if o == nil || o.Turn == nil {
		return nil
	}
	p := o.Turn
	if composeOrient(it.Orient, 0) != p.Target {
		if err := l.unreadable(it); err != nil {
			return err
		}
		st, err := os.Lstat(l.Path(it))
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || p.Size != st.Size() || p.MTime != st.ModTime().Unix() || shownOrient(it) != p.Target {
			return fmt.Errorf("file changed since rotation, keeping display override")
		}
		if err := l.writeTags(it, []string{fmt.Sprintf("-Orientation#=%d", p.Target)}); err != nil {
			return err
		}
		st, err = l.statTurned(it)
		if err != nil {
			return err
		}
		baseKey := l.beforeTurn(it).key
		old := it.key
		l.mu.Lock()
		it.Orient, it.Rot = p.Target, 0 // same displayed pixels, boxes and crop
		it.Size, it.MTime = st.Size(), st.ModTime().Unix()
		l.mu.Unlock()
		l.rekey(it, old, 0)
		if baseKey != it.key {
			l.tiers.mu.Lock()
			os.Remove(l.cacheFile(baseKey, VarLarge))
			if path := l.overflowFile(baseKey, VarLarge); path != "" {
				os.Remove(path)
			}
			l.tiers.mu.Unlock()
		}
	}
	l.editMu.Lock()
	cur := l.edits[l.favKey(it)]
	cur.Rot, cur.Turn = 0, nil
	l.editMu.Unlock()
	l.bump()
	l.saveSoon()
	l.kickXMP()
	if err := l.saveEdits(); err != nil {
		l.editMu.Lock()
		cur.Rot, cur.Turn = o.Rot, p
		l.editMu.Unlock()
		return err
	}
	return nil
}
