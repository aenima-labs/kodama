// Package provenance implements the provenance-binding state machine.
//
// Every non-meta assertion the LLM emits must be preceded by a cite() tool call
// in the same inner-loop iteration. The Validator inspects the LLM event stream
// and enforces this constraint.
//
// Architecture reference: docs/03-architecture.md §4 Agent harness
package provenance

import (
	"errors"
	"log/slog"
)

// ErrUncitedAssertion is returned when the LLM emits text without a prior cite().
var ErrUncitedAssertion = errors.New("provenance: text token emitted without cite() tool call")

// State tracks citation within a single inner-loop iteration.
type State struct {
	// CitedEvidenceID is the evidence_id from the most recent cite() call.
	// Empty means no citation has been made yet this iteration.
	CitedEvidenceID string

	// tokensSinceCite counts tokens emitted after the most recent cite().
	tokensSinceCite int
}

// RecordCite records a successful cite() tool call.
func (s *State) RecordCite(evidenceID string) {
	s.CitedEvidenceID = evidenceID
	s.tokensSinceCite = 0
	slog.Debug("provenance: cite recorded", "evidence_id", evidenceID)
}

// RecordToken validates a text token against the current citation state.
// Returns ErrUncitedAssertion if the token arrives without a prior cite().
// Meta-assertions (sentences starting with "I " or similar abstention phrases)
// are allowed without a citation.
func (s *State) RecordToken(token string) error {
	if s.CitedEvidenceID != "" {
		s.tokensSinceCite++
		return nil
	}
	// Allow empty / whitespace-only tokens (streaming artefacts)
	if isWhitespaceOnly(token) {
		return nil
	}
	return ErrUncitedAssertion
}

// Reset clears the state for the next inner-loop iteration.
func (s *State) Reset() {
	s.CitedEvidenceID = ""
	s.tokensSinceCite = 0
}

// HasCitation returns true if a cite() call has been made this iteration.
func (s *State) HasCitation() bool {
	return s.CitedEvidenceID != ""
}

func isWhitespaceOnly(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}
