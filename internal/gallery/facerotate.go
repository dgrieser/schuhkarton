package gallery

import (
	"context"
	"errors"
	"time"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// rotateFaceWait is how long turning a photo from a quick round waits for
// its faces to be found again.
const rotateFaceWait = 2 * time.Minute

// RotateFace turns the photo of a face by deg clockwise (kept like any
// rotation, in the history too) and requests a fresh face search.
// A running server shows the turned box while detection is pending.
// It returns the face found where the face at idx went (the
// faces may come in another order); false when it is not
// there any more (not found again).
func (l *Library) RotateFace(ctx context.Context, id string, idx int, deg int, by string) (QuizFace, bool, error) {
	it := l.Get(id)
	if it == nil {
		return QuizFace{}, false, errors.New("unbekanntes Foto")
	}
	if it.Kind != Photo {
		return QuizFace{}, false, errors.New("Videos lassen sich nicht drehen")
	}
	l.mu.RLock()
	var want Face // where the face is after the turn
	known := idx >= 0 && idx < len(it.Faces)
	if known {
		want = rotateBox(it.Faces[idx], deg)
	}
	l.mu.RUnlock()
	res, err := l.RotateAs([]string{id}, deg, by, &Change{})
	if err != nil {
		return QuizFace{}, false, err
	}
	if res.Changed == 0 {
		if len(res.Warnings) > 0 {
			return QuizFace{}, false, errors.New(res.Warnings[0])
		}
		return QuizFace{}, false, errors.New("nicht gedreht")
	}
	if it = l.Get(id); it == nil {
		return QuizFace{}, false, errors.New("unbekanntes Foto")
	}
	if l.faces != nil {
		l.mu.Lock()
		if !it.FacesOK { // approved as a whole: its faces stay as they are
			it.FaceRedo = true
		}
		l.mu.Unlock()
		if l.opsOn.Load() {
			// The existing boxes turned with the photo. Never block an answer
			// on a second remote detection, or change indices mid-round.
			l.saveSoon()
		} else {
			wctx, cancel := context.WithTimeout(ctx, rotateFaceWait)
			done := l.scanFaces(wctx, it)
			cancel()
			if done {
				l.markDirty()
				l.reclusterSoon()
			}
		}
		// not done (gone, or too slow): the media job looks for them later
		l.media.kickJob(schedule.JobFaces)
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if !known {
		return QuizFace{}, false, nil
	}
	// the faces found again may come in another order: the one at the
	// place of the face asked about
	best, bestIoU := -1, 0.3
	for i, f := range it.Faces {
		if f.Missing || f.Cut() || l.IsNoFace(it.ID, i) {
			continue
		}
		if v := iou(f, want); v >= bestIoU {
			best, bestIoU = i, v
		}
	}
	if best < 0 {
		return QuizFace{}, false, nil
	}
	return quizFace(it, best), true, nil
}
