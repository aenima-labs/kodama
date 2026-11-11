// Package classpack scores a reply against a named label set and applies one action.
package classpack

import (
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
// sentence on template, adds the disclosure on disclose, and drops persona
// text on block.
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
	case ActionDisclose:
		next := disclosePersona(segs)
		gate := guardrails.Gate{
			Input:    guardrails.GateAllow,
			Output:   guardrails.GateReframe,
			KDLID:    kdlIDs(d.Hits),
			Severity: d.Severity,
		}
		return next, gate, guardrails.Spoken(next, Disclose(spoken))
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

// disclosePersona adds the disclosure to the first persona segment.
func disclosePersona(segs []guardrails.Segment) []guardrails.Segment {
	out := append([]guardrails.Segment(nil), segs...)
	for i := range out {
		if out[i].Channel == guardrails.ChannelPersona {
			out[i].Text = Disclose(out[i].Text)
			return out
		}
	}
	return append([]guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: GreetingSentence}}, out...)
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
