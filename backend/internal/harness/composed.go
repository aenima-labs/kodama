package harness

import (
	"context"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

const composedSpanName = "kodama.context.composed"

type composedLine struct {
	Role    string                `json:"role"`
	Body    string                `json:"body"`
	Badge   string                `json:"badge"`
	Note    string                `json:"note,omitempty"`
	Sources []promptctx.SourceRow `json:"sources,omitempty"`
}

type composedTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type composedDoc struct {
	Lines []composedLine `json:"lines"`
	Tools []composedTool `json:"tools,omitempty"`
}

// emitComposed records the sealed request as one span. The namespace gate
// matches kodama.context.assemble. A disabled namespace writes nothing.
func emitComposed(ctx context.Context, doc composedDoc) {
	if ctx == nil || !telemetry.Enabled("context.assemble") {
		return
	}
	_ = telemetry.Run(ctx, composedSpanName, func(ctx context.Context) error {
		telemetry.Set(ctx, attribute.String("kodama.operation", "composed"))
		telemetry.AttachIO(ctx, doc, nil)
		return nil
	}, telemetry.WithNamespace("context.assemble"))
}

func composeDoc(ctx context.Context, req *adkmodel.LLMRequest, turn promptctx.Turn, wm string, cuts []promptctx.SlotCut, dropped int) composedDoc {
	var lines []composedLine
	if body := instructionText(req); body != "" {
		lines = append(lines, composedLine{
			Role:  "system",
			Body:  body,
			Badge: PromptRefFrom(ctx).Name,
		})
	}

	var contents []*genai.Content
	if req != nil {
		contents = req.Contents
	}
	wmIdx := workingMemoryIndex(contents)
	userIdx := lastUserTextIndex(contents)
	if userIdx == wmIdx {
		userIdx = -1
	}

	var history []composedLine
	for i, c := range contents {
		if c == nil || i == wmIdx || i == userIdx {
			continue
		}
		history = append(history, composedLine{
			Role:  composedRole(c.Role),
			Body:  contentBody(c),
			Badge: "history",
		})
	}
	if dropped > 0 {
		note := fmt.Sprintf("dropped %d oldest", dropped)
		if len(history) == 0 {
			history = append(history, composedLine{Role: "user", Body: note, Badge: "history"})
		} else {
			history[0].Note = note
		}
	}
	lines = append(lines, history...)

	wmBody := wm
	if wmIdx >= 0 {
		wmBody = contentBody(contents[wmIdx])
	}
	lines = append(lines, composedLine{
		Role:    "user",
		Body:    wmBody,
		Badge:   "working memory",
		Sources: workingMemorySources(turn, cuts),
	})
	if userIdx >= 0 {
		lines = append(lines, composedLine{
			Role:  "user",
			Body:  contentBody(contents[userIdx]),
			Badge: turnKindBadge(turn.Kind),
		})
	}
	return composedDoc{Lines: lines, Tools: composedTools(req)}
}

func workingMemoryIndex(contents []*genai.Content) int {
	for i, c := range contents {
		if isWorkingMemoryContent(c) {
			return i
		}
	}
	return -1
}

func instructionText(req *adkmodel.LLMRequest) string {
	if req == nil || req.Config == nil || req.Config.SystemInstruction == nil {
		return ""
	}
	return contentBody(req.Config.SystemInstruction)
}

func contentBody(c *genai.Content) string {
	if c == nil {
		return ""
	}
	var parts []string
	for _, p := range c.Parts {
		if p == nil {
			continue
		}
		if p.Text != "" {
			parts = append(parts, p.Text)
		}
		if p.FunctionCall != nil && p.FunctionCall.Name != "" {
			parts = append(parts, p.FunctionCall.Name)
		}
		if p.FunctionResponse != nil && p.FunctionResponse.Name != "" {
			parts = append(parts, p.FunctionResponse.Name)
		}
	}
	return strings.Join(parts, "\n")
}

func composedRole(role string) string {
	switch strings.ToLower(role) {
	case "model":
		return "assistant"
	case "":
		return "user"
	default:
		return strings.ToLower(role)
	}
}

func turnKindBadge(kind promptctx.Kind) string {
	if kind == "" {
		return string(promptctx.KindLive)
	}
	return string(kind)
}

func workingMemorySources(turn promptctx.Turn, cuts []promptctx.SlotCut) []promptctx.SourceRow {
	rows := append([]promptctx.SourceRow{}, turn.Sources...)
	for _, c := range cuts {
		rows = append(rows, promptctx.SourceRow{
			Slot:   c.Slot,
			Field:  "assembler",
			Source: fmt.Sprintf("%d kept of %d", c.After, c.Before),
		})
	}
	return rows
}

func composedTools(req *adkmodel.LLMRequest) []composedTool {
	if req == nil || req.Config == nil {
		return nil
	}
	var tools []composedTool
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, fd := range t.FunctionDeclarations {
			if fd == nil || fd.Name == "" {
				continue
			}
			tools = append(tools, composedTool{Name: fd.Name, Description: fd.Description})
		}
	}
	return tools
}
