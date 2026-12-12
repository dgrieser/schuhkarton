package gallery

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// The frames of videos that faces were found in, kept beside the face crops
// (faces/<key>_t<ms>.jpg): the quick rounds show a video's face on its
// frame, and making one anew takes ffmpeg a second or two on a small
// machine (seeking in the video on the share). The frame searched for faces
// is kept when the faces are found; an older face gets its frame the first
// time it is asked for, or ahead while a quick round is open (WarmFrames).

// frameStore runs one ffmpeg per frame at a time and keeps the warm-up queue.
type frameStore struct {
	mu   sync.Mutex
	runs map[string]*frameRun // frames being made now, by file

	warmOnce sync.Once
	warm     chan frameWant
}

type frameRun struct {
	done chan struct{}
	data []byte
	err  error
}

type frameWant struct {
	id string
	ms int
}

// frameFile is the kept frame of a video at ms milliseconds.
func (l *Library) frameFile(key string, ms int) string {
	return filepath.Join(l.opt.CacheDir, "faces", key[:2], fmt.Sprintf("%s_t%d.jpg", key, ms))
}

// frameFiles are the kept frames of a key, by their milliseconds.
func (l *Library) frameFiles(key string) map[int]string {
	if len(key) < 2 {
		return nil
	}
	paths, _ := filepath.Glob(filepath.Join(l.opt.CacheDir, "faces", key[:2], key+"_t*.jpg"))
	out := map[int]string{}
	for _, p := range paths {
		ms, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), key+"_t"), ".jpg"))
		if err == nil {
			out[ms] = p
		}
	}
	return out
}

// keepFrame stores the frame of a face found in a video (nothing for no data)
// under key, the key the video had when the frame was taken.
func (l *Library) keepFrame(it *Item, key string, ms int, data []byte) {
	if len(data) == 0 || len(key) < 2 {
		return
	}
	p := l.frameFile(key, ms)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := writeFileAtomic(p, data); err != nil {
		l.logf("frame %s at %d ms: %v", it.Rel, ms, err)
	}
}

// pruneFrames removes the kept frames of a key no face is at any more.
func (l *Library) pruneFrames(key string, keep map[int]bool) {
	for ms, p := range l.frameFiles(key) {
		if !keep[ms] {
			os.Remove(p)
		}
	}
}

// FrameJPEG is the frame of a video at ms milliseconds, as a picture (the
// quick rounds show a face found in a video on it). Only for the moments the
// video's faces were found at (FrameMS). Kept once made.
func (l *Library) FrameJPEG(ctx context.Context, it *Item, ms int) ([]byte, error) {
	if it.Kind != Video {
		return nil, errors.New("not a video")
	}
	l.mu.RLock()
	face := false
	for _, f := range it.Faces {
		face = face || FrameMS(f.T) == ms
	}
	key := it.key
	l.mu.RUnlock()
	if !face {
		return nil, errors.New("no face at this moment of the video")
	}
	if len(key) < 2 {
		return nil, errors.New("not ready yet")
	}
	p := l.frameFile(key, ms)
	if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
		return data, nil
	}
	for {
		data, err := l.frames.make(ctx, p, func() ([]byte, error) {
			if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
				return data, nil // made just now
			}
			release, err := decodeSlot(ctx, false)
			if err != nil {
				return nil, err
			}
			defer release()
			data, err := l.videoFrame(ctx, it, float64(ms)/1000, 1600)
			if err != nil {
				return nil, err
			}
			l.mu.RLock()
			same := it.key == key
			l.mu.RUnlock()
			if same { // not kept for a video changed meanwhile
				l.keepFrame(it, key, ms, data)
			}
			return data, nil
		})
		// made for somebody who gave up meanwhile: once more for this one
		if err != nil && ctx.Err() == nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			continue
		}
		return data, err
	}
}

// make runs fn for the frame file p, once at a time: who asks for the same
// frame meanwhile gets its result (or gives up with ctx).
func (s *frameStore) make(ctx context.Context, p string, fn func() ([]byte, error)) ([]byte, error) {
	s.mu.Lock()
	if r, ok := s.runs[p]; ok {
		s.mu.Unlock()
		select {
		case <-r.done:
			return r.data, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.runs == nil {
		s.runs = map[string]*frameRun{}
	}
	r := &frameRun{done: make(chan struct{})}
	s.runs[p] = r
	s.mu.Unlock()
	r.data, r.err = fn()
	s.mu.Lock()
	delete(s.runs, p)
	s.mu.Unlock()
	close(r.done)
	return r.data, r.err
}

// WarmFrames makes the frames of the video faces of a quick round ahead,
// one after another, while the round is answered: shown at once when they
// come. Faces whose frame is kept already cost nothing.
func (l *Library) WarmFrames(faces []QuizFace) {
	if l.bgCtx == nil {
		return
	}
	l.frames.warmOnce.Do(func() {
		l.frames.warm = make(chan frameWant, 64)
		l.bg.Add(1)
		go l.warmLoop(l.bgCtx)
	})
	for _, f := range faces {
		if !f.Video {
			continue
		}
		select {
		case l.frames.warm <- frameWant{f.Item, f.MS}:
		default: // full: the rest is made when asked for
		}
	}
}

func (l *Library) warmLoop(ctx context.Context) {
	defer l.bg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case w := <-l.frames.warm:
			it := l.Get(w.id)
			if it == nil || it.Kind != Video {
				continue
			}
			l.mu.RLock()
			key := it.key
			l.mu.RUnlock()
			if len(key) < 2 || exists(l.frameFile(key, w.ms)) {
				continue
			}
			// for somebody answering a round now, not bulk work: ffmpeg does
			// not wait behind the night's conversions (a viewer asking for
			// the same frame meanwhile waits for this one)
			fctx, cancel := context.WithTimeout(background.WithoutVisitors(ctx), 90*time.Second)
			l.FrameJPEG(fctx, it, w.ms)
			cancel()
		}
	}
}

// frameNeeded tells whether a face of a video may still come up in a quick
// round: not approved (by hand, by a name, or with its whole item) and not
// cut away. Its frame is kept only then.
func frameNeeded(it *Item, f Face, label string) bool {
	return !faceKept(f, approvedLabel(label)) && !it.FacesOK && !f.Cut()
}

// sweepFrames removes the kept frames no quick round will show any more:
// their faces are approved, gone, or the video is. Asked for again (an
// approval undone), a frame is made anew.
func (l *Library) sweepFrames(ctx context.Context) {
	type kept struct {
		key string
		ms  int
	}
	var files = map[kept]string{}
	filepath.WalkDir(filepath.Join(l.opt.CacheDir, "faces"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := strings.TrimSuffix(d.Name(), ".jpg")
		key, t, ok := strings.Cut(name, "_t")
		if !ok || name == d.Name() {
			return nil
		}
		if ms, err := strconv.Atoi(t); err == nil {
			files[kept{key, ms}] = p
		}
		return nil
	})
	if len(files) == 0 || ctx.Err() != nil {
		return
	}
	labels := l.people.labelsCopy()
	need := map[kept]bool{}
	l.mu.RLock()
	for _, it := range l.items {
		if it.Kind != Video || len(it.Faces) == 0 {
			continue
		}
		for i, f := range it.Faces {
			if frameNeeded(it, f, labels[FaceRef{it.ID, i}.key()]) {
				need[kept{it.key, FrameMS(f.T)}] = true
			}
		}
	}
	l.mu.RUnlock()
	n := 0
	for k, p := range files {
		if !need[k] && os.Remove(p) == nil {
			n++
		}
	}
	if n > 0 {
		l.logf("faces: %d frames of approved faces removed", n)
	}
}

// labelsCopy is a copy of all face labels.
func (s *peopleStore) labelsCopy() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.labels))
	for k, v := range s.labels {
		out[k] = v
	}
	return out
}
