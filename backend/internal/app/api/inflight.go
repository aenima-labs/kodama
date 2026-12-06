package api

import (
	"net/http"
	"sync"
	"time"
)

// inflight counts the requests inside the API handler, so Run can wait for
// them before the database closes. After drain it turns new requests away.
type inflight struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

func (t *inflight) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !t.enter() {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "kodama is shutting down", http.StatusServiceUnavailable)
			return
		}
		defer t.wg.Done()
		h.ServeHTTP(w, r)
	})
}

func (t *inflight) enter() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.wg.Add(1)
	return true
}

// drain turns new requests away and waits up to timeout for open ones. It
// reports whether they all finished.
func (t *inflight) drain(timeout time.Duration) bool {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	done := make(chan struct{})
	go func() {
		t.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
