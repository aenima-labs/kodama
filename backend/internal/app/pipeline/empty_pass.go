package pipeline

import (
	"log/slog"
	"sync"
)

// A donation pass that writes no page fails: the donor's session has something
// to file, and a model's write can vanish without an error (Ollama drops a
// tool call it cannot parse) or be refused by the write guard. The session
// stays unmaintained and the scanner tries it again.
//
// maxEmptyPasses bounds those retries, because each is a full model pass and a
// session with nothing in it to file would otherwise be compiled on every scan
// forever. The count lives in this process: after the last attempt the session
// is left alone, still unmaintained, until the worker restarts.
const maxEmptyPasses = 3

type emptyPassCounter struct {
	mu sync.Mutex
	n  map[string]int
}

var emptyPasses = &emptyPassCounter{n: map[string]int{}}

func (c *emptyPassCounter) record(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[sessionID]++
	if c.n[sessionID] == maxEmptyPasses {
		slog.Error("memorizer: giving up on a session whose passes wrote no page; it stays unmaintained until the worker restarts",
			"session_id", sessionID, "passes", maxEmptyPasses)
	}
}

func (c *emptyPassCounter) exhausted(sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[sessionID] >= maxEmptyPasses
}
