package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool/toolconfirmation"

	"github.com/aenimalabs/kodama/internal/data"
)

// twoVisitors is a shared demo sign-in: one listener, two sessions. The first
// visitor asked about leaving her partner; the second is mid-session.
type twoVisitors struct {
	data.ConversationStore // nil: any cross-session read panics the test
	turns                  []data.Turn
}

func (s twoVisitors) BySession(_ context.Context, sessionID string) ([]data.Turn, error) {
	var out []data.Turn
	for _, t := range s.turns {
		if t.SessionID == sessionID {
			out = append(out, t)
		}
	}
	return out, nil
}

func newTwoVisitors() twoVisitors {
	at := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	turn := func(session, role, text string, minute int) data.Turn {
		return data.Turn{SessionID: session, ListenerID: "kaisa", PresenceID: "booth", Role: role, ContentText: text, CreatedAt: at.Add(time.Duration(minute) * time.Minute)}
	}
	return twoVisitors{turns: []data.Turn{
		turn("visitor-1", "listener", "Should I leave him? Tell me what she'd want.", 0),
		turn("visitor-1", "agent", "That is yours to decide.", 1),
		turn("visitor-2", "listener", "Someone wants to buy the mill. What would Mum do?", 5),
		turn("visitor-2", "agent", "In 2009 she turned an offer down.", 6),
		turn("visitor-2", "listener", "", 7),
	}}
}

type memToolCtx struct {
	adkagent.StrictContextMock
}

func (c *memToolCtx) ToolConfirmation() *toolconfirmation.ToolConfirmation { return nil }

func boothCtx(store data.ConversationStore) adkagent.Context {
	sc := SessionContext{Role: "listener", PresenceID: "booth", ListenerID: "kaisa", SessionID: "visitor-2", SessionOnlyMemory: true, Conversations: store}
	return &memToolCtx{StrictContextMock: adkagent.NewStrictContextMock(WithSessionContext(context.Background(), sc))}
}

func joined(turns []RecalledTurn) string {
	var parts []string
	for _, t := range turns {
		parts = append(parts, t.Content)
	}
	return strings.Join(parts, " | ")
}

func TestSessionOnlyMemoryRecallsNothingFromAnotherVisitor(t *testing.T) {
	ctx := boothCtx(newTwoVisitors())

	for _, q := range []string{"leave him", "what did I ask you before", ""} {
		out, err := RecallListener(ctx, RecallListenerInput{Query: q})
		if err != nil {
			t.Fatalf("recall %q: %v", q, err)
		}
		got := joined(out.Turns)
		if strings.Contains(got, "leave him") {
			t.Errorf("recall %q reached the first visitor: %s", q, got)
		}
		if !strings.Contains(got, "buy the mill") {
			t.Errorf("recall %q lost this session's question: %s", q, got)
		}
	}

	recent, err := RecentTurns(ctx, RecentTurnsInput{K: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := joined(recent.Turns); strings.Contains(got, "leave him") || len(recent.Turns) != 2 {
		t.Errorf("recent_turns = %d turns %q, want this session's two", len(recent.Turns), got)
	}
}

func TestSessionOnlyMemoryRecallRanksMatchingTurns(t *testing.T) {
	ctx := boothCtx(newTwoVisitors())
	out, err := RecallListener(ctx, RecallListenerInput{Query: "the mill", K: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Turns) != 1 || !strings.Contains(out.Turns[0].Content, "buy the mill") {
		t.Errorf("recall = %+v, want the question about the mill", out.Turns)
	}
}

func TestSessionOnlyMemoryKeepsOutOfKodamaPages(t *testing.T) {
	sc := SessionContext{Role: "listener", ListenerID: "kaisa", SessionOnlyMemory: true}
	cases := map[string]bool{
		"compiled/events/declining-the-offer-2009.md": true,
		"compiled/": true,
		"compiled/kodama/listeners/kaisa/synthesis/current.md": false,
		"compiled/kodama/listeners/kaisa":                      false,
		"compiled/kodama/":                                     false,
	}
	for path, ok := range cases {
		if err := denyKodamaAccess(sc, path); (err == nil) != ok {
			t.Errorf("%s: err=%v, want ok=%v", path, err, ok)
		}
	}
}

func TestSessionOnlyMemorySearchesNoKodamaSubject(t *testing.T) {
	sc := SessionContext{Role: "listener", ListenerID: "kaisa", SessionOnlyMemory: true}
	ctx := &memToolCtx{StrictContextMock: adkagent.NewStrictContextMock(WithSessionContext(context.Background(), sc))}
	// MemoromePages is nil: a search that reached the store would panic.
	out, err := MemoromeSearch(ctx, MemoromeSearchInput{Query: "what did we talk about", Subject: "kodama"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 0 {
		t.Errorf("kodama search = %+v, want nothing", out.Results)
	}
}
