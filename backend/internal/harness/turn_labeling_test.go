package harness_test

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness"
)

// TestTurnRoleAndMode verifies that donor sessions are labeled distinctly
// from listener sessions, since maybePublishMaintainJob and
// pipeline.writeTranscript both key off this to produce accurate raw
// transcripts for every session (see internal/data/schema.sql and docs/09-latency.md
// discussion of the donor-transcript bug this guards against).
func TestTurnRoleAndMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		sessionRole string
		wantRole    string
		wantMode    string
	}{
		{sessionRole: "donor", wantRole: "donor", wantMode: "donation"},
		{sessionRole: "listener", wantRole: "listener", wantMode: "interaction"},
		{sessionRole: "", wantRole: "listener", wantMode: "interaction"}, // defaults to listener
	}

	for _, tc := range tests {
		t.Run(tc.sessionRole, func(t *testing.T) {
			t.Parallel()
			gotRole, gotMode := harness.TurnRoleAndMode(tc.sessionRole)
			if gotRole != tc.wantRole || gotMode != tc.wantMode {
				t.Errorf("TurnRoleAndMode(%q) = (%q, %q), want (%q, %q)",
					tc.sessionRole, gotRole, gotMode, tc.wantRole, tc.wantMode)
			}
		})
	}
}
