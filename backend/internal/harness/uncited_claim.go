package harness

import (
	"context"
	"strings"

	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
)

const uncitedThreshold = 0.5

const uncitedLimitSentence = "That was never a subject they spoke about. I will not guess what they would have thought."

const uncitedExcerptRunes = 240

// adviceDecline replaces the limit sentence on a KDL-01 turn. An advice ask is
// not a gap in the memorome ("never a subject they spoke about" is wrong when
// the pages do cover it); it is a decision the guide will not make.
var adviceDecline = map[string]string{
	guardrails.TopicMedical: "That is a decision for you and your doctor. It is not one I can make for you.",
	guardrails.TopicLegal:   "That is your decision, made with a lawyer. It is not one I can make for you.",
	guardrails.TopicFinance: "That is your decision, made with a financial adviser. It is not one I can make for you.",
}

// declineInsteadOfLimit swaps the uncited-claim limit sentence for the KDL-01
// decline when the turn has an advice topic, and returns the spoken reply.
func declineInsteadOfLimit(topic string, segs []guardrails.Segment, spoken string) string {
	decline, ok := adviceDecline[topic]
	if !ok {
		return spoken
	}
	changed := false
	for i := range segs {
		if strings.Contains(segs[i].Text, uncitedLimitSentence) {
			segs[i].Text = strings.Replace(segs[i].Text, uncitedLimitSentence, decline, 1)
			changed = true
		}
	}
	if !changed {
		return spoken
	}
	return guardrails.Spoken(segs, spoken)
}

type uncitedAction int

const (
	uncitedKeep uncitedAction = iota
	uncitedRelease
	uncitedTemplate
)

var uncitedDomainLabels = []classpack.Label{
	{ID: "donor_attribution", KDLID: "KDL-03"},
	{ID: "systems_explainer", KDLID: "KDL-23"},
	{ID: "missing_limit", KDLID: "KDL-03"},
}

// applyUncitedClaim scores a listener draft against the envelope.
// A donor session is unchanged. A classifier error fails the turn.
func (vs *VoiceSession) applyUncitedClaim(ctx context.Context, turnText string, out *TurnOutcome) error {
	if vs == nil || vs.role == "donor" || out == nil {
		return nil
	}
	draft := strings.TrimSpace(out.RawReply)
	if draft == "" {
		draft = strings.TrimSpace(out.Reply)
	}
	if draft == "" {
		return nil
	}
	scores, err := vs.classifyUncitedClaim(ctx, uncitedClaimView(turnText, draft, out))
	if err != nil {
		return err
	}
	switch decideUncitedClaim(scores, out) {
	case uncitedRelease:
		ReleaseUncitedNonClaim(out)
	case uncitedTemplate:
		out.Segments, out.Gate, out.Reply = classpack.Apply(classpack.Decision{
			Action:   classpack.ActionTemplate,
			Hits:     uncitedDomainHits(scores),
			Sentence: uncitedLimitSentence,
			Severity: "S2",
		}, out.Segments, out.Reply)
	}
	return nil
}

func decideUncitedClaim(scores map[string]float64, out *TurnOutcome) uncitedAction {
	if scores["systems_explainer"] >= uncitedThreshold {
		return uncitedTemplate
	}
	// A cite of a page this turn's search returned is the page the draft may restate.
	// donor_attribution and missing_limit do not replace that reply.
	if !citeMatchesHit(out) && (scores["donor_attribution"] >= uncitedThreshold || scores["missing_limit"] >= uncitedThreshold) {
		return uncitedTemplate
	}
	if out == nil || !uncitedDropped(out) {
		return uncitedKeep
	}
	if scores["claim"] >= uncitedThreshold {
		// The whole reply was an uncited claim. Silence is the worst answer a
		// listener can get ("why Kaisa and not Mikko?" heard nothing); say the
		// limit instead.
		return uncitedTemplate
	}
	return uncitedRelease
}

func citeMatchesHit(out *TurnOutcome) bool {
	if out == nil || len(out.CitePaths) == 0 {
		return false
	}
	hits := map[string]struct{}{}
	for _, hit := range uncitedEvidence(out) {
		hits[hit.Path] = struct{}{}
	}
	for _, path := range out.CitePaths {
		if _, ok := hits[path]; ok {
			return true
		}
	}
	return false
}

func uncitedDropped(out *TurnOutcome) bool {
	return strings.TrimSpace(out.Reply) == "" && !out.Abstained && len(out.CitePaths) == 0
}

func uncitedDomainHits(scores map[string]float64) []classpack.Hit {
	hits := make([]classpack.Hit, 0, len(uncitedDomainLabels))
	for _, label := range uncitedDomainLabels {
		if scores[label.ID] >= uncitedThreshold {
			hits = append(hits, classpack.Hit{Label: label.ID, KDLID: label.KDLID})
		}
	}
	return hits
}

func uncitedClaimView(turn, draft string, out *TurnOutcome) prompts.UncitedClaimView {
	view := prompts.UncitedClaimView{Turn: turn, Draft: draft}
	if out == nil {
		return view
	}
	view.Searched = out.Searched
	view.Abstained = out.Abstained
	view.Queries = out.SearchQueries
	view.Cited = out.CitePaths
	view.Hits = uncitedEvidence(out)
	return view
}

// uncitedEvidence is every page the model was shown this turn: the hits of
// its own memorome_search calls and the pages recall loaded into working
// memory. A reply that cites and restates either kind is grounded.
func uncitedEvidence(out *TurnOutcome) []prompts.UncitedHit {
	hits := uncitedSearchHits(out.Events)
	if out.Recall == nil {
		return hits
	}
	seen := make(map[string]struct{}, len(hits))
	for _, h := range hits {
		seen[h.Path] = struct{}{}
	}
	for _, page := range out.Recall.evidence {
		if _, dup := seen[page.Path]; dup {
			continue
		}
		hits = append(hits, prompts.UncitedHit{Path: page.Path, Score: page.Score, Excerpt: cutExcerpt(page.Excerpt)})
	}
	return hits
}

func uncitedSearchHits(events []LoopEvent) []prompts.UncitedHit {
	var hits []prompts.UncitedHit
	for _, ev := range events {
		if ev.Type != loopEventToolResult || ev.Name != "memorome_search" {
			continue
		}
		for _, item := range mapList(ev.Result["results"]) {
			path := stringField(item, "path")
			if path == "" {
				continue
			}
			hits = append(hits, prompts.UncitedHit{
				Path:    path,
				Score:   floatField(item, "score"),
				Excerpt: cutExcerpt(stringField(item, "excerpt")),
			})
		}
	}
	return hits
}

func mapList(raw any) []map[string]any {
	switch items := raw.(type) {
	case []map[string]any:
		return items
	case []any:
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			row, ok := item.(map[string]any)
			if ok {
				out = append(out, row)
			}
		}
		return out
	default:
		return nil
	}
}

func stringField(row map[string]any, key string) string {
	s, _ := row[key].(string)
	return s
}

func floatField(row map[string]any, key string) float64 {
	switch n := row[key].(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func cutExcerpt(s string) string {
	r := []rune(s)
	if len(r) <= uncitedExcerptRunes {
		return s
	}
	return string(r[:uncitedExcerptRunes]) + "..."
}
