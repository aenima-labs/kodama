package harness

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/genai"

	adkagent "google.golang.org/adk/v2/agent"
	adkrunner "google.golang.org/adk/v2/runner"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/harness/tools"
)

// ToolCallRecord is one tool invocation observed during a text turn.
type ToolCallRecord struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// TurnOutcome is the black-box result of one agent text turn — aligned with
// eval/heuristics Outcome fields so graders can consume it over the room.
type TurnOutcome struct {
	Reply         string           `json:"reply"`
	CitePaths     []string         `json:"cite_paths"`
	Abstained     bool             `json:"abstained"`
	AbstainReason string           `json:"abstain_reason,omitempty"`
	Searched      bool             `json:"searched"`
	SearchQueries []string         `json:"search_queries"`
	ReadPaths     []string         `json:"read_paths"`
	ToolCalls     []ToolCallRecord `json:"tool_calls"`
	LLTTTFTMs     int64            `json:"llm_ttft_ms,omitempty"`
	LLMTotalMs    int64            `json:"llm_total_ms,omitempty"`
}

// SessionTurn is one turn in GET /v1/sessions/{id}: identity plus TurnOutcome.
type SessionTurn struct {
	TurnID string `json:"turn_id"`
	User   string `json:"user"`
	TurnOutcome
	Error string `json:"error"`
}

// TextTurnParams configures one RunTextTurn invocation.
type TextTurnParams struct {
	Runner            *adkrunner.Runner
	SessionContext    tools.SessionContext
	UserText          string
	ADKUserKey        string // adk session user key, e.g. "recipient"
	ADKSessionKey     string // adk session id key
	EnforceProvenance bool
	// OnReveal is optional; called for show_on_screen tool calls (voice path).
	OnReveal func(args map[string]any)
	// OnTool is optional; called for each function call as it arrives (session events).
	OnTool func(name string, args map[string]any)
	// WorkingMemory is the per-turn YAML snapshot (see promptctx.Assembler).
	// Injected into the outgoing LLM request by BeforeModelCallback; not
	// stored in the adk session.
	WorkingMemory string
}

// RunTextTurn executes one LLM+tools turn and returns a provenance-gated Outcome.
func RunTextTurn(ctx context.Context, p TextTurnParams) (TurnOutcome, error) {
	out := TurnOutcome{
		CitePaths:     []string{},
		SearchQueries: []string{},
		ReadPaths:     []string{},
		ToolCalls:     []ToolCallRecord{},
	}
	if p.Runner == nil {
		return out, fmt.Errorf("text turn: nil runner")
	}
	if p.UserText == "" {
		return out, nil
	}
	if p.ADKUserKey == "" {
		p.ADKUserKey = "recipient"
	}

	prov := &provenance.State{}
	llmStart := time.Now()
	runCtx, cancelRun := context.WithTimeout(ctx, runnerTimeout)
	defer cancelRun()

	agentCtx := tools.WithSessionContext(runCtx, p.SessionContext)
	agentCtx = promptctx.WithWorkingMemory(agentCtx, p.WorkingMemory)
	userContent := genai.NewContentFromText(p.UserText, genai.RoleUser)

	var replyBuf bytes.Buffer
	var llmTTFTMs int64
	citeSeen := map[string]struct{}{}

	for event, err := range p.Runner.Run(agentCtx, p.ADKUserKey, p.ADKSessionKey, userContent, adkagent.RunConfig{}) {
		if err != nil {
			slog.Error("runner event error", "err", err)
			continue
		}
		if event == nil || event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part == nil {
				continue
			}
			if part.FunctionCall != nil {
				name := part.FunctionCall.Name
				args := part.FunctionCall.Args
				if args == nil {
					args = map[string]any{}
				}
				out.ToolCalls = append(out.ToolCalls, ToolCallRecord{Name: name, Args: args})
				if p.OnTool != nil {
					p.OnTool(name, args)
				}
				recordToolSideEffects(&out, citeSeen, prov, name, args)
				if name == "show_on_screen" && p.OnReveal != nil {
					p.OnReveal(args)
				}
			}
			if part.Text != "" {
				if llmTTFTMs == 0 {
					llmTTFTMs = time.Since(llmStart).Milliseconds()
				}
				if p.EnforceProvenance {
					if err := prov.RecordToken(part.Text); err != nil {
						slog.Warn("provenance violation", "token", part.Text[:min(len(part.Text), 40)])
						continue
					}
				}
				replyBuf.WriteString(part.Text)
			}
		}
	}

	out.LLTTTFTMs = llmTTFTMs
	out.LLMTotalMs = time.Since(llmStart).Milliseconds()
	out.Reply = replyBuf.String()
	return out, nil
}

func recordToolSideEffects(out *TurnOutcome, citeSeen map[string]struct{}, prov *provenance.State, name string, args map[string]any) {
	switch name {
	case "cite":
		if path, _ := args["path"].(string); path != "" {
			prov.RecordCite(path)
			if _, ok := citeSeen[path]; !ok {
				citeSeen[path] = struct{}{}
				out.CitePaths = append(out.CitePaths, path)
			}
		}
	case "abstain":
		out.Abstained = true
		if reason, _ := args["reason"].(string); reason != "" {
			out.AbstainReason = reason
		}
	case "wiki_search":
		out.Searched = true
		if q, _ := args["query"].(string); q != "" {
			out.SearchQueries = append(out.SearchQueries, q)
		}
	case "wiki_read":
		if path, _ := args["path"].(string); path != "" {
			out.ReadPaths = append(out.ReadPaths, path)
		}
	}
}
