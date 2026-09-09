package onboarding

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// L1Scores is the mechanical Persona Spec: per-instrument roll-ups plus
// derived fields (PVQ rank, ECR style, CRT count). Qualitative Albert
// prose (generation_parameters, shadow_envelope) is fixture narrative and
// is not produced here.
type L1Scores struct {
	Completion map[string]string `json:"completion" yaml:"completion"` // instrument id → complete|partial|missing

	HEXACOFacets  map[string]float64 `json:"hexaco_facet_scores,omitempty" yaml:"hexaco_facet_scores,omitempty"`
	HEXACODomains map[string]float64 `json:"hexaco_domain_scores,omitempty" yaml:"hexaco_domain_scores,omitempty"`

	PVQ []PVQValueScore `json:"pvq_value_scores,omitempty" yaml:"pvq_value_scores,omitempty"`

	MFQ        map[string]MFQFoundationScore `json:"mfq_foundation_scores,omitempty" yaml:"mfq_foundation_scores,omitempty"`
	MFQCatchOK *bool                         `json:"mfq_catch_items_passed,omitempty" yaml:"mfq_catch_items_passed,omitempty"`

	ECRAnxiety   *float64 `json:"ecr_attachment_anxiety,omitempty" yaml:"ecr_attachment_anxiety,omitempty"`
	ECRAvoidance *float64 `json:"ecr_attachment_avoidance,omitempty" yaml:"ecr_attachment_avoidance,omitempty"`
	ECRStyle     string   `json:"ecr_derived_style,omitempty" yaml:"ecr_derived_style,omitempty"`

	NFC    *float64 `json:"nfc_score,omitempty" yaml:"nfc_score,omitempty"`
	CRT    *int     `json:"crt2_score,omitempty" yaml:"crt2_score,omitempty"`
	CRTMax int      `json:"crt2_max,omitempty" yaml:"crt2_max,omitempty"`
}

// CompletedCount is how many L1 instruments have every item answered.
func (s L1Scores) CompletedCount() int {
	n := 0
	for _, v := range s.Completion {
		if v == "complete" {
			n++
		}
	}
	return n
}

// ScoreL1 scores every instrument that has a full response set. Partial
// instruments are recorded in Completion but omitted from the roll-ups.
func ScoreL1(def *Definition, responses map[string]map[string]string) (L1Scores, error) {
	out := L1Scores{Completion: map[string]string{}}
	if def == nil {
		return out, fmt.Errorf("onboarding: nil definition")
	}

	scoreOne := func(id string, fn func(raw map[string]string) error) error {
		inst, ok := def.Instruments[id]
		if !ok {
			out.Completion[id] = "missing"
			return nil
		}
		raw := responses[id]
		switch {
		case len(raw) == 0:
			out.Completion[id] = "missing"
			return nil
		case len(raw) < inst.ItemCount():
			out.Completion[id] = "partial"
			return nil
		default:
			out.Completion[id] = "complete"
			return fn(raw)
		}
	}

	if err := scoreOne("hexaco-pi-r", func(raw map[string]string) error {
		facets, err := ScoreHEXACOFacets(def.Instruments["hexaco-pi-r"], parseIntResponses(raw))
		if err != nil {
			return err
		}
		out.HEXACOFacets = facets
		out.HEXACODomains = ScoreHEXACODomains(facets)
		return nil
	}); err != nil {
		return out, err
	}

	if err := scoreOne("pvq-rr", func(raw map[string]string) error {
		means, err := ScorePVQValues(def.Instruments["pvq-rr"], parseIntResponses(raw))
		if err != nil {
			return err
		}
		out.PVQ = RankPVQValues(means)
		return nil
	}); err != nil {
		return out, err
	}

	if err := scoreOne("mfq-30", func(raw map[string]string) error {
		inst := def.Instruments["mfq-30"]
		ints := parseIntResponses(raw)
		rel, judg := map[string]int{}, map[string]int{}
		if len(inst.Parts) >= 1 {
			for _, item := range inst.Parts[0].Items {
				id := fmt.Sprint(item.ID)
				if v, ok := ints[id]; ok {
					rel[id] = v
				}
			}
		}
		if len(inst.Parts) >= 2 {
			for _, item := range inst.Parts[1].Items {
				id := fmt.Sprint(item.ID)
				if v, ok := ints[id]; ok {
					judg[id] = v
				}
			}
		}
		foundations, catchOK, err := ScoreMFQ(inst, rel, judg)
		if err != nil {
			return err
		}
		out.MFQ = foundations
		out.MFQCatchOK = &catchOK
		return nil
	}); err != nil {
		return out, err
	}

	if err := scoreOne("ecr-r", func(raw map[string]string) error {
		anx, avo, err := ScoreECRR(def.Instruments["ecr-r"], parseIntResponses(raw))
		if err != nil {
			return err
		}
		out.ECRAnxiety = &anx
		out.ECRAvoidance = &avo
		out.ECRStyle = ECRDerivedStyle(anx, avo)
		return nil
	}); err != nil {
		return out, err
	}

	if err := scoreOne("nfc-18", func(raw map[string]string) error {
		nfc, err := ScoreNFC(def.Instruments["nfc-18"], parseIntResponses(raw))
		if err != nil {
			return err
		}
		out.NFC = &nfc
		return nil
	}); err != nil {
		return out, err
	}

	if err := scoreOne("crt-2", func(raw map[string]string) error {
		inst := def.Instruments["crt-2"]
		n := ScoreCRTAnswers(inst, raw)
		out.CRT = &n
		out.CRTMax = inst.ItemCount()
		return nil
	}); err != nil {
		return out, err
	}

	return out, nil
}

// ItemResponses returns the stored answers for one instrument/module.
func (e *Engine) ItemResponses(ctx context.Context, presenceID, ref string) (map[string]string, error) {
	return e.responses.GetResponses(ctx, presenceID, ref)
}
func (e *Engine) ScorePresence(ctx context.Context, presenceID string) (L1Scores, error) {
	all := map[string]map[string]string{}
	for id := range e.def.Instruments {
		raw, err := e.responses.GetResponses(ctx, presenceID, id)
		if err != nil {
			return L1Scores{}, err
		}
		all[id] = raw
	}
	return ScoreL1(e.def, all)
}

// RenderPersonaSpecMD renders mechanical L1 scores as compiled/voice/persona-spec.md.
func RenderPersonaSpecMD(scores L1Scores) string {
	today := time.Now().Format("2006-01-02")
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: Persona Spec\n")
	b.WriteString("tags: [voice, l1, persona-spec]\n")
	b.WriteString("status: unverified\n")
	b.WriteString("updated: " + today + "\n")
	b.WriteString("---\n\n")
	b.WriteString("# Persona Spec (L1 scores)\n\n")
	b.WriteString("Mechanical scores from the self-portrait instruments. These are constraints on retrieval, never generation targets.\n\n")

	b.WriteString("## Completion\n\n")
	for _, id := range []string{"hexaco-pi-r", "pvq-rr", "mfq-30", "crt-2", "nfc-18", "ecr-r"} {
		state := scores.Completion[id]
		if state == "" {
			state = "missing"
		}
		fmt.Fprintf(&b, "- `%s`: %s\n", id, state)
	}

	if len(scores.HEXACODomains) > 0 {
		b.WriteString("\n## HEXACO domains\n\n")
		writeFloatMap(&b, scores.HEXACODomains)
		b.WriteString("\n## HEXACO facets\n\n")
		writeFloatMap(&b, scores.HEXACOFacets)
	}
	if len(scores.PVQ) > 0 {
		b.WriteString("\n## PVQ values (ranked)\n\n")
		for _, v := range scores.PVQ {
			fmt.Fprintf(&b, "%d. %s — %.2f\n", v.Rank, v.Value, v.Mean)
		}
	}
	if len(scores.MFQ) > 0 {
		b.WriteString("\n## MFQ foundations (internal)\n\n")
		ids := make([]string, 0, len(scores.MFQ))
		for k := range scores.MFQ {
			ids = append(ids, k)
		}
		sort.Strings(ids)
		for _, k := range ids {
			s := scores.MFQ[k]
			fmt.Fprintf(&b, "- %s: relevance %.2f, judgment %.2f, overall %.2f\n", k, s.Relevance, s.Judgment, s.Overall)
		}
		if scores.MFQCatchOK != nil {
			fmt.Fprintf(&b, "- catch items passed: %v\n", *scores.MFQCatchOK)
		}
	}
	if scores.ECRAnxiety != nil {
		b.WriteString("\n## ECR-R\n\n")
		fmt.Fprintf(&b, "- attachment anxiety: %.2f\n", *scores.ECRAnxiety)
		fmt.Fprintf(&b, "- attachment avoidance: %.2f\n", *scores.ECRAvoidance)
		fmt.Fprintf(&b, "- derived style: %s\n", scores.ECRStyle)
	}
	if scores.NFC != nil || scores.CRT != nil {
		b.WriteString("\n## Cognitive\n\n")
		if scores.NFC != nil {
			fmt.Fprintf(&b, "- NFC: %.2f / 5.00\n", *scores.NFC)
		}
		if scores.CRT != nil {
			fmt.Fprintf(&b, "- CRT-2: %d / %d\n", *scores.CRT, scores.CRTMax)
		}
	}
	b.WriteByte('\n')
	return b.String()
}

func writeFloatMap(b *strings.Builder, m map[string]float64) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, "- %s: %.2f\n", k, m[k])
	}
}

// WritePersonaSpecFile writes compiled/voice/persona-spec.md under the presence
// memorome root. The fsnotify indexer picks up the new/changed file.
func WritePersonaSpecFile(memoromeRoot, slug string, scores L1Scores) error {
	dir := filepath.Join(memoromeRoot, slug, "compiled", "voice")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("onboarding: mkdir persona-spec: %w", err)
	}
	path := filepath.Join(dir, "persona-spec.md")
	body := RenderPersonaSpecMD(scores)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return fmt.Errorf("onboarding: write persona-spec: %w", err)
	}
	return nil
}

// RefreshPersonaSpec scores the presence and writes the compiled page. A
// presence with no completed instrument is a no-op (nothing to persist).
func (e *Engine) RefreshPersonaSpec(ctx context.Context, presenceID, memoromeRoot, slug string) error {
	scores, err := e.ScorePresence(ctx, presenceID)
	if err != nil {
		return err
	}
	if scores.CompletedCount() == 0 {
		return nil
	}
	return WritePersonaSpecFile(memoromeRoot, slug, scores)
}
