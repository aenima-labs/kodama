package provenance_test

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/provenance"
)

func TestValidator(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		actions []func(*provenance.State) error
		wantErr bool
	}{
		"token_after_cite_is_allowed": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { s.RecordCite("ev-001"); return nil },
				func(s *provenance.State) error { return s.RecordToken("He worked") },
			},
		},
		"token_without_cite_is_rejected": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { return s.RecordToken("He worked") },
			},
			wantErr: true,
		},
		"whitespace_token_without_cite_is_allowed": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { return s.RecordToken("  ") },
			},
		},
		"reset_clears_citation": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { s.RecordCite("ev-001"); return nil },
				func(s *provenance.State) error { s.Reset(); return nil },
				func(s *provenance.State) error { return s.RecordToken("He worked") },
			},
			wantErr: true,
		},
		"hedge_after_abstain_is_allowed": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { s.RecordAbstain(); return nil },
				func(s *provenance.State) error {
					return s.RecordToken("I don’t have reliable information about Elias’s favorite color.")
				},
			},
		},
		"reset_clears_abstain": {
			actions: []func(*provenance.State) error{
				func(s *provenance.State) error { s.RecordAbstain(); return nil },
				func(s *provenance.State) error { s.Reset(); return nil },
				func(s *provenance.State) error { return s.RecordToken("I don’t have that.") },
			},
			wantErr: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var state provenance.State
			var lastErr error
			for _, act := range tc.actions {
				if err := act(&state); err != nil {
					lastErr = err
				}
			}
			if tc.wantErr && lastErr == nil {
				t.Error("expected error, got nil")
			}
			if !tc.wantErr && lastErr != nil {
				t.Errorf("unexpected error: %v", lastErr)
			}
		})
	}
}
