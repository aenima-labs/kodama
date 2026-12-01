// Package recall is memorome recall behind one interface: a presence, the
// tail of a conversation and a level go in, compiled pages come out.
//
// Level 0 is the fused FTS5 + cosine search memorome_search runs (Fused).
// Deeper levels are registered on Levels by the code that builds them. The
// reply path (harness) only knows the interface, so a waiting recall and a
// background recall job can each be set to any registered level.
package recall

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/aenimalabs/kodama/internal/model/provider"
)

// Roles of an Utterance.
const (
	RoleListener = "listener"
	RoleAgent    = "agent"
)

// Utterance is one thing said in the conversation.
type Utterance struct {
	// Role is RoleListener for the human (donor or listener) and RoleAgent
	// for Kodama.
	Role string
	Text string
}

// Query is one recall request.
type Query struct {
	PresenceID string
	// Tail is the end of the conversation, oldest first. The last entry is
	// the newest utterance. How much of it a level reads is the level's
	// choice.
	Tail []Utterance
	// Level selects the recall implementation. 0 is the fused search.
	Level int
	// K is how many pages to return at most. Zero means DefaultK.
	K int
	// Slug is the presence's directory on the memorome volume. A level that
	// calls a model reads its deployed prompt there.
	Slug string
	// Reader is the session's recall-reader model (models.recall_reader)
	// for a level that reads with a model (level 2). Zero is the
	// deployment's default LLM. Levels that only search ignore it.
	Reader provider.LLMSettings
}

// DefaultK is how many pages one recall returns when Query.K is zero.
const DefaultK = 4

// Page is one recalled compiled page.
type Page struct {
	// ID is the page's row id in the store, when the level knows it.
	ID string
	// Path identifies the page within its presence. cite takes this path.
	Path    string
	Title   string
	Score   float64
	Excerpt string
}

// Recaller returns the pages that the tail of a conversation brings to mind.
// It must honour ctx: a waiting recall is bounded by the reply's deadline
// and a background job by its own timeout.
type Recaller interface {
	Recall(ctx context.Context, q Query) ([]Page, error)
}

// Func adapts a function to Recaller.
type Func func(ctx context.Context, q Query) ([]Page, error)

// Recall calls f.
func (f Func) Recall(ctx context.Context, q Query) ([]Page, error) { return f(ctx, q) }

// ErrLevelUnavailable is returned by Levels for a level nothing registered.
var ErrLevelUnavailable = errors.New("recall level is not available")

// Levels dispatches a query to the Recaller registered for its level. It
// never substitutes another level: a record of a recall at level N must
// mean level N ran.
type Levels struct {
	mu      sync.RWMutex
	byLevel map[int]Recaller
}

// NewLevels returns a dispatcher with level0 at level 0. A nil level0
// leaves level 0 unregistered.
func NewLevels(level0 Recaller) *Levels {
	l := &Levels{byLevel: map[int]Recaller{}}
	if level0 != nil {
		l.byLevel[0] = level0
	}
	return l
}

// Register sets the Recaller for a level, replacing any earlier one.
func (l *Levels) Register(level int, r Recaller) {
	if l == nil || r == nil || level < 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.byLevel[level] = r
}

// Has reports whether a level is registered.
func (l *Levels) Has(level int) bool {
	if l == nil {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.byLevel[level]
	return ok
}

// Available lists the registered levels in ascending order.
func (l *Levels) Available() []int {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]int, 0, len(l.byLevel))
	for level := range l.byLevel {
		out = append(out, level)
	}
	sort.Ints(out)
	return out
}

// Recall runs the query at its level.
func (l *Levels) Recall(ctx context.Context, q Query) ([]Page, error) {
	if l == nil {
		return nil, fmt.Errorf("recall level %d: %w", q.Level, ErrLevelUnavailable)
	}
	l.mu.RLock()
	r, ok := l.byLevel[q.Level]
	l.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("recall level %d: %w", q.Level, ErrLevelUnavailable)
	}
	return r.Recall(ctx, q)
}
