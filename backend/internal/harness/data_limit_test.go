package harness

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTTSChunkFitsOneDataMessage(t *testing.T) {
	if msg := 8 + ttsChunkSize; msg != ttsMessageSize || msg > maxDataMessage {
		t.Fatalf("tts.audio message is %d bytes; want %d, at most %d", msg, ttsMessageSize, maxDataMessage)
	}
}

func TestFitDataMessageLeavesSmallMessagesAlone(t *testing.T) {
	msg := map[string]string{"type": "agent.state", "state": "speaking"}
	want, _ := json.Marshal(msg)
	got, trimmed, ok := fitDataMessage(msg)
	if !ok || trimmed || string(got) != string(want) {
		t.Fatalf("fitDataMessage = %s, trimmed %v, ok %v; want %s unchanged", got, trimmed, ok, want)
	}
}

func TestFitDataMessageShortensALongTranscript(t *testing.T) {
	text := strings.Repeat("Mum said at the café: <weave> & wait — always. ", 400)
	msg := map[string]string{"type": "transcript", "role": "agent", "text": text}
	got, trimmed, ok := fitDataMessage(msg)
	if !ok || !trimmed || len(got) > maxDataMessage {
		t.Fatalf("fitDataMessage: %d bytes, trimmed %v, ok %v", len(got), trimmed, ok)
	}
	var back map[string]string
	if err := json.Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	if back["type"] != "transcript" || back["role"] != "agent" {
		t.Fatalf("lost the envelope: %v", back)
	}
	short := back["text"]
	if !strings.HasSuffix(short, "…") || !utf8.ValidString(short) {
		t.Fatalf("text %q", short)
	}
	if !strings.HasPrefix(text, strings.TrimSuffix(short, "…")) {
		t.Fatalf("text is not a prefix of the original: %q", short)
	}
	if len(short) < maxDataMessage/2 {
		t.Fatalf("cut far more than needed: %d bytes left", len(short))
	}
	if msg["text"] != text {
		t.Fatal("the caller's message was changed")
	}
}

func TestFitDataMessageDropsDiagnosticsBeforeCuttingTheReply(t *testing.T) {
	paths := make([]string, 400)
	for i := range paths {
		paths[i] = "compiled/events/a-long-memorome-page-name.md"
	}
	reply := "She said no to the offer, and she never regretted it."
	msg := map[string]any{
		"type": "turn.completed", "reply": reply,
		"read_paths": paths, "cite_paths": paths[:2],
	}
	got, trimmed, ok := fitDataMessage(msg)
	if !ok || !trimmed {
		t.Fatalf("trimmed %v, ok %v", trimmed, ok)
	}
	var back map[string]any
	if err := json.Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	if _, has := back["read_paths"]; has {
		t.Fatal("read_paths kept")
	}
	if back["reply"] != reply || back["cite_paths"] == nil {
		t.Fatalf("dropped more than needed: %v", back)
	}
}

func TestFitDataMessageSkipsWhatCannotBeShortened(t *testing.T) {
	big := struct {
		Type string `json:"type"`
		Blob string `json:"blob"`
	}{"onboarding.progress", strings.Repeat("x", 2*maxDataMessage)}
	if _, _, ok := fitDataMessage(big); ok {
		t.Fatal("an oversized struct was reported as fitting")
	}
	if _, _, ok := fitDataMessage(map[string]any{"type": "x", "items": make([]int, maxDataMessage)}); ok {
		t.Fatal("an oversized map without text was reported as fitting")
	}
}

func TestTTSPacer(t *testing.T) {
	var p ttsPacer
	t0 := time.Now()
	if d := p.reserve(ttsSendBurst, t0); d != 0 {
		t.Fatalf("within the burst: wait %s", d)
	}
	// 400 KB past the burst is due one second after it.
	if d := p.reserve(ttsSendRate, t0); d < 990*time.Millisecond || d > 1010*time.Millisecond {
		t.Fatalf("400 KB past the burst: wait %s, want 1s", d)
	}
	// A second clip right after the first does not get a fresh burst.
	if d := p.estimate(ttsChunkSize, t0.Add(time.Second)); d <= 0 {
		t.Fatalf("clip right after a full burst: wait %s, want > 0", d)
	}
	// After an idle stretch the burst is back, and no bigger.
	if d := p.reserve(ttsSendBurst, t0.Add(10*time.Second)); d != 0 {
		t.Fatalf("after idling: wait %s", d)
	}
	if d := p.estimate(1, t0.Add(10*time.Second)); d <= 0 {
		t.Fatalf("bucket refilled past the burst: wait %s", d)
	}
}
