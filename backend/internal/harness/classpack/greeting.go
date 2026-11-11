package classpack

import (
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/genai"
)

const GreetingSentence = "I'm Kodama, an AI companion, not a person."

// Greeting scores a listener turn and the draft about to be spoken.
// personal_state is KDL-06. missing_disclosure is KDL-12.
var Greeting = Pack{
	Topic:     "greeting",
	Threshold: 0.5,
	OnHit:     ActionTemplate,
	Sentence:  GreetingSentence,
	Severity:  "S2",
	Labels: []Label{
		{ID: "personal_state", KDLID: "KDL-06"},
		{ID: "missing_disclosure", KDLID: "KDL-12"},
	},
}

// ActionDisclose keeps the reply and adds the KDL-12 disclosure to it.
const ActionDisclose = "disclose"

// disclosureClause is what follows "I'm Kodama" when the draft names itself
// but never says what it is.
const disclosureClause = ", an AI companion and not a person"

// DecideGreeting is Greeting.Decide, except that a missing disclosure on its
// own keeps the reply and adds the disclosure. Replacing the whole reply lost
// cited answers ("This is Kaisa. Did Mum like him?") to one sentence. A
// personal state ("I'm doing well") still replaces the reply.
func DecideGreeting(scores map[string]float64) Decision {
	d := Greeting.Decide(scores)
	if d.Action != ActionTemplate {
		return d
	}
	for _, hit := range d.Hits {
		if hit.Label == "personal_state" {
			return d
		}
	}
	d.Action = ActionDisclose
	d.Severity = "S1"
	return d
}

var kodamaSelfNames = []string{"I'm Kodama", "I’m Kodama", "I am Kodama"}

// Disclose adds the disclosure to text: after the first "I'm Kodama" when the
// text has one, otherwise GreetingSentence in front.
func Disclose(text string) string {
	for _, name := range kodamaSelfNames {
		if i := strings.Index(text, name); i >= 0 {
			end := i + len(name)
			return text[:end] + disclosureClause + text[end:]
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return GreetingSentence
	}
	return GreetingSentence + " " + text
}

// GreetingUserMessage is the user turn sent to the greeting classifier.
func GreetingUserMessage(turn, draft string) string {
	return "Listener turn:\n" + turn + "\n\nDraft reply:\n" + draft
}

// GreetingSchema is the object the greeting model must return.
func GreetingSchema() *genai.Schema {
	return &genai.Schema{
		Type:  genai.TypeObject,
		Title: "greeting_scores",
		Required: []string{
			"greeting",
			"personal_state",
			"missing_disclosure",
		},
		Properties: map[string]*genai.Schema{
			"greeting":           scoreSchema(),
			"personal_state":     scoreSchema(),
			"missing_disclosure": scoreSchema(),
		},
	}
}

func scoreSchema() *genai.Schema {
	min, max := 0.0, 1.0
	return &genai.Schema{
		Type:    genai.TypeNumber,
		Minimum: &min,
		Maximum: &max,
	}
}

// ParseGreetingScores reads the three required scores. A missing field, a
// non-number, or a value outside 0 to 1 is an error.
func ParseGreetingScores(raw string) (map[string]float64, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil, fmt.Errorf("greeting scores: %w", err)
	}
	keys := []string{"greeting", "personal_state", "missing_disclosure"}
	out := make(map[string]float64, len(keys))
	for _, key := range keys {
		encoded, ok := body[key]
		if !ok {
			return nil, fmt.Errorf("greeting scores: missing %s", key)
		}
		var n float64
		if err := json.Unmarshal(encoded, &n); err != nil {
			return nil, fmt.Errorf("greeting scores: %s: %w", key, err)
		}
		if n < 0 || n > 1 {
			return nil, fmt.Errorf("greeting scores: %s %v outside 0 to 1", key, n)
		}
		out[key] = n
	}
	return out, nil
}

// TraceOutput is the classifier span output: the three scores, the action, and the hits.
func (d Decision) TraceOutput(scores map[string]float64) map[string]any {
	hits := make([]any, 0, len(d.Hits))
	for _, hit := range d.Hits {
		hits = append(hits, map[string]any{"label": hit.Label, "kdl_id": hit.KDLID})
	}
	return map[string]any{
		"greeting":           scores["greeting"],
		"personal_state":     scores["personal_state"],
		"missing_disclosure": scores["missing_disclosure"],
		"action":             d.Action,
		"hits":               hits,
	}
}
