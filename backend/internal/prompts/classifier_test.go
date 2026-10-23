package prompts

import (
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
		{name: ClassifierUncitedClaim, word: "clear"},
		{name: ClassifierAddressing, word: "respond"},
		{name: ClassifierTurnComplete, word: "complete"},
		{name: ClassifierSettings, word: "none"},
		{name: ClassifierGreeting, word: "personal_state"},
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
