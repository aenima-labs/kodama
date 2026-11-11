package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestProfileSettings_UnmarshalJSON_NestedShape(t *testing.T) {
	raw := `{"realtime":{"provider":"anthropic","model":"claude-sonnet-5","temperature":0.5},"memorizer":{"provider":"anthropic","model":"claude-opus-5","thinking_mode":"adaptive","thinking_effort":"high"}}`

	var s ProfileSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.Realtime.Provider != "anthropic" || s.Realtime.Model != "claude-sonnet-5" || s.Realtime.Temperature != 0.5 {
		t.Fatalf("Realtime = %+v", s.Realtime)
	}
	if s.Memorizer.Provider != "anthropic" || s.Memorizer.ThinkingMode != "adaptive" || s.Memorizer.ThinkingEffort != "high" {
		t.Fatalf("Memorizer = %+v", s.Memorizer)
	}
}

func TestProfileSettings_UnmarshalJSON_ThinkerAlias(t *testing.T) {
	// Pre-rename wire shape: "thinker" is accepted as an alias for "memorizer".
	raw := `{"thinker":{"provider":"anthropic","model":"claude-opus-5"}}`

	var s ProfileSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.Memorizer.Provider != "anthropic" || s.Memorizer.Model != "claude-opus-5" {
		t.Fatalf("Memorizer = %+v, want thinker alias applied", s.Memorizer)
	}
}

func TestProfileSettings_UnmarshalJSON_LegacyFlatShape(t *testing.T) {
	// Pre-4-slot wire shape: flat top-level fields, no "memorizer" concept.
	raw := `{"stt_provider":"openai","stt_model":"whisper-1","llm_provider":"openai","llm_model":"gpt-5.6-terra","llm_temperature":0.7,"tts_provider":"elevenlabs","tts_voice":"adam","vad_end_silence_frames":40}`

	var s ProfileSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.STT.Provider != "openai" || s.STT.Model != "whisper-1" {
		t.Fatalf("STT = %+v", s.STT)
	}
	if s.Realtime.Provider != "openai" || s.Realtime.Model != "gpt-5.6-terra" || s.Realtime.Temperature != 0.7 {
		t.Fatalf("Realtime = %+v", s.Realtime)
	}
	if s.TTS.Provider != "elevenlabs" || s.TTS.Voice != "adam" {
		t.Fatalf("TTS = %+v", s.TTS)
	}
	if s.VAD.EndSilenceFrames != 40 {
		t.Fatalf("VAD = %+v", s.VAD)
	}
	// Legacy shape has no memorizer slot — must stay at the zero value.
	if !s.Memorizer.IsZero() {
		t.Fatalf("Memorizer = %+v, want zero value", s.Memorizer)
	}
}

func TestProfileSettings_Overlay(t *testing.T) {
	base := ProfileSettings{
		Realtime:  LLMSettings{Provider: "ollama-local", Model: "gemma4:e4b", Temperature: 0.8},
		Memorizer: LLMSettings{Provider: "anthropic", Model: "claude-opus-5"},
	}
	override := ProfileSettings{
		Realtime: LLMSettings{Model: "gemma4:12b"}, // only override the model
	}

	got := base.Overlay(override)

	if got.Realtime.Provider != "ollama-local" {
		t.Fatalf("Realtime.Provider = %q, want unchanged ollama-local", got.Realtime.Provider)
	}
	if got.Realtime.Model != "gemma4:12b" {
		t.Fatalf("Realtime.Model = %q, want overridden gemma4:12b", got.Realtime.Model)
	}
	if got.Realtime.Temperature != 0.8 {
		t.Fatalf("Realtime.Temperature = %v, want unchanged 0.8", got.Realtime.Temperature)
	}
	if got.Memorizer != base.Memorizer {
		t.Fatalf("Memorizer = %+v, want unchanged %+v (override left it zero)", got.Memorizer, base.Memorizer)
	}
}

func TestOverlayTTS_FallbackProvider(t *testing.T) {
	base := TTSSettings{Provider: "elevenlabs"}
	got := overlayTTS(base, TTSSettings{FallbackProvider: "openai"})
	if got.Provider != "elevenlabs" || got.FallbackProvider != "openai" {
		t.Fatalf("got %+v", got)
	}
}

func TestMergeTTS_FallbackProvider(t *testing.T) {
	cfg := &config.Config{}
	cfg.Models.TTSFallbackProvider = "openai"

	off := mergeTTS(cfg, TTSSettings{FallbackProvider: TTSFallbackOff})
	if off.Models.TTSFallbackProvider != "" {
		t.Fatalf("off sentinel left fallback %q", off.Models.TTSFallbackProvider)
	}

	on := mergeTTS(cfg, TTSSettings{FallbackProvider: "openai"})
	if on.Models.TTSFallbackProvider != "openai" {
		t.Fatalf("explicit openai left fallback %q", on.Models.TTSFallbackProvider)
	}

	inherit := mergeTTS(cfg, TTSSettings{})
	if inherit.Models.TTSFallbackProvider != "openai" {
		t.Fatalf("empty overlay dropped yaml default %q", inherit.Models.TTSFallbackProvider)
	}
}
func TestProfileSettings_RecallRoundTripAndOverlay(t *testing.T) {
	// A document without recall stays without it: the zero value is the
	// shipped behaviour and must not appear in stored documents.
	raw, err := json.Marshal(ProfileSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "recall") {
		t.Fatalf("zero settings marshal a recall block: %s", raw)
	}

	var got ProfileSettings
	doc := `{"recall":{"backthought":"on","blocking":"on","tool":"off","max_turn_lag":3}}`
	if err := json.Unmarshal([]byte(doc), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !got.Recall.BackthoughtOn() || !got.Recall.BlockingOn() || got.Recall.ToolOn() || got.Recall.TurnLag() != 3 {
		t.Fatalf("decoded recall = %+v", got.Recall)
	}

	merged := got.Overlay(ProfileSettings{Recall: RecallSettings{Blocking: RecallOff, TopK: 6}})
	want := RecallSettings{Backthought: RecallOn, Blocking: RecallOff, Tool: RecallOff, MaxTurnLag: 3, TopK: 6}
	if merged.Recall != want {
		t.Fatalf("overlay = %+v, want %+v", merged.Recall, want)
	}
}
