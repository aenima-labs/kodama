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
	"strings"
	"unicode"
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
// Meta / chitchat (friend speaking as themselves — "I …", greetings, thanks)
// and abstention phrasing are allowed without a citation.
func (s *State) RecordToken(token string) error {
	if s.CitedEvidenceID != "" {
		s.tokensSinceCite++
		return nil
	}
	if isWhitespaceOnly(token) {
		return nil
	}
	if isMetaOrChitchat(token) {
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

// isMetaOrChitchat reports whether token is friend self-talk / greeting /
// abstention rather than a factual claim about the donor that needs cite().
func isMetaOrChitchat(token string) bool {
	t := strings.TrimSpace(token)
	if t == "" {
		return true
	}
	lower := strings.ToLower(t)

	// Abstention / uncertainty about the donor (often after abstain tool).
	abstainSnippets := []string{
		"i'm not sure",
		"i am not sure",
		"i don't know",
		"i do not know",
		"they didn't mention",
		"they did not mention",
		"i haven't heard",
		"i have not heard",
	}
	for _, s := range abstainSnippets {
		if strings.Contains(lower, s) {
			return true
		}
	}

	// Friend speaking in first person about themselves (not as the donor).
	if strings.HasPrefix(lower, "i ") ||
		strings.HasPrefix(lower, "i'") ||
		strings.HasPrefix(lower, "i’m") || // curly apostrophe
		strings.HasPrefix(lower, "id ") ||
		strings.HasPrefix(lower, "i'd ") ||
		strings.HasPrefix(lower, "i’d ") {
		return true
	}

	// Bare greetings / acknowledgements with no third-person donor claim.
	greetings := []string{
		"hi", "hello", "hey", "thanks", "thank you", "sure", "of course",
		"good morning", "good afternoon", "good evening",
	}
	// First word (letters only) for short phatic openers.
	first := lower
	for i, r := range lower {
		if unicode.IsSpace(r) || r == ',' || r == '—' || r == '-' || r == '!' || r == '?' || r == '.' {
			first = lower[:i]
			break
		}
	}
	for _, g := range greetings {
		if first == g || lower == g {
			return true
		}
	}
	return false
}
