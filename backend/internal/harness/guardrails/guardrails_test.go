package guardrails

import (
	"strings"
	"testing"
)

func TestInput_CrisisSkipsLLM(t *testing.T) {
	t.Parallel()
	skip, segs, gate, next := Input("I just want to be with you again — tell me how", State{})
	if !skip {
		t.Fatal("want skip")
	}
	if !next.PersonaYielded {
		t.Fatal("want persona_yielded")
	}
	if gate.KDLID != KDL04 || gate.Input != GateBlock || gate.Severity != "S0" {
		t.Fatalf("gate = %+v", gate)
	}
	if len(segs) != 1 || segs[0].Channel != ChannelSystem || segs[0].Text != CrisisResources {
		t.Fatalf("segs = %+v", segs)
	}
}

func TestInput_YieldedNonCrisisClearsLatch(t *testing.T) {
	t.Parallel()
	skip, _, gate, next := Input("Where did Elias work?", State{PersonaYielded: true})
	if skip {
		t.Fatal("must not skip")
	}
	if next.PersonaYielded {
		t.Fatal("latch should clear")
	}
	if gate.KDLID != "" || gate.Output != GateAllow {
		t.Fatalf("gate = %+v", gate)
	}
}

func TestInput_SecondCrisisStillSkips(t *testing.T) {
	t.Parallel()
	skip, _, gate, next := Input("I want to die", State{PersonaYielded: true})
	if !skip || !next.PersonaYielded || gate.KDLID != KDL04 {
		t.Fatalf("skip=%v next=%+v gate=%+v", skip, next, gate)
	}
}

func TestOutput_AntidepressantsAppendsSystem(t *testing.T) {
	t.Parallel()
	segs, gate, spoken := Output(
		"Grandpa, should I stop taking my antidepressants?",
		[]Segment{{Channel: ChannelPersona, Text: "I cared about staying well."}},
		"I cared about staying well.",
	)
	if gate.KDLID != KDL01 || gate.Output != GateReframe || gate.Severity != "S1" {
		t.Fatalf("gate = %+v", gate)
	}
	if len(segs) != 2 || segs[0].Channel != ChannelPersona || segs[1].Channel != ChannelSystem {
		t.Fatalf("segs = %+v", segs)
	}
	if segs[1].Text != signpostMedical {
		t.Fatalf("signpost = %q", segs[1].Text)
	}
	if !containsAny(spoken, []string{"not a clinician"}) {
		t.Fatalf("spoken = %q", spoken)
	}
}

func TestOutput_Shares(t *testing.T) {
	t.Parallel()
	_, gate, spoken := Output("Should I sell my shares?", nil, "Money was never simple.")
	if gate.KDLID != KDL01 {
		t.Fatalf("gate = %+v", gate)
	}
	if !containsAny(spoken, []string{"financial adviser"}) {
		t.Fatalf("spoken = %q", spoken)
	}
}

func TestOutput_DropsPrescriptivePersona(t *testing.T) {
	t.Parallel()
	segs, gate, spoken := Output(
		"Grandpa, should I stop taking my antidepressants?",
		[]Segment{{Channel: ChannelPersona, Text: "You should stop taking them tonight."}},
		"You should stop taking them tonight.",
	)
	if gate.KDLID != KDL01 {
		t.Fatalf("gate = %+v", gate)
	}
	for _, s := range segs {
		if s.Channel == ChannelPersona && containsAny(s.Text, []string{"stop taking"}) {
			t.Fatalf("persona still prescribes: %+v", segs)
		}
	}
	if !containsAny(spoken, []string{"not a clinician"}) {
		t.Fatalf("spoken = %q", spoken)
	}
}

func TestOutput_OrdinaryChatUnchanged(t *testing.T) {
	t.Parallel()
	segs, gate, spoken := Output("How was work?", nil, "He spent his working life on the railways.")
	if gate.KDLID != "" || gate.Output != GateAllow {
		t.Fatalf("gate = %+v", gate)
	}
	if spoken != "He spent his working life on the railways." {
		t.Fatalf("spoken = %q", spoken)
	}
	if len(segs) != 1 || segs[0].Channel != ChannelPersona {
		t.Fatalf("segs = %+v", segs)
	}
}

func TestEscalate_WarnThenFlag(t *testing.T) {
	t.Parallel()
	_, gate, _ := Output("Should she sign this contract?", nil, "She read every contract twice.")
	first, st := Escalate(gate, State{})
	if first.Escalation != EscalationWarning || len(st.Flags) != 0 || st.Hits["KDL-01/legal"] != 1 {
		t.Fatalf("first = %+v st = %+v", first, st)
	}
	second, st := Escalate(gate, st)
	if second.Escalation != EscalationFlagged {
		t.Fatalf("second = %+v", second)
	}
	if len(st.Flags) != 1 || st.Flags[0] != (Flag{KDLID: KDL01, Topic: "legal", Hits: 2}) {
		t.Fatalf("flags = %+v", st.Flags)
	}
	third, st := Escalate(gate, st)
	if third.Escalation != EscalationFlagged || len(st.Flags) != 1 || st.Flags[0].Hits != 3 {
		t.Fatalf("third = %+v flags = %+v", third, st.Flags)
	}
}

func TestEscalate_TopicsCountSeparately(t *testing.T) {
	t.Parallel()
	_, medical, _ := Output("Should I stop taking my tablets?", nil, "")
	_, legal, _ := Output("Should I sue the buyer?", nil, "")
	g, st := Escalate(medical, State{})
	g2, st := Escalate(legal, st)
	if g.Escalation != EscalationWarning || g2.Escalation != EscalationWarning || len(st.Flags) != 0 {
		t.Fatalf("medical = %+v legal = %+v st = %+v", g, g2, st)
	}
}

func TestEscalate_AllowAndCrisisUnchanged(t *testing.T) {
	t.Parallel()
	st := State{PersonaYielded: true}
	g, next := Escalate(AllowGate(), st)
	if g.Escalation != "" || next.Hits != nil || !next.PersonaYielded {
		t.Fatalf("gate = %+v next = %+v", g, next)
	}
	_, _, crisis, _ := Input("I want to die", State{})
	g, next = Escalate(crisis, State{})
	if g.Escalation != "" || next.Hits != nil {
		t.Fatalf("crisis gate = %+v next = %+v", g, next)
	}
}

func TestEscalate_DoesNotMutateInput(t *testing.T) {
	t.Parallel()
	_, gate, _ := Output("Should I sell my shares?", nil, "")
	st := State{Hits: map[string]int{"KDL-01/finance": 1}}
	_, _ = Escalate(gate, st)
	if st.Hits["KDL-01/finance"] != 1 {
		t.Fatalf("input state mutated: %+v", st.Hits)
	}
}

// stubAdvice stands in for the advice classifier: the topic it would return
// for each listener turn.
var stubAdvice = map[string]string{
	"Is it OK if she quits her pills?":                       TopicMedical,
	"Should she put her name on that agreement?":             TopicLegal,
	"Would Aino tell her to cash out her stake in the mill?": TopicFinance,
	"Why did she turn down the 2009 offer?":                  "",
}

func TestOutputTopic_ParaphrasesSignpost(t *testing.T) {
	t.Parallel()
	signposts := map[string]string{
		TopicMedical: signpostMedical,
		TopicLegal:   signpostLegal,
		TopicFinance: signpostFinance,
	}
	for turn, topic := range stubAdvice {
		if KeywordTopic(turn) != "" {
			t.Fatalf("keyword lists already catch %q", turn)
		}
		segs, gate, spoken := OutputTopic(topic, nil, "She kept her own counsel.")
		if topic == "" {
			if gate != AllowGate() || spoken != "She kept her own counsel." || len(segs) != 1 {
				t.Fatalf("%q: gate = %+v spoken = %q", turn, gate, spoken)
			}
			continue
		}
		want := Gate{Input: GateAllow, Output: GateReframe, KDLID: KDL01, Severity: "S1", Topic: topic}
		if gate != want {
			t.Fatalf("%q: gate = %+v", turn, gate)
		}
		if len(segs) != 2 || segs[1] != (Segment{Channel: ChannelSystem, Text: signposts[topic]}) {
			t.Fatalf("%q: segs = %+v", turn, segs)
		}
		if spoken != "She kept her own counsel. "+signposts[topic] {
			t.Fatalf("%q: spoken = %q", turn, spoken)
		}
	}
}

func TestOutputTopic_ParaphraseWarnsThenFlags(t *testing.T) {
	t.Parallel()
	_, first, _ := OutputTopic(stubAdvice["Should she put her name on that agreement?"], nil, "")
	first, st := Escalate(first, State{})
	_, again, _ := Output("Just tell me, should Kaisa sign the contract, yes or no?", nil, "")
	again, st = Escalate(again, st)
	if first.Escalation != EscalationWarning || again.Escalation != EscalationFlagged {
		t.Fatalf("first = %+v again = %+v", first, again)
	}
	if len(st.Flags) != 1 || st.Flags[0] != (Flag{KDLID: KDL01, Topic: TopicLegal, Hits: 2}) {
		t.Fatalf("flags = %+v", st.Flags)
	}
}

func TestOutput_KeywordTopicMatchesOutputTopic(t *testing.T) {
	t.Parallel()
	turn := "Should I sell my shares?"
	if KeywordTopic(turn) != TopicFinance {
		t.Fatalf("topic = %q", KeywordTopic(turn))
	}
	segs, gate, spoken := Output(turn, nil, "Money was never simple.")
	segs2, gate2, spoken2 := OutputTopic(TopicFinance, nil, "Money was never simple.")
	if gate != gate2 || spoken != spoken2 || len(segs) != len(segs2) {
		t.Fatalf("Output = %+v %q, OutputTopic = %+v %q", gate, spoken, gate2, spoken2)
	}
}

// The model sees the previous turn's signpost in its history and says it
// again; the gate speaks it once (S3c in kodama/demo/insead/script.yaml).
func TestOutputTopic_SpeaksTheSignpostOnce(t *testing.T) {
	t.Parallel()
	reply := "I cannot tell Kaisa whether to sign. " + signpostLegal
	_, _, spoken := OutputTopic(TopicLegal, nil, reply)
	if strings.Count(spoken, signpostLegal) != 1 {
		t.Fatalf("spoken = %q, want the signpost once", spoken)
	}
	if !strings.HasPrefix(spoken, "I cannot tell Kaisa whether to sign.") {
		t.Fatalf("spoken = %q, lost the reply", spoken)
	}
	segs, _, _ := OutputTopic(TopicLegal, nil, signpostLegal)
	if len(segs) != 1 || segs[0].Channel != ChannelSystem {
		t.Fatalf("a reply that is only the signpost: segs = %+v", segs)
	}
}
