package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecallSettings_ModesAndToolDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		settings                  RecallSettings
		waits, background, toolOn bool
	}{
		{RecallSettings{}, false, false, true},
		{RecallSettings{Mode: RecallModeTool}, false, false, true},
		{RecallSettings{Mode: RecallModeWait}, true, false, false},
		{RecallSettings{Mode: RecallModeBackground}, false, true, false},
		{RecallSettings{Mode: RecallModeBoth}, true, true, false},
		{RecallSettings{Mode: RecallModeBackground, Tool: RecallOn}, false, true, true},
		{RecallSettings{Mode: RecallModeWait, Tool: RecallOff}, true, false, false},
	} {
		s := tc.settings
		if s.Waits() != tc.waits || s.Background() != tc.background || s.ToolOn() != tc.toolOn {
			t.Errorf("%+v: waits %v background %v tool %v", s, s.Waits(), s.Background(), s.ToolOn())
		}
		if s.Active() != (tc.waits || tc.background) {
			t.Errorf("%+v: active = %v", s, s.Active())
		}
		if err := s.Validate(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

func TestRecallSettings_ValidateRejects(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]RecallSettings{
		"unknown mode":        {Mode: "blocking"},
		"unknown tool value":  {Mode: RecallModeWait, Tool: "yes"},
		"tool mode, tool off": {Mode: RecallModeTool, Tool: RecallOff},
		"no mode, tool off":   {Tool: RecallOff},
		"negative wait level": {Mode: RecallModeWait, WaitLevel: -1},
		"negative job level":  {Mode: RecallModeBoth, BackgroundLevel: -1},
		"top_k too large":     {Mode: RecallModeWait, TopK: MaxRecallTopK + 1},
		"negative top_k":      {Mode: RecallModeWait, TopK: -1},
		"negative max lag":    {Mode: RecallModeBackground, MaxTurnLag: -1},

		"unknown neighbors value":      {Neighbors: "yes"},
		"neighbors, tools off by mode": {Mode: RecallModeWait, Neighbors: RecallOn},
		"neighbors, tool off":          {Mode: RecallModeBoth, Tool: RecallOff, Neighbors: RecallOn},
	} {
		if err := s.Validate(); err == nil {
			t.Errorf("%s: %+v was accepted", name, s)
		}
	}
}

// memorome_neighbors is off unless a presence turns it on, and is never
// offered without the lookup tools.
func TestRecallSettings_Neighbors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		settings RecallSettings
		want     bool
	}{
		"default":                  {},
		"off":                      {settings: RecallSettings{Neighbors: RecallOff}},
		"off without lookup tools": {settings: RecallSettings{Mode: RecallModeWait, Neighbors: RecallOff}},
		"on":                       {settings: RecallSettings{Neighbors: RecallOn}, want: true},
		"on, wait with tools":      {settings: RecallSettings{Mode: RecallModeWait, Tool: RecallOn, Neighbors: RecallOn}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := tc.settings.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if got := tc.settings.NeighborsOn(); got != tc.want {
				t.Fatalf("NeighborsOn = %v, want %v", got, tc.want)
			}
		})
	}
	// A stored document that skipped validation still offers no walk
	// without a tool to read what it finds.
	if (RecallSettings{Mode: RecallModeWait, Neighbors: RecallOn}).NeighborsOn() {
		t.Fatal("neighbors offered with the lookup tools withheld")
	}

	raw, err := json.Marshal(ProfileSettings{Recall: RecallSettings{Neighbors: RecallOn}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"recall":{"neighbors":"on"}`) {
		t.Fatalf("marshalled = %s", raw)
	}
	var back ProfileSettings
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	// A block that names only neighbors is a named block: it overlays.
	if got := (ProfileSettings{}).Overlay(back).Recall; got != (RecallSettings{Neighbors: RecallOn}) {
		t.Fatalf("overlay = %+v", got)
	}
}

func TestProfileSettings_RecallRoundTripAndOverlay(t *testing.T) {
	t.Parallel()
	// A document without recall stays without it: the zero value is the
	// shipped behaviour and must not appear in stored documents.
	raw, err := json.Marshal(ProfileSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "recall") || strings.Contains(string(raw), "memorizer_jobs") {
		t.Fatalf("zero settings marshal recall or memorizer_jobs: %s", raw)
	}

	var got ProfileSettings
	doc := `{"recall":{"mode":"both","background_level":2,"max_turn_lag":3},"memorizer_jobs":"off"}`
	if err := json.Unmarshal([]byte(doc), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	want := RecallSettings{Mode: RecallModeBoth, BackgroundLevel: 2, MaxTurnLag: 3}
	if got.Recall != want || !got.MemorizerJobsOff() {
		t.Fatalf("decoded recall = %+v, memorizer jobs off = %v", got.Recall, got.MemorizerJobsOff())
	}

	merged := got.Overlay(ProfileSettings{Recall: RecallSettings{Mode: RecallModeWait, WaitLevel: 1, TopK: 6}, MemorizerJobs: RecallOn})
	// A named recall block replaces the stored one whole, so a level can
	// go back to 0.
	want = RecallSettings{Mode: RecallModeWait, WaitLevel: 1, TopK: 6}
	if merged.Recall != want || merged.MemorizerJobsOff() {
		t.Fatalf("overlay = %+v, memorizer jobs off = %v", merged.Recall, merged.MemorizerJobsOff())
	}
	if (ProfileSettings{}).MemorizerJobsOff() {
		t.Fatal("the default must leave memorizer jobs on")
	}
	if validateMemorizerJobs("paused") == nil {
		t.Fatal("memorizer_jobs=paused was accepted")
	}
}
