package harness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"go.opentelemetry.io/otel/sdk/trace"
)

func TestInstrumentLLM_RequestPayloadHasNoPromptBodies(t *testing.T) {
	version := "3"
	rec := NewTurnRecorder(false, nil)
	s := telemetry.NewSink()
	tp := trace.NewTracerProvider(trace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	ctx, span := tp.Tracer("test").Start(context.Background(), "generate_content gemma3:4b")
	ctx = WithTurnRecorder(ctx, rec)
	ctx = WithPromptRef(ctx, PromptRef{Name: "friend", Version: version, Part: "system"})

	wm := promptctx.WorkingMemorySentinel + "\nbrief: SESSION BRIEFING hidden\n"
	req := &adkmodel.LLMRequest{
		Model: "gemma3:4b",
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("You are Kodama, a warm and grounded companion", genai.RoleUser),
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{
					{Name: "memorome_search"},
					{Name: "cite"},
				},
			}},
		},
		Contents: []*genai.Content{
			genai.NewContentFromText(wm, genai.RoleUser),
			genai.NewContentFromText("Should I sell my shares?", genai.RoleUser),
		},
	}

	inner := stubLLM{}
	llm := InstrumentLLM(inner, "ollama-local", 0)
	for _, err := range llm.GenerateContent(ctx, req, false) {
		if err != nil {
			t.Fatalf("GenerateContent: %v", err)
		}
	}
	span.End()

	out := rec.Outcome()
	var reqEv *LoopEvent
	for i := range out.Events {
		if out.Events[i].Type == loopEventLLMRequest {
			reqEv = &out.Events[i]
			break
		}
	}
	if reqEv == nil {
		t.Fatal("missing llm.request")
	}
	if reqEv.SpanID != span.SpanContext().SpanID().String() {
		t.Fatalf("span_id = %q, want generate span", reqEv.SpanID)
	}
	raw, err := json.Marshal(reqEv.Payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	body := string(raw)
	if strings.Contains(body, "You are Kodama") || strings.Contains(body, "SESSION BRIEFING") || strings.Contains(body, "friend-body") {
		t.Fatalf("payload leaked prompt text: %s", body)
	}
	prompts, _ := reqEv.Payload["prompts"].([]map[string]string)
	if len(prompts) != 1 || prompts[0]["name"] != "friend" || prompts[0]["version"] != version {
		t.Fatalf("prompts = %#v", reqEv.Payload["prompts"])
	}
	tools, _ := reqEv.Payload["tools"].([]string)
	if len(tools) != 2 || tools[0] != "memorome_search" {
		t.Fatalf("tools = %#v", reqEv.Payload["tools"])
	}
	msgs, _ := reqEv.Payload["messages"].([]map[string]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %#v", reqEv.Payload["messages"])
	}
	if msgs[0]["working_memory"] != true {
		t.Fatalf("first message not marked working_memory: %#v", msgs[0])
	}

	dumps := s.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if dumps[0].Attributes["kodama.prompt.name"] != "friend" {
		t.Fatalf("prompt name = %v", dumps[0].Attributes["kodama.prompt.name"])
	}
	if dumps[0].Attributes["kodama.prompt.version"] != version {
		t.Fatalf("prompt version = %v", dumps[0].Attributes["kodama.prompt.version"])
	}
	if _, ok := dumps[0].Attributes["gen_ai.tool.definitions"]; ok {
		t.Fatalf("tool definitions stored as attribute: %v", dumps[0].Attributes["gen_ai.tool.definitions"])
	}
	promptsIn, _ := dumps[0].Input["prompts"].([]any)
	if len(promptsIn) != 1 {
		t.Fatalf("span prompts = %#v", dumps[0].Input["prompts"])
	}
	toolsIn, _ := dumps[0].Input["tools"].([]any)
	if len(toolsIn) != 2 || toolsIn[0] != "memorome_search" {
		t.Fatalf("span tools = %#v", dumps[0].Input["tools"])
	}
	rawIn, err := json.Marshal(dumps[0].Input)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawIn), "You are Kodama") || strings.Contains(string(rawIn), "SESSION BRIEFING") {
		t.Fatalf("span input leaked prompt text: %s", rawIn)
	}
	spanOut, ok := dumps[0].Output.(map[string]any)
	if !ok || spanOut["text"] != "ok" {
		t.Fatalf("span output = %#v", dumps[0].Output)
	}
}

func TestBilledOutputTokens(t *testing.T) {
	t.Parallel()
	type u = genai.GenerateContentResponseUsageMetadata
	for name, tc := range map[string]struct {
		usage *u
		want  int32
	}{
		// Gemini reports thinking beside the candidates, and in the total.
		"gemini thinking": {&u{PromptTokenCount: 1000, CandidatesTokenCount: 40, ThoughtsTokenCount: 300, TotalTokenCount: 1340}, 340},
		// A built-in tool's prompt is input, not output.
		"gemini tool-use prompt": {&u{PromptTokenCount: 1000, ToolUsePromptTokenCount: 200, CandidatesTokenCount: 40, TotalTokenCount: 1240}, 40},
		// openaimodel counts reasoning inside the candidates and again as thoughts.
		"openai reasoning": {&u{PromptTokenCount: 1000, CandidatesTokenCount: 340, ThoughtsTokenCount: 300, TotalTokenCount: 1340}, 340},
		// anthropicmodel subtracts thinking from the candidates.
		"anthropicmodel thinking": {&u{PromptTokenCount: 1000, CandidatesTokenCount: 40, ThoughtsTokenCount: 300, TotalTokenCount: 1340}, 340},
		"no thinking":             {&u{PromptTokenCount: 10, CandidatesTokenCount: 5, TotalTokenCount: 15}, 5},
		"no total":                {&u{PromptTokenCount: 10, CandidatesTokenCount: 5, ThoughtsTokenCount: 7}, 12},
		// A total smaller than input plus candidates is not trusted.
		"inconsistent total": {&u{PromptTokenCount: 10, CandidatesTokenCount: 5, TotalTokenCount: 12}, 5},
		"nil":                {nil, 0},
	} {
		if got := billedOutputTokens(tc.usage); got != tc.want {
			t.Errorf("%s: billedOutputTokens = %d, want %d", name, got, tc.want)
		}
	}
}
