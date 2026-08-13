package agent

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness"
)

func TestSessionRegistry_ByPresence(t *testing.T) {
	r := newSessionRegistry()
	s1 := &liveSession{vs: harness.NewVoiceSession("s1", "p1", "", "donor", harness.VoiceSessionDeps{})}
	s2 := &liveSession{vs: harness.NewVoiceSession("s2", "p1", "", "listener", harness.VoiceSessionDeps{})}
	s3 := &liveSession{vs: harness.NewVoiceSession("s3", "p2", "", "donor", harness.VoiceSessionDeps{})}

	r.register("p1", "s1", s1)
	r.register("p1", "s2", s2)
	r.register("p2", "s3", s3)

	if got := r.sessions("p1"); len(got) != 2 {
		t.Errorf("sessions(p1) = %d, want 2", len(got))
	}
	if got := r.sessions("p2"); len(got) != 1 {
		t.Errorf("sessions(p2) = %d, want 1", len(got))
	}
	if got := r.sessions("unknown"); len(got) != 0 {
		t.Errorf("sessions(unknown) = %d, want 0", len(got))
	}

	r.unregister("p1", "s1")
	if got := r.sessions("p1"); len(got) != 1 {
		t.Errorf("sessions(p1) after unregister = %d, want 1", len(got))
	}
	if got := r.sessions("p1")[0]; got != s2 {
		t.Errorf("remaining p1 session = %v, want s2", got)
	}

	r.unregister("p1", "s2")
	if got := r.sessions("p1"); len(got) != 0 {
		t.Errorf("sessions(p1) after removing last = %d, want 0", len(got))
	}
	if _, ok := r.byPresence["p1"]; ok {
		t.Error("expected empty presence key to be deleted")
	}

	r.unregister("unknown", "nope") // must not panic
}
