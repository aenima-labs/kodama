package harness

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	adksession "google.golang.org/adk/v2/session"

	"github.com/aenimalabs/kodama/internal/data"
)

// turnListStore serves a session whose stored turns the test sets.
type turnListStore struct {
	stubSessionStore
	turns []data.SessionTurnRecord
}

func (s *turnListStore) Get(context.Context, string) (data.Session, error) {
	return data.Session{ID: "sess-1", Turns: s.turns}, nil
}

func TestTurnViewAfter_RefusesAnEarlierTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &turnListStore{turns: []data.SessionTurnRecord{{TurnID: "t1", UserText: "Hi", Outcome: "{}"}}}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})

	before, err := vs.storedTurns(ctx)
	if err != nil || before != 1 {
		t.Fatalf("storedTurns = %d, %v", before, err)
	}
	if turn, err := vs.turnViewAfter(ctx, before); err == nil {
		t.Fatalf("a turn that stored nothing returned %+v", turn)
	}

	store.turns = append(store.turns, data.SessionTurnRecord{TurnID: "t2", UserText: "And you?", Outcome: "{}"})
	turn, err := vs.turnViewAfter(ctx, before)
	if err != nil {
		t.Fatal(err)
	}
	if turn.TurnID != "t2" || turn.Index != 2 {
		t.Fatalf("turn = %+v, want t2 at index 2", turn)
	}
}

// A guard that has reported must be gone: a watcher left behind takes the
// signal meant for the guard after it, and the interruption is lost.
func TestWithSpeechCancel_FinishedGuardLeavesTheNextSignal(t *testing.T) {
	ch := make(chan struct{}, 1)
	vs := &VoiceSession{deps: VoiceSessionDeps{SpeechStartCh: ch}}
	for i := range 2000 {
		_, first := vs.withSpeechCancel(context.Background())
		if first() {
			t.Fatalf("round %d: superseded without a signal", i)
		}
		ch <- struct{}{}
		child, second := vs.withSpeechCancel(context.Background())
		select {
		case <-child.Done():
		case <-time.After(2 * time.Second):
			t.Fatalf("round %d: the finished guard took the signal", i)
		}
		if !second() {
			t.Fatalf("round %d: not superseded", i)
		}
	}
}

func TestForgetSession_DropsHistoryAndNudges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	keys := []string{"sess-1", "sess-1" + idleNudgeKey, "sess-1" + mediaNudgeKey, "sess-2"}
	for _, key := range keys {
		if err := h.AppendScriptedExchange(ctx, "listener", key, "Hi", "Hello"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.ForgetSession(ctx, "listener", "sess-1"); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		_, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: "kodama-listener", UserID: "recipient", SessionID: key})
		if gone := errors.Is(err, adksession.ErrNotFound); gone != (key != "sess-2") {
			t.Fatalf("%s: err = %v", key, err)
		}
	}
	if err := h.ForgetSession(ctx, "listener", "never-ran"); err != nil {
		t.Fatalf("a session without history: %v", err)
	}
}

func TestShortAgentError_KeepsWholeCharacters(t *testing.T) {
	t.Parallel()
	got := shortAgentError("Kodama could not reply", errors.New(strings.Repeat("я", 400)))
	if !utf8.ValidString(got) {
		t.Fatalf("cut inside a character: %q", got)
	}
}
