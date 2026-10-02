package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// settingsAction is the classifier's decision for one transcript.
type settingsAction string

const (
	settingsActionNone  settingsAction = "none"
	settingsActionSet   settingsAction = "set"
	settingsActionQuery settingsAction = "query"
)

// settingsCommand is a parsed device-settings instruction. Action none means
// the speech is conversation (or the reply could not be trusted).
type settingsCommand struct {
	Action  settingsAction
	Setting string
	Value   string
}

func (c settingsCommand) isCommand() bool {
	return c.Action == settingsActionSet || c.Action == settingsActionQuery
}

// deviceValue is one allowed value of a device setting.
type deviceValue struct {
	ID      string
	Label   string
	Aliases []string
}

// deviceSetting is one client-owned setting the voice classifier may read
// or change. Profile model settings are not in this list.
type deviceSetting struct {
	ID          string
	Description string
	Values      []deviceValue
	// Triggers are extra words, beyond values and aliases, that suggest the
	// utterance might be about this setting. A hit only spends a classifier
	// call; it does not itself change anything.
	Triggers []string
}

// deviceSettings is the only catalog the settings classifier may use.
// A later device setting is another entry here.
var deviceSettings = []deviceSetting{
	{
		ID:          "listen_mode",
		Description: "How the microphone starts and ends an utterance: Auto listens continuously, Hold listens while the button is held, Tap listens from one tap until the next.",
		Values: []deviceValue{
			{ID: "auto", Label: "Auto", Aliases: []string{"automatic", "automatically"}},
			{ID: "hold", Label: "Hold", Aliases: []string{"push to talk", "push-to-talk", "ptt"}},
			{ID: "tap", Label: "Tap", Aliases: []string{"toggle"}},
		},
		Triggers: []string{"listen", "listening", "mic", "microphone"},
	},
}

func deviceSettingByID(id string) (deviceSetting, bool) {
	for _, s := range deviceSettings {
		if s.ID == id {
			return s, true
		}
	}
	return deviceSetting{}, false
}

func (s deviceSetting) triggers() []string {
	out := make([]string, 0, len(s.Triggers)+len(s.Values)*2)
	out = append(out, s.Triggers...)
	for _, v := range s.Values {
		out = append(out, v.ID, v.Label)
		out = append(out, v.Aliases...)
	}
	return out
}

func (s deviceSetting) label(id string) string {
	for _, v := range s.Values {
		if v.ID == id {
			return v.Label
		}
	}
	return id
}

// canonicalize maps a spoken or canonical value onto the setting's id.
func (s deviceSetting) canonicalize(value string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return "", false
	}
	for _, val := range s.Values {
		if v == val.ID || v == strings.ToLower(val.Label) {
			return val.ID, true
		}
		for _, alias := range val.Aliases {
			if v == strings.ToLower(alias) {
				return val.ID, true
			}
		}
	}
	return "", false
}

// settingsMentionsTrigger reports whether text contains a catalog trigger.
// Ordinary turns skip the settings classifier.
func settingsMentionsTrigger(text string) bool {
	folded := strings.ToLower(text)
	for _, s := range deviceSettings {
		for _, trig := range s.triggers() {
			if trig != "" && strings.Contains(folded, strings.ToLower(trig)) {
				return true
			}
		}
	}
	return false
}

// settingsClassifierPrompt describes the catalog and the current values.
// runClassifier appends the transcript. The reply is one line (none, query,
// set, or set <value>) so a small model does not have to emit JSON. A JSON
// object is still accepted.
func settingsClassifierPrompt(currentListenMode string) string {
	if currentListenMode == "" {
		currentListenMode = "auto"
	}
	var b strings.Builder
	b.WriteString("You decide whether a speech transcript is only a request to read or change a device setting. ")
	b.WriteString("If it is conversation, or it only mentions a setting word in passing, reply: none\n\n")
	b.WriteString("Settings:\n")
	for _, s := range deviceSettings {
		fmt.Fprintf(&b, "- %s: %s", s.ID, s.Description)
		if s.ID == "listen_mode" {
			fmt.Fprintf(&b, " Current value: %s.", currentListenMode)
		}
		b.WriteString(" Allowed values:")
		for i, v := range s.Values {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, " %s (%s)", v.ID, v.Label)
		}
		b.WriteString(".\n")
	}
	b.WriteString("\nReply with exactly one line and nothing else:\n")
	b.WriteString("none\n")
	b.WriteString("query\n")
	b.WriteString("set\n")
	b.WriteString("set auto\n")
	b.WriteString("set hold\n")
	b.WriteString("set tap\n\n")
	b.WriteString("When the transcript names more than one mode, set the mode they are asking for, not the one they are leaving.\n")
	b.WriteString("If they ask to change listen_mode but do not name Auto, Hold, or Tap, reply: set\n\n")
	b.WriteString("Transcript: ")
	return b.String()
}

// parseSettingsCommand reads one classifier reply. A blank, mixed, or
// unknown reply is action none. A set with an empty value is kept so the
// caller can speak the allowed options without applying anything.
func parseSettingsCommand(raw string) settingsCommand {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "{") {
		return parseSettingsJSON(raw)
	}
	return parseSettingsLine(raw)
}

// parseSettingsJSON reads a reply that contains one JSON object.
func parseSettingsJSON(raw string) settingsCommand {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return settingsCommand{Action: settingsActionNone}
	}
	var msg struct {
		Action  string `json:"action"`
		Setting string `json:"setting"`
		Value   string `json:"value"`
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &msg); err != nil {
		return settingsCommand{Action: settingsActionNone}
	}
	action := settingsAction(strings.ToLower(strings.TrimSpace(msg.Action)))
	setting := strings.ToLower(strings.TrimSpace(msg.Setting))
	spec, ok := deviceSettingByID(setting)
	if !ok {
		return settingsCommand{Action: settingsActionNone}
	}
	switch action {
	case settingsActionQuery:
		return settingsCommand{Action: settingsActionQuery, Setting: spec.ID}
	case settingsActionSet:
		value := strings.TrimSpace(msg.Value)
		if value == "" {
			return settingsCommand{Action: settingsActionSet, Setting: spec.ID}
		}
		canonical, ok := spec.canonicalize(value)
		if !ok {
			return settingsCommand{Action: settingsActionNone}
		}
		return settingsCommand{Action: settingsActionSet, Setting: spec.ID, Value: canonical}
	default:
		return settingsCommand{Action: settingsActionNone}
	}
}

// parseSettingsLine reads a one-line reply: none, query, set, or set <value>.
func parseSettingsLine(raw string) settingsCommand {
	line := raw
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	line = strings.ToLower(strings.Trim(strings.TrimSpace(line), "`\"'.,"))
	line = strings.Join(strings.Fields(strings.ReplaceAll(line, ":", " ")), " ")
	switch {
	case line == "" || line == "none":
		return settingsCommand{Action: settingsActionNone}
	case line == "query":
		return settingsCommand{Action: settingsActionQuery, Setting: "listen_mode"}
	case line == "set":
		return settingsCommand{Action: settingsActionSet, Setting: "listen_mode"}
	case strings.HasPrefix(line, "set "):
		spec, ok := deviceSettingByID("listen_mode")
		if !ok {
			return settingsCommand{Action: settingsActionNone}
		}
		value := strings.TrimSpace(line[len("set "):])
		canonical, ok := spec.canonicalize(value)
		if !ok {
			// "set tap instead of hold" — the mode they want comes first.
			for _, word := range strings.Fields(value) {
				if c, ok2 := spec.canonicalize(word); ok2 {
					canonical, ok = c, true
					break
				}
			}
		}
		if !ok {
			return settingsCommand{Action: settingsActionNone}
		}
		return settingsCommand{Action: settingsActionSet, Setting: spec.ID, Value: canonical}
	default:
		return settingsCommand{Action: settingsActionNone}
	}
}

const listenCommandWordLimit = 40

var listenIntentWords = map[string]struct{}{
	"change": {},
	"switch": {},
	"set":    {},
	"use":    {},
	"make":   {},
	"turn":   {},
}

// resolveListenCommand accepts a short utterance that is only a listen-mode
// request. A passing mention, an unknown mode, or a long turn returns false
// so the classifier can decide.
func resolveListenCommand(text string) (settingsCommand, bool) {
	spec, ok := deviceSettingByID("listen_mode")
	if !ok || !settingsMentionsTrigger(text) {
		return settingsCommand{}, false
	}
	words := listenWords(text)
	if len(words) == 0 || len(words) > listenCommandWordLimit {
		return settingsCommand{}, false
	}
	hits := findListenModes(spec, strings.ToLower(text))
	asks := listenQuestion(words, text)
	intent := listenIntent(words)
	if asks && (!intent || len(hits) == 0) {
		return settingsCommand{Action: settingsActionQuery, Setting: spec.ID}, true
	}
	if !intent {
		return settingsCommand{}, false
	}
	id, ok := targetListenMode(strings.ToLower(text), hits)
	if !ok {
		return settingsCommand{}, false
	}
	return settingsCommand{Action: settingsActionSet, Setting: spec.ID, Value: id}, true
}

func listenWords(text string) []string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

func listenIntent(words []string) bool {
	for _, w := range words {
		if _, ok := listenIntentWords[w]; ok {
			return true
		}
	}
	return false
}

func listenQuestion(words []string, text string) bool {
	if strings.Contains(text, "?") {
		for _, w := range words {
			if w == "what" || w == "which" || w == "is" {
				return true
			}
		}
	}
	if len(words) == 0 {
		return false
	}
	return words[0] == "what" || words[0] == "which"
}

type listenModeHit struct {
	id         string
	start, end int
}

func findListenModes(spec deviceSetting, text string) []listenModeHit {
	type phrase struct {
		text string
		id   string
	}
	var phrases []phrase
	for _, v := range spec.Values {
		phrases = append(phrases, phrase{strings.ToLower(v.ID), v.ID}, phrase{strings.ToLower(v.Label), v.ID})
		for _, alias := range v.Aliases {
			phrases = append(phrases, phrase{strings.ToLower(alias), v.ID})
		}
	}
	var hits []listenModeHit
	for _, p := range phrases {
		if p.text == "" {
			continue
		}
		from := 0
		for {
			i := strings.Index(text[from:], p.text)
			if i < 0 {
				break
			}
			i += from
			end := i + len(p.text)
			if listenPhraseBounded(text, i, end) {
				hits = append(hits, listenModeHit{id: p.id, start: i, end: end})
			}
			from = i + 1
		}
	}
	// Longer phrases win when they start at the same place ("automatically" over "auto").
	for i := 0; i < len(hits); i++ {
		for j := i + 1; j < len(hits); j++ {
			if hits[j].start < hits[i].start || (hits[j].start == hits[i].start && hits[j].end > hits[i].end) {
				hits[i], hits[j] = hits[j], hits[i]
			}
		}
	}
	kept := hits[:0]
	for _, h := range hits {
		overlap := false
		for _, prev := range kept {
			if h.start < prev.end && prev.start < h.end {
				overlap = true
				break
			}
		}
		if !overlap {
			kept = append(kept, h)
		}
	}
	return kept
}

func listenPhraseBounded(text string, start, end int) bool {
	if start > 0 && listenWordByte(text[start-1]) {
		return false
	}
	if end < len(text) && listenWordByte(text[end]) {
		return false
	}
	return true
}

func listenWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// targetListenMode is the mode they are asking for. "tap instead of hold"
// and "from hold to tap" both mean tap. Two named modes without that shape
// are left for the classifier.
func targetListenMode(text string, hits []listenModeHit) (string, bool) {
	if len(hits) == 0 {
		return "", false
	}
	if idx := strings.Index(text, "instead of"); idx >= 0 {
		var id string
		end := -1
		for _, h := range hits {
			if h.end <= idx && h.end > end {
				id, end = h.id, h.end
			}
		}
		if id != "" {
			return id, true
		}
	}
	if from := strings.Index(text, "from "); from >= 0 {
		if rel := strings.Index(text[from:], " to "); rel >= 0 {
			toAt := from + rel
			for _, h := range hits {
				if h.start >= toAt {
					return h.id, true
				}
			}
		}
	}
	if toAt := strings.LastIndex(text, " to "); toAt >= 0 {
		for i := len(hits) - 1; i >= 0; i-- {
			if hits[i].start >= toAt {
				return hits[i].id, true
			}
		}
	}
	if len(hits) == 1 {
		return hits[0].id, true
	}
	return "", false
}

func clipSettingsReply(reply string) string {
	reply = strings.TrimSpace(reply)
	const max = 160
	if len(reply) <= max {
		return reply
	}
	return reply[:max]
}

// settingsOutcome is the spoken confirmation and whether the client should
// apply a new value. current is the session's last device mode.
func settingsOutcome(cmd settingsCommand, current string) (sentence string, apply bool) {
	if !cmd.isCommand() {
		return "", false
	}
	spec, ok := deviceSettingByID(cmd.Setting)
	if !ok || spec.ID != "listen_mode" {
		return "", false
	}
	if current == "" {
		current = "auto"
	}
	switch cmd.Action {
	case settingsActionQuery:
		return fmt.Sprintf("Listening is %s.", spec.label(current)), false
	case settingsActionSet:
		if cmd.Value == "" {
			return "Listening can be Auto, Hold, or Tap.", false
		}
		if cmd.Value == current {
			return fmt.Sprintf("Listening is already %s.", spec.label(cmd.Value)), false
		}
		return fmt.Sprintf("Listening is now %s.", spec.label(cmd.Value)), true
	default:
		return "", false
	}
}

// settingsHandleResult is how maybeHandleDeviceSettings left the utterance.
type settingsHandleResult int

const (
	// settingsIgnored means the utterance is conversation (or this session
	// does not apply device settings).
	settingsIgnored settingsHandleResult = iota
	// settingsApplied means a command was confirmed. The pending turn is
	// cleared and must not be sent to the interviewer.
	settingsApplied
	// settingsSuperseded means the user started speaking again during the
	// classifier. The pending turn stays open.
	settingsSuperseded
)

// maybeHandleDeviceSettings classifies text as a device-settings command.
// Donor sessions only: the listener app does not handle settings.apply yet,
// so those utterances stay conversation. A command is confirmed with a fixed
// sentence and is not persisted.
//
// A clear listen-mode request is applied here. Anything less clear goes to
// the stateless classifier, not the interviewer.
func (vs *VoiceSession) maybeHandleDeviceSettings(ctx context.Context, text string) (settingsHandleResult, error) {
	if vs == nil || vs.role != "donor" || !settingsMentionsTrigger(text) {
		return settingsIgnored, nil
	}
	if cmd, ok := resolveListenCommand(text); ok {
		vs.pendingText = ""
		vs.pendingSince = time.Time{}
		if err := vs.applySettingsCommand(ctx, cmd); err != nil {
			return settingsApplied, err
		}
		return settingsApplied, nil
	}
	vs.publishAgentState("deciding")
	classCtx, checkSuperseded := vs.withSpeechCancel(ctx)
	reply, err := vs.runClassifier(classCtx, settingsClassifierPrompt(vs.listenDevice), text)
	if checkSuperseded() {
		slog.Info("settings check superseded by new speech", "session", vs.sessionID)
		return settingsSuperseded, nil
	}
	if err != nil {
		slog.Warn("settings classifier failed — treating as conversation", "session", vs.sessionID, "err", err)
		return settingsIgnored, nil
	}
	cmd := parseSettingsCommand(reply)
	if !cmd.isCommand() {
		slog.Info("settings classifier declined", "session", vs.sessionID, "reply", clipSettingsReply(reply))
		return settingsIgnored, nil
	}
	vs.pendingText = ""
	vs.pendingSince = time.Time{}
	if err := vs.applySettingsCommand(ctx, cmd); err != nil {
		return settingsApplied, err
	}
	return settingsApplied, nil
}

// applySettingsCommand publishes settings.apply when the value changes and
// speaks the fixed confirmation. It does not call the interviewer.
func (vs *VoiceSession) applySettingsCommand(ctx context.Context, cmd settingsCommand) error {
	sentence, apply := settingsOutcome(cmd, vs.listenDevice)
	if sentence == "" {
		return nil
	}
	if apply {
		vs.publishJSON(map[string]string{
			"type":    "settings.apply",
			"setting": cmd.Setting,
			"value":   cmd.Value,
		})
		vs.listenDevice = cmd.Value
		slog.Info("device setting applied", "session", vs.sessionID, "setting", cmd.Setting, "value", cmd.Value)
	}
	return vs.speakFixed(ctx, sentence)
}

// speakFixed sends one prepared sentence through TTS. No LLM call and no
// persisted donor turn.
func (vs *VoiceSession) speakFixed(ctx context.Context, sentence string) error {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return nil
	}
	vs.publishTranscript("agent", sentence)
	if vs.textMode || vs.tts() == nil {
		return nil
	}
	vs.publishAgentState("speaking")
	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(true)
	}
	ttsCtx, cancelTTS := context.WithTimeout(ctx, piperTimeout)
	audioOut, err := vs.tts().Synthesize(ttsCtx, sentence)
	cancelTTS()
	if err != nil {
		slog.Warn("settings confirmation TTS failed", "session", vs.sessionID, "err", err)
		vs.publishAgentNotice(shortAgentError("TTS synthesis failed", err))
		if vs.deps.AudioMute != nil {
			vs.deps.AudioMute(false)
		}
		return err
	}
	bargeCtx, checkBargedIn := vs.withBargeInCancel(ctx)
	interrupted := vs.sendTtsAudio(bargeCtx, audioOut)
	if interrupted || checkBargedIn() {
		slog.Info("settings confirmation interrupted by barge-in", "session", vs.sessionID)
		vs.publishTtsStop()
		return nil
	}
	vs.unmuteAfterPlayback(audioOut)
	return nil
}
