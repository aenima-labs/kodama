package harness

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTTSChunkFitsOneDataMessage(t *testing.T) {
	if packet := 8 + ttsChunkSize; packet > maxDataMessage {
		t.Fatalf("tts.audio message is %d bytes; the limit is %d", packet, maxDataMessage)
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
	text := strings.Repeat("Mum said at the café: <weave> & wait — always. ", 90)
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
	if len(short) < 400 {
		t.Fatalf("cut far more than needed: %d bytes left", len(short))
	}
	if msg["text"] != text {
		t.Fatal("the caller's message was changed")
	}
}

func TestFitDataMessageDropsDiagnosticsBeforeCuttingTheReply(t *testing.T) {
	paths := make([]string, 40)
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
	}{"onboarding.progress", strings.Repeat("x", 2000)}
	if _, _, ok := fitDataMessage(big); ok {
		t.Fatal("an oversized struct was reported as fitting")
	}
	if _, _, ok := fitDataMessage(map[string]any{"type": "x", "items": make([]int, 1000)}); ok {
		t.Fatal("an oversized map without text was reported as fitting")
	}
}

func TestTTSPaceDelay(t *testing.T) {
	if d := ttsPaceDelay(ttsSendBurst, 0); d != 0 {
		t.Fatalf("within the burst: wait %s", d)
	}
	// 400 KB past the burst is due one second after the first chunk.
	if d := ttsPaceDelay(ttsSendBurst+ttsSendRate, 250*time.Millisecond); d < 740*time.Millisecond || d > 760*time.Millisecond {
		t.Fatalf("400 KB past the burst at 250 ms: wait %s, want 750ms", d)
	}
	if d := ttsPaceDelay(ttsSendBurst+ttsSendRate, 2*time.Second); d > 0 {
		t.Fatalf("already late: wait %s", d)
	}
}
