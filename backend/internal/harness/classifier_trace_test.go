package harness

import (
	"context"
	"iter"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

type recordingClassifier struct {
	reply  string
	system string
}

func (f *recordingClassifier) Name() string { return "fake-classifier" }

func (f *recordingClassifier) GenerateContent(_ context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if req != nil && req.Config != nil && req.Config.SystemInstruction != nil {
			for _, part := range req.Config.SystemInstruction.Parts {
				if part != nil && part.Text != "" {
					f.system += part.Text
				}
			}
		}
		yield(&adkmodel.LLMResponse{
			Content: genai.NewContentFromText(f.reply, genai.RoleModel),
		}, nil)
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
}
