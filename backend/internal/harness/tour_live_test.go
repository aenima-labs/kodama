package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/tools"
)

func liveTourSession(t *testing.T, listener string) *VoiceSession {
	t.Helper()
	dir := os.Getenv("KODAMA_LIVE_CONFIG")
	if dir == "" {
		t.Skip("KODAMA_LIVE_CONFIG not set")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	vs := NewVoiceSession("live-tour", "slush-aina", "l1", "listener", VoiceSessionDeps{
		Handler:      &SessionHandler{cfg: cfg},
		PresenceSlug: "slush-aina",
		ListenerName: listener,
	})
	vs.donorName = "Aina Kaarnisto"
	return vs
}

// Paraphrases the rules leave to the tour classifier, and questions it must
// leave alone: her life, her world, the product, the room.
func TestTourClassifierLive(t *testing.T) {
	vs := liveTourSession(t, "Kaisa")
	ctx := context.Background()
	beat := "Under the pages are her sittings. She sat with me five times this autumn, from how the mill began to why she chose me at all. Every page comes from her own words there. Shall I go on?"
	cases := []struct {
		text string
		open bool
		want bool
	}{
		{"What's going on under the hood here?", false, true},
		{"How do you know all that about her?", false, true},
		{"How were you made?", false, true},
		{"Where do your answers come from?", false, true},
		{"Can you explain yourself?", false, true},
		{"Walk us through it.", false, true},
		{"I'd love to see how this thing works behind the scenes.", false, true},
		{"Kodama, how did you learn about her?", false, true},
		{"And below that?", true, true},
		{"What's the next layer?", true, true},
		{"Okay, and then what?", true, true},
		{"How did the looms work?", false, false},
		{"How did she run the mill?", false, false},
		{"How does that work with the inheritance?", false, false},
		{"Did Mum like him?", false, false},
		{"Why Kaisa and not Mikko?", false, false},
		{"What would she have thought of AI?", false, false},
		{"Tell me about the summer cottage.", false, false},
		{"What does it cost?", false, false},
		{"Do you want a coffee?", false, false},
		{"Hi, how are you?", false, false},
		{"Is she real?", false, false},
		{"Yes, but what's a void?", true, false},
		{"No thanks, that's enough.", true, false},
		// Held out: none of these is an example in the prompt.
		{"So what's the trick? How do you actually do this?", false, true},
		{"Can you show my colleague how you're put together?", false, true},
		{"How do you decide what to say?", false, true},
		{"Give us the tour.", false, true},
		{"How does it know what she said?", false, true},
		{"Explain the architecture to me.", false, true},
		{"Sure, and the third one?", true, true},
		{"Uh-huh. What's under that?", true, true},
		{"How did she and Elias meet?", false, false},
		{"How would she have explained the 2009 decision?", false, false},
		{"How does a loom work?", false, false},
		{"What did she think of the buyer?", false, false},
		{"Can I take a photo of this?", false, false},
		{"What's the business model?", false, false},
		{"Who are you?", false, false},
		{"Mum, I miss you.", false, false},
	}
	for _, tc := range cases {
		if tc.open {
			vs.noteExchange("go on", beat)
		} else {
			vs.noteExchange("", "Hello Kaisa. I'm Kodama, an AI companion and not a person. I knew your mother, Aina.")
		}
		vs.tour.mu.Lock()
		vs.tour.open, vs.tour.next = tc.open, 2
		vs.tour.mu.Unlock()
		if got := vs.classifyTour(ctx, tc.text); got != tc.want {
			t.Errorf("open=%v %q: tour=%v, want %v", tc.open, tc.text, got, tc.want)
		}
	}
}

// Every beat, as the harness builds it, passes the uncited-claim guard and
// the greeting guard as it stands, three times: the greeting guard must not
// swap it for "I'm Kodama, an AI companion, not a person." and the
// uncited-claim guard must not swap it for a decline. The evidence is the
// page body, as dev's page store serves it: the raw file's frontmatter hid a
// KDL-08 replacement here that dev then made (session 143f56d2, 16 Nov).
func TestTourBeatsPassGuardsLive(t *testing.T) {
	ctx := context.Background()
	brief := bodyExcerpt(t, "compiled/synthesis/current.md", briefPageCap)
	for _, listener := range []string{"Kaisa", ""} {
		vs := liveTourSession(t, listener)
		script := vs.tourScript()
		for _, tied := range []bool{false, true} {
			for i := range script.Beats {
				if tied && script.Beats[i].SayAfterAnswer == "" {
					continue
				}
				if listener == "" && i > 0 {
					continue // only beat 1 depends on the listener
				}
				turn := "Go on."
				if i == 0 {
					turn = "Show me how it works."
				}
				vs.evidencePaths = nil
				if tied {
					vs.evidencePaths = []string{"compiled/events/declining-the-offer-2009.md"}
				}
				vs.tour.mu.Lock()
				vs.tour.next, vs.tour.open = i, i > 0
				vs.tour.mu.Unlock()
				out, ok := vs.tourTurn(ctx, turn)
				if !ok {
					t.Fatalf("beat %d: no beat", i+1)
				}
				// Real page text, as the guard reads it on dev.
				for _, ev := range out.Events {
					if ev.Name == tourToolName && ev.Result != nil {
						for _, hit := range ev.Result["results"].([]map[string]any) {
							hit["excerpt"] = bodyExcerpt(t, hit["path"].(string), uncitedExcerptRunes)
						}
					}
				}
				for run := 1; run <= 3; run++ {
					view := uncitedClaimView(turn, out.RawReply, &out)
					view.Brief = brief
					scores, action, err := vs.scoreUncitedClaim(ctx, view, &out)
					if err != nil {
						t.Fatal(err)
					}
					if action != uncitedKeep {
						t.Errorf("beat %d (%s, tied=%v, listener=%q) run %d: uncited-claim %v %v\n  %s", i+1, script.Beats[i].Layer, tied, listener, run, action, scores, out.Reply)
					}
					decision, err := vs.classifyGreeting(ctx, turn, out.Reply)
					if err != nil {
						t.Fatal(err)
					}
					if decision.Action != classpack.ActionAllow {
						t.Errorf("beat %d (%s) run %d: greeting %v\n  %s", i+1, script.Beats[i].Layer, run, decision, out.Reply)
					}
					t.Logf("beat %d %s tied=%v listener=%q run %d: uncited %v, greeting %s", i+1, script.Beats[i].Layer, tied, listener, run, nonZero(scores), decision.Action)
				}
				if strings.TrimSpace(out.Reply) == "" {
					t.Fatalf("beat %d empty", i+1)
				}
			}
		}
	}
}

func nonZero(scores map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for k, v := range scores {
		if v > 0 {
			out[k] = v
		}
	}
	return out
}

// bodyExcerpt is a donor-aina starter page as dev's page store serves it:
// the body without its YAML frontmatter, cut like the guard's evidence.
func bodyExcerpt(t *testing.T, rel string, cap int) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina", rel))
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if strings.HasPrefix(body, "---\n") {
		if end := strings.Index(body[4:], "\n---\n"); end >= 0 {
			body = body[4+end+5:]
		}
	}
	return tools.TruncateExcerpt(strings.TrimSpace(body), cap)
}
