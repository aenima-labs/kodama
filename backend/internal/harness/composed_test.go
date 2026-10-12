package harness

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

func TestComposedSpan_RecordsOrderAndSeals(t *testing.T) {
	installTracing(t, true)
	turn := promptctx.Turn{
		Kind:     promptctx.KindLive,
		Role:     "donor",
		UserText: "hello",
		System:   promptctx.NewSystemSource("SECRET-ROLE-FILE"),
		Brief: promptctx.BriefView{
			Present:   true,
			Donor:     true,
			DonorName: "Ada",
			Identity:  strings.Repeat("i", 500),
			Current:   strings.Repeat("c", 2000),
			Recap:     strings.Repeat("r", 500),
		},
		Onboarding: promptctx.OnboardingView{
			HasFrontier: true,
			NodeID:      "offer_use_cases",
			Type:        "ask",
			Goal:        "Ask what they want.",
		},
	}
	_, cuts, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	cut := false
	for _, c := range cuts {
		if c.Before != c.After {
			cut = true
		}
	}
	if !cut {
		t.Fatal("fixture did not cut a slot")
	}

	m := promptctx.NewMaterialize(turn)
	parent, span := telemetry.Tracer().Start(context.Background(), "generate_content test")
	ctx := WithPromptRef(promptctx.WithMaterialize(parent, m), PromptRef{Name: "interviewer", Version: "3", Part: "system"})
	agentCtx := adkagent.NewStrictContextMock(ctx)

	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("SECRET-ROLE-FILE", genai.RoleUser),
			Tools: []*genai.Tool{{
				FunctionDeclarations: []*genai.FunctionDeclaration{
					{Name: "memorome_search", Description: "Search the memorome"},
				},
			}},
		},
		Contents: []*genai.Content{
			textContent("user", 5000),
			textContent("model", 5000),
			textContent("user", 5000),
			textContent("model", 5000),
			textContent("user", 5000),
			textContent("model", 5000),
			genai.NewContentFromText("hello", genai.RoleUser),
		},
	}
	trim := trimHistoryBeforeModelCallback("test")
	if _, err := trim(&agentCtx, req); err != nil {
		t.Fatalf("trim: %v", err)
	}
	if m.HistoryDropped() == 0 {
		t.Fatal("expected history drops")
	}
	inject := injectWorkingMemoryCallback()
	if _, err := inject(&agentCtx, req); err != nil {
		t.Fatalf("inject: %v", err)
	}
	if !m.Sealed() {
		t.Fatal("expected sealed")
	}
	if _, err := inject(&agentCtx, req); err != nil {
		t.Fatalf("second inject: %v", err)
	}
	span.End()

	dumps := telemetry.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	var input map[string]any
	composed := 0
	for _, d := range dumps {
		if d.Name != composedSpanName {
			continue
		}
		composed++
		input = d.Input
		if d.Attributes["kodama.operation"] != "composed" {
			t.Fatalf("operation = %v", d.Attributes["kodama.operation"])
		}
	}
	if composed != 1 {
		t.Fatalf("composed spans = %d", composed)
	}
	if input == nil {
		t.Fatal("composed span has no input")
	}

	lines, ok := input["lines"].([]any)
	if !ok || len(lines) < 3 {
		t.Fatalf("lines = %#v", input["lines"])
	}
	first := lineMap(t, lines[0])
	if first["role"] != "system" || first["badge"] != "interviewer" || first["body"] != "SECRET-ROLE-FILE" {
		t.Fatalf("system line = %#v", first)
	}
	last := lineMap(t, lines[len(lines)-1])
	if last["badge"] != "live" || last["body"] != "hello" {
		t.Fatalf("user line = %#v", last)
	}

	wmAt := -1
	history := 0
	for i, raw := range lines {
		line := lineMap(t, raw)
		switch line["badge"] {
		case "working memory":
			if wmAt != -1 {
				t.Fatal("two working-memory lines")
			}
			wmAt = i
			body, _ := line["body"].(string)
			if !strings.Contains(body, promptctx.WorkingMemorySentinel) {
				t.Fatalf("working memory body = %q", body)
			}
			sources, ok := line["sources"].([]any)
			if !ok {
				t.Fatalf("sources = %#v", line["sources"])
			}
			for _, c := range cuts {
				want := fmt.Sprintf("%d kept of %d", c.After, c.Before)
				if !composedSource(sources, c.Slot, "assembler", want) {
					t.Fatalf("sources missing %s assembler %s: %#v", c.Slot, want, sources)
				}
			}
		case "history":
			if wmAt != -1 {
				t.Fatal("history after working memory")
			}
			history++
			if history == 1 {
				want := "dropped " + strconv.Itoa(m.HistoryDropped()) + " oldest"
				if line["note"] != want {
					t.Fatalf("history note = %#v, want %s", line["note"], want)
				}
			}
		}
	}
	if wmAt < 0 {
		t.Fatal("missing working memory line")
	}
	if history == 0 {
		t.Fatal("missing history lines")
	}
	if wmAt != len(lines)-2 {
		t.Fatalf("working memory at %d, len %d", wmAt, len(lines))
	}

	tools, ok := input["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v", input["tools"])
	}
	tool := lineMap(t, tools[0])
	if tool["name"] != "memorome_search" || tool["description"] != "Search the memorome" {
		t.Fatalf("tool = %#v", tool)
	}
}

func TestComposeDoc_NotesEveryDroppedHistoryContent(t *testing.T) {
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			genai.NewContentFromText("hello", genai.RoleUser),
		},
	}
	doc := composeDoc(context.Background(), req, promptctx.Turn{Kind: promptctx.KindSpeakFirst}, "", []promptctx.SlotCut{
		{Slot: "brief", Before: 0, After: 0},
		{Slot: "control", Before: 10, After: 10},
	}, 3)
	if len(doc.Lines) != 3 {
		t.Fatalf("lines = %+v", doc.Lines)
	}
	if doc.Lines[0].Badge != "history" || doc.Lines[0].Body != "dropped 3 oldest" {
		t.Fatalf("history = %+v", doc.Lines[0])
	}
	wm := doc.Lines[1]
	if wm.Badge != "working memory" || wm.Note != "" {
		t.Fatalf("working memory = %+v", wm)
	}
	if !sourceMatches(wm.Sources, "brief", "assembler", "0 kept of 0") ||
		!sourceMatches(wm.Sources, "control", "assembler", "10 kept of 10") {
		t.Fatalf("sources = %+v", wm.Sources)
	}
	if doc.Lines[2].Badge != "speak_first" || doc.Lines[2].Body != "hello" {
		t.Fatalf("user = %+v", doc.Lines[2])
	}
}

func sourceMatches(rows []promptctx.SourceRow, slot, field, source string) bool {
	for _, row := range rows {
		if row.Slot == slot && row.Field == field && row.Source == source {
			return true
		}
	}
	return false
}

func composedSource(rows []any, slot, field, source string) bool {
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if row["slot"] == slot && row["field"] == field && row["source"] == source {
			return true
		}
	}
	return false
}

func lineMap(t *testing.T, raw any) map[string]any {
	t.Helper()
	line, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("line = %#v", raw)
	}
	return line
}
