package prompts

import (
	"embed"
	"fmt"
	"strings"
	"text/template"
)

const (
	ClassifierQuestionnaire = "questionnaire"
	ClassifierUncitedClaim  = "uncited-claim"
	ClassifierAddressing    = "addressing"
	ClassifierTurnComplete  = "turn-complete"
	ClassifierSettings      = "settings"
	ClassifierGreeting      = "greeting"
	ClassifierAdvice        = "advice"
	// ClassifierTour asks whether a listener wants the "how it works" tour
	// (harness/tour.go). Only presences with a tour script run it.
	ClassifierTour = "tour"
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
	ClassifierAdvice,
	ClassifierTour,
}

//go:embed classifier/*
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
	if name == ClassifierUncitedClaim {
		rendered, err := executeClassifier("uncited-claim.md", body, struct{}{})
		if err != nil {
			return "", fmt.Errorf("classifier prompt %q: %w", name, err)
		}
		if strings.TrimSpace(rendered) == "" {
			return "", fmt.Errorf("classifier prompt %q is empty", name)
		}
		return rendered, nil
	}
	return body, nil
}

// UncitedHit is one memorome_search hit already recorded on the turn.
type UncitedHit struct {
	Path    string
	Score   float64
	Excerpt string
}

// UncitedPage is a memorome page the guide already had before this turn.
type UncitedPage struct {
	Path    string
	Excerpt string
}

// UncitedClaimView is the user message for the uncited-claim classifier.
// Brief and Earlier are what the guide already knew before this turn: the
// donor synthesis in its brief and the pages it cited or read on earlier
// turns of this session.
type UncitedClaimView struct {
	Turn      string
	Draft     string
	Searched  bool
	Abstained bool
	Queries   []string
	Cited     []string
	Hits      []UncitedHit
	Brief     string
	Earlier   []UncitedPage
}

// RenderUncitedClaim executes the user-message template.
func RenderUncitedClaim(view UncitedClaimView) (string, error) {
	b, err := classifierFS.ReadFile("classifier/uncited-claim.tmpl")
	if err != nil {
		return "", fmt.Errorf("uncited-claim user template: %w", err)
	}
	return executeClassifier("uncited-claim.tmpl", string(b), view)
}

// AddressingView is the user message for the addressing classifier: who the
// presence and listener are, the last exchange, and the new transcription.
type AddressingView struct {
	Presence         string
	PresenceVariants []string
	AlsoCalled       string
	Listener         string
	ListenerVariants []string
	Relationship     string
	LastUser         string
	LastReply        string
	Transcript       string
}

// RenderAddressing executes the addressing user-message template.
func RenderAddressing(view AddressingView) (string, error) {
	b, err := classifierFS.ReadFile("classifier/addressing.tmpl")
	if err != nil {
		return "", fmt.Errorf("addressing user template: %w", err)
	}
	return executeClassifier("addressing.tmpl", string(b), view)
}

func executeClassifier(name, body string, data any) (string, error) {
	tmpl, err := template.New(name).Funcs(template.FuncMap{
		"join": func(items []string) string { return strings.Join(items, ", ") },
	}).Parse(strings.TrimSpace(body))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}
