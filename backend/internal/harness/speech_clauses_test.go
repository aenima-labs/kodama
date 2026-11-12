package harness

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

func TestFirstClauseEnd(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, want string
	}{
		{"not yet a sentence", "Her heather honey won second prize at the", ""},
		{"one long sentence", "Her heather honey won second prize at the Dunmere fair. She said", "Her heather honey won second prize at the Dunmere fair."},
		{"short sentences join", "Oh, yes. She did. Her honey won second prize at Dunmere. And", "Oh, yes. She did. Her honey won second prize at Dunmere."},
		{"needs white space after the stop", "Her honey won second prize in 1991.5 at the fair, she said", ""},
		{"stop at the very end waits", "Her heather honey won second prize at the Dunmere fair.", ""},
		{"abbreviation", "She went to St. Columba's every Sunday with her sister. Then", "She went to St. Columba's every Sunday with her sister."},
		{"initial", "She wrote to J. Brackwen about the bees every spring. He", "She wrote to J. Brackwen about the bees every spring."},
		{"closing quote", `She always said "the bees know the weather first." Then she`, `She always said "the bees know the weather first."`},
		{"question", "Did you know her honey once won a prize at the fair? It did", "Did you know her honey once won a prize at the fair?"},
		{"line break", "Her heather honey won second prize at Dunmere\nShe said", "Her heather honey won second prize at Dunmere\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			end := firstClauseEnd(tc.text, firstClauseMinChars)
			if got := tc.text[:end]; got != tc.want {
				t.Fatalf("first clause = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRemainderAfter(t *testing.T) {
	t.Parallel()
	spoken := "Her heather honey won second prize at the Dunmere fair. "
	rest, ok := remainderAfter("Her heather honey won second prize at the Dunmere fair.  She said the winner\nadded sugar.", spoken)
	if !ok || rest != "She said the winner added sugar." {
		t.Fatalf("rest = %q, %v", rest, ok)
	}
	if rest, ok := remainderAfter(spoken, spoken); !ok || rest != "" {
		t.Fatalf("whole reply spoken: rest = %q, %v", rest, ok)
	}
	if _, ok := remainderAfter(uncitedLimitSentence, spoken); ok {
		t.Fatal("a templated reply must not count as a continuation")
	}
	if _, ok := remainderAfter("Her heather honey won second prize at the Dunmere fairground.", "Her heather honey won second prize at the Dunmere fair"); ok {
		t.Fatal("a clause that ends inside a word is not a prefix")
	}
}

func TestEarlySpeechReconcile(t *testing.T) {
	t.Parallel()
	spoken := "Her heather honey won second prize at the Dunmere fair. "
	clip := SpeechClip{Text: "Her heather honey won second prize at the Dunmere fair.", SentMs: 4200, AudioMs: 3100}

	e := &earlySpeech{vs: &VoiceSession{}, spoken: spoken, clip: clip}
	out := TurnOutcome{Reply: spoken + "She said the winner added sugar."}
	trace := e.reconcile(&out)
	if trace.Early != "spoken" || trace.Withheld || trace.Rest != "She said the winner added sugar." || len(trace.Clips) != 1 {
		t.Fatalf("continued reply: trace = %+v", trace)
	}
	if out.Reply != spoken+"She said the winner added sugar." {
		t.Fatalf("continued reply changed: %q", out.Reply)
	}

	out = TurnOutcome{Reply: uncitedLimitSentence, Gate: guardrails.Gate{Output: guardrails.GateTemplate}}
	trace = e.reconcile(&out)
	if !trace.Withheld || trace.Rest != "" {
		t.Fatalf("templated reply: trace = %+v", trace)
	}
	if out.Reply != "Her heather honey won second prize at the Dunmere fair." {
		t.Fatalf("templated reply: stored reply = %q, want what was spoken", out.Reply)
	}

	held := &earlySpeech{vs: &VoiceSession{}, declined: "uncited claim"}
	out = TurnOutcome{Reply: "Whole reply."}
	trace = held.reconcile(&out)
	if trace.Early != "uncited claim" || trace.Rest != "Whole reply." || len(trace.Clips) != 0 {
		t.Fatalf("held clause: trace = %+v", trace)
	}
}
