package provider

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

type stubTTS struct {
	wav []byte
	err error
	n   int
}

func (s *stubTTS) Synthesize(context.Context, string) ([]byte, error) {
	s.n++
	return s.wav, s.err
}

func TestIsTTSUnavailable(t *testing.T) {
	t.Parallel()
	quota := errors.New(`elevenlabs tts HTTP 401: {"detail":{"code":"quota_exceeded"}}`)
	if !isTTSUnavailable(quota) {
		t.Fatal("quota_exceeded should fall back")
	}
	if isTTSUnavailable(fmt.Errorf("elevenlabs tts HTTP 400: bad voice")) {
		t.Fatal("HTTP 400 must not fall back")
	}
	if isTTSUnavailable(nil) {
		t.Fatal("nil is available")
	}
}

func TestTTSFallback_QuotaUsesOpenAI(t *testing.T) {
	t.Parallel()
	primary := &stubTTS{err: errors.New(`elevenlabs tts HTTP 401: {"detail":{"code":"quota_exceeded"}}`)}
	fallback := &stubTTS{wav: []byte("RIFF-openai")}
	c := ttsFallback{
		primary: primary, fallback: fallback,
		primaryName: "elevenlabs", fallbackName: "openai",
	}
	got, err := c.Synthesize(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if string(got) != "RIFF-openai" {
		t.Fatalf("got %q", got)
	}
	if primary.n != 1 || fallback.n != 1 {
		t.Fatalf("calls primary=%d fallback=%d", primary.n, fallback.n)
	}
}

func TestTTSFallback_ValidationStaysOnPrimary(t *testing.T) {
	t.Parallel()
	primary := &stubTTS{err: errors.New("elevenlabs tts HTTP 400: empty text")}
	fallback := &stubTTS{wav: []byte("should-not-run")}
	c := ttsFallback{primary: primary, fallback: fallback}
	if _, err := c.Synthesize(context.Background(), ""); err == nil {
		t.Fatal("expected primary error")
	}
	if fallback.n != 0 {
		t.Fatalf("fallback calls = %d, want 0", fallback.n)
	}
}

func TestWrapTTSFallback_OffByDefault(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.OpenAIAPIKey = "sk-test"
	primary := &stubTTS{wav: []byte("eleven")}
	got := wrapTTSFallback(cfg, "elevenlabs", primary)
	if _, ok := got.(*stubTTS); !ok {
		t.Fatalf("got %T, want unwrapped stub when fallback is unset", got)
	}
}

func TestWrapTTSFallback_SkipsWhenPrimaryIsOpenAI(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.TTSFallbackProvider = "openai"
	primary := &stubTTS{wav: []byte("openai")}
	got := wrapTTSFallback(cfg, "openai", primary)
	if _, ok := got.(*stubTTS); !ok {
		t.Fatalf("got %T, want unwrapped stub", got)
	}
}

func TestWrapTTSFallback_WrapsWhenEnabled(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.TTSFallbackProvider = "openai"
	primary := &stubTTS{wav: []byte("eleven")}
	got := wrapTTSFallback(cfg, "elevenlabs", primary)
	fb, ok := got.(ttsFallback)
	if !ok {
		t.Fatalf("got %T, want ttsFallback", got)
	}
	if fb.primaryName != "elevenlabs" || fb.fallbackName != "openai" {
		t.Fatalf("names = %s/%s", fb.primaryName, fb.fallbackName)
	}
}

func TestWrapTTSFallback_OffSentinel(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.TTSFallbackProvider = TTSFallbackOff
	primary := &stubTTS{wav: []byte("eleven")}
	got := wrapTTSFallback(cfg, "elevenlabs", primary)
	if _, ok := got.(*stubTTS); !ok {
		t.Fatalf("got %T, want unwrapped stub when fallback is off", got)
	}
}
