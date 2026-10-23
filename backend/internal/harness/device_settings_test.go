package harness

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/model"
)

func TestParseSettingsCommand(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want settingsCommand
	}{
		{"blank", "", settingsCommand{Action: settingsActionNone}},
		{"prose", "sure, hold on", settingsCommand{Action: settingsActionNone}},
		{"none", `{"action":"none"}`, settingsCommand{Action: settingsActionNone}},
		{"fenced", "```json\n{\"action\":\"none\"}\n```", settingsCommand{Action: settingsActionNone}},
		{
			"set hold",
			`{"action":"set","setting":"listen_mode","value":"hold"}`,
			settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "hold"},
		},
		{
			"alias toggle",
			`{"action":"set","setting":"listen_mode","value":"toggle"}`,
			settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"},
		},
		{
			"label",
			`{"action":"set","setting":"listen_mode","value":"Tap"}`,
			settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"},
		},
		{
			"query",
			`{"action":"query","setting":"listen_mode"}`,
			settingsCommand{Action: settingsActionQuery, Setting: "listen_mode"},
		},
		{
			"missing value",
			`{"action":"set","setting":"listen_mode","value":""}`,
			settingsCommand{Action: settingsActionSet, Setting: "listen_mode"},
		},
		{"unknown setting", `{"action":"set","setting":"temperature","value":"0"}`, settingsCommand{Action: settingsActionNone}},
		{"unknown value", `{"action":"set","setting":"listen_mode","value":"whisper"}`, settingsCommand{Action: settingsActionNone}},
		{"bad json", `{`, settingsCommand{Action: settingsActionNone}},
		{"line tap", "set tap", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}},
		{"line first wins", "set tap\nnot hold", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}},
		{"line extra words", "set tap instead of hold", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}},
		{"line alias", "set toggle", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}},
		{"line push to talk", "set push to talk", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "hold"}},
		{"line colon", "set: tap", settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}},
		{"line query", "query", settingsCommand{Action: settingsActionQuery, Setting: "listen_mode"}},
		{"line missing", "set", settingsCommand{Action: settingsActionSet, Setting: "listen_mode"}},
		{"line none", "none", settingsCommand{Action: settingsActionNone}},
		{"line speech", "I can't change microphone settings from here.", settingsCommand{Action: settingsActionNone}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseSettingsCommand(tc.raw)
			if got != tc.want {
				t.Fatalf("parseSettingsCommand(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestResolveListenCommand(t *testing.T) {
	got, ok := resolveListenCommand("Can you change microphone listening setting to tap instead of hold?")
	if !ok || got.Action != settingsActionSet || got.Value != "tap" {
		t.Fatalf("reported sentence = %+v ok=%v", got, ok)
	}
	got, ok = resolveListenCommand("switch listening to hold")
	if !ok || got.Value != "hold" {
		t.Fatalf("switch = %+v ok=%v", got, ok)
	}
	got, ok = resolveListenCommand("switch from hold to tap")
	if !ok || got.Value != "tap" {
		t.Fatalf("from-to = %+v ok=%v", got, ok)
	}
	got, ok = resolveListenCommand("what is listening set to?")
	if !ok || got.Action != settingsActionQuery {
		t.Fatalf("query = %+v ok=%v", got, ok)
	}
	if _, ok := resolveListenCommand("I used to hold the microphone"); ok {
		t.Fatal("passing mention must stay unresolved")
	}
	if _, ok := resolveListenCommand("change listening to whisper"); ok {
		t.Fatal("unknown mode must stay unresolved")
	}
	long := "change listening to tap " + strings.Repeat("and then I told them about the railway ", 8)
	if _, ok := resolveListenCommand(long); ok {
		t.Fatal("long turn must stay unresolved")
	}
}

func TestSettingsMentionsTrigger(t *testing.T) {
	if !settingsMentionsTrigger("switch listening to hold") {
		t.Fatal("expected a trigger")
	}
	if !settingsMentionsTrigger("I used to hold the dog") {
		t.Fatal("hold in passing still matches; the classifier decides")
	}
	if settingsMentionsTrigger("tell me about the railway") {
		t.Fatal("ordinary speech must not match")
	}
}

func TestSettingsOutcome(t *testing.T) {
	set := settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "hold"}
	sentence, apply := settingsOutcome(set, "auto")
	if sentence != "Listening is now Hold." || !apply {
		t.Fatalf("set = %q apply=%v", sentence, apply)
	}
	sentence, apply = settingsOutcome(set, "hold")
	if sentence != "Listening is already Hold." || apply {
		t.Fatalf("already = %q apply=%v", sentence, apply)
	}
	sentence, apply = settingsOutcome(settingsCommand{Action: settingsActionQuery, Setting: "listen_mode"}, "tap")
	if sentence != "Listening is Tap." || apply {
		t.Fatalf("query = %q apply=%v", sentence, apply)
	}
	sentence, apply = settingsOutcome(settingsCommand{Action: settingsActionSet, Setting: "listen_mode"}, "auto")
	if sentence != "Listening can be Auto, Hold, or Tap." || apply {
		t.Fatalf("missing = %q apply=%v", sentence, apply)
	}
	sentence, apply = settingsOutcome(settingsCommand{Action: settingsActionNone}, "auto")
	if sentence != "" || apply {
		t.Fatalf("none = %q apply=%v", sentence, apply)
	}
}

func TestSettingsClassifierPromptIncludesCurrent(t *testing.T) {
	prompt, err := settingsClassifierPrompt("hold")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "Current value: hold.") {
		t.Fatalf("prompt missing current value: %s", prompt)
	}
	if !strings.Contains(prompt, "listen_mode") || !strings.Contains(prompt, "Transcript: ") {
		t.Fatalf("prompt missing catalog or transcript marker: %s", prompt)
	}
	if !strings.Contains(prompt, "set tap") || strings.Contains(prompt, `"action"`) {
		t.Fatalf("prompt should ask for one line, not JSON: %s", prompt)
	}
}

type fakeTTS struct {
	texts []string
}

func (f *fakeTTS) Synthesize(_ context.Context, text string) ([]byte, error) {
	f.texts = append(f.texts, text)
	return []byte("RIFF"), nil
}

var _ model.BatchTtsClient = (*fakeTTS)(nil)

func TestApplySettingsCommandSpeaksAndRemembers(t *testing.T) {
	tts := &fakeTTS{}
	vs := NewVoiceSession("s1", "p1", "", "donor", VoiceSessionDeps{TTS: tts})
	ctx := context.Background()

	if err := vs.applySettingsCommand(ctx, settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "hold"}); err != nil {
		t.Fatal(err)
	}
	if vs.listenDevice != "hold" {
		t.Fatalf("device = %q, want hold", vs.listenDevice)
	}
	if err := vs.applySettingsCommand(ctx, settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "hold"}); err != nil {
		t.Fatal(err)
	}
	if err := vs.applySettingsCommand(ctx, settingsCommand{Action: settingsActionQuery, Setting: "listen_mode"}); err != nil {
		t.Fatal(err)
	}
	if err := vs.applySettingsCommand(ctx, settingsCommand{Action: settingsActionSet, Setting: "listen_mode", Value: "tap"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Listening is now Hold.",
		"Listening is already Hold.",
		"Listening is Hold.",
		"Listening is now Tap.",
	}
	if len(tts.texts) != len(want) {
		t.Fatalf("tts = %v, want %v", tts.texts, want)
	}
	for i := range want {
		if tts.texts[i] != want[i] {
			t.Fatalf("tts[%d] = %q, want %q", i, tts.texts[i], want[i])
		}
	}
	if vs.listenDevice != "tap" {
		t.Fatalf("device = %q, want tap", vs.listenDevice)
	}
}

func TestSettingsClassifierErrorDoesNotReply(t *testing.T) {
	fake := &recordingClassifier{err: errors.New("temperature rejected")}
	tts := &fakeTTS{}
	vs := NewVoiceSession("s1", "p1", "", "donor", VoiceSessionDeps{Classifier: fake, TTS: tts})
	vs.pendingText = "I used to hold the microphone"
	vs.pendingSince = time.Now().Add(-time.Minute)
	if vs.pendingSettingsAllowsReply(context.Background(), vs.pendingText) {
		t.Fatal("settings error continued into a reply")
	}
	if len(tts.texts) != 0 {
		t.Fatalf("spoke %v", tts.texts)
	}
	if vs.pendingText != "" || !vs.pendingSince.IsZero() {
		t.Fatalf("pending stayed open: %q %v", vs.pendingText, vs.pendingSince)
	}
	if vs.listenDevice != "auto" {
		t.Fatalf("device = %q", vs.listenDevice)
	}
}

func TestSettingsClassifierDeclineStillAllowsReply(t *testing.T) {
	fake := &recordingClassifier{reply: "none"}
	vs := NewVoiceSession("s1", "p1", "", "donor", VoiceSessionDeps{Classifier: fake})
	vs.pendingText = "I used to hold the microphone"
	vs.pendingSince = time.Now()
	if !vs.pendingSettingsAllowsReply(context.Background(), vs.pendingText) {
		t.Fatal("a declined command must stay conversation")
	}
	if vs.pendingText == "" {
		t.Fatal("pending turn was cleared")
	}
}

func TestMaybeHandleDeviceSettingsSkipsListener(t *testing.T) {
	vs := NewVoiceSession("s1", "p1", "l1", "listener", VoiceSessionDeps{})
	got, err := vs.maybeHandleDeviceSettings(context.Background(), "switch listening to hold")
	if err != nil {
		t.Fatal(err)
	}
	if got != settingsIgnored {
		t.Fatalf("listener result = %v, want ignored", got)
	}
}
