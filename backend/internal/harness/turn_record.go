package harness

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aenimalabs/kodama/internal/telemetry"
)

// TurnRecordSpan is the span that carries a turn's record on its trace.
// Its output is a TurnRecord. An analysis reads it from
// GET /v1/sessions/{id}/traces.
const TurnRecordSpan = "kodama.turn.record"

// TurnTiming is the duration of each step on the reply path of one turn.
//
// Every span is in milliseconds. StartedAt is the moment the turn's clock
// starts: for a spoken turn, when the VAD handed over the listener's last
// speech chunk, which is the end of their speech plus the VAD's end-silence
// wait (models.vad.end_silence_frames × 20 ms); for a text turn, when the
// text arrived.
type TurnTiming struct {
	StartedAt time.Time `json:"started_at"`
	// SttMs is the transcription of the last speech chunk.
	SttMs int64 `json:"stt_ms,omitempty"`
	// GatesMs is the addressing and end-of-turn gates on the last chunk.
	GatesMs int64 `json:"gates_ms,omitempty"`
	// DispatchMs is from StartedAt until the turn was dispatched to the
	// reply: transcription, the device-settings check and the gates.
	DispatchMs int64 `json:"dispatch_ms"`
	// CollectMs is the assembly of working memory, the waiting recall
	// included. For an adopted speculation it is the speculation's.
	CollectMs int64 `json:"collect_ms"`
	// RecallWaitMs is the part of CollectMs spent waiting for recall.
	RecallWaitMs int64 `json:"recall_wait_ms"`
	// ReplyMs is from dispatch until the reply model's text was in hand.
	// An adopted speculation that was already done makes it near zero.
	ReplyMs int64 `json:"reply_ms"`
	// LLTTTFTMs and LLMTotalMs are the reply model's first token and whole
	// run, counted from the run's own start (the speculation's, if adopted).
	LLTTTFTMs  int64 `json:"llm_ttft_ms,omitempty"`
	LLMTotalMs int64 `json:"llm_total_ms,omitempty"`
	// OutputGatesMs is the output checks on the reply.
	OutputGatesMs int64 `json:"output_gates_ms"`
	// PathMs is from StartedAt until the reply was decided, gates included.
	// Speech synthesis and playback come after it.
	PathMs int64 `json:"path_ms"`
	// SpeculationAdopted is true when the reply was started before
	// dispatch and adopted; SpeculationHeadStartMs is how long before.
	SpeculationAdopted     bool  `json:"speculation_adopted,omitempty"`
	SpeculationHeadStartMs int64 `json:"speculation_head_start_ms,omitempty"`

	// The fields below exist only after the reply was spoken. The turn
	// document is stored before that, so they are on the trace record only.

	// FirstAudioMs is from StartedAt to the first audio clip of the turn, a
	// filler included: the silence the listener sits through.
	FirstAudioMs int64 `json:"first_audio_ms,omitempty"`
	// ReplyAudioMs is from StartedAt to the first audio clip of the reply.
	ReplyAudioMs int64 `json:"reply_audio_ms,omitempty"`
	// SpeakMs is the whole speak loop: synthesis of every chunk and sends.
	SpeakMs int64 `json:"speak_ms,omitempty"`
	// Fillers is how many filler phrases played before the reply.
	Fillers int `json:"fillers,omitempty"`
	// Interrupted is true when the listener spoke over the reply.
	Interrupted bool `json:"interrupted,omitempty"`
	// Heard is how much of the reply was played when the listener spoke
	// over it: on the voice track, where the turn lasts until its reply has
	// been heard, and nothing when they spoke before its first clip (during
	// a filler, or while it was prepared).
	Heard *ReplyCut `json:"heard,omitempty"`
}

// TurnRecord is what the turn's trace carries for an analysis.
type TurnRecord struct {
	TurnID string       `json:"turn_id"`
	Kind   string       `json:"kind"`
	Recall *RecallTrace `json:"recall,omitempty"`
	Timing *TurnTiming  `json:"timing,omitempty"`
}

// turnMarks are the step times processTurn measures before the turn is
// dispatched.
type turnMarks struct {
	sttMs   int64
	gatesMs int64
}

func (m turnMarks) timing(turnStart time.Time) TurnTiming {
	return TurnTiming{
		StartedAt:  turnStart,
		SttMs:      m.sttMs,
		GatesMs:    m.gatesMs,
		DispatchMs: time.Since(turnStart).Milliseconds(),
	}
}

// recordTurn writes the turn's record as a child span of the turn span,
// which must still be open. A turn with neither a recall record nor
// timings (a held or silent turn) gets none.
func recordTurn(turnSpan trace.Span, turnID string, out *TurnOutcome) {
	if turnSpan == nil || out == nil || (out.Recall == nil && out.Timing == nil) {
		return
	}
	if !turnSpan.SpanContext().IsValid() {
		return
	}
	parent := trace.ContextWithSpan(context.Background(), turnSpan)
	ctx, span := telemetry.Tracer().Start(parent, TurnRecordSpan, trace.WithAttributes(
		attribute.String("kodama.operation", "turn_record"),
		attribute.String("turn_id", turnID),
	))
	if out.Recall != nil {
		span.SetAttributes(
			attribute.String("kodama.recall.mode", out.Recall.Mode),
			attribute.Int("kodama.recall.loaded", len(out.Recall.Loaded)),
		)
	}
	if out.Timing != nil {
		span.SetAttributes(
			attribute.Int64("kodama.turn.path_ms", out.Timing.PathMs),
			attribute.Int64("kodama.turn.first_audio_ms", out.Timing.FirstAudioMs),
		)
	}
	telemetry.AttachIO(ctx, map[string]any{"turn_id": turnID}, TurnRecord{
		TurnID: turnID,
		Kind:   out.Kind,
		Recall: out.Recall,
		Timing: out.Timing,
	})
	span.End()
}

// stampTraceID puts the turn span's trace id on the outcome before the turn
// is stored. finishTurnTrace sets it too, but a turn is stored first and
// the turn API answers from the stored row, so without this the reply to
// POST /v1/sessions/{id}/turns carried no trace_id although the trace
// itself was written to session_traces.
func stampTraceID(span trace.Span, out *TurnOutcome) {
	if span == nil || out == nil {
		return
	}
	if sc := span.SpanContext(); sc.IsValid() {
		out.TraceID = sc.TraceID().String()
	}
}
