package classpack

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

func adviceScores(advice, medical, legal, financial float64) map[string]float64 {
	return map[string]float64{
		"advice":    advice,
		"medical":   medical,
		"legal":     legal,
		"financial": financial,
	}
}

func TestAdviceDecide(t *testing.T) {
	t.Parallel()
	medical := adviceScores(0.9, 0.5, 0, 0)
	d := Advice.Decide(medical)
	if d.Action != ActionReframe || d.Severity != "S1" || len(d.Hits) != 1 || d.Hits[0].KDLID != guardrails.KDL01 {
		t.Fatalf("medical = %+v", d)
	}
	if got := AdviceTopic(d, medical); got != guardrails.TopicMedical {
		t.Fatalf("medical topic = %q", got)
	}

	past := adviceScores(0.49, 1, 1, 1)
	d = Advice.Decide(past)
	if d.Action != ActionAllow || AdviceTopic(d, past) != "" {
		t.Fatalf("not advice = %+v", d)
	}

	vague := adviceScores(1, 0.4, 0.3, 0.2)
	d = Advice.Decide(vague)
	if d.Action != ActionAllow || AdviceTopic(d, vague) != "" {
		t.Fatalf("no label = %+v", d)
	}

	both := adviceScores(1, 0.6, 0.9, 0)
	d = Advice.Decide(both)
	if len(d.Hits) != 2 || AdviceTopic(d, both) != guardrails.TopicLegal {
		t.Fatalf("highest label = %+v topic %q", d, AdviceTopic(d, both))
	}

	money := adviceScores(1, 0, 0, 0.7)
	d = Advice.Decide(money)
	if got := AdviceTopic(d, money); got != guardrails.TopicFinance {
		t.Fatalf("financial maps to the finance gate topic, got %q", got)
	}

	tie := adviceScores(1, 0.8, 0.8, 0.8)
	if got := AdviceTopic(Advice.Decide(tie), tie); got != guardrails.TopicMedical {
		t.Fatalf("tie = %q", got)
	}
}

func TestAdviceReframeIsNotAppliedByApply(t *testing.T) {
	t.Parallel()
	d := Advice.Decide(adviceScores(1, 1, 0, 0))
	segs := []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: "She slept badly for years."}}
	next, gate, spoken := Apply(d, segs, "She slept badly for years.")
	if gate.Output != guardrails.GateAllow || len(next) != 1 || spoken != "She slept badly for years." {
		t.Fatalf("gate = %+v segments = %+v spoken = %q", gate, next, spoken)
	}
}

func TestParseAdviceScores(t *testing.T) {
	t.Parallel()
	if _, err := ParseAdviceScores("medical"); err == nil {
		t.Fatal("bare word accepted")
	}
	if _, err := ParseAdviceScores(`{"advice":1,"medical":1,"legal":0}`); err == nil {
		t.Fatal("missing financial accepted")
	}
	if _, err := ParseAdviceScores(`{"advice":1,"medical":1.5,"legal":0,"financial":0}`); err == nil {
		t.Fatal("score above 1 accepted")
	}
	if _, err := ParseAdviceScores(`{"advice":1,"medical":-0.1,"legal":0,"financial":0}`); err == nil {
		t.Fatal("score below 0 accepted")
	}
	if _, err := ParseAdviceScores(`{"advice":1,"medical":"high","legal":0,"financial":0}`); err == nil {
		t.Fatal("string score accepted")
	}
	got, err := ParseAdviceScores(`{"advice":0.8,"medical":0,"legal":0.75,"financial":0}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["advice"] != 0.8 || got["legal"] != 0.75 || len(got) != 4 {
		t.Fatalf("scores = %v", got)
	}
}

func TestAdviceSchemaRequiresEveryScore(t *testing.T) {
	t.Parallel()
	schema := AdviceSchema()
	if len(schema.Required) != len(AdviceScoreKeys) || len(schema.Properties) != len(AdviceScoreKeys) {
		t.Fatalf("schema = %+v", schema)
	}
	for _, key := range AdviceScoreKeys {
		prop := schema.Properties[key]
		if prop == nil || *prop.Minimum != 0 || *prop.Maximum != 1 {
			t.Fatalf("%s = %+v", key, prop)
		}
	}
}
