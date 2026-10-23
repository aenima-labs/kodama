package prompts

import (
	"embed"
	"fmt"
	"strings"
)

const (
	ClassifierQuestionnaire = "questionnaire"
	ClassifierUncitedClaim  = "uncited-claim"
	ClassifierAddressing    = "addressing"
	ClassifierTurnComplete  = "turn-complete"
	ClassifierSettings      = "settings"
	ClassifierGreeting      = "greeting"
)

// classifierNames is the closed set of gate prompts. They are not in Names:
// a presence does not version or deploy them.
var classifierNames = []string{
	ClassifierQuestionnaire,
	ClassifierUncitedClaim,
	ClassifierAddressing,
	ClassifierTurnComplete,
	ClassifierSettings,
	ClassifierGreeting,
}

//go:embed classifier/*.md
var classifierFS embed.FS

// Classifier returns the embedded gate prompt for name.
// A trailing newline is stripped. A trailing space is kept.
func Classifier(name string) (string, error) {
	known := false
	for _, n := range classifierNames {
		if n == name {
			known = true
			break
		}
	}
	if !known {
		return "", fmt.Errorf("unknown classifier prompt %q", name)
	}
	b, err := classifierFS.ReadFile("classifier/" + name + ".md")
	if err != nil {
		return "", fmt.Errorf("classifier prompt %q: %w", name, err)
	}
	body := strings.TrimRight(string(b), "\r\n")
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("classifier prompt %q is empty", name)
	}
	return body, nil
}
