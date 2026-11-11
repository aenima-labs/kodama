// Package thoughts is the backthought runtime (docs/12-cognition.md §4).
//
// A backthought is a background job that looks at a live conversation and
// writes one snapshot to the thought blackboard (data.ThoughtStore). The
// reply path reads the latest snapshot and never waits for a job: Trigger
// returns before any work starts.
//
// Jobs are started in this process from the session that saved the turn.
// The claim on the blackboard is atomic, so a later JetStream consumer or
// scanner can hand out the same jobs without two workers writing one key.
package thoughts

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// Job is one request to refresh the snapshots of a conversation after a turn
// was saved. TurnSeq is the number of utterances saved in the conversation
// at that moment, the human's and Kodama's both counted.
type Job struct {
	ConversationID string
	PresenceID     string
	TurnSeq        int
	// TopK is how many pages a recall kind keeps. Zero uses the kind's default.
	TopK int
}

// Backthought is one kind of background job.
type Backthought interface {
	// Kind is the blackboard key next to the conversation id.
	Kind() string
	// Priority is stored with the snapshot for the reader's budget.
	Priority() int
	// Freshness is how long a snapshot may be read. Zero means no expiry;
	// the turn-lag rule on the read side still applies.
	Freshness() time.Duration
	// Timeout bounds one run.
	Timeout() time.Duration
	// Think computes the snapshot body (YAML) for the job.
	Think(ctx context.Context, job Job) (string, error)
}

// Runtime starts backthoughts and writes their snapshots.
type Runtime struct {
	store data.ThoughtStore
	kinds []Backthought

	mu   sync.Mutex
	keys map[string]*keyState
	wg   sync.WaitGroup
}

// keyState serializes the jobs of one (conversation, kind). A job that
// arrives while one runs replaces any job still waiting: only the newest
// turn is worth computing.
type keyState struct {
	next *Job
}

// NewRuntime returns a runtime that runs every given kind on each trigger.
func NewRuntime(store data.ThoughtStore, kinds ...Backthought) *Runtime {
	return &Runtime{store: store, kinds: kinds, keys: map[string]*keyState{}}
}

// Trigger schedules every kind for the job and returns at once. It never
// runs a backthought on the caller's goroutine and never blocks on one.
func (r *Runtime) Trigger(job Job) {
	if r == nil || r.store == nil || job.ConversationID == "" {
		return
	}
	for _, kind := range r.kinds {
		r.schedule(kind, job)
	}
}

func (r *Runtime) schedule(kind Backthought, job Job) {
	key := job.ConversationID + "\x00" + kind.Kind()
	r.mu.Lock()
	if state, running := r.keys[key]; running {
		queued := job
		state.next = &queued
		r.mu.Unlock()
		return
	}
	r.keys[key] = &keyState{}
	r.wg.Add(1)
	r.mu.Unlock()

	go func() {
		defer r.wg.Done()
		for current := job; ; {
			r.run(kind, current)
			r.mu.Lock()
			state := r.keys[key]
			if state.next == nil {
				delete(r.keys, key)
				r.mu.Unlock()
				return
			}
			current = *state.next
			state.next = nil
			r.mu.Unlock()
		}
	}()
}

// run claims, computes and writes one snapshot. A failed run writes
// nothing, so the last ready snapshot stays until the reader's staleness
// rule drops it.
func (r *Runtime) run(kind Backthought, job Job) {
	// The session's turn context is cancelled when the turn ends. A
	// backthought outlives the turn, so it runs on its own context.
	ctx, cancel := context.WithTimeout(context.Background(), kind.Timeout())
	defer cancel()
	start := time.Now()

	claim, ok, err := r.store.Claim(ctx, job.ConversationID, kind.Kind(), job.TurnSeq)
	if err != nil {
		slog.Warn("backthought: claim failed", "kind", kind.Kind(), "conversation", job.ConversationID, "err", err)
		return
	}
	if !ok {
		return
	}
	body, err := kind.Think(ctx, job)
	if err != nil {
		slog.Warn("backthought: failed", "kind", kind.Kind(), "conversation", job.ConversationID,
			"turn_seq", job.TurnSeq, "err", err)
		return
	}
	var expires time.Time
	if ttl := kind.Freshness(); ttl > 0 {
		expires = time.Now().Add(ttl)
	}
	written, err := r.store.Complete(ctx, claim, kind.Priority(), body, expires)
	if err != nil {
		slog.Warn("backthought: write failed", "kind", kind.Kind(), "conversation", job.ConversationID, "err", err)
		return
	}
	slog.Info("backthought",
		"kind", kind.Kind(),
		"conversation", job.ConversationID,
		"turn_seq", job.TurnSeq,
		"generation", claim.Generation,
		"written", written,
		"elapsed_ms", time.Since(start).Milliseconds(),
	)
}

// Wait blocks until every scheduled job has finished. Tests and shutdown
// use it. The reply path does not.
func (r *Runtime) Wait() {
	if r == nil {
		return
	}
	r.wg.Wait()
}
