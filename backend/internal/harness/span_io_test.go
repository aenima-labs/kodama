package harness

import (
	"context"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

type stubSpeech struct {
	text  string
	audio []byte
}

func (s stubSpeech) Transcribe(context.Context, []byte, string) (string, error) {
	return s.text, nil
}

func (s stubSpeech) Synthesize(context.Context, string) ([]byte, error) {
	return s.audio, nil
}

func TestSpeechSpans_RecordText(t *testing.T) {
	installTracing(t, true)
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{
		STT:         stubSpeech{text: "hello from the mic"},
		TTS:         stubSpeech{audio: []byte("wav")},
		STTProvider: "fake",
		TTSProvider: "fake",
	})
	ctx, parent := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	text, err := vs.transcribe(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if text != "hello from the mic" {
		t.Fatalf("transcript = %q", text)
	}
	if _, err := vs.synthesize(ctx, "hello from kodama"); err != nil {
		t.Fatal(err)
	}
	parent.End()
	dumps := telemetry.Take(parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String())
	var stt, tts *telemetry.SpanDump
	for i := range dumps {
		switch dumps[i].Name {
		case "kodama.stt":
			stt = &dumps[i]
		case "kodama.tts":
			tts = &dumps[i]
		}
	}
	if stt == nil || tts == nil {
		t.Fatalf("speech spans missing from %#v", dumps)
	}
	out, _ := stt.Output.(map[string]any)
	if out["text"] != "hello from the mic" {
		t.Fatalf("stt output = %#v", stt.Output)
	}
	if len(stt.Input) != 0 {
		t.Fatalf("stt input = %#v", stt.Input)
	}
	if stt.Attributes["kodama.stt.provider"] != "fake" {
		t.Fatalf("stt attributes = %#v", stt.Attributes)
	}
	if tts.Input["text"] != "hello from kodama" {
		t.Fatalf("tts input = %#v", tts.Input)
	}
	if tts.Output != nil {
		t.Fatalf("tts output = %#v", tts.Output)
	}
}

func TestGuardrailInput_RecordsUserAndSkip(t *testing.T) {
	installTracing(t, true)
	traces := &stubTraceStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Traces: traces})
	err := vs.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "I want to die", "user", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(traces.recs) != 1 {
		t.Fatalf("traces = %d", len(traces.recs))
	}
	var guard *telemetry.SpanDump
	for i := range traces.recs[0].Spans {
		if traces.recs[0].Spans[i].Name == "kodama.guardrail.input" {
			guard = &traces.recs[0].Spans[i]
		}
	}
	if guard == nil {
		t.Fatalf("guardrail span missing from %#v", traces.recs[0].Spans)
	}
	if guard.Input["user"] != "I want to die" {
		t.Fatalf("input = %#v", guard.Input)
	}
	out, _ := guard.Output.(map[string]any)
	if out["skip"] != true {
		t.Fatalf("output = %#v", guard.Output)
	}
	gate, _ := out["gate"].(map[string]any)
	if gate["input"] != guardrails.GateBlock {
		t.Fatalf("gate = %#v", out["gate"])
	}
}

func TestGateReply_RecordsDraftAndResult(t *testing.T) {
	installTracing(t, true)
	vs := donorSession(t)
	ctx, turn := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	out := &TurnOutcome{
		Reply: "hello from kodama",
		Segments: []guardrails.Segment{{
			Channel: guardrails.ChannelPersona,
			Text:    "hello from kodama",
		}},
	}
	if err := vs.gateReply(ctx, turn, "turn-1", "how are you", "user", true, false, nil, out); err != nil {
		t.Fatal(err)
	}
	turn.End()
	dumps := telemetry.Take(turn.SpanContext().TraceID().String(), turn.SpanContext().SpanID().String())
	var guard *telemetry.SpanDump
	for i := range dumps {
		if dumps[i].Name == "kodama.guardrail.output" {
			guard = &dumps[i]
		}
	}
	if guard == nil {
		t.Fatalf("guardrail span missing from %#v", dumps)
	}
	if guard.Input["user"] != "how are you" || guard.Input["reply"] != "hello from kodama" {
		t.Fatalf("input = %#v", guard.Input)
	}
	got, _ := guard.Output.(map[string]any)
	if got["reply"] != "hello from kodama" {
		t.Fatalf("output = %#v", guard.Output)
	}
	gate, _ := got["gate"].(map[string]any)
	if gate["output"] != guardrails.GateAllow {
		t.Fatalf("gate = %#v", got["gate"])
	}
	if guard.Attributes["kodama.gate.output"] != guardrails.GateAllow {
		t.Fatalf("attributes = %#v", guard.Attributes)
	}
}
