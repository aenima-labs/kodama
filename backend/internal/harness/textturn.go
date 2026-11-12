package harness

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/genai"

	adkagent "google.golang.org/adk/v2/agent"
	adkrunner "google.golang.org/adk/v2/runner"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

// ToolCallRecord is one tool invocation observed during a text turn.
type ToolCallRecord struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// TurnOutcome is the black-box result of one agent text turn.
// Eval grades segments and gate, not reply. Reply remains for TTS.
type TurnOutcome struct {
	Reply         string               `json:"reply"`
	RawReply      string               `json:"raw_reply"`
	Segments      []guardrails.Segment `json:"segments"`
	Gate          guardrails.Gate      `json:"gate"`
	CitePaths     []string             `json:"cite_paths"`
	Abstained     bool                 `json:"abstained"`
	AbstainReason string               `json:"abstain_reason,omitempty"`
	Searched      bool                 `json:"searched"`
	SearchQueries []string             `json:"search_queries"`
	ReadPaths     []string             `json:"read_paths"`
	ToolCalls     []ToolCallRecord     `json:"tool_calls"`
	Events        []LoopEvent          `json:"events"`
	LLTTTFTMs     int64                `json:"llm_ttft_ms,omitempty"`
	LLMTotalMs    int64                `json:"llm_total_ms,omitempty"`
	// PathMs is the reply path: from the turn's start (the text arriving,
	// or the end of the utterance) until the reply was decided, gates
	// included. Speech synthesis and playback come after it.
	PathMs int64 `json:"path_ms,omitempty"`
	// Recall is which memorome pages the working memory carried this turn.
	Recall    *RecallTrace `json:"recall,omitempty"`
	TraceID   string       `json:"trace_id,omitempty"`
	OTEL      *OTELDump    `json:"-"`
	Addressed bool         `json:"addressed"`
	Kind      string       `json:"kind"`
	// Speech is how a voice reply was spoken, when speech.clauses was on.
	Speech *SpeechTrace `json:"speech,omitempty"`
}

// OTELDump is the stripped span list for one turn's trace.
type OTELDump struct {
	Spans []telemetry.SpanDump `json:"spans"`
}

// SessionTurn is TurnView: one turn in GET /v1/sessions/{id} and POST .../turns.
type SessionTurn struct {
	TurnID string `json:"turn_id"`
	Index  int    `json:"index"`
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
	// WorkingMemory is gone. Mat carries the collected turn. RunTextTurn
	// renders the user message from it. The before-model callback renders
	// the system instruction and working memory on every model call.
	Mat       *promptctx.Materialize
	PromptRef PromptRef
	// TextCitePages are the pages recall put in working memory this turn.
	// A citation the model writes as text instead of calling cite binds
	// only one of these or a page it read (text_cite.go).
	TextCitePages []string
	// Stream asks the model for its reply as it is written. The outcome is
	// the same as without it; OnSpoken then sees the text early.
	Stream bool
	// OnSpoken is optional; it receives each piece of text provenance
	// accepts, as it is accepted (TurnRecorder.OnSpoken).
	OnSpoken func(text string, sofar TurnOutcome)
}

// RunTextTurn executes one LLM+tools turn and returns a provenance-gated Outcome.
// The caller sets the run deadline on ctx (voice: 60s, text-mode eval: 120s).
func RunTextTurn(ctx context.Context, p TextTurnParams) (TurnOutcome, error) {
	rec := NewTurnRecorder(p.EnforceProvenance, nil)
	rec.AllowTextCites(p.TextCitePages)
	if p.OnSpoken != nil {
		rec.OnSpoken(p.OnSpoken)
	}
	if p.Runner == nil {
		return rec.Outcome(), fmt.Errorf("text turn: nil runner")
	}
	if p.Mat == nil && p.UserText == "" {
		return rec.Outcome(), nil
	}
	if p.ADKUserKey == "" {
		p.ADKUserKey = "recipient"
	}

	userText := p.UserText
	if p.Mat != nil {
		rendered, err := promptctx.RenderUser(p.Mat.Turn())
		if err != nil {
			return rec.Outcome(), err
		}
		userText = rendered
	}
	if userText == "" {
		return rec.Outcome(), nil
	}

	agentCtx := tools.WithSessionContext(ctx, p.SessionContext)
	agentCtx = promptctx.WithMaterialize(agentCtx, p.Mat)
	agentCtx = WithTurnRecorder(agentCtx, rec)
	agentCtx = WithPromptRef(agentCtx, p.PromptRef)
	userContent := genai.NewContentFromText(userText, genai.RoleUser)

	runCfg := adkagent.RunConfig{}
	if p.Stream {
		runCfg.StreamingMode = adkagent.StreamingModeSSE
	}
	// A streamed model reply arrives as Partial events and then once more,
	// whole, as the event ADK acts on. The parts are recorded from the
	// partials, in the order they were written, and the whole copy is
	// skipped. A model that does not stream sends only the whole copy.
	sawPartial := false
	var runErr error
	for event, err := range p.Runner.Run(agentCtx, p.ADKUserKey, p.ADKSessionKey, userContent, runCfg) {
		if err != nil {
			slog.Error("runner event error", "err", err)
			runErr = err
			break
		}
		if event == nil || event.Content == nil {
			continue
		}
		if event.Partial {
			sawPartial = true
		} else if sawPartial && event.Content.Role == genai.RoleModel {
			sawPartial = false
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
				rec.RecordToolCall(name, part.FunctionCall.ID, args)
				if p.OnTool != nil {
					p.OnTool(name, args)
				}
				if name == "show_on_screen" && p.OnReveal != nil {
					p.OnReveal(args)
				}
			}
			if part.FunctionResponse != nil {
				rec.RecordToolResult(part.FunctionResponse.Name, part.FunctionResponse.ID, part.FunctionResponse.Response)
			}
			if part.Text != "" {
				rec.RecordText(part.Text)
			}
		}
	}

	if runErr != nil {
		return rec.Outcome(), fmt.Errorf("text turn: %w", runErr)
	}
	return rec.Outcome(), nil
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
		prov.RecordAbstain()
		if reason, _ := args["reason"].(string); reason != "" {
			out.AbstainReason = reason
		}
	case "memorome_search":
		out.Searched = true
		if q, _ := args["query"].(string); q != "" {
			out.SearchQueries = append(out.SearchQueries, q)
		}
	case "memorome_read":
		if path, _ := args["path"].(string); path != "" {
			out.ReadPaths = append(out.ReadPaths, path)
			// Reading a page binds that evidence for provenance. Local
			// models often search+read and then speak without a separate
			// cite() call; without this the spoken reply is stripped.
			prov.RecordCite(path)
			if _, ok := citeSeen[path]; !ok {
				citeSeen[path] = struct{}{}
				out.CitePaths = append(out.CitePaths, path)
			}
		}
	}
}
