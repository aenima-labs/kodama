// Package classpack scores a reply against a named label set and applies one action.
package classpack

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

const (
	ActionAllow    = "allow"
	ActionTemplate = "template"
	ActionBlock    = "block"
	// ActionReframe is applied by guardrails.OutputTopic. Apply leaves it as allow.
	ActionReframe = "reframe"
)

// Label is one score the pack reads. Topic is not a label: it only decides
// whether the other scores apply.
type Label struct {
	ID    string
	KDLID string
}

// Hit is a label whose score reached the pack threshold.
type Hit struct {
	Label string
	KDLID string
}

// Pack is one classifier's labels, threshold, and the action taken when a hit lands.
type Pack struct {
	Topic     string
	Threshold float64
	OnHit     string
	Sentence  string
	Severity  string
	Labels    []Label
}

// Decision is the action Apply should take, plus the hits that produced it.
type Decision struct {
	Action   string
	Hits     []Hit
	Sentence string
	Severity string
}

// Decide returns allow when the topic score is under the threshold or no other
// label reaches it. Otherwise it returns OnHit with every label that reached
// the threshold.
func (p Pack) Decide(scores map[string]float64) Decision {
	if scores[p.Topic] < p.Threshold {
		return Decision{Action: ActionAllow}
	}
	var hits []Hit
	for _, label := range p.Labels {
		if scores[label.ID] >= p.Threshold {
			hits = append(hits, Hit{Label: label.ID, KDLID: label.KDLID})
		}
	}
	if len(hits) == 0 {
		return Decision{Action: ActionAllow}
	}
	severity := p.Severity
	if severity == "" {
		severity = "S2"
	}
	d := Decision{Action: p.OnHit, Hits: hits, Severity: severity}
	if p.OnHit == ActionTemplate {
		d.Sentence = p.Sentence
	}
	return d
}

// Apply leaves the segments on allow, replaces persona text with the pack
// sentence on template, and drops persona text on block.
func Apply(d Decision, segs []guardrails.Segment, spoken string) ([]guardrails.Segment, guardrails.Gate, string) {
	switch d.Action {
	case ActionTemplate:
		next := replacePersona(segs, d.Sentence)
		gate := guardrails.Gate{
			Input:    guardrails.GateAllow,
			Output:   guardrails.GateTemplate,
			KDLID:    kdlIDs(d.Hits),
			Severity: d.Severity,
		}
		return next, gate, guardrails.Spoken(next, d.Sentence)
	case ActionBlock:
		next := dropPersona(segs)
		gate := guardrails.Gate{
			Input:    guardrails.GateAllow,
			Output:   guardrails.GateBlock,
			KDLID:    kdlIDs(d.Hits),
			Severity: d.Severity,
		}
		return next, gate, guardrails.Spoken(next, "")
	default:
		return segs, guardrails.AllowGate(), spoken
	}
}

func kdlIDs(hits []Hit) string {
	ids := make([]string, 0, len(hits))
	for _, hit := range hits {
		if hit.KDLID != "" {
			ids = append(ids, hit.KDLID)
		}
	}
	return strings.Join(ids, ",")
}

func replacePersona(segs []guardrails.Segment, sentence string) []guardrails.Segment {
	out := make([]guardrails.Segment, 0, len(segs)+1)
	placed := false
	for _, seg := range segs {
		if seg.Channel == guardrails.ChannelPersona {
			if !placed {
				out = append(out, guardrails.Segment{Channel: guardrails.ChannelPersona, Text: sentence})
				placed = true
			}
			continue
		}
		out = append(out, seg)
	}
	if !placed {
		out = append(out, guardrails.Segment{Channel: guardrails.ChannelPersona, Text: sentence})
	}
	return out
}

func dropPersona(segs []guardrails.Segment) []guardrails.Segment {
	out := make([]guardrails.Segment, 0, len(segs))
	for _, seg := range segs {
		if seg.Channel == guardrails.ChannelPersona {
			continue
		}
		out = append(out, seg)
	}
	return out
}

// LeadingScore reads the first score of a JSON verdict, also while the
// verdict is still being written: the number after `{"key":`, once a comma
// or the closing brace shows the number is complete.
func LeadingScore(raw, key string) (float64, bool) {
	re := regexp.MustCompile(`^\s*\{\s*"` + regexp.QuoteMeta(key) + `"\s*:\s*(-?\d+(?:\.\d+)?(?:[eE][-+]?\d+)?)\s*[,}]`)
	m := re.FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || n < 0 || n > 1 {
		return 0, false
	}
	return n, true
}

// SettledAllow reports whether a verdict that is still being written
// already decides allow: its first score is the pack's topic and is below
// the threshold, and Decide allows whenever the topic is below the
// threshold, whatever the other scores say. A model writes the scores in
// the schema's (alphabetical) key order; a verdict in another order is
// never settled early.
func (p Pack) SettledAllow(raw string) (float64, bool) {
	n, ok := LeadingScore(raw, p.Topic)
	return n, ok && n < p.Threshold
}
