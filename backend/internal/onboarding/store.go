package onboarding

import (
	"context"
	"time"
)

// State is the persisted per-presence onboarding position: which graph
// version they are pinned to (so a later definition change never
// invalidates an in-flight journey — see the worklog's contrast with
// social-pro's runtime fixHistory() repair) and which section they are in.
// The section's call stack (see StackStore) carries the node-level position
// within that section.
type State struct {
	PresenceID   string
	GraphVersion int
	Section      string
	UpdatedAt    time.Time
}

// StateStore persists State. GetState returns ok=false (not an error) when
// no row exists yet — the caller (Engine.ensureInitialized) treats that as
// "first time," not a fault.
type StateStore interface {
	GetState(ctx context.Context, presenceID string) (State, bool, error)
	SetState(ctx context.Context, st State) error
}

// StackStore persists the explicit call stack for one presence's current
// section, bottom-of-stack (the linear frontier) first. Replacing the whole
// stack on every write (rather than separate push/pop calls) keeps the
// storage contract trivial and avoids any ambiguity about ordering under
// concurrent writes from the same session — see the no-in-memory-state rule:
// a second agent-worker process reading this table mid-session would see
// exactly the same stack a first process would.
type StackStore interface {
	GetStack(ctx context.Context, presenceID string) ([]string, error)
	SetStack(ctx context.Context, presenceID string, nodeIDs []string) error
}

// FactStore persists onboarding_facts as an append-only log (matching the
// memorome_log/conversations convention elsewhere in this codebase) — GetFacts
// resolves "current value" as the most recently recorded row per key, but
// the history is never overwritten, so a full audit of what was recorded
// when and from what source (voice vs. form) is always available.
type FactStore interface {
	RecordFact(ctx context.Context, presenceID, sessionID, key, value, source string) error
	GetFacts(ctx context.Context, presenceID string) (Facts, error)
}

// VisitOutcome is the terminal state of a node visit.
type VisitOutcome string

const (
	OutcomeCompleted VisitOutcome = "completed"
	OutcomeSkipped   VisitOutcome = "skipped"
	OutcomeAbandoned VisitOutcome = "abandoned"
)

// VisitStore records onboarding_node_visits: EnterNode is called whenever a
// node becomes the top of the call stack (by initial section entry, by a
// digression push, or by advancing along an edge), ExitNode when it stops
// being the top for any reason. This single table is what answers "where is
// this donor," "how long did stage X take," and "how were nodes traversed"
// as first-class rows — no reconstruction from turn logs required.
//
// ExitNode closes the most recently opened (exited_at IS NULL) visit row for
// (presenceID, nodeID) rather than taking a visit-id handle, so the engine
// never has to carry visit-id state across a push/pop pair — any process can
// close the currently-open visit for a node purely from the persisted state,
// which is the same "a second process sees the same thing" property the
// no-in-memory-state rule asks for.
type VisitStore interface {
	EnterNode(ctx context.Context, presenceID, sessionID, nodeID, section string) error
	ExitNode(ctx context.Context, presenceID, nodeID string, outcome VisitOutcome) error
}

// ResponseStore persists questionnaire_responses. RecordResponse upserts —
// unlike FactStore, a later answer to the same item replaces the earlier one
// (the donor corrected themselves, or answered by voice after starting the
// form, or vice versa) rather than accumulating history, since only the
// current answer feeds L1 scoring.
type ResponseStore interface {
	RecordResponse(ctx context.Context, presenceID, instrumentID, itemID, response, source, sessionID string) error
	// CountResponses returns how many distinct items have a recorded
	// response for this presence+instrument, used to detect completion
	// against Instrument.ItemCount()/Module.QuestionCount().
	CountResponses(ctx context.Context, presenceID, instrumentID string) (int, error)
	// GetResponses returns the current answer per item_id for this
	// presence+instrument. Missing items are simply absent from the map.
	GetResponses(ctx context.Context, presenceID, instrumentID string) (map[string]string, error)
}
