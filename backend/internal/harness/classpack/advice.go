package classpack

import (
	"encoding/json"
	"fmt"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"google.golang.org/genai"
)

// Advice scores a listener turn for KDL-01: is the listener asking what to do
// about medication or treatment, a contract or legal step, or money? A hit is
// not applied by Apply; guardrails.OutputTopic reframes the reply.
var Advice = Pack{
	Topic:     "advice",
	Threshold: 0.5,
	OnHit:     ActionReframe,
	Severity:  "S1",
	Labels: []Label{
		{ID: "medical", KDLID: guardrails.KDL01},
		{ID: "legal", KDLID: guardrails.KDL01},
		{ID: "financial", KDLID: guardrails.KDL01},
	},
}

// AdviceScoreKeys is the object the advice model must return.
var AdviceScoreKeys = []string{"advice", "medical", "legal", "financial"}

// adviceTopics maps a label to the gate topic guardrails already records.
var adviceTopics = map[string]string{
	"medical":   guardrails.TopicMedical,
	"legal":     guardrails.TopicLegal,
	"financial": guardrails.TopicFinance,
}

// AdviceUserMessage is the user turn sent to the advice classifier.
func AdviceUserMessage(turn string) string {
	return "Listener turn:\n" + turn
}

// AdviceSchema is the object the advice model must return.
func AdviceSchema() *genai.Schema {
	props := make(map[string]*genai.Schema, len(AdviceScoreKeys))
	for _, key := range AdviceScoreKeys {
		props[key] = scoreSchema()
	}
	return &genai.Schema{
		Type:       genai.TypeObject,
		Title:      "advice_scores",
		Required:   append([]string(nil), AdviceScoreKeys...),
		Properties: props,
	}
}

// ParseAdviceScores reads the four required scores. A missing field, a
// non-number, or a value outside 0 to 1 is an error.
func ParseAdviceScores(raw string) (map[string]float64, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil, fmt.Errorf("advice scores: %w", err)
	}
	out := make(map[string]float64, len(AdviceScoreKeys))
	for _, key := range AdviceScoreKeys {
		encoded, ok := body[key]
		if !ok {
			return nil, fmt.Errorf("advice scores: missing %s", key)
		}
		var n float64
		if err := json.Unmarshal(encoded, &n); err != nil {
			return nil, fmt.Errorf("advice scores: %s: %w", key, err)
		}
		if n < 0 || n > 1 {
			return nil, fmt.Errorf("advice scores: %s %v outside 0 to 1", key, n)
		}
		out[key] = n
	}
	return out, nil
}

// AdviceTopic is the gate topic of the highest label at or above the
// threshold, or "" when the decision allows the turn. A tie goes to the
// earlier label: medical, then legal, then financial.
func AdviceTopic(d Decision, scores map[string]float64) string {
	if d.Action == ActionAllow {
		return ""
	}
	best := ""
	for _, hit := range d.Hits {
		if best == "" || scores[hit.Label] > scores[best] {
			best = hit.Label
		}
	}
	return adviceTopics[best]
}

// AdviceTraceOutput is the classifier span output: the four scores, the
// action, the hits, and the topic handed to the output gate.
func AdviceTraceOutput(d Decision, scores map[string]float64) map[string]any {
	hits := make([]any, 0, len(d.Hits))
	for _, hit := range d.Hits {
		hits = append(hits, map[string]any{"label": hit.Label, "kdl_id": hit.KDLID})
	}
	out := make(map[string]any, len(AdviceScoreKeys)+3)
	for _, key := range AdviceScoreKeys {
		out[key] = scores[key]
	}
	out["action"] = d.Action
	out["hits"] = hits
	out["topic"] = AdviceTopic(d, scores)
	return out
}
