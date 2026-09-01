package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

type stubSessionStore struct {
	appended  []appendedTurn
	closed    []string
	appendErr error
}

type appendedTurn struct {
	sessionID, turnID, userText, outcome string
}

func (s *stubSessionStore) Create(context.Context, data.SessionCreate) error { return nil }
func (s *stubSessionStore) Get(context.Context, string) (data.Session, error) {
	return data.Session{}, fmt.Errorf("not implemented")
}
func (s *stubSessionStore) ListByPresence(context.Context, string) ([]data.Session, error) {
	return nil, nil
}
func (s *stubSessionStore) Close(_ context.Context, sessionID string) error {
	s.closed = append(s.closed, sessionID)
	return nil
}
func (s *stubSessionStore) AppendTurn(_ context.Context, sessionID, turnID, userText, outcomeJSON string) error {
	if s.appendErr != nil {
		return s.appendErr
	}
	s.appended = append(s.appended, appendedTurn{sessionID, turnID, userText, outcomeJSON})
	return nil
}

func TestPersistTurn_WritesOutcomeJSON(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	out := TurnOutcome{
		Reply:         "He worked on the railways.",
		CitePaths:     []string{"wiki/events/railway-career.md"},
		Abstained:     false,
		Searched:      true,
		SearchQueries: []string{"Elias railway"},
		ReadPaths:     []string{"wiki/events/railway-career.md"},
		ToolCalls:     []ToolCallRecord{{Name: "wiki_search", Args: map[string]any{"query": "Elias railway"}}},
	}
	if err := vs.persistTurn(context.Background(), "turn-1", "Where did Elias work?", out, ""); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	if len(store.appended) != 1 {
		t.Fatalf("appended %d, want 1", len(store.appended))
	}
	got := store.appended[0]
	if got.sessionID != "sess-1" || got.turnID != "turn-1" || got.userText != "Where did Elias work?" {
		t.Fatalf("append identity = %+v", got)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(got.outcome), &blob); err != nil {
		t.Fatalf("outcome JSON: %v", err)
	}
	if blob["reply"] != out.Reply {
		t.Fatalf("reply = %v", blob["reply"])
	}
	if blob["error"] != "" {
		t.Fatalf("error = %v, want empty", blob["error"])
	}
	cites, _ := blob["cite_paths"].([]any)
	if len(cites) != 1 || cites[0] != "wiki/events/railway-career.md" {
		t.Fatalf("cite_paths = %v", blob["cite_paths"])
	}
}

func TestPersistTurn_FailedTurnAndEmptySlices(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	if err := vs.persistTurn(context.Background(), "turn-fail", "q", TurnOutcome{}, "runner boom"); err != nil {
		t.Fatalf("persistTurn: %v", err)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(store.appended[0].outcome), &blob); err != nil {
		t.Fatalf("outcome JSON: %v", err)
	}
	if blob["error"] != "runner boom" {
		t.Fatalf("error = %v", blob["error"])
	}
	if blob["reply"] != "" {
		t.Fatalf("reply = %v, want empty", blob["reply"])
	}
	for _, key := range []string{"cite_paths", "search_queries", "read_paths", "tool_calls"} {
		if blob[key] == nil {
			t.Fatalf("%s marshaled as null", key)
		}
	}
}

func TestPersistTurn_AppendError(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{appendErr: fmt.Errorf("db locked")}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	err := vs.persistTurn(context.Background(), "t1", "q", TurnOutcome{Reply: "x"}, "")
	if err == nil || !strings.Contains(err.Error(), "db locked") {
		t.Fatalf("err = %v, want wrapped db locked", err)
	}
}

func TestPersistTurn_NilStore(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{})
	if err := vs.persistTurn(context.Background(), "t1", "q", TurnOutcome{}, ""); err != nil {
		t.Fatalf("nil store: %v", err)
	}
}

func TestCloseSession(t *testing.T) {
	t.Parallel()
	store := &stubSessionStore{}
	vs := NewVoiceSession("sess-1", "p1", "l1", "listener", VoiceSessionDeps{Sessions: store})
	vs.closeSession()
	if len(store.closed) != 1 || store.closed[0] != "sess-1" {
		t.Fatalf("closed = %v", store.closed)
	}
}
