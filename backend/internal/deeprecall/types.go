// Package deeprecall is recall from the memorome at three depths, behind one
// function that takes a presence, the end of a conversation and a level:
//
//	level 0  the reply path's fused search (recall.Fused: FTS5 + cosine RRF)
//	level 1  level 0 with the facet filters and the link expansion (W-009)
//	level 2  level 1, then a reader model keeps what the reply needs
//
// The shapes match the recall-placement interface (internal/recall on that
// branch: Utterance, Query, Page, Recaller), so a level registers there with
// a one-line adapter.
package deeprecall

// Utterance is one turn of the conversation.
type Utterance struct {
	Role string // RoleListener or RoleAgent
	Text string
}

// Roles of an utterance.
const (
	RoleListener = "listener"
	RoleAgent    = "agent"
)

// DefaultK is how many pages a reply loads.
const DefaultK = 4
