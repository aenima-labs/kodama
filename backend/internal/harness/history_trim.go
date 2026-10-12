package harness

import (
	"fmt"
	"log/slog"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// realtimeMaxInputChars is a conservative, hand-picked ceiling on the total
// character count of one realtime-reasoning LLM request (system
// instruction + full conversation history + the current turn's injected
// context and user text). It exists because nothing else in this codebase
// bounds input size: adk-go's in-memory session history (see
// google.golang.org/adk/v2/session InMemoryService AppendEvent) grows without
// eviction and is replayed in full on every turn (see
// google.golang.org/adk/v2 internal/llminternal contents_processor
// buildContentsDefault), and no provider config models an input context
// window — only output MaxTokens (see model/provider/settings.go).
//
// 24000 chars (~6k tokens at a ~4 chars/token rule of thumb) is sized to
// leave comfortable headroom for the smallest local model in the catalog
// (Ollama gemma4:e4b, 128k-token context — see docs/03-architecture.md §5)
// once the system prompt, injected session-start/onboarding context, and
// output budget are all accounted for; it is far smaller than Claude's
// actual window, but there is no per-provider catalog value to read yet
// (see the plan's "out of scope" note on modeling per-provider context
// windows), so one conservative constant is used for every provider until
// that lands.
const realtimeMaxInputChars = 24000

// realtimeOutputReserveChars is subtracted from realtimeMaxInputChars
// before computing history's free budget, so there's always room left for
// the model to actually produce a reply rather than the entire window
// being consumed by input. Rough chars-per-token-independent buffer —
// generous enough for the interviewer/friend roles' short, conversational
// turn length (see prompts/interviewer.md's "keep your own contributions
// short" instruction).
const realtimeOutputReserveChars = 2000

// trimHistoryBeforeModelCallback returns a BeforeModelCallback (see
// llmagent.Config.BeforeModelCallbacks) that truncates llmRequest.Contents
// down to fit realtimeMaxInputChars whenever the assembled request would
// exceed it — the "when out of free context" half of the budget-redesign
// work in context_contributions.go: that redesign makes injected
// session-start/onboarding context safely sized against a small, known
// budget, but the *history* half of the request (every prior turn in this
// live session, replayed in full — see the doc comment on
// realtimeMaxInputChars) is unbounded and grows with conversation length.
// This callback is the backstop for long sessions, dropping the oldest
// history first and never touching the current turn's content, system
// instruction, or the model's ability to reply. A working-memory content
// already in the request is kept. The first model call injects that block
// after this callback, so it is not part of the trimmable history then.
//
// This is truncation, not summarization — a dropped turn is simply gone
// from the live LLM context (the durable transcript is unaffected; it's
// persisted to SQLite via saveAndPublishEmbed regardless of what the adk
// session replays). Summarizing dropped history into something the model
// can still make use of is a deliberately deferred follow-up (see the
// plan's "out of scope" note).
func trimHistoryBeforeModelCallback(label string) func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		if req == nil || len(req.Contents) == 0 {
			return nil, nil
		}

		systemChars := 0
		if req.Config != nil && req.Config.SystemInstruction != nil {
			systemChars = contentChars(req.Config.SystemInstruction)
		}

		// The current turn is always the last Content in the slice (the
		// synthetic speak-first/idle-nudge prompt, or the real user
		// utterance plus its injected onboarding-state prefix) — it must
		// never be dropped, so it's carved out of the trimmable range
		// up front rather than treated like ordinary history.
		lastIdx := len(req.Contents) - 1
		currentTurnChars := contentChars(req.Contents[lastIdx])

		var history []*genai.Content
		var pinned []*genai.Content
		pinnedChars := 0
		for _, c := range req.Contents[:lastIdx] {
			if isWorkingMemoryContent(c) {
				pinned = append(pinned, c)
				pinnedChars += contentChars(c)
				continue
			}
			history = append(history, c)
		}

		freeHistoryBudget := realtimeMaxInputChars - systemChars - currentTurnChars - pinnedChars - realtimeOutputReserveChars
		if freeHistoryBudget < 0 {
			freeHistoryBudget = 0
		}

		historyChars := 0
		for _, c := range history {
			historyChars += contentChars(c)
		}
		if historyChars <= freeHistoryBudget {
			return nil, nil
		}

		// Drop oldest-first until what's left fits. This can cut a
		// dangling function-call/function-response pair in half (adk-go
		// pairs them as separate Contents); that's an accepted rough edge
		// of "truncate, don't summarize" — a stray function_response with
		// no matching call earlier in the trimmed history is harmless
		// context noise, not a request-shape error, since each Content
		// here is a complete, independent turn already appended to the
		// session.
		kept := history
		keptChars := historyChars
		dropped := 0
		for keptChars > freeHistoryBudget && len(kept) > 0 {
			keptChars -= contentChars(kept[0])
			kept = kept[1:]
			dropped++
		}

		trimmed := make([]*genai.Content, 0, len(kept)+len(pinned)+1)
		trimmed = append(trimmed, kept...)
		trimmed = append(trimmed, pinned...)
		trimmed = append(trimmed, req.Contents[lastIdx])

		if dropped > 0 {
			promptctx.MaterializeFrom(ctx).SetHistoryDropped(dropped)
		}
		slog.Info("realtime history truncated",
			"label", label,
			"dropped_turns", dropped,
			"history_chars_before", historyChars,
			"history_chars_after", keptChars,
			"free_history_budget", freeHistoryBudget,
		)
		req.Contents = trimmed
		return nil, nil
	}
}

// contentChars estimates one genai.Content's contribution to request size
// in characters. Text parts are counted exactly; function calls/responses
// (tool use, common on the donor/interviewer role — see
// harness/tools/onboarding.go) are estimated from their argument/response
// values' string forms, since those are typically short structured data
// (a node id, a fact key/value) rather than a meaningful truncation target
// in their own right.
func contentChars(c *genai.Content) int {
	if c == nil {
		return 0
	}
	total := 0
	for _, p := range c.Parts {
		if p == nil {
			continue
		}
		total += len(p.Text)
		if p.FunctionCall != nil {
			total += len(p.FunctionCall.Name)
			for k, v := range p.FunctionCall.Args {
				total += len(k) + estimateValueChars(v)
			}
		}
		if p.FunctionResponse != nil {
			total += len(p.FunctionResponse.Name)
			for k, v := range p.FunctionResponse.Response {
				total += len(k) + estimateValueChars(v)
			}
		}
	}
	return total
}

// estimateValueChars gives a cheap, approximate character count for an
// arbitrary function-call argument/response value without pulling in a
// JSON encoder for what is, in practice, always a short string, number, or
// bool (onboarding tool payloads are node ids, fact keys/values — see
// harness/tools/onboarding.go's input/output structs).
func estimateValueChars(v any) int {
	switch t := v.(type) {
	case string:
		return len(t)
	case fmt.Stringer:
		return len(t.String())
	default:
		return 16 // rough constant for numbers/bools/small nested values
	}
}
