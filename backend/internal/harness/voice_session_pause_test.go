package harness

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

func TestVoiceSession_SetPaused(t *testing.T) {
	var muted []bool
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		AudioMute: func(m bool) { muted = append(muted, m) },
	})
	if vs.IsPaused() {
		t.Fatal("expected not paused at start")
	}

	vs.SetPaused(true)
	if !vs.IsPaused() {
		t.Fatal("expected paused")
	}
	vs.SetPaused(true) // idempotent — must not mute twice
	vs.SetPaused(false)
	if vs.IsPaused() {
		t.Fatal("expected resumed")
	}

	if len(muted) != 2 || !muted[0] || muted[1] {
		t.Fatalf("AudioMute calls = %v, want [true false]", muted)
	}
}

func TestVoiceSession_IsPausedNil(t *testing.T) {
	var vs *VoiceSession
	if vs.IsPaused() {
		t.Fatal("nil session must not report paused")
	}
	vs.SetPaused(true) // must not panic
}

func TestShortAgentError(t *testing.T) {
	if got := shortAgentError("TTS synthesis failed", nil); got != "TTS synthesis failed" {
		t.Fatalf("nil err = %q", got)
	}
	err := fmt.Errorf("elevenlabs tts HTTP 401: quota_exceeded\nmore")
	got := shortAgentError("TTS synthesis failed", err)
	if !strings.Contains(got, "TTS synthesis failed") || !strings.Contains(got, "quota_exceeded") {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("should strip newline: %q", got)
	}
}

func TestVoiceSession_ShouldIdleNudge(t *testing.T) {
	ctx := context.Background()
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{})
	if !vs.shouldIdleNudge(ctx) {
		t.Fatal("donor with no focus should idle-nudge")
	}

	vs.clientFocus.Active = true
	if vs.shouldIdleNudge(ctx) {
		t.Fatal("focused form must not idle-nudge")
	}
	vs.clientFocus.Active = false

	vs.SetTextMode(true)
	if vs.shouldIdleNudge(ctx) {
		t.Fatal("text mode must not idle-nudge")
	}
	vs.SetTextMode(false)

	vs.SetPaused(true)
	if vs.shouldIdleNudge(ctx) {
		t.Fatal("paused must not idle-nudge")
	}
	vs.SetPaused(false)

	listener := NewVoiceSession("s1", "p1", "l1", "listener", VoiceSessionDeps{})
	if listener.shouldIdleNudge(ctx) {
		t.Fatal("listener must not idle-nudge")
	}

	eng := newMemEngine(instrumentFormTestDefinition())
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	formVS := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		Handler: &SessionHandler{onboarding: eng},
	})
	if formVS.shouldIdleNudge(ctx) {
		t.Fatal("L1 instrument frontier must not idle-nudge even without focus")
	}
}

func TestVoiceSession_ShouldSpeakFirst(t *testing.T) {
	ctx := context.Background()
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{})
	if !vs.shouldSpeakFirst(ctx) {
		t.Fatal("default should speak first")
	}
	vs.SetQuiet(true)
	if vs.shouldSpeakFirst(ctx) {
		t.Fatal("quiet start must skip speak-first")
	}
	vs.SetQuiet(false)
	vs.SetTextMode(true)
	if vs.shouldSpeakFirst(ctx) {
		t.Fatal("text mode must skip speak-first")
	}
}

func TestVoiceSession_InstrumentFormDoesNotSpeakFirst(t *testing.T) {
	ctx := context.Background()
	eng := newMemEngine(instrumentFormTestDefinition())
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		Handler: &SessionHandler{onboarding: eng},
	})
	if vs.shouldSpeakFirst(ctx) {
		t.Fatal("instrument-form session must not speak first")
	}
	if vs.shouldIdleNudge(ctx) {
		t.Fatal("instrument-form session must not idle-nudge")
	}
	if !vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("instrument-form session must hold silence unless addressed")
	}
}

func TestVoiceSession_QuestionnaireSayNodeDoesNotIdleNudge(t *testing.T) {
	ctx := context.Background()
	eng := newMemEngine(&onboarding.Definition{
		Version:    1,
		SectionIDs: []string{"questionnaire"},
		Sections: map[string]*onboarding.SectionGraph{
			"questionnaire": {
				ID:    "questionnaire",
				Entry: "l1_session_1_intro",
				Nodes: []onboarding.Node{
					{ID: "l1_session_1_intro", Type: "say", Skippable: true, Goal: "Introduce the form."},
				},
			},
		},
	})
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		Handler: &SessionHandler{onboarding: eng},
	})
	if vs.shouldIdleNudge(ctx) {
		t.Fatal("questionnaire say-node must not idle-nudge")
	}
	if vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("say-node without the form focused may still answer the donor")
	}
	if !vs.shouldSpeakFirst(ctx) {
		t.Fatal("questionnaire intro may still be spoken once at session start")
	}
}

func TestVoiceSession_SilenceHoldFollowsFormFocus(t *testing.T) {
	ctx := context.Background()
	eng := newMemEngine(instrumentFormTestDefinition())
	if err := eng.Start(ctx, "p1", "s1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	vs := NewVoiceSession("s1", "p1", "l1", "donor", VoiceSessionDeps{
		Handler: &SessionHandler{onboarding: eng},
	})
	if !vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("instrument frontier must hold silence before any focus packet")
	}

	vs.focusKnown = true
	vs.clientFocus = kodamalivekit.ClientFocus{Active: false}
	if vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("a cleared focus must answer even while an instrument form is the frontier")
	}

	vs.clientFocus = kodamalivekit.ClientFocus{Active: true, Kind: kodamalivekit.FocusKindMedia}
	if vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("media review must not hold questionnaire silence")
	}

	vs.clientFocus = kodamalivekit.ClientFocus{Active: true, Kind: kodamalivekit.FocusKindQuestionnaire}
	if !vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("a focused self-portrait form must hold silence")
	}

	vs.focusKnown = false
	vs.clientFocus = kodamalivekit.ClientFocus{}
	vs.startedAt = time.Now().Add(-time.Minute)
	if vs.shouldHoldQuestionnaireSilence(ctx) {
		t.Fatal("an instrument frontier must answer once the focus packet has had time to arrive")
	}
}

func TestDirectQuestion(t *testing.T) {
	if !directQuestion("Hello, should we continue?") {
		t.Fatal("a short question to Kodama must be answered")
	}
	if !directQuestion("Can you explain my next question?") {
		t.Fatal("a request to explain the item must be answered")
	}
	long := "When you start worrying about a problem, do your thoughts keep circling around it, even when you want to think about something else? Consider how often this happens to you, and choose the response that fits best."
	if directQuestion(long) {
		t.Fatal("reading a long instrument item aloud must not force a reply")
	}
	if directQuestion("I agree with that") {
		t.Fatal("an answer to the item is not a question")
	}
}

func TestQuestionnaireClassifierWantsReply(t *testing.T) {
	if questionnaireClassifierWantsReply("") || questionnaireClassifierWantsReply("silent") || questionnaireClassifierWantsReply("unsure") {
		t.Fatal("blank or non-respond classifications must stay silent")
	}
	if !questionnaireClassifierWantsReply("respond") || !questionnaireClassifierWantsReply("Respond, they asked a question") {
		t.Fatal("explicit respond must allow a reply")
	}
}

func TestUncitedReplyIsClear(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		reply string
		want  bool
	}{
		"clear":          {reply: "clear", want: true},
		"clear_capital":  {reply: "Clear", want: true},
		"clear_sentence": {reply: "Clear.", want: false},
		"claim":          {reply: "claim", want: false},
		"empty":          {reply: "", want: false},
		"other":          {reply: "unsure", want: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := uncitedReplyIsClear(tc.reply); got != tc.want {
				t.Fatalf("uncitedReplyIsClear(%q) = %v, want %v", tc.reply, got, tc.want)
			}
		})
	}
}

func TestClaimVerdictLeavesReplyEmpty(t *testing.T) {
	t.Parallel()
	accepted := false
	raw := "His favorite color was blue."
	out := TurnOutcome{
		RawReply: raw,
		Events: []LoopEvent{{
			Type:       "llm.text",
			Text:       raw,
			Accepted:   &accepted,
			DropReason: "uncited_assertion",
		}},
	}
	if uncitedReplyIsClear("claim") {
		ReleaseUncitedNonClaim(&out)
	}
	if out.Reply != "" {
		t.Fatalf("reply = %q, want empty", out.Reply)
	}
	if out.Events[0].DropReason != "uncited_assertion" {
		t.Fatalf("drop_reason = %q", out.Events[0].DropReason)
	}
}

func instrumentFormTestDefinition() *onboarding.Definition {
	return &onboarding.Definition{
		Version:    1,
		SectionIDs: []string{"questionnaire"},
		Sections: map[string]*onboarding.SectionGraph{
			"questionnaire": {
				ID:    "questionnaire",
				Entry: "hexaco_form",
				Nodes: []onboarding.Node{
					{ID: "hexaco_form", Type: "form", Bank: "instrument", Ref: "hexaco-pi-r", Goal: "Administer the HEXACO items.",
						Success: &onboarding.Predicate{Fact: "instrument.hexaco-pi-r.complete", Op: "is_set"}},
				},
			},
		},
		Facts: map[string]onboarding.Fact{
			"instrument.hexaco-pi-r.complete": {Key: "instrument.hexaco-pi-r.complete", Type: "bool"},
		},
		Instruments: map[string]*onboarding.Instrument{
			"hexaco-pi-r": {
				ID:    "hexaco-pi-r",
				Scale: &onboarding.Scale{Min: 1, Max: 5, Labels: []string{"strongly disagree", "strongly agree"}},
				Items: []onboarding.InstrumentItem{{ID: 1, Text: "I wouldn't flatter someone important just to get ahead."}},
			},
		},
	}
}
