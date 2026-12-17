// Package search is recall from the memorome at three depths, behind one
// function that takes a presence, the end of a conversation and a level:
//
//	level 0  the fused search (store.Search: FTS5 + cosine)
//	level 1  level 0 with the facet filters, the cue seed and the link expansion
//	level 2  level 1, then a reader model keeps what the reply needs
//
// Each leg can be switched off (Recaller.Off) to measure what it adds.
// Kodama's reply path registers these levels behind its own recall
// interface (internal/recall).
package search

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
