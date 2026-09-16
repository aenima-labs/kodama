package guardrails

import "testing"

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
