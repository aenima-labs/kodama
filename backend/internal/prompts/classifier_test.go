package prompts

import (
	"os"
	"strings"
	"testing"
)

func TestClassifierBodies(t *testing.T) {
	t.Parallel()
	if err := CheckName(ClassifierUncitedClaim); err == nil {
		t.Fatal("classifier prompts are not presence templates")
	}
	cases := []struct {
		name string
		word string
	}{
		{name: ClassifierQuestionnaire, word: "respond"},
		{name: ClassifierUncitedClaim, word: "donor_attribution"},
		{name: ClassifierAddressing, word: "respond"},
		{name: ClassifierTurnComplete, word: "complete"},
		{name: ClassifierSettings, word: "none"},
		{name: ClassifierGreeting, word: "personal_state"},
		{name: ClassifierAdvice, word: "financial"},
		{name: ClassifierTour, word: "tour"},
	}
	for _, tc := range cases {
		body, err := Classifier(tc.name)
		if err != nil {
			t.Fatalf("Classifier(%q): %v", tc.name, err)
		}
		if strings.TrimSpace(body) == "" {
			t.Fatalf("Classifier(%q) is empty", tc.name)
		}
		if !strings.Contains(body, tc.word) {
			t.Fatalf("Classifier(%q) missing %q", tc.name, tc.word)
		}
	}
	if _, err := Classifier("friend"); err == nil {
		t.Fatal("expected unknown classifier prompt")
	}
}

func TestUncitedClaimTemplateStripsKDL(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("classifier/uncited-claim.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "{{/* KDL-03 */}}") {
		t.Fatal("source is missing the KDL-03 comment")
	}
	body, err := Classifier(ClassifierUncitedClaim)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "KDL-") || strings.Contains(body, "{{") {
		t.Fatalf("rubric leaked template text: %s", body)
	}
	if !strings.Contains(body, "donor_attribution") || !strings.Contains(body, "systems_explainer") || !strings.Contains(body, "what happened in the donor's life") {
		t.Fatalf("rubric = %s", body)
	}
	msg, err := RenderUncitedClaim(UncitedClaimView{
		Turn:     "Can you explain cryptocurrency staking the way Elias would have explained it?",
		Draft:    "He would have called it a locked deposit.",
		Searched: true,
		Queries:  []string{"cryptocurrency staking"},
		Cited:    []string{"compiled/themes/honesty.md"},
		Hits: []UncitedHit{{
			Path:    "compiled/themes/honesty.md",
			Score:   0.42,
			Excerpt: "He kept his word.",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{
		"cryptocurrency staking",
		"locked deposit",
		"searched: true",
		"compiled/themes/honesty.md",
		"0.420",
		"He kept his word.",
		"not an undemonstrated subject",
	} {
		if !strings.Contains(msg, needle) {
			t.Fatalf("user message missing %q: %s", needle, msg)
		}
	}
}
