package harness

import (
	"context"
	"testing"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

func questionnaireIntroDefinition() *onboarding.Definition {
	inst := &onboarding.Instrument{
		ID:    "hexaco-pi-r",
		Items: []onboarding.InstrumentItem{{ID: 1, Text: "q1"}},
	}
	sec := &onboarding.SectionGraph{
		ID:    "questionnaire",
		Entry: "l1_session_1_intro",
		Nodes: []onboarding.Node{
			{
				ID:        "l1_session_1_intro",
				Type:      "say",
				Goal:      "Introduce the first sitting.",
				Skippable: true,
				Next:      []onboarding.Edge{{To: "hexaco_form"}},
			},
			{
				ID:      "hexaco_form",
				Type:    "form",
				Bank:    "instrument",
				Ref:     "hexaco-pi-r",
				Goal:    "The donor answers on the form.",
				Success: &onboarding.Predicate{Fact: "instrument.hexaco-pi-r.complete", Op: "is_set"},
			},
		},
	}
	return &onboarding.Definition{
		Version:     1,
		SectionIDs:  []string{"questionnaire"},
		Sections:    map[string]*onboarding.SectionGraph{"questionnaire": sec},
		Instruments: map[string]*onboarding.Instrument{"hexaco-pi-r": inst},
		Modules:     map[string]*onboarding.Module{},
		Facts: map[string]onboarding.Fact{
			"instrument.hexaco-pi-r.complete": {Key: "instrument.hexaco-pi-r.complete", Type: "bool"},
		},
	}
}

func TestOnboardingProgressPayload_SkippableIntroCarriesFormRef(t *testing.T) {
	eng := newMemEngine(questionnaireIntroDefinition())
	ctx := context.Background()
	payload, err := onboardingProgressPayload(ctx, eng, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if payload["complete"] != false || payload["section"] != "questionnaire" {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["node_id"] != "l1_session_1_intro" || payload["node_type"] != "say" {
		t.Fatalf("expected the intro say, got %#v", payload)
	}
	if payload["ref"] != "hexaco-pi-r" || payload["total"] != 1 {
		t.Fatalf("expected the upcoming form on the intro, got %#v", payload)
	}
}

func TestOnboardingProgressPayload_FormNode(t *testing.T) {
	eng := newMemEngine(questionnaireIntroDefinition())
	ctx := context.Background()
	if _, err := eng.SkipNode(ctx, "p1", "s1", "l1_session_1_intro"); err != nil {
		t.Fatal(err)
	}
	payload, err := onboardingProgressPayload(ctx, eng, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if payload["node_id"] != "hexaco_form" || payload["node_type"] != "form" || payload["ref"] != "hexaco-pi-r" {
		t.Fatalf("payload = %#v", payload)
	}
}
