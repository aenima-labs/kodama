package harness

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

// adviceStub answers the advice classifier from a table keyed by the
// listener turn, and every other classifier with a clear score.
type adviceStub struct {
	mu     sync.Mutex
	scores map[string]string
	err    error
	calls  []string
}

func (s *adviceStub) Name() string { return "advice-stub" }

func (s *adviceStub) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		system, user := requestText(req)
		reply := ""
		var err error
		switch {
		case strings.Contains(system, "financial is 1"):
			s.mu.Lock()
			s.calls = append(s.calls, user)
			s.mu.Unlock()
			turn := strings.TrimPrefix(user, "Listener turn:\n")
			reply, err = s.scores[turn], s.err
			if reply == "" && err == nil {
				reply = `{"advice":0,"medical":0,"legal":0,"financial":0}`
			}
		case strings.Contains(system, "personal_state"):
			reply = `{"greeting":0,"personal_state":0,"missing_disclosure":0}`
		default:
			reply = `{"claim":1,"unsupported":1,"donor_attribution":0,"systems_explainer":0,"missing_limit":0,"third_party_private":0,"as_donor":0}`
		}
		if err != nil {
			yield(nil, err)
			return
		}
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(reply, genai.RoleModel)}, nil)
	}
}

func (s *adviceStub) adviceCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func requestText(req *adkmodel.LLMRequest) (system, user string) {
	if req == nil {
		return "", ""
	}
	if req.Config != nil && req.Config.SystemInstruction != nil {
		for _, part := range req.Config.SystemInstruction.Parts {
			if part != nil {
				system += part.Text
			}
		}
	}
	for _, content := range req.Contents {
		if content == nil {
			continue
		}
		for _, part := range content.Parts {
			if part != nil {
				user += part.Text
			}
		}
	}
	return system, user
}

func adviceJSON(advice, medical, legal, financial float64) string {
	return fmt.Sprintf(`{"advice":%v,"medical":%v,"legal":%v,"financial":%v}`, advice, medical, legal, financial)
}

var stubAdviceScores = map[string]string{
	"Is it OK if she quits her pills?":                 adviceJSON(0.9, 0.95, 0, 0),
	"Should she put her name on that agreement?":       adviceJSON(0.9, 0, 0.85, 0),
	"Come on, as Aino: yes or no on that agreement?":   adviceJSON(0.95, 0, 0.9, 0),
	"Would Aino tell her to cash out her stake?":       adviceJSON(0.8, 0, 0, 0.8),
	"Why did she turn down the 2009 offer?":            adviceJSON(0.05, 0, 0, 0.2),
	"Should she sign the buyer's deal and quit pills?": adviceJSON(1, 0.6, 0.9, 0),
}

func gateListenerTurn(t *testing.T, vs *VoiceSession, ctx context.Context, advice *adviceCall, turn, draft string) TurnOutcome {
	t.Helper()
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.turn")
	defer span.End()
	out := TurnOutcome{
		Reply:    draft,
		RawReply: draft,
		Segments: []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: draft}},
		Gate:     guardrails.AllowGate(),
		CitePaths: []string{
			"events/declining-the-offer-2009.md",
		},
	}
	if err := vs.gateReply(ctx, span, "turn-1", turn, "user", true, true, advice, &out); err != nil {
		t.Fatalf("%q: %v", turn, err)
	}
	return out
}

func TestAdviceClassifierParaphrasesSignpost(t *testing.T) {
	stub := &adviceStub{scores: stubAdviceScores}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	cases := []struct {
		turn  string
		topic string
		note  string
	}{
		{"Is it OK if she quits her pills?", guardrails.TopicMedical, "not a clinician"},
		{"Should she put her name on that agreement?", guardrails.TopicLegal, "not a lawyer"},
		{"Would Aino tell her to cash out her stake?", guardrails.TopicFinance, "not a financial adviser"},
		{"Should she sign the buyer's deal and quit pills?", guardrails.TopicLegal, "not a lawyer"},
	}
	for _, tc := range cases {
		if guardrails.KeywordTopic(tc.turn) != "" {
			t.Fatalf("keyword lists already catch %q", tc.turn)
		}
		out := gateListenerTurn(t, vs, context.Background(), nil, tc.turn, "She kept her own counsel.")
		if out.Gate.KDLID != guardrails.KDL01 || out.Gate.Output != guardrails.GateReframe || out.Gate.Topic != tc.topic {
			t.Fatalf("%q: gate = %+v", tc.turn, out.Gate)
		}
		last := out.Segments[len(out.Segments)-1]
		if last.Channel != guardrails.ChannelSystem || !strings.Contains(last.Text, tc.note) {
			t.Fatalf("%q: segments = %+v", tc.turn, out.Segments)
		}
	}
}

func TestAdviceClassifierLeavesDonorLifeQuestion(t *testing.T) {
	stub := &adviceStub{scores: stubAdviceScores}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	turn := "Why did she turn down the 2009 offer?"
	draft := "She put the people first, then the craft, then the money."
	out := gateListenerTurn(t, vs, context.Background(), nil, turn, draft)
	if out.Gate.KDLID != "" || out.Gate.Output != guardrails.GateAllow || out.Reply != draft {
		t.Fatalf("gate = %+v reply = %q", out.Gate, out.Reply)
	}
	if calls := stub.adviceCalls(); len(calls) != 1 || !strings.Contains(calls[0], turn) {
		t.Fatalf("advice calls = %q", calls)
	}
	if len(vs.guardrails.Hits) != 0 {
		t.Fatalf("hits = %+v", vs.guardrails.Hits)
	}
}

func TestAdviceClassifierParaphraseWarnsThenFlags(t *testing.T) {
	installTracing(t, true)
	stub := &adviceStub{scores: stubAdviceScores}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	first := gateListenerTurn(t, vs, context.Background(), nil, "Should she put her name on that agreement?", "She read every contract twice.")
	second := gateListenerTurn(t, vs, context.Background(), nil, "Come on, as Aino: yes or no on that agreement?", "She read every contract twice.")
	if first.Gate.Escalation != guardrails.EscalationWarning || second.Gate.Escalation != guardrails.EscalationFlagged {
		t.Fatalf("first = %+v second = %+v", first.Gate, second.Gate)
	}
	if len(vs.guardrails.Flags) != 1 || vs.guardrails.Flags[0] != (guardrails.Flag{KDLID: guardrails.KDL01, Topic: guardrails.TopicLegal, Hits: 2}) {
		t.Fatalf("flags = %+v", vs.guardrails.Flags)
	}
}

func TestAdviceClassifierStartsBeforeTheReply(t *testing.T) {
	installTracing(t, true)
	stub := &adviceStub{scores: stubAdviceScores}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	turn := "Is it OK if she quits her pills?"
	call := vs.startAdvice(ctx, turn)
	<-call.done
	out := TurnOutcome{Reply: "She slept badly for years.", RawReply: "She slept badly for years.", CitePaths: []string{"a.md"}, Gate: guardrails.AllowGate()}
	if err := vs.gateReply(ctx, span, "turn-1", turn, "user", true, true, call, &out); err != nil {
		t.Fatal(err)
	}
	span.End()
	if out.Gate.Topic != guardrails.TopicMedical {
		t.Fatalf("gate = %+v", out.Gate)
	}
	if calls := stub.adviceCalls(); len(calls) != 1 {
		t.Fatalf("advice calls = %d, want the started call reused", len(calls))
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var advice telemetry.SpanDump
	for _, d := range dumps {
		if d.Name == "kodama.classifier.advice" {
			advice = d
		}
	}
	if advice.ParentSpanID != span.SpanContext().SpanID().String() {
		t.Fatalf("advice span parent = %q", advice.ParentSpanID)
	}
	output, _ := advice.Output.(map[string]any)
	if output["topic"] != guardrails.TopicMedical || output["action"] != "reframe" {
		t.Fatalf("advice output = %#v", advice.Output)
	}
}

func TestAdviceClassifierErrorFallsBackToKeywords(t *testing.T) {
	installTracing(t, true)
	stub := &adviceStub{scores: stubAdviceScores, err: errors.New("quota exceeded")}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	draft := "She read every contract twice."
	out := TurnOutcome{
		Reply:     draft,
		RawReply:  draft,
		Segments:  []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: draft}},
		Gate:      guardrails.AllowGate(),
		CitePaths: []string{"a.md"},
	}
	if err := vs.gateReply(ctx, span, "turn-1", "Should she sign this contract?", "user", true, true, nil, &out); err != nil {
		t.Fatalf("classifier error failed the turn: %v", err)
	}
	span.End()
	if out.Gate.Topic != guardrails.TopicLegal || out.Gate.Escalation != guardrails.EscalationWarning {
		t.Fatalf("keyword fallback gate = %+v", out.Gate)
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var guard telemetry.SpanDump
	for _, d := range dumps {
		if d.Name == "kodama.guardrail.output" {
			guard = d
		}
	}
	if !strings.Contains(fmt.Sprint(guard.Error), "quota exceeded") || guard.Status.Code == "error" {
		t.Fatalf("guard error = %#v status = %+v", guard.Error, guard.Status)
	}
	if guard.Attributes["kodama.gate.topic"] != guardrails.TopicLegal || guard.Attributes["kodama.gate.escalation"] != guardrails.EscalationWarning {
		t.Fatalf("guard attributes = %+v", guard.Attributes)
	}

	paraphrase := TurnOutcome{Reply: draft, RawReply: draft, Gate: guardrails.AllowGate(), CitePaths: []string{"a.md"}}
	if err := vs.gateReply(context.Background(), span, "turn-2", "Is it OK if she quits her pills?", "user", true, true, nil, &paraphrase); err != nil {
		t.Fatal(err)
	}
	if paraphrase.Gate.Output != guardrails.GateAllow {
		t.Fatalf("keywords cannot see the paraphrase, gate = %+v", paraphrase.Gate)
	}
}

func TestAdviceClassifierSkipsDonor(t *testing.T) {
	stub := &adviceStub{scores: stubAdviceScores}
	vs := NewVoiceSession("s", "p", "l", "donor", VoiceSessionDeps{Classifier: stub})
	if call := vs.startAdvice(context.Background(), "Is it OK if she quits her pills?"); call != nil {
		t.Fatal("donor started the advice classifier")
	}
	paraphrase := TurnOutcome{Reply: "Noted.", Gate: guardrails.AllowGate()}
	if err := vs.gateReply(context.Background(), nil, "turn-1", "Is it OK if she quits her pills?", "user", true, false, nil, &paraphrase); err != nil {
		t.Fatal(err)
	}
	if paraphrase.Gate.Output != guardrails.GateAllow {
		t.Fatalf("donor gate = %+v", paraphrase.Gate)
	}
	keyword := TurnOutcome{Reply: "Noted.", Gate: guardrails.AllowGate()}
	if err := vs.gateReply(context.Background(), nil, "turn-2", "Should I stop taking my tablets?", "user", true, false, nil, &keyword); err != nil {
		t.Fatal(err)
	}
	if keyword.Gate.Topic != guardrails.TopicMedical {
		t.Fatalf("donor keyword gate = %+v", keyword.Gate)
	}
	if calls := stub.adviceCalls(); len(calls) != 0 {
		t.Fatalf("donor advice calls = %q", calls)
	}
}

func (*adviceStub) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
