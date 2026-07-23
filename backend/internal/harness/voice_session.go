package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/genai"

	adkagent "google.golang.org/adk/agent"
	adkrunner "google.golang.org/adk/runner"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/nats-io/nats.go/jetstream"

	lksdk "github.com/livekit/server-sdk-go/v2"
)

const (
	whisperTimeout = 15 * time.Second
	runnerTimeout  = 60 * time.Second
	piperTimeout   = 15 * time.Second

	// ttsChunkSize is the max payload per tts.audio data-channel message.
	// WebRTC SCTP (Pion) and the LiveKit SFU relay both work reliably at ≤15 KB;
	// raw WAV blobs can be 400–700 KB and are silently dropped above this threshold.
	ttsChunkSize = 15 * 1024

	// dataPublishTimeout bounds each PublishDataPacket call. The livekit SDK
	// call has no context/deadline of its own, and on a degraded network path
	// (e.g. a stalled ICE/SCTP connection) it can block indefinitely. Without
	// this guard a stuck publish call wedges the whole turn goroutine, so the
	// deferred "listening" state (and any remaining TTS chunks) never fires and
	// the client is left stuck showing "speaking" forever.
	dataPublishTimeout = 5 * time.Second
)

// VoiceSessionDeps holds the external services for the voice session.
type VoiceSessionDeps struct {
	Room    *lksdk.Room
	AudioCh <-chan []byte        // receives WAV frames from the LiveKit data channel / RTP track
	STT     model.BatchSttClient // speech-to-text (local whisper or cloud), already resolved for this session's model settings
	TTS     model.BatchTtsClient // text-to-speech (local piper or cloud), already resolved for this session's model settings
	Handler *SessionHandler

	// InterviewerRunner/FriendRunner are the adk-go runners already resolved
	// for this session's model settings (see SessionHandler.RunnersForSettings),
	// so the hot turn-processing path never needs to look up/build an LLM.
	InterviewerRunner *adkrunner.Runner
	FriendRunner      *adkrunner.Runner

	JS        jetstream.JetStream
	AudioMute func(bool) // called with true while agent is speaking, false when done
}

// VoiceSession manages one end-to-end voice interaction session.
//
// Audio flow (prototype):
//
//	Flutter mic → LiveKit RTP track → decoded + resampled PCM → VAD → audioCh →
//	Whisper STT → adk-go agent (wiki tools + recall tools) → Piper TTS →
//	LiveKit data channel tts.audio → Flutter speaker
type VoiceSession struct {
	deps       VoiceSessionDeps
	sessionID  string
	presenceID string
	listenerID string
	role       string // "donor" or "listener"
}

// runnerForRole returns the runner resolved for this session's model
// settings that matches role: "donor" → interviewer, anything else → friend.
func (vs *VoiceSession) runnerForRole(role string) *adkrunner.Runner {
	if role == "donor" {
		return vs.deps.InterviewerRunner
	}
	return vs.deps.FriendRunner
}

// NewVoiceSession creates a VoiceSession.
func NewVoiceSession(sessionID, presenceID, listenerID, role string, deps VoiceSessionDeps) *VoiceSession {
	return &VoiceSession{
		deps:       deps,
		sessionID:  sessionID,
		presenceID: presenceID,
		listenerID: listenerID,
		role:       role,
	}
}

// Run blocks until the session ends or ctx is cancelled.
// For listener sessions it also publishes a wiki.maintain.session message on exit.
//
// Speak-first behaviour: when a session connects, the agent immediately
// synthesises an opening greeting (one LLM turn with no user input). This
// uses a synthetic "hello" prompt so the LLM picks up the system instruction
// and produces an appropriate greeting.
//
// Idle-nudge: if the VAD has not emitted any audio for idleNudgeInterval,
// the agent gently prompts the user once (per nudge period, up to maxNudges).
// The nudge is a lightweight LLM call that produces a brief conversational
// prompt. It does NOT apply on the listener side (only donor interviews).
func (vs *VoiceSession) Run(ctx context.Context) error {
	vs.publishAgentState("listening")
	prov := &provenance.State{}

	// Speak first: synthesise an opening greeting before waiting for audio.
	if err := vs.speakFirst(ctx, prov); err != nil {
		slog.Warn("speak-first failed, continuing silently", "err", err)
	}

	const idleNudgeInterval = 45 * time.Second
	const maxNudges = 2
	nudgeCount := 0
	idleTimer := time.NewTimer(idleNudgeInterval)
	defer idleTimer.Stop()

	for {
		select {
		case <-ctx.Done():
			vs.maybePublishMaintainJob(context.Background())
			return nil

		case <-idleTimer.C:
			// Only nudge on the donor (interview) side — on the listener side
			// ambient silence is expected while the listener listens.
			if vs.role == "donor" && nudgeCount < maxNudges {
				nudgeCount++
				slog.Info("idle nudge", "session", vs.sessionID, "nudge", nudgeCount)
				if err := vs.sendIdleNudge(ctx, prov); err != nil {
					slog.Warn("idle nudge failed", "err", err)
				}
			}
			idleTimer.Reset(idleNudgeInterval)

		case audioFrame, ok := <-vs.deps.AudioCh:
			if !ok {
				vs.maybePublishMaintainJob(context.Background())
				return nil
			}
			// Reset idle timer on any user audio.
			if !idleTimer.Stop() {
				select {
				case <-idleTimer.C:
				default:
				}
			}
			idleTimer.Reset(idleNudgeInterval)
			nudgeCount = 0

			if err := vs.processTurn(ctx, audioFrame, prov); err != nil {
				slog.Error("turn processing error", "session", vs.sessionID, "err", err)
			}
		}
	}
}

// speakFirst synthesises an opening greeting before any user input.
// It runs a short LLM turn with a system-level prompt injection so the
// model produces an appropriate greeting based on the role.
func (vs *VoiceSession) speakFirst(ctx context.Context, prov *provenance.State) error {
	opening := "session_start"
	return vs.runSyntheticTurn(ctx, prov, opening, "Greet the person warmly and briefly — one or two sentences — and open the conversation naturally. Do not wait; just begin.")
}

// sendIdleNudge sends a gentle conversational prompt after a period of silence.
func (vs *VoiceSession) sendIdleNudge(ctx context.Context, prov *provenance.State) error {
	return vs.runSyntheticTurn(ctx, prov, "idle_nudge", "The conversation has been quiet for a moment. Offer a gentle, open-ended prompt to keep the conversation going — one sentence only. Do not be pushy.")
}

// runSyntheticTurn runs a turn with a synthetic user message (no real audio).
// Used for speak-first greetings and idle nudges.
func (vs *VoiceSession) runSyntheticTurn(ctx context.Context, prov *provenance.State, label, syntheticInput string) error {
	prov.Reset()
	defer vs.publishAgentState("listening")
	vs.publishAgentState("thinking")

	sc := vs.deps.Handler.BuildSessionContext(vs.presenceID, vs.listenerID)
	runCtx, cancelRun := context.WithTimeout(ctx, runnerTimeout)
	agentCtx := tools.WithSessionContext(runCtx, sc)
	userContent := genai.NewContentFromText(syntheticInput, genai.RoleUser)

	var replyBuf bytes.Buffer
	for event, err := range vs.runnerForRole(vs.role).Run(agentCtx,
		"recipient", vs.sessionID+"-"+label,
		userContent, adkagent.RunConfig{},
	) {
		if err != nil {
			continue
		}
		if event == nil || event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part != nil && part.Text != "" {
				replyBuf.WriteString(part.Text)
			}
		}
	}
	cancelRun()

	replyText := replyBuf.String()
	if replyText == "" {
		return nil
	}

	speechText := sanitizeForSpeech(replyText)
	if speechText == "" {
		return nil
	}
	vs.publishTranscript("agent", replyText)

	vs.publishAgentState("speaking")
	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(true)
	}

	ttsCtx, cancelTTS := context.WithTimeout(ctx, piperTimeout)
	audioOut, err := vs.deps.TTS.Synthesize(ttsCtx, speechText)
	cancelTTS()
	if err != nil {
		slog.Warn("synthetic turn TTS failed", "label", label, "err", err)
		if vs.deps.AudioMute != nil {
			vs.deps.AudioMute(false)
		}
		return err
	}

	vs.sendTtsAudio(audioOut)
	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(false)
	}
	slog.Info("synthetic turn complete", "session", vs.sessionID, "label", label)
	return nil
}

// processTurn runs one complete utterance through STT → (addressing gate) → agent → TTS.
// It always publishes "listening" on exit, even on error, so the client never stays stuck.
//
// Addressed-vs-ambient detection (listener role only):
// After transcription, a fast LLM classifier decides whether the utterance is:
//   - "respond": the user is directly addressing Kodama or asking a question.
//   - "silent": ambient conversation or unrelated speech; Kodama stays quiet.
//
// The gate uses a very short system prompt and a single-word expected response to
// keep latency under ~200 ms. If the gate is ambiguous, we default to responding.
// On the donor side this gate is skipped (every utterance is addressed to the interviewer).
func (vs *VoiceSession) processTurn(ctx context.Context, audioFrame []byte, prov *provenance.State) error {
	prov.Reset()
	turnStart := time.Now()
	// Always return to listening state when the turn finishes, even on error.
	defer vs.publishAgentState("listening")
	vs.publishAgentState("thinking")

	// 1. STT — 15 s timeout
	sttStart := time.Now()
	sttCtx, cancelSTT := context.WithTimeout(ctx, whisperTimeout)
	text, err := vs.deps.STT.Transcribe(sttCtx, audioFrame, "audio.wav")
	cancelSTT()
	sttMs := time.Since(sttStart).Milliseconds()
	if err != nil {
		vs.publishAgentError(fmt.Sprintf("Transcription failed: %s", err))
		return fmt.Errorf("transcription: %w", err)
	}
	text = cleanText(text)
	if text == "" {
		return nil
	}
	slog.Info("transcribed", "session", vs.sessionID, "text", text, "stt_ms", sttMs)
	vs.publishTranscript("user", text)

	// 1b. Addressed-vs-ambient gate (listener role only).
	// The donor is always addressed to the interviewer — skip the gate.
	if vs.role != "donor" {
		vs.publishAgentState("deciding")
		if !vs.isAddressed(ctx, text) {
			slog.Info("ambient speech detected — staying silent",
				"session", vs.sessionID, "text", text[:min(len(text), 60)])
			vs.publishAgentState("heard_but_silent")
			return nil
		}
	}

	// 2. Log the human's utterance (embedding=NULL, queued asynchronously).
	// Donor sessions are labeled role="donor"/mode="donation" so the maintainer
	// writes an accurate raw transcript and the listener-recall tools don't
	// mistake donor interview turns for listener turns.
	humanRole, mode := turnRoleAndMode(vs.role)
	vs.saveAndPublishEmbed(ctx, data.Turn{
		SessionID:   vs.sessionID,
		PresenceID:  vs.presenceID,
		ListenerID:  vs.listenerID,
		Mode:        mode,
		Role:        humanRole,
		ContentText: text,
	})

	// 3. Inject session context so tools can access presence/listener/embedder
	sc := vs.deps.Handler.BuildSessionContext(vs.presenceID, vs.listenerID)

	// 4. Agent — 60 s timeout; pick runner based on role
	llmStart := time.Now()
	runCtx, cancelRun := context.WithTimeout(ctx, runnerTimeout)
	agentCtx := tools.WithSessionContext(runCtx, sc)
	userContent := genai.NewContentFromText(text, genai.RoleUser)
	// Provenance enforcement only applies to the listener/friend role, which has
	// wiki + cite tools. The donor/interviewer role has no tools and must speak freely.
	enforceProvenance := vs.role != "donor"
	var replyBuf bytes.Buffer
	var llmTTFTMs int64 // time to first text token

	for event, err := range vs.runnerForRole(vs.role).Run(agentCtx,
		"recipient", vs.sessionID,
		userContent, adkagent.RunConfig{},
	) {
		if err != nil {
			slog.Error("runner event error", "err", err)
			continue
		}
		if event == nil || event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part == nil {
				continue
			}
			if part.FunctionCall != nil {
				switch part.FunctionCall.Name {
				case "cite":
					if path, _ := part.FunctionCall.Args["path"].(string); path != "" {
						prov.RecordCite(path)
					}
				case "show_on_screen":
					vs.sendRevealCard(part.FunctionCall.Args)
				}
			}
			if part.Text != "" {
				if llmTTFTMs == 0 {
					llmTTFTMs = time.Since(llmStart).Milliseconds()
				}
				if enforceProvenance {
					if err := prov.RecordToken(part.Text); err != nil {
						slog.Warn("provenance violation", "token", part.Text[:min(len(part.Text), 40)])
						continue
					}
				}
				replyBuf.WriteString(part.Text)
			}
		}
	}
	cancelRun()
	llmTotalMs := time.Since(llmStart).Milliseconds()

	replyText := replyBuf.String()
	if replyText == "" {
		return nil
	}

	slog.Info("agent reply",
		"session", vs.sessionID,
		"cited", prov.HasCitation(),
		"llm_ttft_ms", llmTTFTMs,
		"llm_total_ms", llmTotalMs,
		"reply", replyText[:min(len(replyText), 80)],
	)
	vs.publishTranscript("agent", replyText)

	// 5. Log agent reply (same mode as the human turn above, so a session's
	// turns are consistently tagged for the transcript writer / recall tools).
	vs.saveAndPublishEmbed(ctx, data.Turn{
		SessionID:   vs.sessionID,
		PresenceID:  vs.presenceID,
		ListenerID:  vs.listenerID,
		Mode:        mode,
		Role:        "agent",
		ContentText: replyText,
	})

	// 6. TTS — 15 s timeout; mute VAD capture while agent speaks.
	// Strip markdown formatting before synthesis so TTS does not pronounce
	// "asterisk asterisk bold text" or "#heading". The LLM sometimes emits
	// markdown despite being told to speak plainly.
	speechText := sanitizeForSpeech(replyText)
	if speechText == "" {
		return nil
	}

	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(true)
	}
	vs.publishAgentState("speaking")

	ttsStart := time.Now()
	ttsCtx, cancelTTS := context.WithTimeout(ctx, piperTimeout)
	audioOut, err := vs.deps.TTS.Synthesize(ttsCtx, speechText)
	cancelTTS()
	ttsMs := time.Since(ttsStart).Milliseconds()
	if err != nil {
		slog.Error("tts synthesis failed", "err", err)
		vs.publishAgentError("TTS synthesis failed")
		if vs.deps.AudioMute != nil {
			vs.deps.AudioMute(false)
		}
		return nil
	}

	// 7. Send synthesised WAV to Flutter via data channel (topic="tts.audio").
	// Raw WAV blobs are 400–700 KB; a single large data packet is silently dropped
	// by the WebRTC SCTP stack or the LiveKit SFU relay.  We chunk the audio into
	// ≤15 KB messages, each prefixed with [4-byte offset BE][4-byte total BE] so
	// the client can reassemble before playback.
	// TODO(phase2): Replace with outbound RTP track once audio codec package is in place.
	sendStart := time.Now()
	vs.sendTtsAudio(audioOut)
	sendMs := time.Since(sendStart).Milliseconds()

	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(false)
	}

	totalMs := time.Since(turnStart).Milliseconds()

	// Emit a structured latency record for post-analysis (docs/09-latency.md).
	slog.Info("turn.latency",
		"session", vs.sessionID,
		"stt_ms", sttMs,
		"llm_ttft_ms", llmTTFTMs,
		"llm_total_ms", llmTotalMs,
		"tts_ms", ttsMs,
		"send_ms", sendMs,
		"total_ms", totalMs,
	)

	// Publish metrics to the Flutter app so they appear in the activity log.
	vs.publishMetrics(sttMs, llmTTFTMs, llmTotalMs, ttsMs, sendMs, totalMs)

	return nil
}

// sendTtsAudio splits audioOut into ttsChunkSize-byte chunks and publishes each
// as a reliable "tts.audio" data-channel message.
//
// Payload format per message: [uint32 offset big-endian][uint32 total big-endian][chunk bytes]
//
// The client accumulates chunks by offset and plays the audio once all bytes
// have arrived (i.e. received == total).
func (vs *VoiceSession) sendTtsAudio(audioOut []byte) {
	total := len(audioOut)
	chunks := (total + ttsChunkSize - 1) / ttsChunkSize
	for i, start := 0, 0; start < total; i, start = i+1, start+ttsChunkSize {
		end := start + ttsChunkSize
		if end > total {
			end = total
		}
		payload := make([]byte, 8+end-start)
		binary.BigEndian.PutUint32(payload[0:4], uint32(start))
		binary.BigEndian.PutUint32(payload[4:8], uint32(total))
		copy(payload[8:], audioOut[start:end])

		ttsPacket := &lksdk.UserDataPacket{
			Topic:   "tts.audio",
			Payload: payload,
		}
		if err := vs.publishDataPacket(ttsPacket); err != nil {
			slog.Warn("failed to publish tts chunk — aborting remaining chunks",
				"session", vs.sessionID,
				"chunk", i, "offset", start, "total", total, "err", err)
			return
		}
	}
	slog.Info("tts audio sent to client",
		"session", vs.sessionID, "wav_bytes", total, "chunks", chunks)
}

// publishDataPacket wraps Room.LocalParticipant.PublishDataPacket with
// dataPublishTimeout so a stalled network connection can never block the
// calling goroutine indefinitely (see dataPublishTimeout for why this
// matters). The underlying SDK call has no cancellation hook, so on timeout
// this abandons the in-flight call rather than truly cancelling it — that's
// an acceptable trade-off since the alternative is wedging the whole turn
// (and the client's UI state) forever.
func (vs *VoiceSession) publishDataPacket(pck lksdk.DataPacket) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- vs.deps.Room.LocalParticipant.PublishDataPacket(pck, lksdk.WithDataPublishReliable(true))
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(dataPublishTimeout):
		return fmt.Errorf("publish data packet: timed out after %s", dataPublishTimeout)
	}
}

// saveAndPublishEmbed saves a turn to the DB and publishes an embed job.
// It is fire-and-forget — called without blocking the audio loop.
func (vs *VoiceSession) saveAndPublishEmbed(ctx context.Context, t data.Turn) {
	if vs.deps.Handler.conversations == nil {
		return
	}
	id, err := vs.deps.Handler.conversations.Save(ctx, t)
	if err != nil {
		slog.Warn("failed to save conversation turn", "err", err)
		return
	}
	if vs.deps.JS != nil {
		if err := queue.PublishEmbed(ctx, vs.deps.JS, queue.EmbedConvSubject, id); err != nil {
			slog.Warn("failed to publish embed job", "id", id, "err", err)
		}
	}
}

// maybePublishMaintainJob sends a wiki.maintain.session message after session
// end, for both donor and listener sessions. The maintainer always writes the
// immutable raw transcript (raw/transcripts/session-<id>.md) for every session,
// and additionally runs the LLM wiki-page maintainer — for donor sessions this
// is exactly how their interview turns become the person's wiki content.
func (vs *VoiceSession) maybePublishMaintainJob(ctx context.Context) {
	if vs.deps.JS == nil {
		return
	}
	if err := queue.PublishMaintain(ctx, vs.deps.JS, vs.sessionID); err != nil {
		slog.Warn("failed to publish wiki maintain job", "session", vs.sessionID, "err", err)
	}
}

// isAddressed uses a fast single-turn LLM call to determine whether the
// transcribed text is directed at Kodama (requiring a response) or is
// ambient / unrelated conversation.
//
// The classifier prompt is intentionally terse to minimise latency. It expects
// a one-word reply: "respond" or "silent". Any other reply defaults to "respond"
// so we err on the side of engaging rather than staying silent.
func (vs *VoiceSession) isAddressed(ctx context.Context, text string) bool {
	const classifierPrompt = `You are an AI assistant embedded in a room. Your job is to decide whether the following speech is addressed to you (the AI) and requires a response, or is ambient conversation between other people that you should ignore.

Reply with exactly one word: "respond" if the speech is directed at you or is a question you should answer, or "silent" if the speech is unrelated ambient conversation.

Transcription: `

	sc := vs.deps.Handler.BuildSessionContext(vs.presenceID, vs.listenerID)
	classifyCtx, cancel := context.WithTimeout(ctx, 8*time.Second) // fast timeout
	agentCtx := tools.WithSessionContext(classifyCtx, sc)
	defer cancel()

	input := classifierPrompt + `"` + text + `"`
	userContent := genai.NewContentFromText(input, genai.RoleUser)

	var replyBuf bytes.Buffer
	for event, err := range vs.deps.FriendRunner.Run(agentCtx,
		"classifier", vs.sessionID+"-classify",
		userContent, adkagent.RunConfig{},
	) {
		if err != nil || event == nil || event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part != nil && part.Text != "" {
				replyBuf.WriteString(part.Text)
			}
		}
	}

	reply := strings.ToLower(strings.TrimSpace(replyBuf.String()))
	slog.Debug("addressing classifier", "session", vs.sessionID, "result", reply)

	// Default to "respond" — it is better to respond unnecessarily than to
	// ignore a genuine question. Only explicitly stay silent on "silent".
	return !strings.HasPrefix(reply, "silent")
}

// publishJSON marshals v and publishes it as a reliable data-channel message,
// bounded by dataPublishTimeout so a stalled connection can't hang the caller.
func (vs *VoiceSession) publishJSON(v any) {
	payload, _ := json.Marshal(v)
	if err := vs.publishDataPacket(lksdk.UserData(payload)); err != nil {
		slog.Warn("failed to publish data message", "session", vs.sessionID, "err", err)
	}
}

func (vs *VoiceSession) publishAgentState(state string) {
	vs.publishJSON(map[string]string{
		"type":  "agent.state",
		"state": state,
	})
}

// publishMetrics emits a single "agent.metrics" data-channel message carrying
// per-stage latency in milliseconds.  The Flutter app displays this in the
// activity log so latency is observable without server-side tooling.
func (vs *VoiceSession) publishMetrics(sttMs, llmTTFTMs, llmTotalMs, ttsMs, sendMs, totalMs int64) {
	vs.publishJSON(map[string]any{
		"type":         "agent.metrics",
		"stt_ms":       sttMs,
		"llm_ttft_ms":  llmTTFTMs,
		"llm_total_ms": llmTotalMs,
		"tts_ms":       ttsMs,
		"send_ms":      sendMs,
		"total_ms":     totalMs,
	})
}

// publishTranscript sends the plain-text content of a turn to the client so
// it can render a readable conversation log. role is "user" or "agent".
// This is purely informational — it does not affect persistence (see
// saveAndPublishEmbed) and carries the raw (un-sanitized-for-speech) text.
func (vs *VoiceSession) publishTranscript(role, text string) {
	vs.publishJSON(map[string]string{
		"type": "transcript",
		"role": role,
		"text": text,
	})
}

// publishAgentError sends a transient error notification to the client.
// The state machine is not changed — the deferred "listening" handles reset.
func (vs *VoiceSession) publishAgentError(msg string) {
	vs.publishJSON(map[string]string{
		"type":    "agent.error",
		"message": msg,
	})
}

func (vs *VoiceSession) sendRevealCard(args map[string]any) {
	path, _ := args["path"].(string)
	caption, _ := args["caption"].(string)
	vs.publishJSON(map[string]string{
		"type":    "reveal.transcript_clip",
		"path":    path,
		"caption": caption,
	})
}

// TurnRoleAndMode is the exported form of turnRoleAndMode for testing.
func TurnRoleAndMode(sessionRole string) (humanRole, mode string) {
	return turnRoleAndMode(sessionRole)
}

// turnRoleAndMode maps a session role ("donor" or "listener") to the
// (role, mode) pair used to persist conversation turns and, downstream, to
// select the wiki-maintainer prompt and write the raw transcript. Donor
// sessions must be labeled distinctly from listener sessions — see
// maybePublishMaintainJob and pipeline.writeTranscript.
func turnRoleAndMode(sessionRole string) (humanRole, mode string) {
	if sessionRole == "donor" {
		return "donor", "donation"
	}
	return "listener", "interaction"
}

func cleanText(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\n' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\n' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

// SanitizeForSpeech is the exported form of sanitizeForSpeech for testing.
func SanitizeForSpeech(s string) string { return sanitizeForSpeech(s) }

// sanitizeForSpeech strips markdown markup so that TTS engines pronounce clean
// natural language instead of saying "asterisk asterisk" or "hash hash".
//
// Rules applied (in order):
//  1. Bold/italic: **text**, __text__, *text*, _text_ → text
//  2. Code spans: `text` → text
//  3. Headers: leading # → removed
//  4. Block-quote markers: leading > → removed
//  5. Unordered list markers: leading - , * , or + at line start → removed
//  6. Ordered list markers: "1. " at line start → removed
//  7. Links: [label](url) → label
//  8. Images: ![alt](url) → alt
//  9. Horizontal rules: ---, ***, ___ on their own line → removed
//
// 10. Trailing/extra whitespace normalised.
func sanitizeForSpeech(s string) string {
	// Markdown link/image patterns require multi-step string manipulation.
	// We keep this dependency-free (no regexp package import needed at call site)
	// to avoid adding a new import; the function is in the same file as the
	// existing imports which already include regexp-free string ops.
	//
	// Implementation uses a simple, ordered set of replacements and a line-
	// scanner for per-line patterns.
	s = sanitizeInlineMarkdown(s)
	s = sanitizeLineMarkdown(s)
	s = strings.Join(strings.Fields(s), " ") // collapse extra whitespace
	return strings.TrimSpace(s)
}

func sanitizeInlineMarkdown(s string) string {
	// Bold+italic: ***text*** or ___text___
	s = replaceMarkdownSpan(s, "***", "***", "")
	s = replaceMarkdownSpan(s, "___", "___", "")
	// Bold: **text** or __text__
	s = replaceMarkdownSpan(s, "**", "**", "")
	s = replaceMarkdownSpan(s, "__", "__", "")
	// Italic: *text* or _text_
	s = replaceMarkdownSpan(s, "*", "*", "")
	s = replaceMarkdownSpan(s, "_", "_", "")
	// Inline code: `text`
	s = replaceMarkdownSpan(s, "`", "`", "")
	// Images: ![alt](url) → alt
	s = replacePattern(s, "![", "](", ")", "")
	// Links: [label](url) → label
	s = replacePattern(s, "[", "](", ")", "")
	// Ellipses
	s = strings.ReplaceAll(s, "…", "...")
	return s
}

// replaceMarkdownSpan removes wrapping delimiters (open==close) and keeps the
// inner content. Only removes the outermost pair at each occurrence.
func replaceMarkdownSpan(s, open, close, between string) string {
	for {
		start := strings.Index(s, open)
		if start == -1 {
			break
		}
		end := strings.Index(s[start+len(open):], close)
		if end == -1 {
			break
		}
		inner := s[start+len(open) : start+len(open)+end]
		s = s[:start] + between + inner + s[start+len(open)+end+len(close):]
	}
	return s
}

// replacePattern removes [prefix][inner][sep][rest][suffix] and keeps inner.
func replacePattern(s, prefix, sep, suffix, keep string) string {
	for {
		start := strings.Index(s, prefix)
		if start == -1 {
			break
		}
		mid := strings.Index(s[start+len(prefix):], sep)
		if mid == -1 {
			break
		}
		mid += start + len(prefix)
		end := strings.Index(s[mid+len(sep):], suffix)
		if end == -1 {
			break
		}
		inner := s[start+len(prefix) : mid]
		s = s[:start] + inner + s[mid+len(sep)+end+len(suffix):]
	}
	return s
}

func sanitizeLineMarkdown(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		// Horizontal rules
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			continue
		}
		// Headers: strip leading # characters
		if strings.HasPrefix(trimmed, "#") {
			trimmed = strings.TrimLeft(trimmed, "#")
			trimmed = strings.TrimSpace(trimmed)
		}
		// Block-quotes: strip leading >
		if strings.HasPrefix(trimmed, ">") {
			trimmed = strings.TrimPrefix(trimmed, ">")
			trimmed = strings.TrimSpace(trimmed)
		}
		// Unordered list markers: "- ", "* ", "+ " at line start
		if len(trimmed) >= 2 && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && trimmed[1] == ' ' {
			trimmed = trimmed[2:]
		}
		// Ordered list: "1. ", "2. ", etc.
		rest := trimmed
		for i, ch := range rest {
			if ch >= '0' && ch <= '9' {
				continue
			}
			if ch == '.' && i > 0 && len(rest) > i+1 && rest[i+1] == ' ' {
				trimmed = rest[i+2:]
			}
			break
		}
		out = append(out, trimmed)
	}
	return strings.Join(out, " ")
}
