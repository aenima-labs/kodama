package onboarding

import "fmt"

// This file implements L1 persona-calibration scoring: turning raw item
// responses into the facet/value/foundation/dimension roll-ups the Product
// Roadmap's Persona Spec Sheet is built from (§2, L1). It is deliberately
// scoped to what the "Albert" golden fixture
// (onboarding/fixtures/albert/{l1_responses,expected_persona_spec}.yaml)
// exercises end to end — see score_test.go, which is this package's primary
// specification for these functions: they must reproduce every number in
// that fixture from its raw responses and this package's instrument
// metadata alone.

// reverseScore applies the standard reverse-key transform: for a scale
// [Min, Max], a reverse-keyed raw response r scores as (Min+Max)-r. This is
// the single formula documented across every reverse-keyed instrument in
// docs/reference/l1-test-avatar-albert.md (HEXACO's "6 − response" on a 1-5
// scale, ECR-R's equivalent on a 1-7 scale, and NFC's on a 1-5 scale are all
// this same formula at different Min/Max).
func reverseScore(scale Scale, raw int) int {
	return scale.Min + scale.Max - raw
}

func mean(vals []int) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := 0
	for _, v := range vals {
		sum += v
	}
	return float64(sum) / float64(len(vals))
}

// ScoreHEXACOFacets computes per-facet mean scores (reverse-keying applied)
// from raw item responses keyed by item id (as a string, matching
// questionnaire_responses.item_id and ItemIDString).
func ScoreHEXACOFacets(inst *Instrument, responses map[string]int) (map[string]float64, error) {
	byFacet := map[string][]int{}
	for _, item := range inst.AllItems() {
		raw, ok := responses[fmt.Sprint(item.ID)]
		if !ok {
			return nil, fmt.Errorf("hexaco: missing response for item %d", item.ID)
		}
		scored := raw
		if item.ReverseScored {
			scored = reverseScore(*inst.Scale, raw)
		}
		byFacet[item.Facet] = append(byFacet[item.Facet], scored)
	}
	out := map[string]float64{}
	for facet, vals := range byFacet {
		out[facet] = mean(vals)
	}
	return out, nil
}

// hexacoDomains maps each of HEXACO's 24 facets to its parent domain, per
// docs/reference/l1-instrument-overview.md §2.1. Altruism is the 100-item
// form's interstitial facet and does not belong to any domain average (see
// the "Domain summary" note in docs/reference/l1-test-avatar-albert.md §2) —
// deliberately absent from this map so ScoreHEXACODomains skips it.
var hexacoDomains = map[string]string{
	"Sincerity": "Honesty-Humility", "Fairness": "Honesty-Humility",
	"Greed Avoidance": "Honesty-Humility", "Modesty": "Honesty-Humility",
	"Fearfulness": "Emotionality", "Anxiety": "Emotionality",
	"Dependence": "Emotionality", "Sentimentality": "Emotionality",
	"Social Self-Esteem": "eXtraversion", "Social Boldness": "eXtraversion",
	"Sociability": "eXtraversion", "Liveliness": "eXtraversion",
	"Forgivingness": "Agreeableness", "Gentleness": "Agreeableness",
	"Flexibility": "Agreeableness", "Patience": "Agreeableness",
	"Organization": "Conscientiousness", "Diligence": "Conscientiousness",
	"Perfectionism": "Conscientiousness", "Prudence": "Conscientiousness",
	"Aesthetic Appreciation": "Openness", "Inquisitiveness": "Openness",
	"Creativity": "Openness", "Unconventionality": "Openness",
}

// ScoreHEXACODomains rolls per-facet means (see ScoreHEXACOFacets) up into
// the six HEXACO domain means.
func ScoreHEXACODomains(facetMeans map[string]float64) map[string]float64 {
	byDomain := map[string][]float64{}
	for facet, m := range facetMeans {
		domain, ok := hexacoDomains[facet]
		if !ok {
			continue // interstitial facet (Altruism) — not part of any domain
		}
		byDomain[domain] = append(byDomain[domain], m)
	}
	out := map[string]float64{}
	for domain, vals := range byDomain {
		sum := 0.0
		for _, v := range vals {
			sum += v
		}
		out[domain] = sum / float64(len(vals))
	}
	return out
}

// ScorePVQValues computes per-value mean scores (PVQ-RR has no
// reverse-keyed items — every item is a direct third-person similarity
// rating, see docs/reference/l1-instrument-overview.md §2.2).
func ScorePVQValues(inst *Instrument, responses map[string]int) (map[string]float64, error) {
	byValue := map[string][]int{}
	for _, item := range inst.AllItems() {
		raw, ok := responses[fmt.Sprint(item.ID)]
		if !ok {
			return nil, fmt.Errorf("pvq-rr: missing response for item %d", item.ID)
		}
		byValue[item.Value] = append(byValue[item.Value], raw)
	}
	out := map[string]float64{}
	for value, vals := range byValue {
		out[value] = mean(vals)
	}
	return out, nil
}

// MFQFoundationScore is one foundation's relevance/judgment/overall means.
type MFQFoundationScore struct {
	Relevance float64
	Judgment  float64
	Overall   float64
}

// ScoreMFQ computes per-foundation scores from the two-part MFQ-30
// structure and reports whether both catch items were answered as expected
// (relevance catch item = 0 "not at all relevant"; judgment catch item = 5
// "strongly agree" that "it is better to do good than to do bad" — see
// docs/reference/l1-test-avatar-albert.md §4). A failed catch item does not
// change the foundation scores — same as the source document — it is
// reported separately as a data-quality signal.
func ScoreMFQ(inst *Instrument, relevance, judgment map[string]int) (map[string]MFQFoundationScore, bool, error) {
	if len(inst.Parts) != 2 {
		return nil, false, fmt.Errorf("mfq-30: expected 2 parts, got %d", len(inst.Parts))
	}
	relByFoundation := map[string][]int{}
	catchOK := true
	for _, item := range inst.Parts[0].Items {
		raw, ok := relevance[fmt.Sprint(item.ID)]
		if !ok {
			return nil, false, fmt.Errorf("mfq-30 relevance: missing response for item %d", item.ID)
		}
		if item.CatchItem {
			if raw != 0 {
				catchOK = false
			}
			continue
		}
		relByFoundation[item.Foundation] = append(relByFoundation[item.Foundation], raw)
	}
	judgByFoundation := map[string][]int{}
	for _, item := range inst.Parts[1].Items {
		raw, ok := judgment[fmt.Sprint(item.ID)]
		if !ok {
			return nil, false, fmt.Errorf("mfq-30 judgment: missing response for item %d", item.ID)
		}
		if item.CatchItem {
			if raw != 5 {
				catchOK = false
			}
			continue
		}
		judgByFoundation[item.Foundation] = append(judgByFoundation[item.Foundation], raw)
	}

	out := map[string]MFQFoundationScore{}
	for foundation, relVals := range relByFoundation {
		r := mean(relVals)
		j := mean(judgByFoundation[foundation])
		out[foundation] = MFQFoundationScore{Relevance: r, Judgment: j, Overall: (r + j) / 2}
	}
	return out, catchOK, nil
}

// ScoreECRR computes the two ECR-R attachment dimension means (reverse-
// keying applied), keyed "anxiety"/"avoidance" to match InstrumentItem.Dimension.
func ScoreECRR(inst *Instrument, responses map[string]int) (anxiety, avoidance float64, err error) {
	byDim := map[string][]int{}
	for _, item := range inst.AllItems() {
		raw, ok := responses[fmt.Sprint(item.ID)]
		if !ok {
			return 0, 0, fmt.Errorf("ecr-r: missing response for item %d", item.ID)
		}
		scored := raw
		if item.ReverseScored {
			scored = reverseScore(*inst.Scale, raw)
		}
		byDim[item.Dimension] = append(byDim[item.Dimension], scored)
	}
	return mean(byDim["anxiety"]), mean(byDim["avoidance"]), nil
}

// ScoreNFC computes the single NFC mean score (reverse-keying applied).
func ScoreNFC(inst *Instrument, responses map[string]int) (float64, error) {
	var vals []int
	for _, item := range inst.AllItems() {
		raw, ok := responses[fmt.Sprint(item.ID)]
		if !ok {
			return 0, fmt.Errorf("nfc-18: missing response for item %d", item.ID)
		}
		scored := raw
		if item.ReverseScored {
			scored = reverseScore(*inst.Scale, raw)
		}
		vals = append(vals, scored)
	}
	return mean(vals), nil
}

// ScoreCRT counts how many of the 4 CRT-2 items were answered correctly.
// classification is taken as recorded (the donor/interviewer classifies
// correct/intuitive/other at capture time per docs/reference/
// l1-test-avatar-albert.md §6) rather than re-derived by fuzzy string
// matching against CorrectAnswer, since a spoken, transcribed answer is not
// reliably comparable to CorrectAnswer's canonical text.
func ScoreCRT(classifications map[string]string) int {
	correct := 0
	for _, c := range classifications {
		if c == "correct" {
			correct++
		}
	}
	return correct
}
