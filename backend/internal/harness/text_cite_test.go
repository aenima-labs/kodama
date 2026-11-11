package harness

import (
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/thoughts"
)

const (
	corwinPage = "compiled/events/w-corwin.md"
	otherPage  = "compiled/events/b-bees.md"
	corwinFact = "Tessaly trained one apprentice, Corwin Hale, who started by sweeping the shop floor at sixteen."
)

// stream feeds text to the recorder in small chunks, as a model streams it.
func stream(rec *TurnRecorder, text string, size int) {
	for len(text) > 0 {
		n := min(size, len(text))
		rec.RecordText(text[:n])
		text = text[n:]
	}
}

func withRecall(out TurnOutcome, pages ...string) *TurnOutcome {
	trace := &RecallTrace{Pages: pages}
	for _, p := range pages {
		trace.evidence = append(trace.evidence, thoughts.RecallHit{Path: p, Excerpt: corwinFact})
	}
	out.Recall = trace
	return &out
}

func TestParseTextCite(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		line, path, rest string
		ok               bool
	}{
		"call":        {line: "cite(compiled/events/w-corwin.md)\n", path: corwinPage, rest: "\n", ok: true},
		"colon":       {line: "cite:compiled/events/w-corwin.md\n", path: corwinPage, rest: "\n", ok: true},
		"colon_space": {line: "Cite: compiled/events/w-corwin.md Then speech.", path: corwinPage, rest: " Then speech.", ok: true},
		"quoted":      {line: `cite("compiled/events/w-corwin.md")`, path: corwinPage, ok: true},
		"prose":       {line: "Cited in the paper, she said.", ok: false},
		"mid_line":    {line: "She would cite(compiled/events/w-corwin.md) here.", ok: false},
		"empty_call":  {line: "cite()", ok: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path, rest, ok := parseTextCite(tc.line)
			if ok != tc.ok || path != tc.path || (ok && rest != tc.rest) {
				t.Fatalf("parse(%q) = %q, %q, %v", tc.line, path, rest, ok)
			}
		})
	}
}

// A written citation of a page in working memory counts as a cite call: the
// claim is spoken, the citation line is not, and the gate keeps the reply.
func TestTextCiteOfWorkingMemoryPageIsACite(t *testing.T) {
	t.Parallel()
	for _, draft := range []string{
		"cite(" + corwinPage + ")\n" + corwinFact,
		"cite:" + corwinPage + "\n" + corwinFact,
	} {
		for _, size := range []int{1, 3, 7, 500} {
			rec := NewTurnRecorder(true, nil)
			rec.AllowTextCites([]string{otherPage, corwinPage})
			stream(rec, draft, size)
			out := rec.Outcome()
			if out.Reply != corwinFact {
				t.Fatalf("chunk %d: reply = %q, want the fact alone", size, out.Reply)
			}
			if out.RawReply != draft {
				t.Fatalf("chunk %d: raw_reply = %q, want the draft unchanged", size, out.RawReply)
			}
			if len(out.CitePaths) != 1 || out.CitePaths[0] != corwinPage {
				t.Fatalf("chunk %d: cite_paths = %v", size, out.CitePaths)
			}
			if len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "cite" || out.ToolCalls[0].Args["source"] != "text" {
				t.Fatalf("chunk %d: tool_calls = %+v, want one cite marked source=text", size, out.ToolCalls)
			}
			// Any classifier verdict on the claim: the reply stands.
			if got := decideUncitedClaim(uncitedScores(1, 1, 0, 1), withRecall(out, corwinPage)); got != uncitedKeep {
				t.Fatalf("chunk %d: gate = %v, want keep", size, got)
			}
		}
	}
}

// A written citation of a page the model was not shown binds nothing: the
// claim is stripped and the gate speaks the limit sentence, as before.
func TestTextCiteOfPageNotLoadedIsStillTemplated(t *testing.T) {
	t.Parallel()
	draft := "cite(" + corwinPage + ")\n" + corwinFact
	rec := NewTurnRecorder(true, nil)
	rec.AllowTextCites([]string{otherPage})
	stream(rec, draft, 4)
	out := rec.Outcome()
	if out.Reply != "" || len(out.CitePaths) != 0 || len(out.ToolCalls) != 0 {
		t.Fatalf("reply=%q cite_paths=%v tool_calls=%v, want nothing bound", out.Reply, out.CitePaths, out.ToolCalls)
	}
	if got := decideUncitedClaim(uncitedScores(1, 0, 0, 0), withRecall(out, otherPage)); got != uncitedTemplate {
		t.Fatalf("gate = %v, want template", got)
	}
	// Released as a non-claim, the citation line is still not spoken.
	ReleaseUncitedNonClaim(&out)
	if strings.Contains(out.Reply, "cite") || out.Reply != corwinFact {
		t.Fatalf("released reply = %q", out.Reply)
	}
}

// A page read with memorome_read may be cited in writing too.
func TestTextCiteOfReadPageIsACite(t *testing.T) {
	t.Parallel()
	rec := NewTurnRecorder(true, nil)
	rec.RecordToolCall("memorome_read", "r1", map[string]any{"path": corwinPage})
	rec.RecordText("Sure.\ncite: " + corwinPage + "\n" + corwinFact)
	out := rec.Outcome()
	if !strings.HasSuffix(out.Reply, corwinFact) || strings.Contains(out.Reply, "cite") {
		t.Fatalf("reply = %q", out.Reply)
	}
}

// Text held back as a possible citation keeps its place before a real tool
// call, so provenance still drops speech that came before the cite.
func TestHeldTextStaysBeforeLaterToolCall(t *testing.T) {
	t.Parallel()
	rec := NewTurnRecorder(true, nil)
	rec.RecordText("Ci")
	rec.RecordToolCall("cite", "c1", map[string]any{"path": corwinPage})
	rec.RecordText(corwinFact)
	out := rec.Outcome()
	if out.Reply != corwinFact {
		t.Fatalf("reply = %q, want the uncited fragment dropped", out.Reply)
	}
}

// Without provenance (donor sessions) text passes through untouched.
func TestTextCiteIgnoredWithoutProvenance(t *testing.T) {
	t.Parallel()
	draft := "cite(" + corwinPage + ")\n" + corwinFact
	rec := NewTurnRecorder(false, nil)
	rec.AllowTextCites([]string{corwinPage})
	rec.RecordText(draft)
	out := rec.Outcome()
	if out.Reply != draft || len(out.ToolCalls) != 0 {
		t.Fatalf("reply=%q tool_calls=%v", out.Reply, out.ToolCalls)
	}
}
