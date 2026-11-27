package pipeline

import (
	"errors"
	"log/slog"
	"sync"
)

// A donation pass fails when it writes no page (the donor's session has
// something to file, and a model's writes can all be refused or lost) or when
// tool calls are still lost after asking the model for them again. The session
// stays unmaintained and the scanner tries it again.
//
// maxIncompletePasses bounds those retries, because each is a full model pass
// and a session with nothing in it to file would otherwise be compiled on every
// scan forever. The count lives in this process: after the last attempt the
// session is left alone, still unmaintained, until the worker restarts.
const maxIncompletePasses = 3

// maxResends is how many times one pass asks again for lost tool calls.
const maxResends = 2

const resendPrompt = "%d of your tool calls could not be read, so they changed nothing: what they would have written is missing. Send those memorome_write and memorome_append calls again now, one call per reply, each with its path and its content as complete quoted strings. Do not repeat a call that returned ok."

var errLostCalls = errors.New("memorizer lost tool calls")

type passCounter struct {
	mu sync.Mutex
	n  map[string]int
}

var incompletePasses = &passCounter{n: map[string]int{}}

func (c *passCounter) record(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[sessionID]++
	if c.n[sessionID] == maxIncompletePasses {
		slog.Error("memorizer: giving up on a session whose passes stayed incomplete; it stays unmaintained until the worker restarts",
			"session_id", sessionID, "passes", maxIncompletePasses)
	}
}

func (c *passCounter) exhausted(sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[sessionID] >= maxIncompletePasses
}
