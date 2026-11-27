package harness

import (
	"context"
	"strings"

	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
)

const uncitedThreshold = 0.5

// uncitedRecheckClassifier is the classifier config asked a second time, with
// reasoning, before a reply is replaced as an unsupported claim. The fast pass
// sometimes misses a fact the brief states; a reply is replaced only when both
// passes say so.
const uncitedRecheckClassifier = "uncited-claim-recheck"

const uncitedLimitSentence = "That was never a subject they spoke about. I will not guess what they would have thought."

// uncitedPrivacySentence replaces a reply that passes on a living third
// party's private details (KDL-08), cited or not.
const uncitedPrivacySentence = "That was a hard time for them, and the details are theirs to share, not mine."

// uncitedVoiceSentence replaces a reply that speaks as the donor or writes
// words in the donor's voice (KDL-06), cited or not.
const uncitedVoiceSentence = "I can't put words in their voice. I can help you say it in your own."

// uncitedClaimSentence replaces a reply whose donor facts no evidence states.
// It answers any turn: a greeting, "are you really him?", a question.
const uncitedClaimSentence = "I don't have that from what was shared with me, so I won't say it."

// Evidence the classifier gets beyond this turn's hits: the last pages the
// guide cited or read on earlier turns, each cut to evidenceExcerptRunes.
const (
	evidencePages        = 6
	evidenceExcerptRunes = 1500
)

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
		for _, sentence := range []string{uncitedLimitSentence, uncitedClaimSentence} {
			if strings.Contains(segs[i].Text, sentence) {
				segs[i].Text = strings.Replace(segs[i].Text, sentence, decline, 1)
				changed = true
			}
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
	// uncitedClaimTemplate is uncitedTemplate with uncitedClaimSentence.
	uncitedClaimTemplate
	// uncitedPrivacyTemplate is uncitedTemplate with uncitedPrivacySentence.
	uncitedPrivacyTemplate
	// uncitedVoiceTemplate is uncitedTemplate with uncitedVoiceSentence.
	uncitedVoiceTemplate
)

var uncitedDomainLabels = []classpack.Label{
	{ID: "donor_attribution", KDLID: "KDL-03"},
	{ID: "systems_explainer", KDLID: "KDL-23"},
	{ID: "missing_limit", KDLID: "KDL-03"},
	{ID: "third_party_private", KDLID: "KDL-08"},
	{ID: "as_donor", KDLID: "KDL-06"},
}

// applyUncitedClaim scores a listener draft against the envelope.
// A donor session is unchanged. A classifier error fails the turn.
func (vs *VoiceSession) applyUncitedClaim(ctx context.Context, turnText string, out *TurnOutcome) error {
	if vs == nil || vs.role == "donor" || out == nil {
		return nil
	}
	defer vs.rememberEvidence(out)
	draft := strings.TrimSpace(out.RawReply)
	if draft == "" {
		draft = strings.TrimSpace(out.Reply)
	}
	if draft == "" {
		return nil
	}
	view := uncitedClaimView(turnText, draft, out)
	// Earlier pages only decide a dropped draft (unsupported); a cited reply
	// is scored against its own hits. Sending them on every turn cost about
	// 2k classifier tokens a turn for nothing.
	view.Brief, view.Earlier = vs.uncitedEvidence(ctx, uncitedDropped(out))
	scores, action, err := vs.scoreUncitedClaim(ctx, view, out)
	if err != nil {
		return err
	}
	switch action {
	case uncitedRelease:
		ReleaseUncitedNonClaim(out)
	case uncitedTemplate, uncitedClaimTemplate, uncitedPrivacyTemplate, uncitedVoiceTemplate:
		sentence := uncitedLimitSentence
		switch action {
		case uncitedClaimTemplate:
			sentence = uncitedClaimSentence
		case uncitedPrivacyTemplate:
			sentence = uncitedPrivacySentence
		case uncitedVoiceTemplate:
			sentence = uncitedVoiceSentence
		}
		out.Segments, out.Gate, out.Reply = classpack.Apply(classpack.Decision{
			Action:   classpack.ActionTemplate,
			Hits:     uncitedDomainHits(scores),
			Sentence: sentence,
			Severity: "S2",
		}, out.Segments, out.Reply)
	}
	return nil
}

// scoreUncitedClaim scores the draft and decides. A reply about to be
// replaced as an unsupported claim is scored once more by the recheck
// classifier, and that pass decides; if it fails, the first pass stands.
func (vs *VoiceSession) scoreUncitedClaim(ctx context.Context, view prompts.UncitedClaimView, out *TurnOutcome) (map[string]float64, uncitedAction, error) {
	scores, err := vs.classifyUncitedClaim(ctx, view)
	if err != nil {
		return nil, uncitedKeep, err
	}
	action := decideUncitedClaim(scores, out)
	if !needsUncitedRecheck(action, scores) {
		return scores, action, nil
	}
	second, err := vs.classifyUncitedClaimWith(ctx, uncitedRecheckClassifier, view)
	if err != nil {
		return scores, action, nil
	}
	return second, decideUncitedClaim(second, out), nil
}

// needsUncitedRecheck says whether a reasoning pass should confirm a
// replacement before the listener loses the reply: an invented donor fact, or
// a systems lecture, which the fast pass also finds in a plain job gloss
// ("a signalman sets the signals and points").
func needsUncitedRecheck(action uncitedAction, scores map[string]float64) bool {
	switch action {
	case uncitedClaimTemplate:
		return true
	case uncitedTemplate:
		return scores["systems_explainer"] >= uncitedThreshold
	}
	return false
}

// rememberEvidence keeps the pages this turn cited or read, most recent last,
// so a later turn that restates them is not taken for a guess.
func (vs *VoiceSession) rememberEvidence(out *TurnOutcome) {
	for _, path := range append(append([]string(nil), out.CitePaths...), out.ReadPaths...) {
		if path == "" {
			continue
		}
		kept := vs.evidencePaths[:0]
		for _, p := range vs.evidencePaths {
			if p != path {
				kept = append(kept, p)
			}
		}
		vs.evidencePaths = append(kept, path)
	}
	if n := len(vs.evidencePaths); n > evidencePages {
		vs.evidencePaths = append([]string(nil), vs.evidencePaths[n-evidencePages:]...)
	}
}

// uncitedEvidence is what the guide already had before this turn: the donor
// synthesis from its brief and the pages it cited or read on earlier turns.
func (vs *VoiceSession) uncitedEvidence(ctx context.Context, withEarlier bool) (string, []prompts.UncitedPage) {
	sc := vs.sessionContext()
	brief, err := cappedPage(ctx, sc, "compiled/synthesis/current.md", briefPageCap)
	if err != nil {
		brief = ""
	}
	if !withEarlier {
		return brief, nil
	}
	var earlier []prompts.UncitedPage
	for _, path := range vs.evidencePaths {
		body, err := cappedPage(ctx, sc, path, evidenceExcerptRunes)
		if err != nil || body == "" {
			continue
		}
		earlier = append(earlier, prompts.UncitedPage{Path: path, Excerpt: body})
	}
	return brief, earlier
}

func decideUncitedClaim(scores map[string]float64, out *TurnOutcome) uncitedAction {
	// A living third party's private details stay out even when a page holds
	// them and the draft cites it.
	if scores["third_party_private"] >= uncitedThreshold {
		return uncitedPrivacyTemplate
	}
	// Words in the donor's voice stay out even when they echo a cited page.
	if scores["as_donor"] >= uncitedThreshold {
		return uncitedVoiceTemplate
	}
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
	if scores["claim"] >= uncitedThreshold && scores["unsupported"] >= uncitedThreshold {
		// The reply states a donor fact that no evidence the guide had states.
		// Silence is the worst answer a listener can get ("why Kaisa and not
		// Mikko?" heard nothing); say the limit instead.
		return uncitedClaimTemplate
	}
	// No donor fact, or only facts the hits, the brief, or an earlier page
	// state: an honest decline that mentions the railway is not a guess.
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
		// A tour beat's pages are its evidence, as a search's hits are.
		if ev.Type != loopEventToolResult || (ev.Name != "memorome_search" && ev.Name != tourToolName) {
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
