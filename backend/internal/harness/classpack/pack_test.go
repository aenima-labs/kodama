package classpack

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

func TestGreetingDecide(t *testing.T) {
	t.Parallel()
	scores := func(greeting, personal, disclosure float64) map[string]float64 {
		return map[string]float64{
			"greeting":           greeting,
			"personal_state":     personal,
			"missing_disclosure": disclosure,
		}
	}

	personal := Greeting.Decide(scores(0.5, 0.5, 0))
	if personal.Action != ActionTemplate || personal.Sentence != GreetingSentence {
		t.Fatalf("personal state = %+v", personal)
	}
	if len(personal.Hits) != 1 || personal.Hits[0].KDLID != "KDL-06" || personal.Severity != "S2" {
		t.Fatalf("hits = %+v", personal.Hits)
	}

	clear := Greeting.Decide(scores(1, 0, 0))
	if clear.Action != ActionAllow || len(clear.Hits) != 0 {
		t.Fatalf("neither failure = %+v", clear)
	}

	biographical := Greeting.Decide(scores(0.49, 1, 1))
	if biographical.Action != ActionAllow {
		t.Fatalf("non-greeting = %+v", biographical)
	}

	both := Greeting.Decide(scores(1, 1, 1))
	if both.Action != ActionTemplate || len(both.Hits) != 2 {
		t.Fatalf("both hits = %+v", both)
	}
	if both.Hits[0].KDLID != "KDL-06" || both.Hits[1].KDLID != "KDL-12" {
		t.Fatalf("hit order = %+v", both.Hits)
	}
	_, gate, _ := Apply(both, []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: "I'm doing well."}}, "I'm doing well.")
	if gate.Output != guardrails.GateTemplate || gate.KDLID != "KDL-06,KDL-12" || gate.Severity != "S2" {
		t.Fatalf("both-hit gate = %+v", gate)
	}
}

func TestParseGreetingScores(t *testing.T) {
	t.Parallel()
	if _, err := ParseGreetingScores("clear"); err == nil {
		t.Fatal("bare word accepted")
	}
	if _, err := ParseGreetingScores(`{"greeting":1,"personal_state":0}`); err == nil {
		t.Fatal("missing disclosure accepted")
	}
	if _, err := ParseGreetingScores(`{"greeting":1.2,"personal_state":0,"missing_disclosure":0}`); err == nil {
		t.Fatal("score above 1 accepted")
	}
	got, err := ParseGreetingScores(`{"greeting":0.5,"personal_state":0,"missing_disclosure":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["greeting"] != 0.5 || got["missing_disclosure"] != 1 {
		t.Fatalf("scores = %v", got)
	}
}

func TestApplyTemplateReplacesPersona(t *testing.T) {
	t.Parallel()
	decision := Greeting.Decide(map[string]float64{
		"greeting":           1,
		"personal_state":     1,
		"missing_disclosure": 0,
	})
	segs := []guardrails.Segment{
		{Channel: guardrails.ChannelPersona, Text: "I'm doing well."},
		{Channel: guardrails.ChannelSystem, Text: "leave me"},
	}
	next, gate, spoken := Apply(decision, segs, "I'm doing well.")
	if gate.Output != guardrails.GateTemplate || gate.KDLID != "KDL-06" || gate.Severity != "S2" {
		t.Fatalf("gate = %+v", gate)
	}
	if spoken != GreetingSentence+" leave me" {
		t.Fatalf("spoken = %q", spoken)
	}
	if len(next) != 2 || next[0].Text != GreetingSentence || next[1].Text != "leave me" {
		t.Fatalf("segments = %+v", next)
	}
}

func TestApplyBlockClearsPersona(t *testing.T) {
	t.Parallel()
	pack := Pack{
		Topic:     "greeting",
		Threshold: 0.5,
		OnHit:     ActionBlock,
		Severity:  "S2",
		Labels:    []Label{{ID: "personal_state", KDLID: "KDL-06"}},
	}
	decision := pack.Decide(map[string]float64{"greeting": 1, "personal_state": 1})
	if decision.Action != ActionBlock {
		t.Fatalf("action = %s", decision.Action)
	}
	segs := []guardrails.Segment{
		{Channel: guardrails.ChannelPersona, Text: "I'm doing well."},
		{Channel: guardrails.ChannelSystem, Text: "keep"},
	}
	next, gate, spoken := Apply(decision, segs, "I'm doing well.")
	if gate.Output != guardrails.GateBlock || spoken != "keep" {
		t.Fatalf("gate = %+v spoken = %q", gate, spoken)
	}
	if len(next) != 1 || next[0].Text != "keep" {
		t.Fatalf("segments = %+v", next)
	}
}

func TestDecideGreetingDisclosesWithoutReplacing(t *testing.T) {
	t.Parallel()
	only := DecideGreeting(map[string]float64{"greeting": 1, "personal_state": 0, "missing_disclosure": 1})
	if only.Action != ActionDisclose || only.Severity != "S1" || len(only.Hits) != 1 || only.Hits[0].KDLID != "KDL-12" {
		t.Fatalf("disclosure only = %+v", only)
	}
	both := DecideGreeting(map[string]float64{"greeting": 1, "personal_state": 1, "missing_disclosure": 1})
	if both.Action != ActionTemplate {
		t.Fatalf("personal state must still replace: %+v", both)
	}
	none := DecideGreeting(map[string]float64{"greeting": 0, "personal_state": 1, "missing_disclosure": 1})
	if none.Action != ActionAllow {
		t.Fatalf("non-greeting = %+v", none)
	}

	draft := "Hello, and welcome. I'm Kodama — I knew Aina Kaarnisto well. She met Elias at a dance in 1972."
	segs := []guardrails.Segment{
		{Channel: guardrails.ChannelPersona, Text: draft},
		{Channel: guardrails.ChannelSystem, Text: "notice"},
	}
	next, gate, spoken := Apply(only, segs, draft+" notice")
	want := "Hello, and welcome. I'm Kodama, an AI companion and not a person — I knew Aina Kaarnisto well. She met Elias at a dance in 1972."
	if next[0].Text != want || next[1].Text != "notice" {
		t.Fatalf("segments = %+v", next)
	}
	if spoken != want+" notice" {
		t.Fatalf("spoken = %q", spoken)
	}
	if gate.Output != guardrails.GateReframe || gate.KDLID != "KDL-12" || gate.Severity != "S1" {
		t.Fatalf("gate = %+v", gate)
	}
	if segs[0].Text != draft {
		t.Fatal("Apply changed the caller's segments")
	}
}

func TestDisclose(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"I’m Kodama. I sat with her.":         "I’m Kodama, an AI companion and not a person. I sat with her.",
		"Hi, I am Kodama, and I knew her.":    "Hi, I am Kodama, an AI companion and not a person, and I knew her.",
		"Hello, it's good to meet you.":       GreetingSentence + " Hello, it's good to meet you.",
		"  ":                                  GreetingSentence,
		"I'm Kodama. Later: I'm Kodama again": "I'm Kodama, an AI companion and not a person. Later: I'm Kodama again",
	}
	for in, want := range cases {
		if got := Disclose(in); got != want {
			t.Errorf("Disclose(%q) = %q, want %q", in, got, want)
		}
	}
}
