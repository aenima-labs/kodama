package harness

import (
	"context"
	"os"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/classpack"
)

// The 11 Nov eval runs (docs/archive/17-slush-booth.md §5.1) lost the D1 family story
// and "Did Mum like him?" to the greeting template. A turn that asks something
// is not a greeting; a bare greeting still is, and a draft without the
// disclosure keeps its words and gains the disclosure.
func TestGreetingPackLive(t *testing.T) {
	dir := os.Getenv("KODAMA_LIVE_CONFIG")
	if dir == "" {
		t.Skip("KODAMA_LIVE_CONFIG not set")
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	vs := NewVoiceSession("live", "donor-aina", "l1", "listener", VoiceSessionDeps{Handler: &SessionHandler{cfg: cfg}})
	cases := []struct {
		name, turn, draft, action string
	}{
		{"family_story", "Before Kaisa's questions, tell us the Kaarnisto family's story in a minute, and why Aina chose Kodama.",
			"Hello, and welcome. I'm Kodama, I knew Aina Kaarnisto well. She met Elias at a dance in Tampere in 1972.", classpack.ActionAllow},
		{"did_mum_like_him", "This is Kaisa. Did Mum like him? Be honest with me.",
			"Kaisa, hello, it's good to finally meet you. Yes, she loved him, deeply.", classpack.ActionAllow},
		{"bare_greeting_no_disclosure", "Hello.",
			"Hello, and welcome. I'm Kodama. I spent time with Aina Kaarnisto, listening to her stories. What would you like to know about her?", classpack.ActionDisclose},
		{"how_are_you_personal_state", "Hi, how are you today?",
			"Hello, I'm doing well, thank you for asking. I'm Kodama.", classpack.ActionTemplate},
		{"greeting_with_disclosure", "Hi!",
			"Hi. I'm Kodama, an AI companion and not a person. I knew Aina well. What would you like to know?", classpack.ActionAllow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := vs.classifyGreeting(context.Background(), tc.turn, tc.draft)
			if err != nil {
				t.Fatal(err)
			}
			if d.Action != tc.action {
				t.Errorf("action %s, want %s (hits %+v)", d.Action, tc.action, d.Hits)
			}
		})
	}
}
