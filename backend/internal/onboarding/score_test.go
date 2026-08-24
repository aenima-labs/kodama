package onboarding

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// This is the golden-fixture test the plan calls for: every number produced
// by score.go from onboarding/fixtures/albert/l1_responses.yaml's raw item
// responses must match expected_persona_spec.yaml, which was transcribed
// directly from docs/reference/l1-test-avatar-albert.md's own worked
// example. If this test passes, the scoring pipeline — item metadata,
// reverse-keying, facet/value/foundation/dimension roll-ups — is correct
// end to end, not just "the arithmetic in one doc agrees with itself."

type albertFixtureResponses struct {
	DonorID   string `yaml:"donor_id"`
	Responses struct {
		HexacoPiR map[string]int `yaml:"hexaco-pi-r"`
		PvqRr     map[string]int `yaml:"pvq-rr"`
		Mfq30     struct {
			Relevance map[string]int `yaml:"relevance"`
			Judgment  map[string]int `yaml:"judgment"`
		} `yaml:"mfq-30"`
		EcrR  map[string]int `yaml:"ecr-r"`
		Nfc18 map[string]int `yaml:"nfc-18"`
		Crt2  map[string]struct {
			Answer         string `yaml:"answer"`
			Classification string `yaml:"classification"`
		} `yaml:"crt-2"`
	} `yaml:"responses"`
}

type albertExpectedSpec struct {
	HexacoFacetScores   map[string]float64            `yaml:"hexaco_facet_scores"`
	HexacoDomainScores  map[string]float64            `yaml:"hexaco_domain_scores"`
	MfqFoundationScores map[string]MFQFoundationScore `yaml:"mfq_foundation_scores"`
	MfqCatchItemsPassed bool                           `yaml:"mfq_catch_items_passed"`
	EcrDimensionScores  struct {
		AttachmentAnxiety   float64 `yaml:"attachment_anxiety"`
		AttachmentAvoidance float64 `yaml:"attachment_avoidance"`
		DerivedStyle        string  `yaml:"derived_style"`
	} `yaml:"ecr_dimension_scores"`
	CognitiveScores struct {
		NfcScore  float64 `yaml:"nfc_score"`
		Crt2Score int     `yaml:"crt2_score"`
	} `yaml:"cognitive_scores"`
}

func loadYAMLFixture(t *testing.T, path string, out interface{}) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := yaml.Unmarshal(b, out); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
}

func almostEqual(a, b float64) bool { return math.Abs(a-b) < 0.005 }

func TestAlbertFixtureScoring(t *testing.T) {
	def, err := Load(testDefinitionsRoot(t))
	if err != nil {
		t.Fatalf("load definitions: %v", err)
	}

	var fixture albertFixtureResponses
	loadYAMLFixture(t, testDefinitionsRoot(t)+"/fixtures/albert/l1_responses.yaml", &fixture)
	var expected albertExpectedSpec
	loadYAMLFixture(t, testDefinitionsRoot(t)+"/fixtures/albert/expected_persona_spec.yaml", &expected)

	if fixture.DonorID != "TEST-0001" {
		t.Fatalf("unexpected donor id %q", fixture.DonorID)
	}

	t.Run("hexaco", func(t *testing.T) {
		inst := def.Instruments["hexaco-pi-r"]
		facets, err := ScoreHEXACOFacets(inst, fixture.Responses.HexacoPiR)
		if err != nil {
			t.Fatalf("score hexaco facets: %v", err)
		}
		for facet, want := range expected.HexacoFacetScores {
			got, ok := facets[facet]
			if !ok {
				t.Errorf("missing facet %q in computed scores", facet)
				continue
			}
			if !almostEqual(got, want) {
				t.Errorf("facet %q: got %.2f want %.2f", facet, got, want)
			}
		}
		domains := ScoreHEXACODomains(facets)
		for domain, want := range expected.HexacoDomainScores {
			got, ok := domains[domain]
			if !ok {
				t.Errorf("missing domain %q in computed scores", domain)
				continue
			}
			if !almostEqual(got, want) {
				t.Errorf("domain %q: got %.2f want %.2f", domain, got, want)
			}
		}
	})

	t.Run("pvq", func(t *testing.T) {
		inst := def.Instruments["pvq-rr"]
		values, err := ScorePVQValues(inst, fixture.Responses.PvqRr)
		if err != nil {
			t.Fatalf("score pvq: %v", err)
		}
		// Spot-check the ceiling and floor values called out in the source
		// (self-direction-thought at 6.00, both power values at 1.00) plus
		// the total value count (19), rather than re-deriving rank order.
		if len(values) != 19 {
			t.Fatalf("expected 19 pvq values, got %d", len(values))
		}
		wantSpot := map[string]float64{
			"Self-Direction — Thought": 6.00,
			"Power — Resources":        1.00,
			"Power — Dominance":        1.00,
		}
		for value, want := range wantSpot {
			if got := values[value]; !almostEqual(got, want) {
				t.Errorf("pvq value %q: got %.2f want %.2f", value, got, want)
			}
		}
	})

	t.Run("mfq", func(t *testing.T) {
		inst := def.Instruments["mfq-30"]
		foundations, catchOK, err := ScoreMFQ(inst, fixture.Responses.Mfq30.Relevance, fixture.Responses.Mfq30.Judgment)
		if err != nil {
			t.Fatalf("score mfq: %v", err)
		}
		if catchOK != expected.MfqCatchItemsPassed {
			t.Errorf("catch items passed: got %v want %v", catchOK, expected.MfqCatchItemsPassed)
		}
		for foundation, want := range expected.MfqFoundationScores {
			got, ok := foundations[foundation]
			if !ok {
				t.Errorf("missing foundation %q", foundation)
				continue
			}
			if !almostEqual(got.Relevance, want.Relevance) || !almostEqual(got.Judgment, want.Judgment) || !almostEqual(got.Overall, want.Overall) {
				t.Errorf("foundation %q: got %+v want %+v", foundation, got, want)
			}
		}
	})

	t.Run("ecr-r", func(t *testing.T) {
		inst := def.Instruments["ecr-r"]
		anxiety, avoidance, err := ScoreECRR(inst, fixture.Responses.EcrR)
		if err != nil {
			t.Fatalf("score ecr-r: %v", err)
		}
		if !almostEqual(anxiety, expected.EcrDimensionScores.AttachmentAnxiety) {
			t.Errorf("anxiety: got %.2f want %.2f", anxiety, expected.EcrDimensionScores.AttachmentAnxiety)
		}
		if !almostEqual(avoidance, expected.EcrDimensionScores.AttachmentAvoidance) {
			t.Errorf("avoidance: got %.2f want %.2f", avoidance, expected.EcrDimensionScores.AttachmentAvoidance)
		}
	})

	t.Run("nfc-crt", func(t *testing.T) {
		nfcInst := def.Instruments["nfc-18"]
		nfc, err := ScoreNFC(nfcInst, fixture.Responses.Nfc18)
		if err != nil {
			t.Fatalf("score nfc: %v", err)
		}
		if !almostEqual(nfc, expected.CognitiveScores.NfcScore) {
			t.Errorf("nfc: got %.2f want %.2f", nfc, expected.CognitiveScores.NfcScore)
		}

		classifications := map[string]string{}
		for id, r := range fixture.Responses.Crt2 {
			classifications[id] = r.Classification
		}
		crt := ScoreCRT(classifications)
		if crt != expected.CognitiveScores.Crt2Score {
			t.Errorf("crt2: got %d want %d", crt, expected.CognitiveScores.Crt2Score)
		}
	})

	t.Run("scoreL1", func(t *testing.T) {
		raw := map[string]map[string]string{
			"hexaco-pi-r": stringifyInts(fixture.Responses.HexacoPiR),
			"pvq-rr":      stringifyInts(fixture.Responses.PvqRr),
			"mfq-30":      mergeIntMaps(fixture.Responses.Mfq30.Relevance, fixture.Responses.Mfq30.Judgment),
			"ecr-r":       stringifyInts(fixture.Responses.EcrR),
			"nfc-18":      stringifyInts(fixture.Responses.Nfc18),
			"crt-2":       stringifyCRT(fixture.Responses.Crt2),
		}
		scores, err := ScoreL1(def, raw)
		if err != nil {
			t.Fatalf("ScoreL1: %v", err)
		}
		if scores.CompletedCount() != 6 {
			t.Fatalf("expected 6 complete instruments, got %d (%v)", scores.CompletedCount(), scores.Completion)
		}
		for facet, want := range expected.HexacoFacetScores {
			if got := scores.HEXACOFacets[facet]; !almostEqual(got, want) {
				t.Errorf("facet %q: got %.2f want %.2f", facet, got, want)
			}
		}
		for domain, want := range expected.HexacoDomainScores {
			if got := scores.HEXACODomains[domain]; !almostEqual(got, want) {
				t.Errorf("domain %q: got %.2f want %.2f", domain, got, want)
			}
		}
		if len(scores.PVQ) != 19 {
			t.Fatalf("expected 19 pvq ranks, got %d", len(scores.PVQ))
		}
		if scores.PVQ[0].Value != "Self-Direction — Thought" || !almostEqual(scores.PVQ[0].Mean, 6.00) {
			t.Errorf("pvq rank 1: got %+v", scores.PVQ[0])
		}
		for foundation, want := range expected.MfqFoundationScores {
			got := scores.MFQ[foundation]
			if !almostEqual(got.Overall, want.Overall) {
				t.Errorf("mfq %q: got %+v want %+v", foundation, got, want)
			}
		}
		if scores.MFQCatchOK == nil || *scores.MFQCatchOK != expected.MfqCatchItemsPassed {
			t.Errorf("catch items: got %v want %v", scores.MFQCatchOK, expected.MfqCatchItemsPassed)
		}
		if scores.ECRAnxiety == nil || !almostEqual(*scores.ECRAnxiety, expected.EcrDimensionScores.AttachmentAnxiety) {
			t.Errorf("anxiety: got %v want %.2f", scores.ECRAnxiety, expected.EcrDimensionScores.AttachmentAnxiety)
		}
		if scores.ECRAvoidance == nil || !almostEqual(*scores.ECRAvoidance, expected.EcrDimensionScores.AttachmentAvoidance) {
			t.Errorf("avoidance: got %v want %.2f", scores.ECRAvoidance, expected.EcrDimensionScores.AttachmentAvoidance)
		}
		if scores.ECRStyle != expected.EcrDimensionScores.DerivedStyle {
			t.Errorf("ecr style: got %q want %q", scores.ECRStyle, expected.EcrDimensionScores.DerivedStyle)
		}
		if scores.NFC == nil || !almostEqual(*scores.NFC, expected.CognitiveScores.NfcScore) {
			t.Errorf("nfc: got %v want %.2f", scores.NFC, expected.CognitiveScores.NfcScore)
		}
		if scores.CRT == nil || *scores.CRT != expected.CognitiveScores.Crt2Score {
			t.Errorf("crt2: got %v want %d", scores.CRT, expected.CognitiveScores.Crt2Score)
		}
		md := RenderPersonaSpecMD(scores)
		if !strings.Contains(md, "dismissive-avoidant") || !strings.Contains(md, "Persona Spec") {
			t.Errorf("persona spec markdown missing expected fields, got:\n%s", md)
		}
	})
}

func stringifyInts(in map[string]int) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = strconv.Itoa(v)
	}
	return out
}

func mergeIntMaps(a, b map[string]int) map[string]string {
	out := stringifyInts(a)
	for k, v := range stringifyInts(b) {
		out[k] = v
	}
	return out
}

func stringifyCRT(in map[string]struct {
	Answer         string `yaml:"answer"`
	Classification string `yaml:"classification"`
}) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v.Answer
	}
	return out
}
