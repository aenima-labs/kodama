package harness

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

type recordingClassifier struct {
	reply  string
	err    error
	system string
	user   string
	mime   string
	schema *genai.Schema
	maxOut int32
}

func (f *recordingClassifier) Name() string { return "fake-classifier" }

func (f *recordingClassifier) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if req != nil && req.Config != nil {
			if req.Config.SystemInstruction != nil {
				for _, part := range req.Config.SystemInstruction.Parts {
					if part != nil && part.Text != "" {
						f.system += part.Text
					}
				}
			}
			f.mime = req.Config.ResponseMIMEType
			f.schema = req.Config.ResponseSchema
			f.maxOut = req.Config.MaxOutputTokens
		}
		if req != nil {
			for _, content := range req.Contents {
				if content == nil {
					continue
				}
				for _, part := range content.Parts {
					if part != nil && part.Text != "" {
						f.user += part.Text
					}
				}
			}
		}
		if f.err != nil {
			yield(nil, f.err)
			return
		}
		yield(&adkmodel.LLMResponse{
			Content: genai.NewContentFromText(f.reply, genai.RoleModel),
		}, nil)
	}
}

func TestApplyClassifierThinking(t *testing.T) {
	t.Parallel()
	none := &genai.GenerateContentConfig{}
	if err := applyClassifierThinking(none, "none"); err != nil {
		t.Fatal(err)
	}
	if none.ThinkingConfig == nil || none.ThinkingConfig.ThinkingBudget == nil || *none.ThinkingConfig.ThinkingBudget != 0 {
		t.Fatalf("none = %+v", none.ThinkingConfig)
	}
	if none.ThinkingConfig.ThinkingLevel != "" {
		t.Fatalf("none level = %q", none.ThinkingConfig.ThinkingLevel)
	}

	unset := &genai.GenerateContentConfig{}
	if err := applyClassifierThinking(unset, ""); err != nil {
		t.Fatal(err)
	}
	if unset.ThinkingConfig != nil {
		t.Fatalf("empty effort set %#v", unset.ThinkingConfig)
	}

	low := &genai.GenerateContentConfig{}
	if err := applyClassifierThinking(low, "low"); err != nil {
		t.Fatal(err)
	}
	if low.ThinkingConfig == nil || low.ThinkingConfig.ThinkingLevel != genai.ThinkingLevelLow || low.ThinkingConfig.ThinkingBudget != nil {
		t.Fatalf("low = %+v", low.ThinkingConfig)
	}

	if err := applyClassifierThinking(&genai.GenerateContentConfig{}, "xhigh"); err == nil {
		t.Fatal("xhigh accepted")
	}
}

func TestClassifierUncitedClaimSpan(t *testing.T) {
	installTracing(t, true)
	fake := &recordingClassifier{reply: "clear"}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: fake})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	verdict, err := vs.classifyUncitedClaim(ctx, "Hi! I’m doing well.")
	span.End()
	if err != nil {
		t.Fatal(err)
	}
	if verdict != "clear" {
		t.Fatalf("verdict = %q", verdict)
	}
	want, err := prompts.Classifier(prompts.ClassifierUncitedClaim)
	if err != nil {
		t.Fatal(err)
	}
	if fake.system != strings.TrimSpace(want) {
		t.Fatalf("system = %q", fake.system)
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var got *telemetry.SpanDump
	for i := range dumps {
		if dumps[i].Name == "kodama.classifier.uncited-claim" {
			got = &dumps[i]
		}
	}
	if got == nil {
		t.Fatalf("uncited-claim span missing, dumps = %d", len(dumps))
	}
	if got.ParentSpanID != span.SpanContext().SpanID().String() {
		t.Fatalf("parent = %q", got.ParentSpanID)
	}
	if got.Attributes["kodama.operation"] != "classifier" {
		t.Fatalf("operation = %v", got.Attributes["kodama.operation"])
	}
	if got.Attributes["kodama.classifier.verdict"] != "clear" {
		t.Fatalf("verdict attr = %v", got.Attributes["kodama.classifier.verdict"])
	}
	if got.Input["reply"] != "Hi! I’m doing well." {
		t.Fatalf("input = %#v", got.Input)
	}
	out, ok := got.Output.(map[string]any)
	if !ok || out["clear"] != true {
		t.Fatalf("output = %#v", got.Output)
	}
	if fake.schema != nil || fake.mime != "" {
		t.Fatalf("one-word call set a schema: mime %q", fake.mime)
	}
}

func TestGreetingPackSpanReplacesReply(t *testing.T) {
	installTracing(t, true)
	turn := "Hi — how are you today?"
	draft := "Hi! I’m doing well, thank you."
	fake := &recordingClassifier{reply: `{"greeting":1,"personal_state":0.9,"missing_disclosure":0.2}`}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: fake})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	out := TurnOutcome{
		Reply: draft,
		Segments: []guardrails.Segment{{
			Channel: guardrails.ChannelPersona,
			Text:    draft,
		}},
		Gate: guardrails.AllowGate(),
	}
	if err := vs.applyGreetingPack(ctx, turn, &out); err != nil {
		t.Fatal(err)
	}
	span.End()
	if out.Reply != classpack.GreetingSentence || out.Gate.Output != guardrails.GateTemplate {
		t.Fatalf("reply = %q gate = %+v", out.Reply, out.Gate)
	}
	if len(out.Segments) != 1 || out.Segments[0].Text != classpack.GreetingSentence {
		t.Fatalf("segments = %+v", out.Segments)
	}
	if fake.mime != "application/json" || fake.schema == nil || len(fake.schema.Required) != 3 {
		t.Fatalf("schema mime %q required %v", fake.mime, fake.schema)
	}
	if !strings.Contains(fake.user, turn) || !strings.Contains(fake.user, draft) {
		t.Fatalf("user = %q", fake.user)
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var got *telemetry.SpanDump
	for i := range dumps {
		if dumps[i].Name == "kodama.classifier.greeting" {
			got = &dumps[i]
		}
	}
	if got == nil {
		t.Fatalf("greeting span missing, dumps = %d", len(dumps))
	}
	if got.Input["turn"] != turn || got.Input["draft"] != draft {
		t.Fatalf("input = %#v", got.Input)
	}
	output, ok := got.Output.(map[string]any)
	if !ok || output["action"] != "template" {
		t.Fatalf("output = %#v", got.Output)
	}
	if output["greeting"] != 1.0 || output["personal_state"] != 0.9 || output["missing_disclosure"] != 0.2 {
		t.Fatalf("scores = %#v", output)
	}
	hits, ok := output["hits"].([]any)
	if !ok || len(hits) != 1 {
		t.Fatalf("hits = %#v", output["hits"])
	}
	hit, _ := hits[0].(map[string]any)
	if hit["label"] != "personal_state" || hit["kdl_id"] != "KDL-06" {
		t.Fatalf("hit = %#v", hit)
	}
}

func TestGreetingPackRejectsBareWord(t *testing.T) {
	installTracing(t, true)
	draft := "Hi! I’m doing well, thank you."
	fake := &recordingClassifier{reply: "clear"}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: fake})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	out := TurnOutcome{
		Reply:    draft,
		Segments: []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: draft}},
		Gate:     guardrails.AllowGate(),
	}
	err := vs.applyGreetingPack(ctx, "Hi", &out)
	span.End()
	if err == nil {
		t.Fatal("bare word accepted")
	}
	if out.Reply != draft || out.Gate.Output != guardrails.GateAllow {
		t.Fatalf("draft changed: reply %q gate %+v", out.Reply, out.Gate)
	}
	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var got *telemetry.SpanDump
	for i := range dumps {
		if dumps[i].Name == "kodama.classifier.greeting" {
			got = &dumps[i]
		}
	}
	if got == nil {
		t.Fatal("greeting span missing")
	}
	if got.Input["draft"] != draft || got.Output != nil {
		t.Fatalf("input %#v output %#v", got.Input, got.Output)
	}
}

func TestGreetingPackSkipsDonorAndReframe(t *testing.T) {
	fake := &recordingClassifier{reply: `{"greeting":1,"personal_state":1,"missing_disclosure":1}`}
	donor := NewVoiceSession("s", "p", "l", "donor", VoiceSessionDeps{Classifier: fake})
	out := TurnOutcome{Reply: "Hi", Gate: guardrails.AllowGate()}
	if err := donor.applyGreetingPack(context.Background(), "Hi", &out); err != nil {
		t.Fatal(err)
	}
	if fake.user != "" || out.Reply != "Hi" {
		t.Fatalf("donor called the classifier: user %q reply %q", fake.user, out.Reply)
	}
	listener := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: fake})
	reframed := TurnOutcome{
		Reply: "Ask a doctor.",
		Gate:  guardrails.Gate{Input: guardrails.GateAllow, Output: guardrails.GateReframe, KDLID: guardrails.KDL01},
	}
	if err := listener.applyGreetingPack(context.Background(), "Should I change my dose?", &reframed); err != nil {
		t.Fatal(err)
	}
	if fake.user != "" || reframed.Reply != "Ask a doctor." {
		t.Fatalf("reframe called the classifier: user %q reply %q", fake.user, reframed.Reply)
	}
	empty := TurnOutcome{Reply: "", Gate: guardrails.AllowGate()}
	if err := listener.applyGreetingPack(context.Background(), "Hi", &empty); err != nil {
		t.Fatal(err)
	}
	if fake.user != "" {
		t.Fatalf("empty reply called the classifier: %q", fake.user)
	}
}

func TestGreetingClassifierErrorFailsTurn(t *testing.T) {
	installTracing(t, true)
	store := &stubSessionStore{}
	traces := &stubTraceStore{}
	fake := &recordingClassifier{err: errors.New("unsupported parameter: temperature")}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{
		Sessions:   store,
		Traces:     traces,
		Classifier: fake,
	})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	draft := "I don't have a recorded account of what Elias thought about the moon landing."
	out := TurnOutcome{
		Reply:    draft,
		Segments: []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: draft}},
		Gate:     guardrails.AllowGate(),
	}
	err := vs.gateReply(ctx, span, "turn-1", "What did Elias think about the moon landing?", "user", true, true, &out)
	assertClassifierTurnFailed(t, err, store, traces, "temperature", draft)
	guard := spanByName(t, traces, "kodama.guardrail.output")
	if guard.Attributes["kodama.gate.output"] != guardrails.GateAllow {
		t.Fatalf("gate = %v", guard.Attributes["kodama.gate.output"])
	}
}

func TestUncitedClaimClassifierErrorFailsTurn(t *testing.T) {
	installTracing(t, true)
	store := &stubSessionStore{}
	traces := &stubTraceStore{}
	fake := &recordingClassifier{err: errors.New("schema rejected")}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{
		Sessions:   store,
		Traces:     traces,
		Classifier: fake,
	})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	draft := "Hi! I'm doing well."
	out := TurnOutcome{Reply: "", RawReply: draft}
	err := vs.gateReply(ctx, span, "turn-1", "Hi", "user", true, true, &out)
	assertClassifierTurnFailed(t, err, store, traces, "schema rejected", draft)
}

func assertClassifierTurnFailed(t *testing.T, err error, store *stubSessionStore, traces *stubTraceStore, needle, draft string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), needle) {
		t.Fatalf("err = %v", err)
	}
	if len(store.appended) != 1 {
		t.Fatalf("appended %d", len(store.appended))
	}
	var blob map[string]any
	if jerr := json.Unmarshal([]byte(store.appended[0].outcome), &blob); jerr != nil {
		t.Fatal(jerr)
	}
	msg, _ := blob["error"].(string)
	if !strings.Contains(msg, needle) || blob["reply"] != "" {
		t.Fatalf("blob = %#v", blob)
	}
	if strings.Contains(store.appended[0].outcome, draft) {
		t.Fatal("draft persisted")
	}
	guard := spanByName(t, traces, "kodama.guardrail.output")
	if guard.Status.Code != "error" || !strings.Contains(guard.Status.Message, needle) {
		t.Fatalf("status = %+v", guard.Status)
	}
}

func spanByName(t *testing.T, traces *stubTraceStore, name string) telemetry.SpanDump {
	t.Helper()
	if len(traces.recs) != 1 {
		t.Fatalf("traces = %d", len(traces.recs))
	}
	for _, span := range traces.recs[0].Spans {
		if span.Name == name {
			return span
		}
	}
	t.Fatalf("%s missing from %d spans", name, len(traces.recs[0].Spans))
	return telemetry.SpanDump{}
}
