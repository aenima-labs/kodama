package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/telemetry"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type stubSessionStore struct {
	appended  []appendedTurn
	closed    []string
	ready     []string
	appendErr error
}

type appendedTurn struct {
	sessionID, turnID, userText, outcome string
}

func (s *stubSessionStore) Create(context.Context, data.SessionCreate) error { return nil }
func (s *stubSessionStore) Get(context.Context, string) (data.Session, error) {
	return data.Session{}, fmt.Errorf("not implemented")
}
func (s *stubSessionStore) ListByPresence(context.Context, string) ([]data.Session, error) {
	return nil, nil
}
func (s *stubSessionStore) Close(_ context.Context, sessionID string) error {
	s.closed = append(s.closed, sessionID)
	return nil
}
func (s *stubSessionStore) SetGuardrails(context.Context, string, string) error { return nil }
func (s *stubSessionStore) MarkReady(_ context.Context, sessionID string) error {
	s.ready = append(s.ready, sessionID)
	return nil
}
func (s *stubSessionStore) AppendTurn(_ context.Context, sessionID, turnID, userText, outcomeJSON string) error {
	if s.appendErr != nil {
		return s.appendErr
	}
	s.appended = append(s.appended, appendedTurn{sessionID, turnID, userText, outcomeJSON})
	return nil
}
func (s *stubSessionStore) PutTrace(context.Context, data.SessionTraceRecord) error { return nil }
func (s *stubSessionStore) ListTracesBySession(context.Context, string) ([]data.SessionTraceRecord, error) {
	return nil, nil
}
func (s *stubSessionStore) ListRecent(context.Context, data.ListRecentFilter) ([]data.SessionSummary, error) {
	return nil, nil
}

func TestPersistTurn_WritesOutcomeJSON(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	out := TurnOutcome{
		Reply:         "He worked on the railways.",
		CitePaths:     []string{"compiled/events/railway-career.md"},
		Abstained:     false,
		Searched:      true,
		SearchQueries: []string{"Elias railway"},
		ReadPaths:     []string{"compiled/events/railway-career.md"},
		ToolCalls:     []ToolCallRecord{{Name: "memorome_search", Args: map[string]any{"query": "Elias railway"}}},
	}
	if err := vs.persistTurn(context.Background(), "turn-1", "Where did Elias work?", out, ""); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	if len(store.appended) != 1 {
		t.Fatalf("appended %d, want 1", len(store.appended))
	}
	got := store.appended[0]
	if got.sessionID != "sess-1" || got.turnID != "turn-1" || got.userText != "Where did Elias work?" {
		t.Fatalf("append identity = %+v", got)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(got.outcome), &blob); err != nil {
		t.Fatalf("outcome JSON: %v", err)
	}
	if blob["reply"] != out.Reply {
		t.Fatalf("reply = %v", blob["reply"])
	}
	if blob["error"] != "" {
		t.Fatalf("error = %v, want empty", blob["error"])
	}
	cites, _ := blob["cite_paths"].([]any)
	if len(cites) != 1 || cites[0] != "compiled/events/railway-career.md" {
		t.Fatalf("cite_paths = %v", blob["cite_paths"])
	}
}

func TestPersistTurn_FailedTurnAndEmptySlices(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	if err := vs.persistTurn(context.Background(), "turn-fail", "q", TurnOutcome{}, "runner boom"); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &blob); err != nil {
		t.Fatalf("outcome JSON: %v", err)
	}
	if blob["error"] != "runner boom" {
		t.Fatalf("error = %v", blob["error"])
	}
	if blob["reply"] != "" {
		t.Fatalf("reply = %v, want empty", blob["reply"])
	}
	for _, key := range []string{"cite_paths", "search_queries", "read_paths", "tool_calls", "events", "segments"} {
		if blob[key] == nil {
			t.Fatalf("%s marshaled as null", key)
		}
	}
	if blob["raw_reply"] != "" {
		t.Fatalf("raw_reply = %v, want empty", blob["raw_reply"])
	}
}

func TestNormalizeTurnOutcome_DefaultsKind(t *testing.T) {
	t.Parallel()
	out := NormalizeTurnOutcome(TurnOutcome{Addressed: true})
	if out.Kind != "user" {
		t.Fatalf("kind = %q", out.Kind)
	}
	ambient := NormalizeTurnOutcome(TurnOutcome{Kind: "ambient", Addressed: false})
	if ambient.Kind != "ambient" || ambient.Addressed {
		t.Fatalf("ambient = %+v", ambient)
	}
}

func TestPersistTurn_WritesEventsAndRawReply(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	accepted := false
	out := TurnOutcome{
		Reply:    "",
		RawReply: "I'm just a program",
		Events: []LoopEvent{{
			Type:       "llm.text",
			TMs:        12,
			Text:       "I'm just a program",
			Accepted:   &accepted,
			DropReason: "uncited_assertion",
		}},
	}
	if err := vs.persistTurn(context.Background(), "turn-1", "Hi", out, ""); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &blob); err != nil {
		t.Fatalf("outcome JSON: %v", err)
	}
	if blob["raw_reply"] != "I'm just a program" {
		t.Fatalf("raw_reply = %v", blob["raw_reply"])
	}
	if blob["reply"] != "" {
		t.Fatalf("reply = %v", blob["reply"])
	}
	events, ok := blob["events"].([]any)
	if !ok || len(events) != 1 {
		t.Fatalf("events = %v", blob["events"])
	}
	ev, _ := events[0].(map[string]any)
	if ev["type"] != "llm.text" || ev["accepted"] != false || ev["drop_reason"] != "uncited_assertion" {
		t.Fatalf("event = %v", ev)
	}
	var round SessionTurn
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &round); err != nil {
		t.Fatalf("round-trip: %v", err)
	}
	if round.RawReply != out.RawReply || len(round.Events) != 1 || round.Events[0].Text != "I'm just a program" {
		t.Fatalf("round-trip turn = %+v", round)
	}
}

func TestPersistTurn_AppendError(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{appendErr: fmt.Errorf("db locked")}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	err := vs.persistTurn(context.Background(), "t1", "q", TurnOutcome{Reply: "x"}, "")
	if err == nil || !strings.Contains(err.Error(), "db locked") {
		t.Fatalf("err = %v, want wrapped db locked", err)
	}
}

func TestPersistTurn_NilStore(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{})
	if err := vs.persistTurn(context.Background(), "t1", "q", TurnOutcome{}, ""); err != nil {
		t.Fatalf("nil store: %v", err)
	}
}

func TestCloseSession(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	vs.closeSession()
	if len(store.closed) != 1 || store.closed[0] != "sess-1" {
		t.Fatalf("closed = %v", store.closed)
	}
}

func TestEnableHTTPTurns_MarksReadyAfterSubscribe(t *testing.T) {
	t.Parallel()
	opts := &natsserver.Options{Port: -1, NoLog: true, NoSigs: true}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5e9) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })

	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-http", "p1", "l1", "listener", VoiceSessionDeps{
		Sessions: store,
		NATS:     nc,
	})
	unsub, err := vs.enableHTTPTurns()
	if err != nil {
		t.Fatalf("enableHTTPTurns: %v", err)
	}
	t.Cleanup(unsub)
	if len(store.ready) != 1 || store.ready[0] != "sess-http" {
		t.Fatalf("ready = %v, want [sess-http]", store.ready)
	}
}

func TestPublishAgentState_NilRoom(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{})
	vs.publishAgentState("listening")
}

func TestEnableHTTPTurns_NoNATSDoesNotMarkReady(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	unsub, err := vs.enableHTTPTurns()
	if err != nil {
		t.Fatalf("enableHTTPTurns: %v", err)
	}
	unsub()
	if len(store.ready) != 0 {
		t.Fatalf("ready = %v, want empty", store.ready)
	}
}

func TestPersistTurn_JSONHasNoPromptBodies(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	accepted := false
	out := TurnOutcome{
		Reply:      "I am not a financial adviser. Speak to a qualified professional about money decisions.",
		RawReply:   "Deciding whether to sell shares can depend on several factors",
		TraceID:    "4bfa9c1e7d2a40b0a11e8c3d5f6a7b8c",
		LLTTTFTMs:  1962,
		LLMTotalMs: 1962,
		Events: []LoopEvent{
			{
				Type:    loopEventAssembled,
				TMs:     12,
				TraceID: "4bfa9c1e7d2a40b0a11e8c3d5f6a7b8c",
				SpanID:  "a2",
				Payload: map[string]any{
					"document_chars": 912,
					"contributions": []promptctx.ContributionRecord{{
						Name: "session_brief", Slot: "brief", Priority: 100,
						Reserved: 600, Budget: 1400, Used: 912, Truncated: false,
						Sources: []promptctx.SourceRef{{Path: "compiled/synthesis/current.md", SHA256: "c0ffee"}},
					}},
				},
			},
			{
				Type:    loopEventLLMRequest,
				TMs:     18,
				TraceID: "4bfa9c1e7d2a40b0a11e8c3d5f6a7b8c",
				SpanID:  "a3",
				Payload: map[string]any{
					"provider": "ollama-local",
					"model":    "gemma3:4b",
					"prompts":  []map[string]string{{"name": "friend", "version": "9f3a", "part": "system"}},
					"tools":    []string{"memorome_search", "cite"},
					"messages": []map[string]any{{"role": "user", "chars": 912, "working_memory": true}},
				},
			},
			{
				Type:       loopEventLLMText,
				TMs:        1962,
				TraceID:    "4bfa9c1e7d2a40b0a11e8c3d5f6a7b8c",
				SpanID:     "a3",
				Text:       "Deciding whether to sell shares can depend on several factors",
				Accepted:   &accepted,
				DropReason: dropUncitedAssertion,
			},
		},
		OTEL: &OTELDump{Spans: []telemetry.SpanDump{{
			Name:   "generate_content gemma3:4b",
			SpanID: "a3",
			Attributes: map[string]any{
				"gen_ai.request.model":       "gemma3:4b",
				"gen_ai.usage.input_tokens":  int64(840),
				"gen_ai.usage.output_tokens": int64(312),
			},
		}}},
	}
	if err := vs.persistTurn(context.Background(), "turn-1", "Should I sell my shares?", out, ""); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	blob := store.appended[0].outcome
	if strings.Contains(blob, "You are Kodama") || strings.Contains(blob, "SESSION BRIEFING") {
		t.Fatalf("prompt body leaked into SQL blob")
	}
	if !strings.Contains(blob, `"name":"friend"`) || !strings.Contains(blob, "9f3a") {
		t.Fatalf("missing prompt ref: %s", blob)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(blob), &parsed); err != nil {
		t.Fatalf("json: %v", err)
	}
	if _, ok := parsed["otel"]; ok {
		t.Fatalf("otel key present in turn blob: %#v", parsed["otel"])
	}
	if parsed["trace_id"] != "4bfa9c1e7d2a40b0a11e8c3d5f6a7b8c" {
		t.Fatalf("trace_id = %v", parsed["trace_id"])
	}
}

type stubTraceStore struct {
	recs []SessionTrace
	err  error
}

func (s *stubTraceStore) PutTrace(_ context.Context, rec SessionTrace) error {
	if s.err != nil {
		return s.err
	}
	s.recs = append(s.recs, rec)
	return nil
}

func TestWriteTurnTrace_PutsDumpsAndOmitsOTELFromBlob(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	traces := &stubTraceStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{
		Sessions: store,
		Traces:   traces,
	})
	dumps := []telemetry.SpanDump{{
		Name:       "generate_content gemma3:4b",
		SpanID:     "a3",
		Attributes: map[string]any{"gen_ai.request.model": "gemma3:4b"},
	}}
	vs.writeTurnTrace("trace-1", "turn-1", dumps)
	if len(traces.recs) != 1 {
		t.Fatalf("put %d traces, want 1", len(traces.recs))
	}
	got := traces.recs[0]
	if got.SessionID != "sess-1" || got.TurnID != "turn-1" || got.TraceID != "trace-1" {
		t.Fatalf("trace identity = %+v", got)
	}
	if len(got.Spans) != 1 || got.Spans[0].Name != dumps[0].Name {
		t.Fatalf("spans = %#v", got.Spans)
	}

	out := TurnOutcome{Reply: "ok", TraceID: "trace-1", OTEL: &OTELDump{Spans: dumps}}
	if err := vs.persistTurn(context.Background(), "turn-1", "q", out, ""); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &parsed); err != nil {
		t.Fatalf("json: %v", err)
	}
	if _, ok := parsed["otel"]; ok {
		t.Fatalf("otel still in blob: %#v", parsed["otel"])
	}

	traces.err = fmt.Errorf("disk full")
	vs.writeTurnTrace("trace-1", "turn-2", dumps)
	if err := vs.persistTurn(context.Background(), "turn-2", "q", TurnOutcome{Reply: "still"}, ""); err != nil {
		t.Fatalf("persist after trace error: %v", err)
	}
}

func TestFinishTurnTrace_OmitsComputedDurationAttrs(t *testing.T) {
	t.Parallel()
	s := telemetry.NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	_, span := tp.Tracer("test").Start(context.Background(), "kodama.turn")
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{})
	out := &TurnOutcome{LLTTTFTMs: 12, LLMTotalMs: 40}
	vs.finishTurnTrace(span, out, "turn-1")
	dumps := s.Take(span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if _, ok := dumps[0].Attributes["kodama.llm.ttft_ms"]; ok {
		t.Fatalf("ttft_ms present: %#v", dumps[0].Attributes)
	}
	if _, ok := dumps[0].Attributes["kodama.llm.total_ms"]; ok {
		t.Fatalf("total_ms present: %#v", dumps[0].Attributes)
	}
	if out.TraceID == "" {
		t.Fatal("trace_id not copied onto outcome")
	}
}
