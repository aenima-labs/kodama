package provider

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
)

// findProvider returns the ProviderOption with the given id, failing the
// test if it isn't present.
func findProvider(t *testing.T, providers []ProviderOption, id string) ProviderOption {
	t.Helper()
	for _, p := range providers {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("provider %q not found", id)
	return ProviderOption{}
}

func TestLocalReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	ctx := context.Background()

	if !localReachable(ctx, srv.URL, 500*time.Millisecond) {
		t.Errorf("expected reachable server to report reachable")
	}

	// Bind a listener and immediately close it to get a base URL with no
	// listener on the other end — guaranteed refused connection.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	deadURL := "http://" + ln.Addr().String()
	ln.Close()

	if localReachable(ctx, deadURL, 500*time.Millisecond) {
		t.Errorf("expected closed port to report unreachable")
	}

	if localReachable(ctx, "", 500*time.Millisecond) {
		t.Errorf("expected empty base URL to report unreachable")
	}

	if localReachable(ctx, "not a url", 500*time.Millisecond) {
		t.Errorf("expected unparsable base URL to report unreachable")
	}
}

// baseConfig returns a minimal *config.Config for Options() tests, with all
// three local sidecar base URLs pointed at unreachable addresses by default.
func baseConfig() *config.Config {
	var cfg config.Config
	cfg.Whisper.BaseURL = "http://127.0.0.1:1" // reserved, always refused
	cfg.Ollama.BaseURL = "http://127.0.0.1:1"
	cfg.Piper.BaseURL = "http://127.0.0.1:1"
	return &cfg
}

func TestOptions_LocalProvidersUnavailableWhenSidecarsUnreachable(t *testing.T) {
	cfg := baseConfig()
	// No API keys configured either, so cloud providers stay unavailable too.

	opts := Options(context.Background(), cfg)

	if p := findProvider(t, opts.STT.Providers, "local"); p.Available {
		t.Errorf("expected local STT to be unavailable when whisper sidecar is unreachable")
	}
	if p := findProvider(t, opts.LLM.Providers, "local"); p.Available {
		t.Errorf("expected local LLM to be unavailable when ollama sidecar is unreachable")
	}
	if p := findProvider(t, opts.TTS.Providers, "local"); p.Available {
		t.Errorf("expected local TTS to be unavailable when piper sidecar is unreachable")
	}
}

func TestOptions_LocalProvidersAvailableWhenSidecarsReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	cfg := baseConfig()
	cfg.Whisper.BaseURL = srv.URL
	cfg.Ollama.BaseURL = srv.URL
	cfg.Piper.BaseURL = srv.URL

	opts := Options(context.Background(), cfg)

	if p := findProvider(t, opts.STT.Providers, "local"); !p.Available {
		t.Errorf("expected local STT to be available when whisper sidecar is reachable")
	}
	if p := findProvider(t, opts.LLM.Providers, "local"); !p.Available {
		t.Errorf("expected local LLM to be available when ollama sidecar is reachable")
	}
	if p := findProvider(t, opts.TTS.Providers, "local"); !p.Available {
		t.Errorf("expected local TTS to be available when piper sidecar is reachable")
	}
}

func TestOptions_DefaultFallsBackWhenLocalDefaultUnreachable(t *testing.T) {
	cfg := baseConfig()
	cfg.Models.OpenAIAPIKey = "test-key" // makes the openai STT/LLM/TTS options available
	cfg.Models.STTProvider = "local"
	cfg.Models.LLMProvider = "local"
	cfg.Models.TTSProvider = "local"

	opts := Options(context.Background(), cfg)

	if opts.STT.Default != "openai" {
		t.Errorf("STT default = %q, want fallback to %q", opts.STT.Default, "openai")
	}
	if opts.LLM.Default != "openai" {
		t.Errorf("LLM default = %q, want fallback to %q", opts.LLM.Default, "openai")
	}
	if opts.TTS.Default != "openai" {
		t.Errorf("TTS default = %q, want fallback to %q", opts.TTS.Default, "openai")
	}
}

func TestOptions_DefaultUnchangedWhenNoProviderAvailable(t *testing.T) {
	cfg := baseConfig()
	cfg.Models.STTProvider = "local"

	opts := Options(context.Background(), cfg)

	// Nothing is available (no sidecar, no API key) — fallbackDefault should
	// leave the originally configured default untouched rather than picking
	// an arbitrary unavailable provider.
	if opts.STT.Default != "local" {
		t.Errorf("STT default = %q, want unchanged %q when nothing is available", opts.STT.Default, "local")
	}
}

func TestOptions_ElevenLabsVoiceCatalog(t *testing.T) {
	cfg := baseConfig()
	cfg.Models.ElevenLabsAPIKey = "test-key"

	opts := Options(context.Background(), cfg)
	el := findProvider(t, opts.TTS.Providers, "elevenlabs")

	if len(el.Voices) < 2 {
		t.Fatalf("expected multiple ElevenLabs voices, got %d", len(el.Voices))
	}

	var jessica *ModelChoice
	for i := range el.Voices {
		if el.Voices[i].ID == "cgSgspJ2msm6clMCkdW9" {
			jessica = &el.Voices[i]
		}
	}
	if jessica == nil {
		t.Fatalf("expected the deployment-default voice ID to be present in the catalog")
	}
	if jessica.Label == "" || jessica.Label == "Adam — clear, neutral" {
		t.Errorf("voice cgSgspJ2msm6clMCkdW9 label = %q, want it correctly labeled Jessica, not Adam", jessica.Label)
	}
}

func TestOptions_DefaultModelAndVoice(t *testing.T) {
	cfg := baseConfig()
	cfg.Models.OpenAIAPIKey = "test-key"
	cfg.Models.ElevenLabsAPIKey = "test-key"
	cfg.Models.OpenAITTSModel = "tts-1-hd"
	cfg.Models.OpenAITTSVoice = "nova"
	cfg.Models.ElevenLabsModelID = "eleven_multilingual_v2"
	cfg.Models.ElevenLabsVoiceID = "JBFqnCBsd6RMkjVDRZzb"

	opts := Options(context.Background(), cfg)

	openaiTTS := findProvider(t, opts.TTS.Providers, "openai")
	if openaiTTS.DefaultModel != "tts-1-hd" {
		t.Errorf("OpenAI TTS DefaultModel = %q, want configured %q", openaiTTS.DefaultModel, "tts-1-hd")
	}
	if openaiTTS.DefaultVoice != "nova" {
		t.Errorf("OpenAI TTS DefaultVoice = %q, want configured %q", openaiTTS.DefaultVoice, "nova")
	}

	elevenlabs := findProvider(t, opts.TTS.Providers, "elevenlabs")
	if elevenlabs.DefaultModel != "eleven_multilingual_v2" {
		t.Errorf("ElevenLabs DefaultModel = %q, want configured %q", elevenlabs.DefaultModel, "eleven_multilingual_v2")
	}
	if elevenlabs.DefaultVoice != "JBFqnCBsd6RMkjVDRZzb" {
		t.Errorf("ElevenLabs DefaultVoice = %q, want configured %q", elevenlabs.DefaultVoice, "JBFqnCBsd6RMkjVDRZzb")
	}
}

func TestOptions_DefaultModelAndVoice_FallsBackWhenUnconfigured(t *testing.T) {
	cfg := baseConfig()
	cfg.Models.OpenAIAPIKey = "test-key"
	cfg.Models.ElevenLabsAPIKey = "test-key"
	// No OpenAITTSModel/Voice or ElevenLabs overrides configured — Options
	// should report the same hardcoded fallback the client constructors
	// apply (see openai.NewTTS and elevenlabs.New), not an empty string.

	opts := Options(context.Background(), cfg)

	openaiTTS := findProvider(t, opts.TTS.Providers, "openai")
	if openaiTTS.DefaultModel != "tts-1" {
		t.Errorf("OpenAI TTS DefaultModel = %q, want hardcoded fallback %q", openaiTTS.DefaultModel, "tts-1")
	}
	if openaiTTS.DefaultVoice != "onyx" {
		t.Errorf("OpenAI TTS DefaultVoice = %q, want hardcoded fallback %q", openaiTTS.DefaultVoice, "onyx")
	}

	elevenlabs := findProvider(t, opts.TTS.Providers, "elevenlabs")
	if elevenlabs.DefaultModel != "eleven_turbo_v2_5" {
		t.Errorf("ElevenLabs DefaultModel = %q, want hardcoded fallback %q", elevenlabs.DefaultModel, "eleven_turbo_v2_5")
	}
	if elevenlabs.DefaultVoice != "cgSgspJ2msm6clMCkdW9" {
		t.Errorf("ElevenLabs DefaultVoice = %q, want hardcoded fallback %q", elevenlabs.DefaultVoice, "cgSgspJ2msm6clMCkdW9")
	}
}

func TestFallbackDefault(t *testing.T) {
	providers := []ProviderOption{
		{ID: "local", Available: false},
		{ID: "openai", Available: true},
	}

	if got := fallbackDefault("local", providers); got != "openai" {
		t.Errorf("fallbackDefault(local, ...) = %q, want %q", got, "openai")
	}
	if got := fallbackDefault("openai", providers); got != "openai" {
		t.Errorf("fallbackDefault(openai, ...) = %q, want %q", got, "openai")
	}

	noneAvailable := []ProviderOption{
		{ID: "local", Available: false},
		{ID: "openai", Available: false},
	}
	if got := fallbackDefault("local", noneAvailable); got != "local" {
		t.Errorf("fallbackDefault with none available = %q, want unchanged %q", got, "local")
	}
}
