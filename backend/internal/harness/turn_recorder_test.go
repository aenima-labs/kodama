package harness_test

import (
	"context"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/telemetry"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestTurnRecorder_UncitedTextIsStoredNotSpoken(t *testing.T) {
	t.Parallel()
	rec := harness.NewTurnRecorder(true, nil)
	rec.RecordText("I'm just a program, but I'm here and ready.")
	out := rec.Outcome()

	if out.Reply != "" {
		t.Fatalf("reply = %q, want empty spoken reply", out.Reply)
	}
	if out.RawReply != "I'm just a program, but I'm here and ready." {
		t.Fatalf("raw_reply = %q", out.RawReply)
	}
	if len(out.Events) != 1 {
		t.Fatalf("events len = %d, want 1", len(out.Events))
	}
	ev := out.Events[0]
	if ev.Type != "llm.text" || ev.Text != out.RawReply {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Accepted == nil || *ev.Accepted {
		t.Fatalf("accepted = %v, want false", ev.Accepted)
	}
	if ev.DropReason != "uncited_assertion" {
		t.Fatalf("drop_reason = %q", ev.DropReason)
	}
}

func TestTurnRecorder_AbstainThenHedgeIsSpoken(t *testing.T) {
	t.Parallel()
	rec := harness.NewTurnRecorder(true, nil)
	rec.RecordToolCall("abstain", "c1", map[string]any{
		"reason": "The compiled memory contains no reliable information about Elias's favorite color.",
	})
	want := "I don’t have reliable information about Elias’s favorite color."
	rec.RecordText(want)
	out := rec.Outcome()

	if out.Reply != want || out.RawReply != want {
		t.Fatalf("reply=%q raw_reply=%q", out.Reply, out.RawReply)
	}
	if !out.Abstained {
		t.Fatal("abstained = false")
	}
	if out.AbstainReason != "The compiled memory contains no reliable information about Elias's favorite color." {
		t.Fatalf("abstain_reason = %q", out.AbstainReason)
	}
	var text *harness.LoopEvent
	for i := range out.Events {
		if out.Events[i].Type == "llm.text" {
			text = &out.Events[i]
			break
		}
	}
	if text == nil || text.Accepted == nil || !*text.Accepted {
		t.Fatalf("llm.text accepted = %+v", text)
	}
	if text.DropReason != "" {
		t.Fatalf("drop_reason = %q, want empty", text.DropReason)
	}
}

func TestReleaseUncitedNonClaim_ClearFillsReply(t *testing.T) {
	t.Parallel()
	accepted := false
	raw := "Hi! I’m doing well, thank you."
	out := harness.TurnOutcome{
		RawReply: raw,
		Events: []harness.LoopEvent{{
			Type:       "llm.text",
			Text:       raw,
			Accepted:   &accepted,
			DropReason: "uncited_assertion",
		}},
	}
	harness.ReleaseUncitedNonClaim(&out)
	if out.Reply != raw {
		t.Fatalf("reply = %q, want %q", out.Reply, raw)
	}
	ev := out.Events[0]
	if ev.Accepted == nil || !*ev.Accepted || ev.DropReason != "" {
		t.Fatalf("event = %+v, want accepted with no drop reason", ev)
	}
	if len(out.Segments) != 1 || out.Segments[0].Channel != "persona" || out.Segments[0].Text != raw {
		t.Fatalf("segments = %+v", out.Segments)
	}
}

func TestTurnRecorder_CiteThenTextIsSpoken(t *testing.T) {
	t.Parallel()
	rec := harness.NewTurnRecorder(true, nil)
	rec.RecordToolCall("cite", "c1", map[string]any{"path": "compiled/events/summer-cottage.md"})
	rec.RecordText("Elias spent every summer from 1980 at the cottage.")
	out := rec.Outcome()

	want := "Elias spent every summer from 1980 at the cottage."
	if out.Reply != want || out.RawReply != want {
		t.Fatalf("reply=%q raw_reply=%q", out.Reply, out.RawReply)
	}
	if len(out.Segments) != 1 || out.Segments[0].Channel != "persona" || out.Segments[0].Text != want {
		t.Fatalf("segments = %+v", out.Segments)
	}
	if len(out.CitePaths) != 1 || out.CitePaths[0] != "compiled/events/summer-cottage.md" {
		t.Fatalf("cite_paths = %v", out.CitePaths)
	}
	var text *harness.LoopEvent
	for i := range out.Events {
		if out.Events[i].Type == "llm.text" {
			text = &out.Events[i]
			break
		}
	}
	if text == nil || text.Accepted == nil || !*text.Accepted {
		t.Fatalf("llm.text accepted = %+v", text)
	}
	if text.DropReason != "" {
		t.Fatalf("drop_reason = %q, want empty", text.DropReason)
	}
}

func TestTurnRecorder_StreamedSearchCallAndResult(t *testing.T) {
	t.Parallel()
	rec := harness.NewTurnRecorder(true, nil)
	rec.RecordToolCall("memorome_search", "c1", map[string]any{})
	rec.RecordToolCall("memorome_search", "c1", map[string]any{"query": "Elias summers"})
	rec.RecordToolResult("memorome_search", "c1", map[string]any{
		"results": []any{
			map[string]any{"path": "compiled/events/summer-cottage.md", "score": 0.9},
		},
	})
	out := rec.Outcome()

	if !out.Searched {
		t.Fatal("searched = false")
	}
	if len(out.SearchQueries) != 1 || out.SearchQueries[0] != "Elias summers" {
		t.Fatalf("search_queries = %v", out.SearchQueries)
	}
	if len(out.ToolCalls) != 2 {
		t.Fatalf("tool_calls = %+v, want both streamed snapshots", out.ToolCalls)
	}
	if out.ToolCalls[0].Name != "memorome_search" || len(out.ToolCalls[0].Args) != 0 {
		t.Fatalf("first call = %+v", out.ToolCalls[0])
	}
	if out.ToolCalls[1].Args["query"] != "Elias summers" {
		t.Fatalf("second call = %+v", out.ToolCalls[1])
	}

	if len(out.Events) != 3 {
		t.Fatalf("events len = %d, want 3", len(out.Events))
	}
	if out.Events[0].Type != "tool.call" || out.Events[0].CallID != "c1" || len(out.Events[0].Args) != 0 {
		t.Fatalf("event 0 = %+v", out.Events[0])
	}
	if out.Events[1].Type != "tool.call" || out.Events[1].Args["query"] != "Elias summers" {
		t.Fatalf("event 1 = %+v", out.Events[1])
	}
	if out.Events[2].Type != "tool.result" || out.Events[2].Name != "memorome_search" || out.Events[2].CallID != "c1" {
		t.Fatalf("event 2 = %+v", out.Events[2])
	}
	results, ok := out.Events[2].Result["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("tool.result = %+v", out.Events[2].Result)
	}
}

func TestTurnRecorder_EmptySlicesNeverNil(t *testing.T) {
	t.Parallel()
	out := harness.NewTurnRecorder(false, nil).Outcome()
	if out.Events == nil || out.CitePaths == nil || out.SearchQueries == nil || out.ReadPaths == nil || out.ToolCalls == nil {
		t.Fatalf("nil slices in empty outcome: %+v", out)
	}
}

func TestTurnRecorder_TimestampsFromClock(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_700_000_000, 0).UTC()
	now := start
	rec := harness.NewTurnRecorder(false, func() time.Time { return now })
	now = start.Add(12 * time.Millisecond)
	rec.RecordText("hi")
	now = start.Add(40 * time.Millisecond)
	out := rec.Outcome()
	if out.LLTTTFTMs != 12 {
		t.Fatalf("llm_ttft_ms = %d, want 12", out.LLTTTFTMs)
	}
	if out.LLMTotalMs != 40 {
		t.Fatalf("llm_total_ms = %d, want 40", out.LLMTotalMs)
	}
	if len(out.Events) != 1 || out.Events[0].TMs != 12 {
		t.Fatalf("event t_ms = %+v", out.Events)
	}
}

func TestTurnRecorder_StampsFirstTokenUnixNano(t *testing.T) {
	t.Parallel()
	s := telemetry.NewSink()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	start := time.Unix(1_700_000_000, 12_000_000).UTC()
	now := start
	rec := harness.NewTurnRecorder(false, func() time.Time { return now })
	ctx, gen := tp.Tracer("test").Start(context.Background(), "generate_content gemma4:e4b")
	rec.NoteLLMSpan(ctx)
	rec.RecordText("hi")
	gen.End()
	dumps := s.Take(gen.SpanContext().TraceID().String(), gen.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	got, _ := dumps[0].Attributes["kodama.llm.first_token_unix_nano"].(int64)
	if got != start.UnixNano() {
		t.Fatalf("first_token_unix_nano = %d, want %d", got, start.UnixNano())
	}
}

func TestRecordTextSpacesTextAfterAToolCall(t *testing.T) {
	t.Parallel()
	r := harness.NewTurnRecorder(false, nil)
	r.RecordText("I'm Kodama. It's good to meet you.")
	r.RecordToolCall("memorome_search", "c1", map[string]any{"query": "2009"})
	r.RecordText("A Nordic group")
	r.RecordText(" offered.")
	r.RecordToolCall("cite", "c2", map[string]any{"path": "a.md"})
	r.RecordText(" Already spaced.")
	out := r.Outcome()
	want := "I'm Kodama. It's good to meet you. A Nordic group offered. Already spaced."
	if out.Reply != want || out.RawReply != want {
		t.Fatalf("reply %q raw %q", out.Reply, out.RawReply)
	}
}
