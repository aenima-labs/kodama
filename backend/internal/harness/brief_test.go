package harness

import (
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

// TestSummarizeTurns_SkipsAgentAndReordersChronologically verifies that the
// session-brief recap only reflects what the human actually said (not
// Kodama's own replies) and reads oldest-first even though the input is
// most-recent-first (as returned by Recent/RecentByPresence).
func TestSummarizeTurns_SkipsAgentAndReordersChronologically(t *testing.T) {
	turns := []data.Turn{
		{Role: "agent", ContentText: "That's wonderful, tell me more."},
		{Role: "donor", ContentText: "second thing I said"},
		{Role: "agent", ContentText: "I see."},
		{Role: "donor", ContentText: "first thing I said"},
	}

	got := summarizeTurns(turns)

	if strings.Contains(got, "wonderful") || strings.Contains(got, "I see") {
		t.Fatalf("summarizeTurns() included an agent turn, got %q", got)
	}
	firstIdx := strings.Index(got, "first thing I said")
	secondIdx := strings.Index(got, "second thing I said")
	if firstIdx == -1 || secondIdx == -1 {
		t.Fatalf("summarizeTurns() missing expected content, got %q", got)
	}
	if firstIdx > secondIdx {
		t.Errorf("summarizeTurns() = %q, want chronological order (oldest first)", got)
	}
}

// TestSummarizeTurns_EmptyWhenOnlyAgentTurns verifies an all-agent turn list
// (nothing the human actually said) yields no recap rather than empty text.
func TestSummarizeTurns_EmptyWhenOnlyAgentTurns(t *testing.T) {
	turns := []data.Turn{
		{Role: "agent", ContentText: "hello"},
	}
	if got := summarizeTurns(turns); got != "" {
		t.Errorf("summarizeTurns() = %q, want empty", got)
	}
}

// TestSummarizeTurns_Truncates verifies the recap is capped so the brief
// stays small regardless of how much was said.
func TestCutRecap_OmitsOpenTurn(t *testing.T) {
	turns := []data.Turn{
		{TurnID: "open", Role: "listener", ContentText: "How did he meet Aino?"},
		{TurnID: "prev", Role: "listener", ContentText: "Where did he work?"},
	}
	got := cutRecap(turns, "open")
	if strings.Contains(got, "Aino") || !strings.Contains(got, "Where did he work?") {
		t.Fatalf("recap = %q", got)
	}
}

func TestSummarizeTurns_Truncates(t *testing.T) {
	turns := []data.Turn{
		{Role: "donor", ContentText: strings.Repeat("word ", 200)},
	}
	got := summarizeTurns(turns)
	if len(got) > 420 { // 400-char cap + "..." + word-boundary slack
		t.Errorf("summarizeTurns() length = %d, want capped near 400", len(got))
	}
}
