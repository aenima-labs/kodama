package provider

import (
	"encoding/json"
	"testing"
)

func TestProfileSettings_ListenerMemoryRoundTripsAndOverlays(t *testing.T) {
	var s ProfileSettings
	if err := json.Unmarshal([]byte(`{"realtime":{"model":"claude-sonnet-5"},"listener_memory":"session"}`), &s); err != nil {
		t.Fatal(err)
	}
	if !s.SessionOnlyListenerMemory() {
		t.Fatalf("listener_memory=session not decoded: %+v", s)
	}
	// Session start passes the document through JSON to the agent.
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back ProfileSettings
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !back.SessionOnlyListenerMemory() {
		t.Fatalf("lost in the round trip: %s", raw)
	}
	if got := s.Overlay(ProfileSettings{}); !got.SessionOnlyListenerMemory() {
		t.Fatal("an empty overlay dropped listener_memory")
	}
	if got := s.Overlay(ProfileSettings{ListenerMemory: ListenerMemoryRemember}); got.SessionOnlyListenerMemory() {
		t.Fatal("overlay could not switch back to remember")
	}
	if (ProfileSettings{}).SessionOnlyListenerMemory() {
		t.Fatal("default must remember listeners")
	}
}
