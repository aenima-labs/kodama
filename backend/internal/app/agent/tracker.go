package agent

import (
	"log/slog"
	"sync"
	"time"
)

// sessionDrain bounds how long Run waits for live voice sessions to finish
// their last writes after its context ends. Cloud Run allows 10 s after
// SIGTERM; a database handoff closes the database right after Run returns.
const sessionDrain = 8 * time.Second

// sessionTracker counts running voice sessions so Run can wait for them
// before the database is closed.
type sessionTracker struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

// start runs fn in a goroutine unless the tracker is closed.
func (t *sessionTracker) start(fn func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		fn()
	}()
	return true
}

// closeAndWait refuses new sessions and waits up to timeout for running ones.
// It reports whether they all finished.
func (t *sessionTracker) closeAndWait(timeout time.Duration) bool {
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
		slog.Warn("agent: voice sessions still running after drain timeout", "timeout", timeout)
		return false
	}
}
