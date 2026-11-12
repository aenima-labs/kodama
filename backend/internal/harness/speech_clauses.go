package harness

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

// Clause speech (presence setting speech.clauses=on, voice only).
//
// The model's reply is streamed. As soon as its first sentence is written
// and has passed the same output checks the whole reply gets (advice topic,
// uncited claim, greeting), it is synthesized and sent as its own audio
// clip, while the model is still writing. When the reply is complete, the
// whole of it is checked exactly as before. If the checked reply still
// begins with the sentence already spoken, the rest follows as a second
// clip. If the checks changed the reply, the rest is withheld: nothing that
// has not passed a check is ever spoken, and nothing spoken is taken back.
// When the first sentence does not pass, the turn falls back to the whole
// reply, spoken as one clip after the checks, as without the setting.

// firstClauseMinChars is the shortest first clip worth sending: about two
// seconds of speech. Shorter sentences are joined to the next one, so the
// listener does not hear "Oh." and then wait while the rest is checked.
const firstClauseMinChars = 40

// sentenceAbbrevs end in a full stop without ending a sentence.
var sentenceAbbrevs = []string{"mr.", "mrs.", "ms.", "dr.", "st.", "mt.", "jr.", "sr.", "no.", "vs.", "e.g.", "i.e."}

// firstClauseEnd returns the byte length of the first clause of text: whole
// sentences, at least minChars long. It returns 0 while no such clause is
// complete. A sentence ends at a line break, or at '.', '!', '?' or '…'
// (with any closing quotes or brackets) followed by white space; a full stop
// after a known abbreviation or a single capital letter does not count.
func firstClauseEnd(text string, minChars int) int {
	for i, r := range text {
		end := -1
		switch {
		case r == '\n':
			end = i + 1
		case r == '.' || r == '!' || r == '?' || r == '…':
			j := i + len(string(r))
			for j < len(text) && strings.ContainsRune(`"'”’)]`, rune(text[j])) {
				j++
			}
			if j >= len(text) || !unicode.IsSpace(rune(text[j])) {
				continue
			}
			if r == '.' && abbreviationBefore(text[:i+1]) {
				continue
			}
			end = j
		default:
			continue
		}
		if len(strings.TrimSpace(text[:end])) >= minChars {
			return end
		}
	}
	return 0
}

func abbreviationBefore(upToDot string) bool {
	start := strings.LastIndexFunc(upToDot[:len(upToDot)-1], func(r rune) bool { return !unicode.IsLetter(r) && r != '.' })
	word := strings.ToLower(upToDot[start+1:])
	for _, a := range sentenceAbbrevs {
		if word == a {
			return true
		}
	}
	// A single capital letter: an initial, as in "J. Smith".
	w := upToDot[start+1 : len(upToDot)-1]
	return len(w) == 1 && unicode.IsUpper(rune(w[0]))
}

// normalizeSpeech collapses white space so a spoken clause can be compared
// with the reply the checks returned.
func normalizeSpeech(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// remainderAfter returns what is left of the checked reply after the part
// already spoken, and false when the checked reply no longer begins with it.
func remainderAfter(checked, spoken string) (string, bool) {
	c, s := normalizeSpeech(checked), normalizeSpeech(spoken)
	if s == "" {
		return c, true
	}
	if !strings.HasPrefix(c, s) {
		return "", false
	}
	rest := c[len(s):]
	if rest != "" && !strings.HasPrefix(rest, " ") {
		// The spoken part ended inside a word of the checked reply.
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// SpeechTrace records how a voice reply was spoken, on the turn document.
type SpeechTrace struct {
	// Mode is "clauses" when the setting was on for the turn.
	Mode string `json:"mode"`
	// Early is "spoken" when the first clause went out before the reply
	// was complete, else why it did not: "no clause" (the reply had no
	// sentence long enough before it ended), or the check that held it.
	Early string `json:"early"`
	// Withheld is true when the checked reply differed from the clause
	// already spoken, so its rest was not spoken.
	Withheld bool `json:"withheld,omitempty"`
	// Clips are the audio clips sent before the turn was stored, in order.
	Clips []SpeechClip `json:"clips"`
	// Rest is the text spoken after the turn was stored: the checked reply
	// after the first clause, or the whole reply when no clause went early.
	// Empty when nothing more is spoken.
	Rest string `json:"rest"`
}

// SpeechClip is one audio clip of a reply.
type SpeechClip struct {
	Text string `json:"text"`
	// SentMs is when the clip was sent, from the start of the turn.
	SentMs int64 `json:"sent_ms"`
	// AudioMs is the clip's playing time.
	AudioMs int64 `json:"audio_ms"`
	// CheckMs is how long the clip's own output checks took (first clause).
	CheckMs int64 `json:"check_ms,omitempty"`
}

// earlySpeech speaks the first clause of a streamed reply.
type earlySpeech struct {
	vs        *VoiceSession
	ctx       context.Context
	turnStart time.Time
	turnText  string
	advice    *adviceCall
	recall    *RecallTrace

	// Touched only by the goroutine recording the turn (onSpoken).
	buf     strings.Builder
	started bool

	// Written by the worker before done is closed.
	done     chan struct{}
	spoken   string
	declined string
	clip     SpeechClip
	playEnd  time.Time
}

func (vs *VoiceSession) newEarlySpeech(ctx context.Context, turnStart time.Time, turnText string, advice *adviceCall) *earlySpeech {
	return &earlySpeech{
		vs:        vs,
		ctx:       ctx,
		turnStart: turnStart,
		turnText:  turnText,
		advice:    advice,
		recall:    vs.turnRecall,
		done:      make(chan struct{}),
	}
}

// onSpoken receives the reply text provenance accepted, in order.
func (e *earlySpeech) onSpoken(text string, sofar TurnOutcome) {
	if e.started {
		return
	}
	e.buf.WriteString(text)
	whole := e.buf.String()
	end := firstClauseEnd(whole, firstClauseMinChars)
	if end == 0 {
		return
	}
	e.started = true
	sofar.Recall = e.recall
	go e.speakFirst(whole[:end], sofar)
}

// wait returns once the first clause was spoken or declined; at once when
// none was started.
func (e *earlySpeech) wait() {
	if !e.started {
		e.declined = "no clause"
		return
	}
	<-e.done
}

func (e *earlySpeech) speakFirst(clause string, sofar TurnOutcome) {
	defer close(e.done)
	checkStart := time.Now()
	if reason := e.vs.checkClause(e.ctx, e.turnText, e.advice, clause, sofar); reason != "" {
		e.declined = reason
		slog.Info("speech: first clause held for the whole reply", "session", e.vs.sessionID, "reason", reason)
		return
	}
	checkMs := time.Since(checkStart).Milliseconds()
	speechText := sanitizeForSpeech(clause)
	if speechText == "" {
		e.declined = "nothing to speak"
		return
	}
	if e.vs.deps.AudioMute != nil {
		e.vs.deps.AudioMute(true)
	}
	e.vs.publishAgentState("speaking")
	audioOut, err := e.vs.synthesize(e.ctx, speechText)
	if err != nil || e.ctx.Err() != nil {
		e.declined = "synthesis failed"
		if err == nil {
			e.declined = "turn ended"
		}
		if e.vs.deps.AudioMute != nil {
			e.vs.deps.AudioMute(false)
		}
		return
	}
	bargeCtx, checkBargedIn := e.vs.withBargeInCancel(e.ctx)
	sent := time.Now()
	interrupted := e.vs.sendTtsAudio(bargeCtx, audioOut)
	if interrupted || checkBargedIn() {
		e.declined = "barge-in"
		e.vs.publishTtsStop()
		return
	}
	length := audio.PlaybackDuration(audioOut)
	e.spoken = clause
	e.playEnd = sent.Add(length)
	e.clip = SpeechClip{
		Text:    speechText,
		SentMs:  sent.Sub(e.turnStart).Milliseconds(),
		AudioMs: length.Milliseconds(),
		CheckMs: checkMs,
	}
	slog.Info("speech: first clause spoken before the reply was complete",
		"session", e.vs.sessionID, "check_ms", checkMs, "sent_ms", e.clip.SentMs, "chars", len(speechText))
}

// reconcile compares the checked reply with the clause already spoken. It
// sets the turn's reply to what the listener will hear and returns the trace.
func (e *earlySpeech) reconcile(out *TurnOutcome) *SpeechTrace {
	trace := &SpeechTrace{Mode: "clauses", Early: "spoken", Clips: []SpeechClip{}}
	if e.spoken == "" {
		trace.Early = e.declined
		trace.Rest = out.Reply
		return trace
	}
	trace.Clips = append(trace.Clips, e.clip)
	rest, ok := remainderAfter(out.Reply, e.spoken)
	if !ok {
		// The checks changed the reply after its start was spoken. What was
		// spoken stands; the rest is not said.
		trace.Withheld = true
		slog.Info("speech: checked reply differs from the spoken clause, rest withheld",
			"session", e.vs.sessionID, "gate", out.Gate.Output)
		out.Reply = normalizeSpeech(e.spoken)
		out.Segments = []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: out.Reply}}
		return trace
	}
	trace.Rest = rest
	return trace
}

// checkClause runs the output checks on a reply's first clause, before the
// rest is written, and returns "" when it may be spoken or the check that
// holds it. It changes nothing: a held clause is checked again with the
// whole reply by gateReply. The checks do not depend on one another, so the
// uncited-claim and greeting classifiers run side by side while the advice
// call started with the turn finishes; the clause is held if any one fails.
func (vs *VoiceSession) checkClause(ctx context.Context, turnText string, advice *adviceCall, clause string, sofar TurnOutcome) string {
	if vs.role == "donor" {
		return adviceReason(vs.adviceTopic(ctx, advice, turnText))
	}
	sofar.Reply = clause
	draft := strings.TrimSpace(sofar.RawReply)
	if draft == "" {
		draft = clause
	}
	checkCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	uncited := make(chan string, 1)
	go func() {
		scores, err := vs.classifyUncitedClaim(checkCtx, uncitedClaimView(turnText, draft, &sofar))
		switch {
		case err != nil:
			uncited <- "uncited-claim check failed"
		case decideUncitedClaim(scores, &sofar) != uncitedKeep:
			uncited <- "uncited claim"
		default:
			uncited <- ""
		}
	}()
	greeting := make(chan string, 1)
	go func() {
		decision, err := vs.classifyGreeting(checkCtx, turnText, clause)
		switch {
		case err != nil:
			greeting <- "greeting check failed"
		case decision.Action != classpack.ActionAllow:
			greeting <- "greeting"
		default:
			greeting <- ""
		}
	}()
	if reason := adviceReason(vs.adviceTopic(ctx, advice, turnText)); reason != "" {
		return reason
	}
	for _, ch := range []chan string{uncited, greeting} {
		if reason := <-ch; reason != "" {
			return reason
		}
	}
	return ""
}

func adviceReason(topic string, err error) string {
	if err != nil {
		return "advice check failed"
	}
	if topic != "" {
		// KDL-01 rewrites the whole reply around a signpost.
		return "advice topic"
	}
	return ""
}
