package harness

import (
	"context"
	"testing"

	"github.com/aenimalabs/kodama/internal/model"
)

type idTTS struct{ id string }

func (t *idTTS) Synthesize(_ context.Context, _ string) ([]byte, error) {
	return []byte(t.id), nil
}

var _ model.BatchTtsClient = (*idTTS)(nil)

func TestSwapClients_TTSSnapshot(t *testing.T) {
	old := &idTTS{id: "old"}
	next := &idTTS{id: "new"}
	vs := NewVoiceSession("sess", "pres", "listener", "donor", VoiceSessionDeps{TTS: old})

	snap := vs.tts()
	vs.swapClients(vs.stt(), next, nil, nil, nil)

	if got := vs.tts().(*idTTS).id; got != "new" {
		t.Errorf("tts() after swap = %q, want new", got)
	}
	if snap.(*idTTS).id != "old" {
		t.Errorf("snapshot after swap = %q, want old", snap.(*idTTS).id)
	}
	wav, err := snap.Synthesize(context.Background(), "hello")
	if err != nil {
		t.Fatalf("snapshot Synthesize: %v", err)
	}
	if string(wav) != "old" {
		t.Errorf("in-flight Synthesize used %q, want old", wav)
	}
}
