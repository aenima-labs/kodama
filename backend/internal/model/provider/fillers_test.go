package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFillerSettings_OmittedWhenUnsetAndRoundTrips(t *testing.T) {
	raw, err := json.Marshal(ProfileSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fillers") {
		t.Fatalf("an unset fillers object must stay out of stored documents: %s", raw)
	}
	in := ProfileSettings{Fillers: FillerSettings{Level: FillerLevelHeavy, AfterMs: 900}}
	raw, _ = json.Marshal(in)
	var out ProfileSettings
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Fillers != in.Fillers {
		t.Fatalf("round trip: %+v from %s", out.Fillers, raw)
	}
}

func TestFillerSettings_OverlayAndValidate(t *testing.T) {
	base := ProfileSettings{Fillers: FillerSettings{Level: FillerLevelLight, AfterMs: 2000}}
	got := base.Overlay(ProfileSettings{Fillers: FillerSettings{Level: FillerLevelOff}}).Fillers
	if got.Level != FillerLevelOff || got.AfterMs != 2000 {
		t.Fatalf("overlay = %+v", got)
	}
	for _, ok := range []FillerSettings{{}, {Level: FillerLevelNormal}, {AfterMs: MaxFillerAfterMs}} {
		if err := ok.Validate(); err != nil {
			t.Fatalf("%+v rejected: %v", ok, err)
		}
	}
	for _, bad := range []FillerSettings{{Level: "loud"}, {AfterMs: -1}, {AfterMs: MaxFillerAfterMs + 1}} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("%+v accepted", bad)
		}
	}
}
