// Package background coordinates bulk work with requests for the gallery.
package background

import (
	"context"
	"sync"
	"time"
)

// Visitors counts overlapping requests. Workers wait only at boundaries
// where a visitor cannot be waiting for a lock or result held by that worker.
type Visitors struct {
	mu     sync.Mutex
	active int
	idle   chan struct{}
}

func (v *Visitors) Begin() func() {
	v.mu.Lock()
	if v.active == 0 {
		v.idle = make(chan struct{})
	}
	v.active++
	v.mu.Unlock()
	return func() {
		v.mu.Lock()
		v.active--
		if v.active == 0 {
			close(v.idle)
			v.idle = nil
		}
		v.mu.Unlock()
	}
}

type visitorsKey struct{}

func (v *Visitors) Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitorsKey{}, v)
}

// Wait yields background IO until the last visitor finishes or the job's
// window closes. Ordinary contexts (CLI commands and foreground work) pass.
func Wait(ctx context.Context) error {
	return WaitUnless(ctx, nil)
}

// WaitUnless lets a worker continue when the visitor is waiting for this
// very result (for example a browser joining a video being prepared).
func WaitUnless(ctx context.Context, needed <-chan struct{}) error {
	v, _ := ctx.Value(visitorsKey{}).(*Visitors)
	if v != nil {
		for {
			v.mu.Lock()
			idle := v.idle
			v.mu.Unlock()
			if idle == nil {
				break
			}
			select {
			case <-idle:
			case <-needed:
				return ctx.Err()
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return ctx.Err()
}

// Bulk reports whether the caller is working on the library's background queue.
func Bulk(ctx context.Context) bool {
	v, _ := ctx.Value(visitorsKey{}).(*Visitors)
	return v != nil
}

// WithoutVisitors retains the deadline while a worker holds a lock needed by readers.
func WithoutVisitors(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitorsKey{}, (*Visitors)(nil))
}

// AfterFunc runs a deferred bulk write at background priority.
func AfterFunc(delay time.Duration, fn func()) *time.Timer {
	return time.AfterFunc(delay, func() {
		LowerThread()
		fn()
	})
}
