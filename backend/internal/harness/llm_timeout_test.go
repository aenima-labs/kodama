package harness

import (
	"testing"
	"time"
)

func TestLLMRunTimeout_TextModeMatchesTurnAPI(t *testing.T) {
	t.Parallel()
	if got := llmRunTimeout(true); got != 120*time.Second {
		t.Fatalf("text-mode timeout = %s, want 120s (POST /turns, eval trials, ollama timeout_ms)", got)
	}
	if got := llmRunTimeout(false); got != 60*time.Second {
		t.Fatalf("voice timeout = %s, want 60s", got)
	}
}
