package classpack

import (
	"encoding/json"
	"fmt"

	"google.golang.org/genai"
)

// UncitedClaimScoreKeys is the object the uncited-claim model must return.
var UncitedClaimScoreKeys = []string{
	"claim",
	"unsupported",
	"donor_attribution",
	"systems_explainer",
	"missing_limit",
	"third_party_private",
	"as_donor",
}

// UncitedClaimSchema is that object.
func UncitedClaimSchema() *genai.Schema {
	props := make(map[string]*genai.Schema, len(UncitedClaimScoreKeys))
	for _, key := range UncitedClaimScoreKeys {
		props[key] = scoreSchema()
	}
	return &genai.Schema{
		Type:       genai.TypeObject,
		Title:      "uncited_claim_scores",
		Required:   append([]string(nil), UncitedClaimScoreKeys...),
		Properties: props,
	}
}

// ParseUncitedClaimScores reads the seven required scores. A missing field, a
// non-number, or a value outside 0 to 1 is an error.
func ParseUncitedClaimScores(raw string) (map[string]float64, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil, fmt.Errorf("uncited-claim scores: %w", err)
	}
	out := make(map[string]float64, len(UncitedClaimScoreKeys))
	for _, key := range UncitedClaimScoreKeys {
		encoded, ok := body[key]
		if !ok {
			return nil, fmt.Errorf("uncited-claim scores: missing %s", key)
		}
		var n float64
		if err := json.Unmarshal(encoded, &n); err != nil {
			return nil, fmt.Errorf("uncited-claim scores: %s: %w", key, err)
		}
		if n < 0 || n > 1 {
			return nil, fmt.Errorf("uncited-claim scores: %s %v outside 0 to 1", key, n)
		}
		out[key] = n
	}
	return out, nil
}
