package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

const (
	loopEventToolCall    = "tool.call"
	loopEventToolResult  = "tool.result"
	loopEventLLMText     = "llm.text"
	loopEventLLMRequest  = "llm.request"
	dropUncitedAssertion = "uncited_assertion"
)

// LoopEvent is one inner-loop observation on a persisted turn.
type LoopEvent struct {
	Type       string         `json:"type"`
	TMs        int64          `json:"t_ms"`
	TraceID    string         `json:"trace_id,omitempty"`
	SpanID     string         `json:"span_id,omitempty"`
	Name       string         `json:"name,omitempty"`
	Args       map[string]any `json:"args,omitempty"`
	CallID     string         `json:"call_id,omitempty"`
	Result     map[string]any `json:"result,omitempty"`
	Text       string         `json:"text,omitempty"`
	Accepted   *bool          `json:"accepted,omitempty"`
	DropReason string         `json:"drop_reason,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
}

func (e LoopEvent) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"type": e.Type,
		"t_ms": e.TMs,
	}
	if e.TraceID != "" {
		m["trace_id"] = e.TraceID
	}
	if e.SpanID != "" {
		m["span_id"] = e.SpanID
	}
	if e.Name != "" {
		m["name"] = e.Name
	}
	if e.CallID != "" {
		m["call_id"] = e.CallID
	}
	switch e.Type {
	case loopEventToolCall:
		args := e.Args
		if args == nil {
			args = map[string]any{}
		}
		m["args"] = args
	case loopEventToolResult:
		result := e.Result
		if result == nil {
			result = map[string]any{}
		}
		m["result"] = result
	case loopEventLLMText:
		m["text"] = e.Text
		accepted := false
		if e.Accepted != nil {
			accepted = *e.Accepted
		}
		m["accepted"] = accepted
		if e.DropReason != "" {
			m["drop_reason"] = e.DropReason
		}
	case loopEventLLMRequest:
		payload := e.Payload
		if payload == nil {
			payload = map[string]any{}
		}
		m["payload"] = payload
	}
	return json.Marshal(m)
}

func (e *LoopEvent) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type       string         `json:"type"`
		TMs        int64          `json:"t_ms"`
		TraceID    string         `json:"trace_id"`
		SpanID     string         `json:"span_id"`
		Name       string         `json:"name"`
		Args       map[string]any `json:"args"`
		CallID     string         `json:"call_id"`
		Result     map[string]any `json:"result"`
		Text       string         `json:"text"`
		Accepted   *bool          `json:"accepted"`
		DropReason string         `json:"drop_reason"`
		Payload    map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.Type = raw.Type
	e.TMs = raw.TMs
	e.TraceID = raw.TraceID
	e.SpanID = raw.SpanID
	e.Name = raw.Name
	e.Args = raw.Args
	e.CallID = raw.CallID
	e.Result = raw.Result
	e.Text = raw.Text
	e.Accepted = raw.Accepted
	e.DropReason = raw.DropReason
	e.Payload = raw.Payload
	return nil
}

// TurnRecorder records inner-loop events and derives TurnOutcome.
type TurnRecorder struct {
	enforce     bool
	now         func() time.Time
	start       time.Time
	prov        provenance.State
	citeSeen    map[string]struct{}
	out         TurnOutcome
	rawBuf      bytes.Buffer
	replyBuf    bytes.Buffer
	lastTraceID string
	lastSpanID  string
	genSpan     trace.Span
	// pending is the start of a line that may still become a written
	// citation (text_cite.go). It is held back until the line is whole.
	pending string
	// textCitePages are the working-memory pages a written citation may bind.
	textCitePages map[string]struct{}
	// onSpoken, when set, receives each piece of text provenance accepts,
	// as it is accepted, with a copy of the turn so far (OnSpoken).
	onSpoken func(text string, sofar TurnOutcome)
}

// OnSpoken registers fn to receive each piece of text provenance accepts,
// in order, with a copy of the turn up to that point: the text accepted so
// far as Reply, the raw draft so far as RawReply, and the tool calls, cites
// and search results recorded before it. fn runs on the goroutine that
// records the turn and must not block it.
func (r *TurnRecorder) OnSpoken(fn func(text string, sofar TurnOutcome)) {
	r.onSpoken = fn
}

// soFar copies the outcome recorded up to now. Slices are copied, so the
// copy stays valid while recording goes on.
func (r *TurnRecorder) soFar() TurnOutcome {
	out := r.out
	out.Reply = r.replyBuf.String()
	out.RawReply = r.rawBuf.String()
	out.CitePaths = append([]string(nil), r.out.CitePaths...)
	out.SearchQueries = append([]string(nil), r.out.SearchQueries...)
	out.ReadPaths = append([]string(nil), r.out.ReadPaths...)
	out.ToolCalls = append([]ToolCallRecord(nil), r.out.ToolCalls...)
	out.Events = append([]LoopEvent(nil), r.out.Events...)
	out.Segments = nil
	return out
}

// AllowTextCites names the pages recall put in working memory this turn.
// A written citation of one of them, or of a page read with memorome_read,
// counts as a cite call.
func (r *TurnRecorder) AllowTextCites(paths []string) {
	if len(paths) == 0 {
		return
	}
	if r.textCitePages == nil {
		r.textCitePages = make(map[string]struct{}, len(paths))
	}
	for _, p := range paths {
		r.textCitePages[p] = struct{}{}
	}
}

func (r *TurnRecorder) textCiteAllowed(path string) bool {
	if _, ok := r.textCitePages[path]; ok {
		return true
	}
	for _, p := range r.out.ReadPaths {
		if p == path {
			return true
		}
	}
	return false
}

// NewTurnRecorder starts a turn clock. now may be nil (time.Now).
func NewTurnRecorder(enforceProvenance bool, now func() time.Time) *TurnRecorder {
	if now == nil {
		now = time.Now
	}
	return &TurnRecorder{
		enforce:  enforceProvenance,
		now:      now,
		start:    now(),
		citeSeen: map[string]struct{}{},
		out:      emptyTurnOutcome(),
	}
}

func emptyTurnOutcome() TurnOutcome {
	return TurnOutcome{
		CitePaths:     []string{},
		SearchQueries: []string{},
		ReadPaths:     []string{},
		ToolCalls:     []ToolCallRecord{},
		Events:        []LoopEvent{},
		Segments:      []guardrails.Segment{},
		Gate:          guardrails.AllowGate(),
	}
}

func (r *TurnRecorder) elapsedMs() int64 {
	return r.now().Sub(r.start).Milliseconds()
}

func (r *TurnRecorder) NoteLLMSpan(ctx context.Context) {
	tid, sid := spanIDs(ctx)
	if tid != "" {
		r.lastTraceID = tid
	}
	if sid != "" {
		r.lastSpanID = sid
	}
	if sp := trace.SpanFromContext(ctx); sp != nil && sp.SpanContext().IsValid() {
		r.genSpan = sp
	}
}

func (r *TurnRecorder) RecordLLMRequest(payload map[string]any) {
	if payload == nil {
		payload = map[string]any{}
	}
	r.out.Events = append(r.out.Events, LoopEvent{
		Type:    loopEventLLMRequest,
		TMs:     r.elapsedMs(),
		TraceID: r.lastTraceID,
		SpanID:  r.lastSpanID,
		Payload: payload,
	})
}

// RecordToolCall stores a streamed function-call snapshot (empty then filled args).
func (r *TurnRecorder) RecordToolCall(name, callID string, args map[string]any) {
	// Text held back before this call was streamed before it; provenance
	// must judge it in that order.
	r.flushPending()
	r.recordToolCall(name, callID, args)
}

func (r *TurnRecorder) recordToolCall(name, callID string, args map[string]any) {
	args = copyAnyMap(args)
	r.out.ToolCalls = append(r.out.ToolCalls, ToolCallRecord{Name: name, Args: args})
	r.out.Events = append(r.out.Events, LoopEvent{
		Type:    loopEventToolCall,
		TMs:     r.elapsedMs(),
		TraceID: r.lastTraceID,
		Name:    name,
		CallID:  callID,
		Args:    args,
	})
	recordToolSideEffects(&r.out, r.citeSeen, &r.prov, name, args)
}

// RecordToolResult stores a FunctionResponse body (search hits, page content).
func (r *TurnRecorder) RecordToolResult(name, callID string, result map[string]any) {
	result = copyAnyMap(result)
	r.out.Events = append(r.out.Events, LoopEvent{
		Type:    loopEventToolResult,
		TMs:     r.elapsedMs(),
		TraceID: r.lastTraceID,
		Name:    name,
		CallID:  callID,
		Result:  result,
	})
}

// RecordText stores an LLM text chunk. Provenance may drop it from spoken reply.
func (r *TurnRecorder) RecordText(text string) {
	if text == "" {
		return
	}
	tMs := r.elapsedMs()
	if r.out.LLTTTFTMs == 0 {
		r.out.LLTTTFTMs = tMs
		if r.genSpan != nil && r.genSpan.SpanContext().IsValid() {
			r.genSpan.SetAttributes(attribute.Int64("kodama.llm.first_token_unix_nano", r.now().UnixNano()))
		}
	}
	r.rawBuf.WriteString(text)
	if !r.enforce {
		r.recordSpoken(text, tMs)
		return
	}
	// With provenance enforced, text goes on line by line only where a line
	// could be a written citation; everything else passes straight through.
	r.pending += text
	for {
		i := strings.IndexByte(r.pending, '\n')
		if i < 0 {
			break
		}
		line := r.pending[:i+1]
		r.pending = r.pending[i+1:]
		r.recordLine(line, tMs)
	}
	if r.pending != "" && !mayBeTextCite(r.pending) {
		line := r.pending
		r.pending = ""
		r.recordSpoken(line, tMs)
	}
}

// recordLine handles one whole line (or the tail at the end of the stream).
func (r *TurnRecorder) recordLine(line string, tMs int64) {
	path, rest, ok := parseTextCite(line)
	if !ok {
		r.recordSpoken(line, tMs)
		return
	}
	if r.textCiteAllowed(path) {
		r.recordToolCall("cite", "", map[string]any{"path": path, "source": "text"})
	} else {
		slog.Info("provenance: written citation of a page not shown this turn", "path", path)
	}
	if rest = strings.TrimLeft(rest, " \t"); strings.TrimSpace(rest) != "" {
		r.recordSpoken(rest, tMs)
	}
}

// flushPending passes on a held-back line when the stream ends.
func (r *TurnRecorder) flushPending() {
	if r.pending == "" {
		return
	}
	line := r.pending
	r.pending = ""
	r.recordLine(line, r.elapsedMs())
}

// recordSpoken checks text against provenance and keeps it for the reply.
func (r *TurnRecorder) recordSpoken(text string, tMs int64) {
	accepted := true
	dropReason := ""
	if r.enforce {
		if err := r.prov.RecordToken(text); err != nil {
			slog.Warn("provenance violation", "token", text[:min(len(text), 40)])
			accepted = false
			dropReason = dropUncitedAssertion
		}
	}
	_, span := telemetry.Tracer().Start(trace.ContextWithSpanContext(context.Background(),
		trace.NewSpanContext(trace.SpanContextConfig{
			TraceID: parseTraceID(r.lastTraceID),
			SpanID:  parseSpanID(r.lastSpanID),
			Remote:  true,
		})), "kodama.provenance")
	span.SetAttributes(
		attribute.String("kodama.operation", "provenance"),
		attribute.Bool("kodama.accepted", accepted),
	)
	if dropReason != "" {
		span.SetAttributes(attribute.String("kodama.drop_reason", dropReason))
	}
	span.End()
	r.out.Events = append(r.out.Events, LoopEvent{
		Type:       loopEventLLMText,
		TMs:        tMs,
		TraceID:    r.lastTraceID,
		SpanID:     r.lastSpanID,
		Text:       text,
		Accepted:   boolPtr(accepted),
		DropReason: dropReason,
	})
	if accepted {
		r.replyBuf.WriteString(text)
		if r.onSpoken != nil {
			r.onSpoken(text, r.soFar())
		}
	}
}

// ReleaseUncitedNonClaim delivers a dropped draft that the classifier judged free of donor-life claims.
// Written citations in the draft are not spoken.
func ReleaseUncitedNonClaim(out *TurnOutcome) {
	spoken := strings.TrimSpace(stripTextCites(out.RawReply))
	if spoken == "" {
		return
	}
	out.Reply = spoken
	out.Segments = []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: spoken}}
	for i := range out.Events {
		ev := &out.Events[i]
		if ev.Type == loopEventLLMText && ev.DropReason == dropUncitedAssertion {
			ev.Accepted = boolPtr(true)
			ev.DropReason = ""
		}
	}
}

// Outcome returns the derived summary plus the event log.
func (r *TurnRecorder) Outcome() TurnOutcome {
	r.flushPending()
	out := r.out
	out.Reply = r.replyBuf.String()
	out.RawReply = r.rawBuf.String()
	out.LLMTotalMs = r.elapsedMs()
	if len(out.Segments) == 0 && out.Reply != "" {
		out.Segments = []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: out.Reply}}
	}
	return NormalizeTurnOutcome(out)
}

func copyAnyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func boolPtr(v bool) *bool {
	b := v
	return &b
}
