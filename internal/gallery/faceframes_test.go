package gallery

import (
	"bytes"
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestKeptFrames(t *testing.T) {
	l, _ := testLib(t, "v.jpg")
	it := byRel(l, "v.jpg")
	l.mu.Lock()
	it.Kind = Video
	it.Faces = []Face{{T: 1.5}, {T: 3.25}}
	key := it.key
	l.mu.Unlock()

	l.keepFrame(it, key, FrameMS(1.5), []byte("frame-a"))
	l.keepFrame(it, key, FrameMS(3.25), []byte("frame-b"))
	l.keepFrame(it, key, 9000, []byte("old"))
	if got := len(l.frameFiles(key)); got != 3 {
		t.Fatalf("frames kept: %d", got)
	}

	// a kept frame comes without ffmpeg
	data, err := l.FrameJPEG(context.Background(), it, FrameMS(1.5))
	if err != nil || !bytes.Equal(data, []byte("frame-a")) {
		t.Fatalf("kept frame: %q %v", data, err)
	}
	// no face there: nothing
	if _, err := l.FrameJPEG(context.Background(), it, 9000); err == nil {
		t.Fatal("frame without a face was served")
	}

	l.pruneFrames(key, map[int]bool{FrameMS(1.5): true, FrameMS(3.25): true})
	if fs := l.frameFiles(key); len(fs) != 2 || fs[9000] != "" {
		t.Fatalf("after prune: %v", fs)
	}

	// a new key (the file changed in place): the frames move along
	l.mu.Lock()
	it.MTime++
	l.mu.Unlock()
	l.rekey(it, key, 0)
	l.mu.RLock()
	newKey := it.key
	l.mu.RUnlock()
	if newKey == key || len(l.frameFiles(key)) != 0 || len(l.frameFiles(newKey)) != 2 {
		t.Fatalf("rekey: old %v new %v", l.frameFiles(key), l.frameFiles(newKey))
	}
	if b, _ := os.ReadFile(l.frameFile(newKey, FrameMS(3.25))); string(b) != "frame-b" {
		t.Fatalf("moved frame: %q", b)
	}

	l.removeDerivatives(newKey, 0, it.Kind)
	if fs := l.frameFiles(newKey); len(fs) != 0 {
		t.Fatalf("after removal: %v", fs)
	}
}

func TestFrameMakeOnce(t *testing.T) {
	var s frameStore
	var runs atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			data, err := s.make(context.Background(), "p", func() ([]byte, error) {
				runs.Add(1)
				time.Sleep(50 * time.Millisecond)
				return []byte("x"), nil
			})
			if err != nil || string(data) != "x" {
				t.Errorf("make: %q %v", data, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Fatalf("made %d times", n)
	}
}

func TestSweepFrames(t *testing.T) {
	l, _ := testLib(t, "v.jpg")
	it := byRel(l, "v.jpg")
	l.mu.Lock()
	it.Kind = Video
	it.Faces = []Face{{T: 1}, {T: 2, OK: true}, {T: 3}}
	key := it.key
	l.mu.Unlock()
	for _, ms := range []int{1000, 2000, 3000, 4000} {
		l.keepFrame(it, key, ms, []byte("f"))
	}
	l.keepFrame(it, "ffffffffffffffffffff", 1000, []byte("gone")) // a video no longer there
	l.people.mu.Lock()
	l.people.labels[FaceRef{it.ID, 2}.key()] = "Anna" // named by hand: approved
	l.people.mu.Unlock()

	l.sweepFrames(context.Background())
	fs := l.frameFiles(key)
	if len(fs) != 1 || fs[1000] == "" {
		t.Fatalf("left: %v", fs)
	}
	if len(l.frameFiles("ffffffffffffffffffff")) != 0 {
		t.Fatal("frame of a missing video kept")
	}

	// the whole item approved: none needed
	l.mu.Lock()
	it.FacesOK = true
	l.mu.Unlock()
	l.sweepFrames(context.Background())
	if fs := l.frameFiles(key); len(fs) != 0 {
		t.Fatalf("left after approval: %v", fs)
	}
}
