package gallery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A service that allows a few requests per window: requests wait for the
// next window instead of getting 429, and a 429 anyway is sent again.
func TestRateBudget(t *testing.T) {
	defer func(w, u time.Duration) { rateWindow, rateUnknown = w, u }(rateWindow, rateUnknown)
	// a window long enough that a busy CI runner's scheduling delays stay small
	rateWindow, rateUnknown = time.Second, time.Second
	const perWindow = 10
	var mu sync.Mutex
	start, used := time.Now(), 0
	var got429, served atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if time.Since(start) >= rateWindow {
			start, used = time.Now(), 0
		}
		used++
		left := perWindow - used
		mu.Unlock()
		w.Header().Set("x-ratelimit-user-limit-requests", strconv.Itoa(perWindow))
		w.Header().Set("x-ratelimit-user-remaining-requests", strconv.Itoa(max(0, left)))
		if left < 0 {
			got429.Add(1)
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"Rate limit exceeded"}}`))
			return
		}
		served.Add(1)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := newAIClient(AIOptions{URL: srv.URL, Key: "k"})
	var wg sync.WaitGroup
	errs := make(chan error, 30)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				var out map[string]any
				if err := c.send(context.Background(), "POST", "/x", "application/json", []byte(`{}`), &out); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("request failed: %v", err)
	}
	if served.Load() != 30 {
		t.Errorf("served %d of 30", served.Load())
	}
	// without the budget most of the 30 hit 429; with it a few: this server
	// starts its window with the first request after the last one ended
	t.Logf("429: %d", got429.Load())
	if n := got429.Load(); n > 8 {
		t.Errorf("%d answers were 429", n)
	}
}

// Always 429: given up after a few tries, so the job pauses.
func TestRateBudgetGivesUp(t *testing.T) {
	defer func(u time.Duration) { rateUnknown = u }(rateUnknown)
	rateUnknown = 10 * time.Millisecond
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"Rate limit exceeded"}}`))
	}))
	defer srv.Close()
	c := newAIClient(AIOptions{URL: srv.URL})
	var out map[string]any
	err := c.send(context.Background(), "POST", "/x", "application/json", []byte(`{}`), &out)
	if !rateLimited(err) || calls.Load() != int64(rateRetries) {
		t.Errorf("err %v after %d calls", err, calls.Load())
	}
}
