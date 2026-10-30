// Package provenance implements the provenance-binding state machine.
//
// Factual speech must be preceded by cite() or memorome_read() in the same
// turn. abstain() licenses the spoken hedge for that turn. Other text is
// rejected. The license is the tool call, not the wording of the sentence.
//
// Architecture reference: docs/03-architecture.md §4 Agent harness
package provenance

import (
	"errors"
	"log/slog"
)

// ErrUncitedAssertion is returned when the LLM emits text without cite() or abstain().
var ErrUncitedAssertion = errors.New("provenance: text token emitted without cite() or abstain()")

// State tracks citation and abstention within a single turn.
type State struct {
	// CitedEvidenceID is the evidence id from the most recent cite() or
	// memorome_read() call. Empty means no citation has been made yet this turn.
	CitedEvidenceID string

	// tokensSinceCite counts tokens emitted after the most recent cite().
	tokensSinceCite int

	// abstained is set by abstain(). It licenses the hedge spoken after the call.
	abstained bool
}

// RecordCite records a successful cite() or memorome_read() call.
func (s *State) RecordCite(evidenceID string) {
	s.CitedEvidenceID = evidenceID
	s.tokensSinceCite = 0
	slog.Debug("provenance: cite recorded", "evidence_id", evidenceID)
}

// RecordAbstain records abstain(). Speech after this call is the hedge.
func (s *State) RecordAbstain() {
	s.abstained = true
	slog.Debug("provenance: abstain recorded")
}

// RecordToken validates a text token against the current license.
// Returns ErrUncitedAssertion when the token arrives with neither a citation
// nor an abstention on this turn.
func (s *State) RecordToken(token string) error {
	if s.CitedEvidenceID != "" {
		s.tokensSinceCite++
		return nil
	}
	if s.abstained {
		return nil
	}
	// Allow empty / whitespace-only tokens (streaming artefacts)
	if isWhitespaceOnly(token) {
		return nil
	}
	return ErrUncitedAssertion
}

// Reset clears the state for the next turn.
func (s *State) Reset() {
	s.CitedEvidenceID = ""
	s.tokensSinceCite = 0
	s.abstained = false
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
