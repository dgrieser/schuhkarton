//go:build unix

package gallery

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The fake encoder publishes a prefix, then waits for a signal. This
// makes a disconnect, overlapping reads and a failed exit deterministic.
func TestSharedVideoEncode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ENCODE_TEST_DIR", dir)
	ff := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ff, []byte(`#!/bin/sh
for arg do last="$arg"; done
archive=${last#*]}
archive=${archive%%|*}
archive="$PWD/$archive"
cd "$ENCODE_TEST_DIR" || exit 1
echo start >> calls
printf first
while [ ! -e release ]; do sleep 0.02; done
[ ! -e fail ] || exit 1
printf last
printf indexed > "$archive"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	l := &Library{opt: Options{CacheDir: dir, Roots: []Root{{Name: "B", Path: dir}}, FFmpeg: ff, Transcode: true}}
	l.media = newMediaGen(l)
	it := &Item{RootName: "B", Rel: "test.mov", key: "abcd", Kind: Video, Codec: "hvc1"}
	final := l.CachePath(it, VarH264)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	firstCtx, leave := context.WithCancel(ctx)
	defer leave()
	firstRead, firstWrite := io.Pipe()
	defer firstRead.Close()
	first := make(chan error, 1)
	go func() {
		err := l.StreamH264(firstCtx, it, firstWrite)
		firstWrite.CloseWithError(err)
		first <- err
	}()
	prefix := make([]byte, 5)
	if _, err := io.ReadFull(firstRead, prefix); err != nil || string(prefix) != "first" {
		t.Fatalf("live prefix %q: %v", prefix, err)
	}
	second := make(chan error, 1)
	read, write := io.Pipe()
	go func() {
		err := l.StreamH264(ctx, it, write)
		write.CloseWithError(err)
		second <- err
	}()
	if _, err := io.ReadFull(read, prefix); err != nil || string(prefix) != "first" {
		t.Fatalf("joined prefix %q: %v", prefix, err)
	}
	leave()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first disconnect: %v", err)
	}
	if exists(final) {
		t.Fatal("partial cache hit")
	}
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tail, err := io.ReadAll(read)
	if err != nil || string(tail) != "last" {
		t.Fatalf("remaining viewer %q: %v", tail, err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(final)
	if err != nil || string(data) != "indexed" {
		t.Fatalf("completed file %q: %v", data, err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if string(calls) != "start\n" {
		t.Fatalf("duplicate encoder: %q", calls)
	}
	if err := os.Remove(final); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.StreamH264(ctx, it, io.Discard); err == nil || exists(final) {
		t.Fatal("failed encode published")
	}
	os.Remove(filepath.Join(dir, "fail"))
	os.Remove(filepath.Join(dir, "release"))

	// Preparation pauses its next write for an unrelated page request.
	// Opening the very same video must release that pause immediately.
	finish := l.Visitors.Begin()
	defer finish()
	prepared := make(chan error, 1)
	go func() { prepared <- l.prepareCopy(l.Visitors.Background(ctx), it, l.prepareVariant(it)) }()
	for {
		calls, _ = os.ReadFile(filepath.Join(dir, "calls"))
		if bytes.Count(calls, []byte("start")) == 3 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	os.WriteFile(filepath.Join(dir, "release"), nil, 0o600)
	var got bytes.Buffer
	if err := l.StreamH264(ctx, it, &got); err != nil || got.String() != "firstlast" {
		t.Fatalf("promotion %q: %v", got.String(), err)
	}
	if err := <-prepared; err != nil {
		t.Fatal(err)
	}
	if files, _ := filepath.Glob(final + ".tmp-*"); len(files) != 0 {
		t.Fatalf("temp files: %v", files)
	}
	calls, _ = os.ReadFile(filepath.Join(dir, "calls"))
	if bytes.Count(calls, []byte("start")) != 3 {
		t.Fatalf("preparation not shared: %q", calls)
	}
}
