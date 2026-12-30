package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/genai"

	adkmodel "google.golang.org/adk/v2/model"
	adkrunner "google.golang.org/adk/v2/runner"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/recall"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/aenimalabs/kodama/internal/usage"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

const (
	whisperTimeout = 15 * time.Second
	runnerTimeout  = 60 * time.Second
	// Text-mode evals share the POST /v1/sessions/{id}/turns NATS wait
	// (120s) and local Ollama timeout_ms. Voice stays on runnerTimeout.
	textTurnTimeout = 120 * time.Second
	// Cloud TTS (OpenAI WAV/MP3 of a multi-sentence reply) regularly takes
	// longer than the 15s that was enough for the local Piper sidecar.
	piperTimeout = 45 * time.Second

	// ttsChunkSize is the audio per tts.audio data-channel message: the
	// 8-byte framing header plus the chunk make one ttsMessageSize message
	// (see data_limit.go).
	ttsChunkSize = ttsMessageSize - 8

	// dataPublishTimeout bounds each PublishDataPacket call. The livekit SDK
	// call has no context/deadline of its own, and on a degraded network path
	// (e.g. a stalled ICE/SCTP connection) it can block indefinitely. Without
	// this guard a stuck publish call wedges the whole turn goroutine, so the
	// deferred "listening" state (and any remaining TTS chunks) never fires and
	// the client is left stuck showing "speaking" forever.
	dataPublishTimeout = 5 * time.Second
)

func llmRunTimeout(textMode bool) time.Duration {
	if textMode {
		return textTurnTimeout
	}
	return runnerTimeout
}

// VoiceSessionDeps holds the external services for the voice session.
type VoiceSessionDeps struct {
	Room        *lksdk.Room
	AudioCh     <-chan audio.Utterance // receives VAD/PTT-flushed WAV frames from the LiveKit RTP track
	STT         model.BatchSttClient   // speech-to-text (local whisper or cloud), already resolved for this session's model settings
	TTS         model.BatchTtsClient   // text-to-speech (local piper or cloud), already resolved for this session's model settings
	STTModel    string
	STTProvider string
	TTSModel    string
	TTSProvider string
	Handler     *SessionHandler

	// InterviewerRunner/FriendRunner are the adk-go runners already resolved
	// for this session's model settings (see SessionHandler.RunnersForSettings),
	// so the hot turn-processing path never needs to look up or build an LLM.
	// Classifier is the unit-test client used when Handler has no config.
	// A session with a config resolves each gate from models.classifiers.
	InterviewerRunner *adkrunner.Runner
	FriendRunner      *adkrunner.Runner
	Classifier        adkmodel.LLM
	// Live, when set, runs this listener voice session on the Gemini Live
	// engine instead of the cascade (see live_engine.go).
	Live *LiveDeps

	// VoiceTrack, when set, publishes the agent's voice track in the room
	// (voice.audio: track). The cascade's speech then goes out on it, not
	// as tts.audio clips (track_speech.go). When it fails, clips.
	VoiceTrack func() (VoiceTrack, error)
	// ExtendMute moves the end of the VAD mute that AudioMuteFor started
	// without resetting its barge-in count. Used with VoiceTrack.
	ExtendMute func(time.Duration)

	JS        jetstream.JetStream
	AudioMute func(bool) // called with true while agent is speaking, false when done

	// PresenceSlug is the donor profile slug, used to write
	// compiled/voice/persona-spec.md when an L1 instrument completes via voice
	// and to load {slug}/prompts/{friend|interviewer}.md at session start.
	PresenceSlug string
	// ListenerName and ListenerRelationship name the listener a passkey
	// signed in; empty when the listener is anonymous.
	ListenerName         string
	ListenerRelationship string
	// Fillers is the presence's filler level (models.fillers). The
	// deployment switch Voice.Fillers still turns fillers off for all.
	Fillers provider.FillerSettings
	// SessionOnlyMemory is the presence setting listener_memory=session:
	// the listener is remembered only within this session.
	SessionOnlyMemory bool
	// Recall is the presence setting models.recall: where memorome recall
	// sits on a listener's reply path (recall_placement.go).
	Recall provider.RecallSettings
	// RecallReader is the presence setting models.recall_reader: the model
	// recall level 2 reads its candidates with.
	RecallReader provider.LLMSettings
	// MemorizerJobsOff is the presence setting memorizer_jobs=off: the
	// session starts no memorizer job when it ends.
	MemorizerJobsOff bool

	// PromptVersion is the catalog pin for this role, the integer version as
	// a decimal string. Session start fails when it is missing.
	PromptVersion string

	// AudioMuteFor, if set, mutes capture immediately and auto-unmutes after
	// the given duration (see AudioSession.MuteFor). Used instead of
	// AudioMute(false) so the VAD stays muted for the client's actual TTS
	// playback duration rather than unmuting the instant bytes are sent —
	// otherwise speaker→mic echo of the agent's own reply can trigger a
	// phantom "user" utterance. Falls back to AudioMute(false) if nil.
	AudioMuteFor func(time.Duration)

	// SpeechStartCh, if set, receives a (coalesced) signal every time the VAD
	// detects that the user has resumed speaking (see AudioSession.OnSpeechStart).
	// processTurn uses this to cancel in-flight end-of-turn/addressing
	// classifier calls the instant they're superseded by new speech, rather
	// than waiting them out — see withSpeechCancel.
	SpeechStartCh <-chan struct{}

	// BargeInCh, if set, receives a (coalesced) signal every time the VAD
	// detects a deliberate interruption while the agent is speaking (see
	// AudioSession.OnBargeIn). By the time this fires, VAD capture has
	// already been unmuted by AudioSession itself; respondToTurn/Run use
	// this purely to stop sending/tell the client to stop playing the
	// now-superseded TTS reply — see withBargeInCancel and publishTtsStop.
	BargeInCh <-chan struct{}

	// TextCh, if set, receives user text turns from the LiveKit data channel
	// (topic user.text). Used by eval / text-mode sessions to bypass STT.
	TextCh <-chan string

	// ControlCh, if set, receives true on session.pause and false on
	// session.resume (incoming call / app background). A nil channel is
	// ignored by the Run select (never fires).
	ControlCh <-chan bool

	// FocusCh, if set, receives client-originated questionnaire-focus
	// updates (topic "questionnaire" — see kodamalivekit.ClientFocus): the
	// donor's self-portrait form telling the agent which item, if any, is
	// currently on screen. A nil channel is ignored by the Run select.
	FocusCh <-chan kodamalivekit.ClientFocus

	// DeviceCh, if set, receives the client's device listen mode
	// ("auto", "hold", or "tap") and whether it queues tts.audio clips,
	// from listen.mode packets. A nil channel is ignored by the Run select.
	DeviceCh <-chan kodamalivekit.ListenDevice

	// Voice switches speculation, parallel gates, fillers, and chunked TTS
	// (config.VoiceConfig). The zero value is the sequential turn.
	Voice config.VoiceConfig

	// ListenerMic, if set, closes once the listener's microphone track is
	// subscribed. The opening greeting waits for it (see awaitListenerMic).
	ListenerMic <-chan struct{}

	// Sessions persists TurnOutcome for GET /v1/sessions/{id}. Nil in unit
	// tests that do not exercise the durable session document.
	Sessions data.SessionStore

	// Traces persists SpanDump rows in session_traces. Nil when otel.store is
	// none or in tests that do not exercise traces.
	Traces TraceStore

	// NATS, if set, receives HTTP eval turns on TurnSubject(sessionID).
	NATS *nats.Conn
}

// SetPresenceSettings copies the presence settings that change how a session
// behaves onto d. Every process that starts a voice session calls it, so a
// setting works the same wherever a session starts. The STT and
// TTS clients and the runners are built by the caller.
func (d *VoiceSessionDeps) SetPresenceSettings(s provider.ProfileSettings) {
	d.Fillers = s.Fillers
	d.SessionOnlyMemory = s.SessionOnlyListenerMemory()
	d.Recall = s.Recall
	d.RecallReader = s.RecallReader
	d.MemorizerJobsOff = s.MemorizerJobsOff()
}

// ttsPlaybackMargin is added on top of the computed playback duration
// before re-enabling VAD capture, to absorb final-chunk network transit,
// client-side reassembly, and any residual echo tail.
const ttsPlaybackMargin = 1200 * time.Millisecond

// focusSilenceGrace is how long an instrument-form frontier may hold
// silence before any focus packet arrives. The form sends
// questionnaire.focus as soon as it is on screen; if that packet never
// comes, the donor is on the conversation and should get a reply.
const focusSilenceGrace = 4 * time.Second

// maxPendingTurnWait bounds how long processTurn will keep accumulating
// consecutive speech chunks (separated by VAD pauses) into one pending turn
// before forcing a response, even if the end-of-turn classifier still judges
// the speaker's turn incomplete. This is a safety valve against a
// long-winded utterance or a misclassification stalling the conversation.
const maxPendingTurnWait = 6 * time.Second

// VoiceSession manages one end-to-end voice interaction session.
//
// Audio flow (prototype):
//
//	Flutter mic → LiveKit RTP track → decoded + resampled PCM → VAD → audioCh →
//	Whisper STT → adk-go agent (memorome tools + recall tools) → Piper TTS →
//	LiveKit data channel tts.audio → Flutter speaker
type VoiceSession struct {
	deps       VoiceSessionDeps
	sessionID  string
	presenceID string
	listenerID string
	role       string // "donor" or "listener"
	// textMode disables speak-first, idle nudge, and TTS for eval / text ingress.
	textMode bool
	// quiet skips speak-first on in-app drop reconnects so Kodama does not
	// re-greet while the donor is still filling the self-portrait form.
	// Unlock and resume-after-dead-room stay false.
	quiet      bool
	guardrails guardrails.State
	turnMu     sync.Mutex

	// mu guards STT/TTS/runner pointers so a mid-session settings hot-swap
	// can replace them between turns without racing an in-flight Synthesize
	// or Run. Callers snapshot via stt()/tts()/runnerForRole() and invoke
	// the returned client without holding the lock.
	mu sync.Mutex

	// evidencePaths are the pages cited or read on earlier listener turns,
	// most recent last (see rememberEvidence). Turns run one at a time.
	evidencePaths []string
	// photos is the presence's photos.md, read once; shownPhotos are the
	// family photos already put on the listener's screen this session.
	photosOnce  sync.Once
	photos      []familyPhoto
	shownPhotos map[string]bool
	// tour is the "how it works" walk-through (tour.go).
	tour tourState

	// donorName is resolved once at session start for the working-memory
	// brief (see collectBrief). Empty if the presence has no display name.
	donorName string

	// sttPrompt is the names hint sent with every transcription (see
	// sttVocabulary). Set once at session start; read by transcribe.
	sttPrompt atomic.Pointer[string]

	// systemSource is the presence role file loaded at Run start. In-flight
	// sessions keep this body after a later deploy. Every model call fills
	// it onto SystemInstruction.
	systemSource    promptctx.SystemSource
	loadedPromptRef PromptRef

	// pendingText accumulates transcribed speech across consecutive
	// VAD-flushed chunks that the end-of-turn classifier (isTurnComplete)
	// judged incomplete — e.g. a mid-sentence pause — so the agent doesn't
	// respond prematurely. It is cleared once a turn is judged complete (or
	// forced by maxPendingTurnWait) and dispatched to the agent. Only
	// processTurn touches this; VoiceSession.Run calls it serially, so no
	// locking is needed.
	pendingText string
	// pendingSince is when the current pending turn's first chunk arrived;
	// the zero Time means there is no pending turn. Used to enforce
	// maxPendingTurnWait.
	pendingSince time.Time

	// lastExchange is the last answered turn and its reply, for the
	// addressing gate. Guarded by mu: HTTP turns answer off the Run loop.
	lastExchange exchange

	// onboardingSpokenNodeID is the onboarding frontier node the agent
	// already spoke on during this live session. Used so subsequent
	// ONBOARDING STATE injections say "already delivered" instead of
	// re-stating the goal (which made the AI-disclosure repeat every turn).
	onboardingSpokenNodeID string

	// clientFocus is the most recent questionnaire-focus signal from the
	// client (see FocusCh/kodamalivekit.ClientFocus). Only ever read/written
	// from within Run's select loop, so — like onboardingSpokenNodeID — it
	// needs no lock.
	clientFocus kodamalivekit.ClientFocus
	// focusKnown is set once any focus or clear packet has been applied.
	// Until then an instrument-form frontier still holds silence, so Kodama
	// does not answer in the gap before the form's focus packet arrives.
	// After questionnaire.clear, the frontier alone does not hold silence.
	focusKnown bool
	// startedAt bounds the pre-focus silence grace. Zero is treated as
	// "just started" so tests that construct a session and immediately
	// check the hold still see it.
	startedAt time.Time

	// mediaNudged is true after one polite upload-helper synthetic turn for
	// the current media.focus overlay. Reset when focus clears.
	mediaNudged bool

	// paused is set while the client has sent session.pause (phone call /
	// background). Run drops audio frames, skips idle nudges, and does not
	// force pending turns until session.resume.
	paused atomic.Bool

	accountMu      sync.Mutex
	activeMark     time.Time
	pendingActive  int
	usageAcc       *usage.Accumulator
	metricPresence string
	metricKind     string

	turnSpan   trace.Span
	turnCtx    context.Context
	openTurnID string

	// sessionSpanID is the live kodama.session span. Turn traces copy it so
	// a turn's parent resolves inside the stored batch. The span itself stays
	// open until Run returns. sessionCtx carries that span; HTTP turns arrive
	// on context.Background and still start kodama.turn from sessionCtx.
	sessionSpanID string
	sessionCtx    context.Context
	sessionStart  time.Time

	// listenDevice is the client's last reported listen mode: "auto",
	// "hold", or "tap". Default "auto" until a listen.mode packet arrives.
	// Only touched from Run's select loop (including processTurn).
	listenDevice string

	// ttsQueue is true once the client said it queues tts.audio clips
	// (listen.mode tts:"queue"). Fillers and chunked replies need it.
	ttsQueue atomic.Bool

	// spec is the reply being prepared ahead of dispatch (speculation.go).
	specMu sync.Mutex
	spec   *speculation

	// recall is the session's recall placement state (recall_placement.go).
	// Nil in tests that build a session by hand: nothing is recalled.
	recall *recallSession
	// turnRecall is the recall record of the turn collectTurn last
	// assembled. Turns run one at a time.
	turnRecall *RecallTrace
	// marks are the step times of the turn processTurn is working on
	// (turn_record.go). Only the Run goroutine touches them.
	marks turnMarks

	// fillers holds the session's pre-synthesized filler phrases (filler.go).
	fillers *fillerBank
	// early is a filler plan armed before the gates decide (filler.go).
	early *earlyFillers
	// ttsPace paces every tts.audio chunk the session sends.
	ttsPace ttsPacer
	// track, when set, carries the session's speech instead of tts.audio
	// (track_speech.go). Set once in Run, before any speech.
	track *trackSpeech

	// packetSink, when set, receives every data packet instead of the room.
	// Tests use it to see what the client would hear.
	packetSink func(lksdk.DataPacket) error
}

// runnerForRole returns a snapshot of the runner resolved for this session's
// model settings that matches role: "donor" → interviewer, anything else → friend.
func (vs *VoiceSession) runnerForRole(role string) *adkrunner.Runner {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	if role == "donor" {
		return vs.deps.InterviewerRunner
	}
	return vs.deps.FriendRunner
}

func (vs *VoiceSession) stt() model.BatchSttClient {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.deps.STT
}

func (vs *VoiceSession) tts() model.BatchTtsClient {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.deps.TTS
}

func (vs *VoiceSession) classifierClient(id string) (adkmodel.LLM, provider.LLMSettings, error) {
	vs.mu.Lock()
	handler := vs.deps.Handler
	override := vs.deps.Classifier
	vs.mu.Unlock()
	if handler != nil && handler.cfg != nil {
		return handler.ClassifierClient(id)
	}
	if override != nil {
		return override, provider.LLMSettings{Provider: "test", Model: "fake", MaxTokens: 32, Temperature: 0}, nil
	}
	return nil, provider.LLMSettings{}, fmt.Errorf("classifier %s: model unavailable", id)
}

// ApplySettings rebuilds STT/TTS clients and realtime runners from settings
// and swaps them in for the next turn. An in-flight Synthesize/Transcribe/Run
// keeps the pointer it already snapshotted. Build failures return an error
// and leave the existing clients in place — the LiveKit room is never cancelled.
func (vs *VoiceSession) ApplySettings(cfg *config.Config, settings provider.ProfileSettings) error {
	sttClient, err := provider.BuildSTT(cfg, settings.STT)
	if err != nil {
		return fmt.Errorf("apply settings: build STT: %w", err)
	}
	ttsClient, err := provider.BuildTTS(cfg, settings.TTS)
	if err != nil {
		return fmt.Errorf("apply settings: build TTS: %w", err)
	}
	var interviewer, friend *adkrunner.Runner
	if vs.deps.Handler != nil {
		interviewer, friend, err = vs.deps.Handler.RunnersForSettings(provider.CascadeRealtime(settings.Realtime))
		if err != nil {
			return fmt.Errorf("apply settings: runners: %w", err)
		}
	}
	vs.swapClients(sttClient, ttsClient, interviewer, friend)
	vs.mu.Lock()
	vs.deps.STTModel = settings.STT.Model
	ttsModel := settings.TTS.Model
	if ttsModel == "" {
		ttsModel = settings.TTS.Voice
	}
	vs.deps.TTSModel = ttsModel
	vs.deps.Fillers = settings.Fillers
	vs.deps.Recall = settings.Recall
	vs.deps.MemorizerJobsOff = settings.MemorizerJobsOff()
	sessionCtx := vs.sessionCtx
	vs.mu.Unlock()
	vs.recall.setSettings(settings.Recall, settings.RecallReader)
	if sessionCtx != nil {
		// The voice may have changed; fillers must not speak in the old
		// one. A presence that just turned fillers on needs them too.
		vs.warmFillers(sessionCtx)
	}
	return nil
}

// swapClients replaces the session's STT/TTS/runner pointers. Nil runners are
// left unchanged so tests can swap TTS/STT in isolation.
func (vs *VoiceSession) swapClients(stt model.BatchSttClient, tts model.BatchTtsClient, interviewer, friend *adkrunner.Runner) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	vs.deps.STT = stt
	vs.deps.TTS = tts
	if interviewer != nil {
		vs.deps.InterviewerRunner = interviewer
	}
	if friend != nil {
		vs.deps.FriendRunner = friend
	}
}

// NewVoiceSession creates a VoiceSession.
func NewVoiceSession(sessionID, presenceID, listenerID, role string, deps VoiceSessionDeps) *VoiceSession {
	var recaller recall.Recaller
	if deps.Handler != nil {
		recaller = deps.Handler.recaller
	}
	return &VoiceSession{
		recall:       newRecallSession(deps.Recall, recaller, presenceID, sessionID).withReader(deps.PresenceSlug, deps.RecallReader),
		deps:         deps,
		sessionID:    sessionID,
		presenceID:   presenceID,
		listenerID:   listenerID,
		role:         role,
		startedAt:    time.Now(),
		listenDevice: "auto",
		fillers:      newFillerBank(),
	}
}

// LastReplyCut is how much of a reply the listener heard the last time they
// talked over one on the voice track, or nil.
func (vs *VoiceSession) LastReplyCut() *ReplyCut {
	if vs.track == nil {
		return nil
	}
	return vs.track.lastReplyCut()
}

// clientQueuesTTS reports whether the client plays tts.audio clips one after
// another instead of replacing the playing clip.
// The voice track plays clips back to back for any client.
func (vs *VoiceSession) clientQueuesTTS() bool { return vs.track != nil || vs.ttsQueue.Load() }

// warmFillers synthesizes the filler phrases with the session's current TTS.
func (vs *VoiceSession) warmFillers(ctx context.Context) {
	if !vs.deps.Voice.Fillers || vs.textMode || vs.fillers == nil {
		return
	}
	if _, on := vs.fillerStyle(); !on {
		return
	}
	go vs.fillers.warm(ctx, vs.synthesizeIn)
}

func (vs *VoiceSession) sttModelName() string {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.deps.STTModel
}

func (vs *VoiceSession) ttsModelName() string {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.deps.TTSModel
}

func (vs *VoiceSession) promptRef() PromptRef {
	return vs.loadedPromptRef
}

func (vs *VoiceSession) loadSystemPrompt() error {
	slug := vs.deps.PresenceSlug
	if slug == "" {
		return fmt.Errorf("system prompt: presence slug is empty")
	}
	name := prompts.NameForRole(vs.role)
	body, err := prompts.Read(config.MemoromeRoot(), slug, name)
	if err != nil {
		return fmt.Errorf("system prompt %s: %w", name, err)
	}
	version := strings.TrimSpace(vs.deps.PromptVersion)
	n, nerr := strconv.Atoi(version)
	if nerr != nil || n < 1 {
		return fmt.Errorf("system prompt %s: catalog version is required", name)
	}
	vs.systemSource = promptctx.NewSystemSource(body)
	vs.loadedPromptRef = PromptRef{Name: name, Version: version, Part: "system"}
	return nil
}

func (vs *VoiceSession) finishTurnTrace(span trace.Span, out *TurnOutcome, turnID string) {
	if span == nil || out == nil {
		return
	}
	sc := span.SpanContext()
	if sc.IsValid() {
		out.TraceID = sc.TraceID().String()
	}
	recordTurn(span, turnID, out)
	span.End()
	vs.clearOpenTurn()
	if out.TraceID == "" {
		return
	}
	dumps := telemetry.Take(out.TraceID, sc.SpanID().String())
	dumps = vs.withSessionSpan(dumps)
	vs.writeTurnTrace(out.TraceID, turnID, dumps)
}

// withSessionSpan copies the live session span into the turn batch so the
// turn's parent_span_id resolves. The session span has not ended yet.
func (vs *VoiceSession) withSessionSpan(dumps []telemetry.SpanDump) []telemetry.SpanDump {
	if vs == nil || vs.sessionSpanID == "" {
		return dumps
	}
	for _, d := range dumps {
		if d.SpanID == vs.sessionSpanID {
			return dumps
		}
	}
	end := uint64(time.Now().UnixNano())
	start := uint64(vs.sessionStart.UnixNano())
	if end < start {
		end = start
	}
	session := telemetry.SpanDump{
		Name:          "kodama.session",
		SpanID:        vs.sessionSpanID,
		StartUnixNano: start,
		EndUnixNano:   end,
		Attributes: map[string]any{
			"kodama.operation": "session",
			"session.id":       vs.sessionID,
			"role":             vs.role,
			"text_mode":        vs.textMode,
			"presence":         vs.presenceID,
		},
	}
	return append([]telemetry.SpanDump{session}, dumps...)
}

func (vs *VoiceSession) ensureTurnSpan(ctx context.Context, turnID string, userChars int) (context.Context, trace.Span) {
	if vs.turnSpan != nil && vs.turnSpan.SpanContext().IsValid() {
		vs.turnSpan.SetAttributes(attribute.Int("user_chars", userChars))
		return vs.turnCtx, vs.turnSpan
	}
	if turnID == "" {
		turnID = fmt.Sprintf("%s-%d", vs.sessionID[:min(len(vs.sessionID), 8)], time.Now().UnixNano())
	}
	vs.openTurnID = turnID
	parent := ctx
	if vs.sessionCtx != nil {
		parent = vs.sessionCtx
	}
	vs.turnCtx, vs.turnSpan = telemetry.Tracer().Start(parent, "kodama.turn", trace.WithAttributes(
		attribute.String("kodama.operation", "turn"),
		attribute.String("turn_id", turnID),
		attribute.Int("user_chars", userChars),
	))
	return vs.turnCtx, vs.turnSpan
}

func (vs *VoiceSession) abandonOpenTurn() {
	if vs.turnSpan != nil {
		vs.turnSpan.End()
	}
	vs.clearOpenTurn()
}

func (vs *VoiceSession) clearOpenTurn() {
	vs.turnSpan = nil
	vs.turnCtx = nil
	vs.openTurnID = ""
}

func (vs *VoiceSession) mintTurnID(at time.Time) string {
	prefix := vs.sessionID
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return fmt.Sprintf("%s-%d", prefix, at.UnixNano())
}

func (vs *VoiceSession) sttPromptText() string {
	if p := vs.sttPrompt.Load(); p != nil {
		return *p
	}
	return ""
}

func (vs *VoiceSession) transcribe(ctx context.Context, wav []byte) (string, error) {
	sttStart := time.Now()
	parent := ctx
	if vs.turnCtx != nil {
		parent = vs.turnCtx
	}
	sttCtx, sttSpan := telemetry.Tracer().Start(parent, "kodama.stt", trace.WithAttributes(
		attribute.String("kodama.operation", "stt"),
		attribute.String("kodama.stt.model", vs.sttModelName()),
	))
	defer sttSpan.End()
	timeoutCtx, cancel := context.WithTimeout(sttCtx, whisperTimeout)
	defer cancel()
	var text string
	var err error
	client := vs.stt()
	if prompted, ok := client.(model.PromptedSttClient); ok && vs.sttPromptText() != "" {
		text, err = prompted.TranscribeWithPrompt(timeoutCtx, wav, "audio.wav", vs.sttPromptText())
	} else {
		text, err = client.Transcribe(timeoutCtx, wav, "audio.wav")
	}
	text = cleanText(text)
	telemetry.AttachIO(sttCtx, nil, map[string]any{"text": text})
	sttSpan.SetAttributes(
		attribute.Int("kodama.stt.chars", len(text)),
		attribute.String("kodama.stt.provider", vs.deps.STTProvider),
	)
	usage.Record(sttCtx, usage.Event{
		Component: "stt", Provider: vs.deps.STTProvider, Model: vs.sttModelName(),
		AudioSeconds: audio.PlaybackDuration(wav).Seconds(), Characters: len(text),
	})
	slog.Info("stt", "session", vs.sessionID, "stt_ms", time.Since(sttStart).Milliseconds(), "chars", len(text))
	if err != nil {
		telemetry.Fail(sttSpan, err)
	}
	return text, err
}

func (vs *VoiceSession) synthesize(ctx context.Context, text string) ([]byte, error) {
	parent := ctx
	if vs.turnCtx != nil {
		parent = vs.turnCtx
	}
	return vs.synthesizeIn(parent, text)
}

// synthesizeIn is synthesize under an explicit parent context. It does not
// read the Run goroutine's turn state, so it is safe from other goroutines
// (filler warm-up, the chunked-reply producer).
func (vs *VoiceSession) synthesizeIn(parent context.Context, text string) ([]byte, error) {
	ttsStart := time.Now()
	ttsCtx, ttsSpan := telemetry.Tracer().Start(parent, "kodama.tts", trace.WithAttributes(
		attribute.String("kodama.operation", "tts"),
		attribute.String("kodama.tts.model", vs.ttsModelName()),
		attribute.Int("kodama.tts.chars", len(text)),
	))
	defer ttsSpan.End()
	telemetry.AttachIO(ttsCtx, map[string]any{"text": text}, nil)
	timeoutCtx, cancel := context.WithTimeout(ttsCtx, piperTimeout)
	defer cancel()
	audioOut, err := vs.tts().Synthesize(timeoutCtx, text)
	ttsSpan.SetAttributes(attribute.String("kodama.tts.provider", vs.deps.TTSProvider))
	if err == nil {
		usage.Record(ttsCtx, usage.Event{
			Component: "tts", Provider: vs.deps.TTSProvider, Model: vs.ttsModelName(),
			AudioSeconds: audio.PlaybackDuration(audioOut).Seconds(), Characters: len(text),
		})
	}
	slog.Info("tts", "session", vs.sessionID, "tts_ms", time.Since(ttsStart).Milliseconds(), "chars", len(text))
	if err != nil {
		telemetry.Fail(ttsSpan, err)
	}
	return audioOut, err
}

func (vs *VoiceSession) writeTurnTrace(traceID, turnID string, dumps []telemetry.SpanDump) {
	if vs.deps.Traces == nil || len(dumps) == 0 {
		return
	}
	if err := vs.deps.Traces.PutTrace(context.Background(), SessionTrace{
		SessionID: vs.sessionID,
		TurnID:    turnID,
		TraceID:   traceID,
		Spans:     dumps,
	}); err != nil {
		slog.Warn("put session trace", "session_id", vs.sessionID, "turn_id", turnID, "err", err)
	}
}

func (vs *VoiceSession) sessionContext() tools.SessionContext {
	if vs.deps.Handler == nil {
		return tools.SessionContext{PresenceID: vs.presenceID, ListenerID: vs.listenerID, SessionID: vs.sessionID, PresenceSlug: vs.deps.PresenceSlug, Role: vs.role,
			ListenerName: vs.deps.ListenerName, ListenerRelationship: vs.deps.ListenerRelationship, SessionOnlyMemory: vs.deps.SessionOnlyMemory}
	}
	sc := vs.deps.Handler.BuildSessionContext(vs.presenceID, vs.listenerID, vs.sessionID, vs.role)
	sc.PresenceSlug = vs.deps.PresenceSlug
	sc.ListenerName = vs.deps.ListenerName
	sc.ListenerRelationship = vs.deps.ListenerRelationship
	sc.SessionOnlyMemory = vs.deps.SessionOnlyMemory
	return sc
}

// SetTextMode enables text-only session behaviour (no speak-first / idle nudge / TTS).
func (vs *VoiceSession) SetTextMode(on bool) { vs.textMode = on }

// SetQuiet skips the opening greeting. Used for in-app drop reconnects.
func (vs *VoiceSession) SetQuiet(on bool) { vs.quiet = on }

// shouldSpeakFirst reports whether this session should synthesise an opening
// greeting before any user audio. Text-mode eval and quiet reconnects skip it.
// An L1 instrument form also skips it: after the explanation of how the
// sitting works, Kodama stays quiet and does not offer help.
func (vs *VoiceSession) shouldSpeakFirst(ctx context.Context) bool {
	if vs == nil || vs.textMode || vs.quiet {
		return false
	}
	if vs.onboardingInstrumentForm(ctx) {
		return false
	}
	return true
}

// shouldIdleNudge reports whether a donor idle prompt is allowed right now.
// Skipped in text mode, while paused, for listeners, while the self-portrait
// form is focused, and for the whole questionnaire section — including the
// say-nodes around an instrument — so a pause never becomes another offer of help.
func (vs *VoiceSession) shouldIdleNudge(ctx context.Context) bool {
	if vs == nil || vs.textMode || vs.role != "donor" || vs.IsPaused() {
		return false
	}
	if vs.clientFocus.Active {
		return false
	}
	if vs.questionnaireSilence(ctx) {
		return false
	}
	return true
}

// shouldHoldQuestionnaireSilence reports whether donor audio should be
// ignored unless it is clearly addressed to Kodama. True while the
// self-portrait form is focused. An L1 instrument frontier also holds
// silence for focusSilenceGrace after the session starts, so Kodama does
// not talk over a form whose focus packet is still in flight. After that
// grace, or once any focus packet has been seen, the frontier alone does
// not hold silence — the donor may be on the conversation.
func (vs *VoiceSession) shouldHoldQuestionnaireSilence(ctx context.Context) bool {
	if vs == nil || vs.role != "donor" {
		return false
	}
	if vs.clientFocus.Active && vs.clientFocus.Kind == kodamalivekit.FocusKindQuestionnaire {
		return true
	}
	if vs.focusKnown || !vs.onboardingInstrumentForm(ctx) {
		return false
	}
	started := vs.startedAt
	if started.IsZero() {
		started = time.Now()
	}
	return time.Since(started) < focusSilenceGrace
}

// SetPaused freezes (true) or thaws (false) the Run loop: mute VAD, drop
// incoming audio, skip idle nudges. Safe to call from LiveKit callbacks.
func (vs *VoiceSession) SetPaused(pause bool) {
	if vs == nil {
		return
	}
	vs.captureActive()
	was := vs.paused.Swap(pause)
	if was == pause {
		return
	}
	if pause {
		slog.Info("session paused", "session", vs.sessionID)
		if vs.deps.AudioMute != nil {
			vs.deps.AudioMute(true)
		}
		return
	}
	slog.Info("session resumed", "session", vs.sessionID)
	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(false)
	}
}

// IsPaused reports whether [SetPaused](true) is currently in effect.
func (vs *VoiceSession) IsPaused() bool {
	if vs == nil {
		return false
	}
	return vs.paused.Load()
}

// Run blocks until the session ends or ctx is cancelled.
// For listener sessions it also publishes a memorome.maintain.session message on exit.
//
// Speak-first behaviour: when a session connects, the agent immediately
// synthesises an opening greeting (one LLM turn with no user input). This
// uses a synthetic "hello" prompt, prefixed with a deterministic session
// brief (see BuildSessionBrief), so the LLM picks up the system instruction
// and produces a continuity-aware greeting instead of starting cold.
// Quiet starts (in-app drop reconnect) skip the greeting.
//
// Idle-nudge: if the VAD has not emitted any audio for idleNudgeInterval,
// the agent gently prompts the user once (per nudge period, up to maxNudges).
// The nudge is a lightweight LLM call that produces a brief conversational
// prompt. It does NOT apply on the listener side, while the self-portrait
// form is focused, or anywhere in the questionnaire section.
func (vs *VoiceSession) Run(ctx context.Context) error {
	if vs.deps.Live != nil && !vs.textMode {
		return vs.runLive(ctx)
	}
	ctx = vs.startAccounting(ctx)
	go vs.heartbeat(ctx)
	vs.sessionStart = time.Now()
	ctx, sessionSpan := telemetry.Tracer().Start(ctx, "kodama.session", trace.WithAttributes(
		attribute.String("kodama.operation", "session"),
		attribute.String("session.id", vs.sessionID),
		attribute.String("role", vs.role),
		attribute.Bool("text_mode", vs.textMode),
		attribute.String("presence", vs.presenceID),
	))
	vs.sessionSpanID = sessionSpan.SpanContext().SpanID().String()
	vs.mu.Lock()
	vs.sessionCtx = ctx
	vs.mu.Unlock()
	defer func() {
		sessionSpan.End()
		telemetry.Drop(sessionSpan.SpanContext().TraceID().String())
	}()
	defer vs.closeSession()
	defer vs.dropSpeculation("session ended")
	defer vs.recall.close()
	if err := vs.loadSystemPrompt(); err != nil {
		return err
	}
	if vs.deps.VoiceTrack != nil && !vs.textMode {
		if tr, err := startVoiceTrack(ctx, vs.sessionID, vs.deps.VoiceTrack); err != nil {
			slog.Warn("no voice track, sending tts.audio clips", "session", vs.sessionID, "err", err)
		} else {
			vs.track = newTrackSpeech(vs, tr)
			defer tr.close()
			slog.Info("speech on the voice track", "session", vs.sessionID)
		}
	}
	vs.startRecall(ctx)
	vs.warmFillers(ctx)
	if vs.deps.Sessions != nil {
		if sess, err := vs.deps.Sessions.Get(ctx, vs.sessionID); err == nil && sess.Guardrails != "" {
			var st guardrails.State
			if json.Unmarshal([]byte(sess.Guardrails), &st) == nil {
				vs.guardrails = st
			}
		}
	}
	unsub, err := vs.enableHTTPTurns()
	if err != nil {
		slog.Error("enable http turns", "session", vs.sessionID, "err", err)
	} else {
		defer unsub()
	}
	vs.publishAgentState("listening")
	prov := &provenance.State{}

	// Build the session-start continuity brief once, before speaking. This
	// is a handful of fast local DB/file reads (no LLM call), so it adds
	// negligible latency ahead of the opening greeting.
	sc := vs.sessionContext()
	donorName, err := vs.deps.Handler.PresenceDisplayName(ctx, vs.presenceID)
	if err != nil {
		slog.Warn("failed to resolve donor display name for brief", "err", err)
	}
	vs.donorName = donorName
	sttPrompt := sttVocabulary(donorName, vs.deps.ListenerName, memoromeEntityTitles(vs.deps.PresenceSlug))
	vs.sttPrompt.Store(&sttPrompt)
	if vs.role == "donor" && sc.Onboarding != nil {
		if err := sc.Onboarding.Start(ctx, vs.presenceID, vs.sessionID); err != nil {
			slog.Warn("failed to start/resume onboarding engine", "err", err)
		}
	}
	_, onboardingActive := vs.onboardingFrontier(ctx)
	slog.Info("session context assembled",
		"session", vs.sessionID, "role", vs.role,
		"onboarding_active", onboardingActive)

	// Text-mode (eval) sessions skip speak-first / idle nudge so the grader
	// drives the conversation exclusively via user.text packets. Quiet
	// starts (in-app drop reconnect) skip the greeting so Kodama does not
	// re-introduce itself mid-form.
	if vs.shouldSpeakFirst(ctx) {
		vs.awaitListenerMic(ctx)
		if err := vs.speakFirst(ctx, prov); err != nil {
			slog.Warn("speak-first failed, continuing silently", "err", err)
		}
	} else if vs.quiet {
		slog.Info("speak-first skipped (quiet start)", "session", vs.sessionID)
	}
	// After the greeting (which may have advanced a say-node) or instead of
	// one, when the session resumes already on a form. The donor app opens
	// the questionnaire from this snapshot.
	vs.publishOnboardingProgress(ctx)
	vs.publishSessionReady()

	const idleNudgeInterval = 45 * time.Second
	const maxNudges = 2
	nudgeCount := 0
	idleTimer := time.NewTimer(idleNudgeInterval)
	defer idleTimer.Stop()
	if vs.textMode {
		idleTimer.Stop()
	}

	// pendingTurnTicker is the watchdog for processTurn's end-of-turn
	// accumulation (see pendingText/pendingSince, maxPendingTurnWait):
	// isTurnComplete/maxPendingTurnWait only ever get (re-)evaluated when
	// another VAD chunk arrives. If the speaker pauses mid-thought and then
	// falls fully silent — no further chunk ever arrives — a pending turn
	// would otherwise sit unresolved forever, and that speech would simply
	// be lost. This ticker checks independently of new audio and forces the
	// pending turn through once it has waited longer than maxPendingTurnWait.
	const pendingTurnCheckInterval = 1 * time.Second
	pendingTicker := time.NewTicker(pendingTurnCheckInterval)
	defer pendingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			vs.maybePublishMaintainJob(context.Background())
			return nil

		case pause, ok := <-vs.deps.ControlCh:
			if !ok {
				continue
			}
			vs.SetPaused(pause)
			if pause {
				if vs.track != nil {
					vs.track.cut("pause", 0)
				}
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
			} else if !vs.textMode {
				idleTimer.Reset(idleNudgeInterval)
				if vs.shouldIdleNudge(ctx) {
					nudgeCount = 0
				}
				vs.publishAgentState("listening")
			} else {
				vs.publishAgentState("listening")
			}

		case <-pendingTicker.C:
			if vs.IsPaused() {
				continue
			}
			if vs.pendingSince.IsZero() || time.Since(vs.pendingSince) <= maxPendingTurnWait {
				continue
			}
			turnText := vs.pendingText
			if !vs.pendingSettingsAllowsReply(ctx, turnText) {
				vs.publishAgentState("listening")
				continue
			}
			vs.pendingText = ""
			vs.pendingSince = time.Time{}
			slog.Info("pending turn wait exceeded with no further speech — forcing response",
				"session", vs.sessionID, "pending_chars", len(turnText))
			vs.publishAgentState("thinking")
			if err := vs.respondToTurn(ctx, prov, time.Now(), turnText, "user", true); err != nil {
				slog.Error("forced pending-turn response error", "session", vs.sessionID, "err", err)
			}
			vs.publishAgentState("listening")

		case device, ok := <-vs.deps.DeviceCh:
			if !ok {
				continue
			}
			switch device.Mode {
			case "auto", "hold", "tap":
				vs.listenDevice = device.Mode
				slog.Info("device listen mode", "session", vs.sessionID, "device", device.Mode)
			}
			if vs.ttsQueue.Swap(device.TTSQueue) != device.TTSQueue {
				slog.Info("client tts queue", "session", vs.sessionID, "queue", device.TTSQueue)
			}

		case focus, ok := <-vs.deps.FocusCh:
			if !ok {
				continue
			}
			vs.focusKnown = true
			vs.clientFocus = focus
			slog.Info("client focus updated", "session", vs.sessionID,
				"active", focus.Active, "kind", focus.Kind, "ref", focus.Ref, "item_id", focus.ItemID)
			if !focus.Active {
				vs.mediaNudged = false
				continue
			}
			if focus.Kind == kodamalivekit.FocusKindMedia && focus.Nudge && !vs.mediaNudged {
				vs.mediaNudged = true
				if err := vs.sendMediaNudge(ctx, prov); err != nil {
					slog.Warn("media nudge failed", "err", err)
					vs.mediaNudged = false
				}
			}

		case <-vs.deps.BargeInCh:
			slog.Info("barge-in detected during trailing TTS playback — stopping", "session", vs.sessionID)
			if vs.track != nil {
				vs.track.cut("barge-in", 0)
			}
			vs.publishTtsStop()
			if !idleTimer.Stop() {
				select {
				case <-idleTimer.C:
				default:
				}
			}
			if !vs.textMode {
				idleTimer.Reset(idleNudgeInterval)
			}
			nudgeCount = 0

		case <-idleTimer.C:
			if vs.textMode {
				continue
			}
			if vs.IsPaused() {
				idleTimer.Reset(idleNudgeInterval)
				continue
			}
			if vs.shouldIdleNudge(ctx) && nudgeCount < maxNudges {
				nudgeCount++
				slog.Info("idle nudge", "session", vs.sessionID, "nudge", nudgeCount)
				if err := vs.sendIdleNudge(ctx, prov); err != nil {
					slog.Warn("idle nudge failed", "err", err)
				}
			}
			idleTimer.Reset(idleNudgeInterval)

		case text, ok := <-vs.deps.TextCh:
			if !ok {
				vs.maybePublishMaintainJob(context.Background())
				return nil
			}
			if vs.IsPaused() {
				continue
			}
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			vs.publishAgentState("thinking")
			if err := vs.handleUserText(ctx, text, "user"); err != nil {
				slog.Error("text turn processing error", "session", vs.sessionID, "err", err)
			}
			vs.publishAgentState("listening")

		case audioFrame, ok := <-vs.deps.AudioCh:
			if !ok {
				vs.maybePublishMaintainJob(context.Background())
				return nil
			}
			if vs.textMode {
				// Ignore mic audio during text-mode eval sessions.
				continue
			}
			if vs.IsPaused() {
				continue
			}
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

func (vs *VoiceSession) collectTurn(ctx context.Context, kind promptctx.Kind, userText string) (*promptctx.Materialize, error) {
	if vs.deps.Handler != nil {
		name, err := vs.deps.Handler.PresenceDisplayName(ctx, vs.presenceID)
		if err != nil {
			return nil, err
		}
		if name != "" {
			vs.donorName = name
		}
	}
	mat, trace, err := collectTurnFrom(ctx, vs.sessionContext(), vs.turnRequest(userText), kind, vs.systemSource, vs.recall)
	vs.turnRecall = trace
	return mat, err
}

// turnRequest snapshots the Run goroutine's turn state for an assembly that
// may run elsewhere (a speculation).
func (vs *VoiceSession) turnRequest(userText string) promptctx.Request {
	return promptctx.Request{
		Role:                vs.role,
		TurnText:            userText,
		ConversationID:      vs.sessionID,
		PresenceID:          vs.presenceID,
		ListenerID:          vs.listenerID,
		DonorName:           vs.donorName,
		DeliveredNodeID:     vs.onboardingSpokenNodeID,
		OpenTurnID:          vs.openTurnID,
		ClientFocusActive:   vs.clientFocus.Active,
		ClientFocusKind:     vs.clientFocus.Kind,
		ClientFocusText:     vs.clientFocus.Text,
		ClientFocusAnalysis: vs.clientFocus.Analysis,
	}
}

// collectTurnFrom assembles one turn's views from an explicit request. It
// touches no VoiceSession state, so a speculation can run it off the Run
// goroutine. rc is safe to share. The returned trace is the turn's recall
// record, nil when the turn has none (donor sessions, synthetic turns).
func collectTurnFrom(ctx context.Context, sc tools.SessionContext, req promptctx.Request, kind promptctx.Kind, system promptctx.SystemSource, rc *recallSession) (*promptctx.Materialize, *RecallTrace, error) {
	collected, err := collectTurnViews(ctx, sc, req)
	if err != nil {
		return nil, nil, err
	}
	collected.Kind = kind
	collected.UserText = req.TurnText
	collected.System = system
	trace := recallForTurn(ctx, rc, req, kind, &collected)
	return promptctx.NewMaterialize(collected), trace, nil
}

// listenerMicWait bounds how long the greeting waits for the listener's
// microphone. A client that never publishes one is still greeted.
var listenerMicWait = 8 * time.Second

// awaitListenerMic holds the opening greeting until the listener's
// microphone is live. The listener app drops tts.audio until it has
// published its microphone, and the agent used to greet as soon as the
// greeting was synthesised: on 14 Nov 2026 the greeting's first chunks
// often landed in that gap, so it never played, more often on phones.
func (vs *VoiceSession) awaitListenerMic(ctx context.Context) {
	if vs.deps.ListenerMic == nil {
		return
	}
	start := time.Now()
	select {
	case <-vs.deps.ListenerMic:
		slog.Info("listener microphone live; greeting",
			"session", vs.sessionID, "waited_ms", time.Since(start).Milliseconds())
	case <-time.After(listenerMicWait):
		slog.Warn("listener microphone not live; greeting anyway",
			"session", vs.sessionID, "waited_ms", time.Since(start).Milliseconds())
	case <-ctx.Done():
	}
}

// speakFirst synthesises an opening greeting before any user input.
// The greeting user message is rendered when the turn starts and stored in
// the adk session. Working memory is written into the first model request
// of that run and left there.
func (vs *VoiceSession) speakFirst(ctx context.Context, prov *provenance.State) error {
	return vs.traceSynthetic(ctx, func(ctx context.Context) error {
		mat, err := vs.collectTurn(ctx, promptctx.KindSpeakFirst, "")
		if err != nil {
			return err
		}
		return vs.runSyntheticTurn(ctx, prov, "session_start", vs.sessionID, mat)
	})
}

func (vs *VoiceSession) onboardingInstrumentForm(ctx context.Context) bool {
	fr, ok := vs.onboardingFrontier(ctx)
	if !ok {
		return false
	}
	return fr.Top.Type == "form" && fr.Top.Bank == "instrument"
}

// questionnaireSilence is true for the whole L1 questionnaire section, so
// idle prompts do not fire on the say-nodes around an instrument either.
func (vs *VoiceSession) questionnaireSilence(ctx context.Context) bool {
	fr, ok := vs.onboardingFrontier(ctx)
	if !ok {
		return false
	}
	if fr.Section == "questionnaire" {
		return true
	}
	return fr.Top.Type == "form" && fr.Top.Bank == "instrument"
}

func (vs *VoiceSession) onboardingFrontier(ctx context.Context) (onboarding.Frontier, bool) {
	if vs == nil || vs.role != "donor" {
		return onboarding.Frontier{}, false
	}
	sc := vs.sessionContext()
	if sc.Onboarding == nil {
		return onboarding.Frontier{}, false
	}
	fr, _, ok, err := sc.Onboarding.Frontier(ctx, vs.presenceID)
	if err != nil || !ok {
		return onboarding.Frontier{}, false
	}
	return fr, true
}

// sendIdleNudge sends a gentle conversational prompt after a period of silence.
func (vs *VoiceSession) sendIdleNudge(ctx context.Context, prov *provenance.State) error {
	return vs.traceSynthetic(ctx, func(ctx context.Context) error {
		mat, err := vs.collectTurn(ctx, promptctx.KindIdleNudge, "")
		if err != nil {
			return err
		}
		return vs.runSyntheticTurn(ctx, prov, "idle_nudge", vs.sessionID+idleNudgeKey, mat)
	})
}

func (vs *VoiceSession) sendMediaNudge(ctx context.Context, prov *provenance.State) error {
	return vs.traceSynthetic(ctx, func(ctx context.Context) error {
		mat, err := vs.collectTurn(ctx, promptctx.KindMediaNudge, "")
		if err != nil {
			return err
		}
		return vs.runSyntheticTurn(ctx, prov, "media_nudge", vs.sessionID+mediaNudgeKey, mat)
	})
}

// traceSynthetic opens a kodama.turn, runs fn, and stores that subtree.
// Speak-first, idle, and media calls sit on the session span otherwise, and
// Drop at session end discards them.
func (vs *VoiceSession) traceSynthetic(ctx context.Context, fn func(context.Context) error) error {
	turnID := vs.mintTurnID(time.Now())
	turnCtx, turnSpan := vs.ensureTurnSpan(ctx, turnID, 0)
	err := fn(turnCtx)
	out := &TurnOutcome{}
	vs.finishTurnTrace(turnSpan, out, turnID)
	return err
}

// runSyntheticTurn runs a turn with a synthetic user message (no real audio).
// Used for speak-first greetings and idle nudges. adkSessionKey selects which
// adk-go in-memory conversation this turn is appended to — speakFirst shares
// processTurn's key (vs.sessionID) so the greeting carries into the real
// conversation; idle nudges use a separate key so they don't pollute it.
func (vs *VoiceSession) runSyntheticTurn(ctx context.Context, prov *provenance.State, label, adkSessionKey string, mat *promptctx.Materialize) error {
	prov.Reset()
	defer vs.publishAgentState("listening")
	vs.publishAgentState("thinking")

	sc := vs.sessionContext()
	runCtx, cancel := context.WithTimeout(ctx, runnerTimeout)
	defer cancel()
	out, err := RunTextTurn(runCtx, TextTurnParams{
		Runner:            vs.runnerForRole(vs.role),
		SessionContext:    sc,
		ADKUserKey:        "recipient",
		ADKSessionKey:     adkSessionKey,
		EnforceProvenance: false,
		OnTool:            vs.publishToolCalled,
		Mat:               mat,
		PromptRef:         vs.promptRef(),
	})
	if err != nil {
		vs.publishAgentError(shortAgentError("Kodama could not reply", err))
		return err
	}
	out.Kind = "wait"
	out.Addressed = true
	if vs.textMode && label == "idle_nudge" {
		turnID := fmt.Sprintf("%s-%d", vs.sessionID[:min(len(vs.sessionID), 8)], time.Now().UnixNano())
		userText, rerr := promptctx.RenderUser(mat.Turn())
		if rerr != nil {
			return rerr
		}
		if perr := vs.persistTurn(ctx, turnID, userText, out, ""); perr != nil {
			return perr
		}
		if out.Reply != "" {
			vs.publishTranscript("agent", out.Reply)
		}
		return nil
	}
	replyText := out.Reply
	if replyText == "" {
		if label == "session_start" {
			err := fmt.Errorf("speak-first: empty reply")
			vs.publishAgentError(err.Error())
			return err
		}
		return nil
	}

	speechText := sanitizeForSpeech(replyText)
	if speechText == "" {
		return nil
	}
	vs.publishTranscript("agent", replyText)
	// The speech gate shows the classifier what the presence said last. On
	// 16 Nov 2026 it held "Oh, hi, how are you doing?" right after the
	// greeting, because only answered turns were noted, so a reply to the
	// greeting looked like room talk.
	vs.noteExchange("", replyText)

	if label == "session_start" {
		_, mode := turnRoleAndMode(vs.role)
		vs.saveAndPublishEmbed(ctx, data.Turn{
			SessionID:   vs.sessionID,
			PresenceID:  vs.presenceID,
			ListenerID:  vs.listenerID,
			Mode:        mode,
			Role:        "agent",
			ContentText: replyText,
		})
		// The greeting is the conversation's first utterance, and a
		// background recall job starts from it like from any reply.
		vs.recall.noteReply(replyText)
		if vs.role == "donor" {
			noteOnboardingSpeech(ctx, sc, &vs.onboardingSpokenNodeID)
		}
	}

	sp := vs.newTurnSpeaker(ctx)
	if _, err := vs.speakReply(ctx, sp, speechText); err != nil {
		sp.close()
		slog.Warn("synthetic turn TTS failed", "label", label, "err", err)
		vs.publishAgentNotice(shortAgentError("TTS synthesis failed", err))
		return err
	}
	if sp.close() {
		slog.Info("synthetic turn interrupted by barge-in", "session", vs.sessionID, "label", label)
		vs.trimToHeard(ctx, adkSessionKey, out.InvocationID, replyText, speechText, sp.replyCut())
		return nil
	}
	slog.Info("synthetic turn complete", "session", vs.sessionID, "label", label)
	return nil
}

// processTurn runs one VAD-flushed speech chunk through
// STT → (device-settings gate) → (addressing gate) → (end-of-turn gate) → agent → TTS.
// It always publishes "listening" on exit, even on error, so the client never stays stuck.
//
// Addressed-vs-ambient detection:
// After transcription, a fast LLM classifier decides whether the utterance is:
//   - "respond": the user is directly addressing Kodama or asking a question.
//   - "silent": ambient conversation or unrelated speech; Kodama stays quiet.
//
// The gate uses a very short system prompt and a single-word expected response to
// keep latency under ~200 ms. Listeners default to responding when the
// classifier is ambiguous. During the self-portrait form the donor gate
// defaults to silence, so thinking aloud does not draw an offer of help.
//
// End-of-turn detection (both roles):
// The VAD flushes a speech chunk to audioCh whenever the user pauses for
// EndSilenceFrames — but a pause doesn't necessarily mean the user is done
// talking (mid-sentence pauses, trailing off, "um... let me think"). Rather
// than assume every VAD-flushed chunk is a finished turn, processTurn appends
// each chunk's text to vs.pendingText and asks a fast semantic classifier
// (isTurnComplete) whether the accumulated text is a complete thought. If
// not — and we haven't exceeded maxPendingTurnWait — it keeps listening
// instead of responding; the next chunk is appended to the same pending
// turn. Once judged complete (or forced by the wait cap), the *entire*
// accumulated pendingText is what gets persisted and sent to the agent, not
// just the last chunk.
func (vs *VoiceSession) processTurn(ctx context.Context, utt audio.Utterance, prov *provenance.State) error {
	turnStart := time.Now()
	vs.marks = turnMarks{}
	// Always return to listening state when the turn finishes, even on error.
	defer vs.publishAgentState("listening")
	vs.publishAgentState("thinking")

	// 1. STT — 15 s timeout. Start kodama.turn first so STT is a child span.
	turnID := vs.openTurnID
	if turnID == "" {
		turnID = vs.mintTurnID(turnStart)
	}
	vs.ensureTurnSpan(ctx, turnID, 0)
	text, err := vs.transcribe(ctx, utt.WAV)
	if err != nil {
		vs.abandonOpenTurn()
		vs.publishAgentError(fmt.Sprintf("Transcription failed: %s", err))
		return fmt.Errorf("transcription: %w", err)
	}
	if text == "" {
		vs.abandonOpenTurn()
		slog.Info("transcription empty", "session", vs.sessionID)
		vs.publishAgentNotice("Heard nothing — the transcription was empty.")
		return nil
	}
	slog.Info("transcribed", "session", vs.sessionID, "chars", len(text))
	vs.marks.sttMs = time.Since(turnStart).Milliseconds()
	// Publish before the silence and end-of-turn gates. A held turn never
	// reaches respondToTurn, which is otherwise the only place the user
	// line is shown — so a quiet form or a dropped classifier used to look
	// like speech that was never heard.
	vs.publishTranscript("user", text)

	// Discard any stale speech-start signal belonging to this same chunk's
	// own start (see drainSpeechStart) before guarding any classifier calls
	// below with withSpeechCancel — otherwise the very first guard would
	// immediately misfire as "superseded".
	vs.drainSpeechStart()

	// 1a. Device settings. A pure "switch listening to hold" (and the same
	// for any later catalog entry) is applied and confirmed here, before
	// the silence and addressing gates, so it works while Kodama is
	// thinking, speaking, or a pane is open — and it is not stored as
	// biography. The pending ticker repeats this check before it forces a
	// response.
	candidate := text
	if vs.pendingText != "" {
		candidate = strings.TrimSpace(vs.pendingText + " " + text)
	}
	settingsResult, settingsErr := vs.maybeHandleDeviceSettings(ctx, candidate)
	if settingsErr != nil {
		if settingsResult != settingsApplied {
			vs.abandonSettingsClassifier(settingsErr)
		}
		return settingsErr
	}
	if settingsResult == settingsApplied {
		return nil
	}
	if settingsResult == settingsSuperseded {
		// The user is already talking again. Keep this chunk on the pending
		// turn and do not answer it on its own.
		if vs.pendingSince.IsZero() {
			vs.pendingSince = turnStart
			vs.pendingText = text
		} else {
			vs.pendingText = strings.TrimSpace(vs.pendingText + " " + text)
		}
		return nil
	}

	// The text this turn would carry if it were dispatched now.
	turnText := text
	if vs.pendingText != "" {
		turnText = strings.TrimSpace(vs.pendingText + " " + text)
	}
	vs.ensureTurnSpan(ctx, turnID, len(turnText))

	// Start the reply now, while the gates below decide whether there is
	// one to give (speculation.go). Adopted only if exactly this text is
	// dispatched; a later chunk restarts it, a "not addressed" drops it.
	vs.speculate(ctx, turnText)

	// 1b/1c. Addressed-vs-ambient and end-of-turn gates (turn_gates.go).
	// Listeners ignore room chatter. Donors are normally always addressed,
	// except while a self-portrait form is in front of them: thinking aloud
	// or reacting to an item must not make Kodama offer help.
	//
	// VAD flushed this chunk merely because of a pause, which may be
	// mid-sentence rather than end-of-turn, so a fast semantic classifier
	// judges whether the accumulated turn is complete. A PTT/tap close is
	// an explicit end of turn, and a turn pending longer than
	// maxPendingTurnWait is forced through: neither asks the classifier.
	addr := vs.addressGateFor(ctx)
	pendingSince := vs.pendingSince
	if pendingSince.IsZero() {
		pendingSince = turnStart
	}
	needEOT := !utt.ExplicitEnd() && time.Since(pendingSince) <= maxPendingTurnWait
	if addr != addressGateNone || needEOT {
		vs.publishAgentState("deciding")
	}
	// A question, or a turn the user closed by hand, almost always gets a
	// reply, so its fillers start before the end-of-turn gate decides: a
	// slow classifier otherwise leaves the whole wait silent. Any other
	// chunk waits for the gates, since a filler in a paused thought would
	// talk over it, and a self-portrait form must stay quiet. A listener's
	// question first waits for the speech gate, so a question between
	// visitors ("do you want a coffee?") gets no "Hmm." before the gate
	// holds it back; a gate error answers anyway, so it arms them too.
	early := addr != addressGateQuestionnaire && (utt.ExplicitEnd() || directQuestion(turnText))
	if early && addr == addressGateNone {
		vs.armEarlyFillers(ctx, turnText, turnStart)
	}
	defer vs.dropEarlyFillers()
	var afterAddr func(turnGates)
	if early && addr == addressGateListener {
		afterAddr = func(g turnGates) {
			if g.addressed || g.addrErr != nil {
				vs.armEarlyFillers(ctx, turnText, turnStart)
			}
		}
	}
	gatesStart := time.Now()
	gates := vs.runTurnGates(ctx, text, turnText, addr, needEOT, afterAddr)
	vs.marks.gatesMs = time.Since(gatesStart).Milliseconds()

	switch addr {
	case addressGateQuestionnaire:
		if gates.addrSuperseded {
			slog.Info("questionnaire check superseded by new speech — staying quiet",
				"session", vs.sessionID)
			return nil
		}
		if gates.addrErr != nil {
			vs.publishAgentError(shortAgentError("Could not tell if this needs a reply", gates.addrErr))
			return fmt.Errorf("questionnaire classifier: %w", gates.addrErr)
		}
		// A short question ("should we continue?") is addressed to Kodama
		// even when the silence classifier, biased toward staying quiet,
		// says otherwise.
		if !gates.wantsReply && !directQuestion(text) {
			slog.Info("questionnaire aside — staying silent",
				"session", vs.sessionID, "chars", len(text))
			vs.publishAgentNotice("Heard you, staying quiet — self-portrait form.")
			vs.publishAgentState("heard_but_silent")
			vs.abandonOpenTurn()
			return nil
		}
		if !gates.wantsReply {
			slog.Info("questionnaire question — answering",
				"session", vs.sessionID, "chars", len(text))
		}
	case addressGateListener:
		addressed, classErr := gates.addressed, gates.addrErr
		if gates.addrSuperseded {
			// The user is already talking again — don't trust a
			// cancelled/blank classification either way, just keep going
			// (isAddressed's own default already leans "respond" on a blank
			// reply, so this is mostly a documented no-op, but we're
			// explicit rather than relying on that coincidence).
			slog.Debug("addressing check superseded by new speech — treating as addressed",
				"session", vs.sessionID)
		} else if classErr != nil {
			// A slow or failed gate must not drop a question: answer it.
			// The classifier span already records the error.
			slog.Warn("addressing classifier failed — treating as addressed",
				"session", vs.sessionID, "err", classErr)
			vs.publishAgentNotice(shortAgentError("Could not tell if this was addressed to Kodama, answering", classErr))
		} else if !addressed {
			vs.dropSpeculation("not addressed")
			slog.Info("ambient speech detected — staying silent",
				"session", vs.sessionID, "chars", len(text))
			vs.holdUnaddressed(ctx, turnID, text)
			return nil
		}
	}

	// Accumulate this chunk into the current pending turn. If the turn is
	// incomplete, keep listening: the next chunk is appended to it. The
	// speculation keeps running meanwhile — if no more speech comes, the
	// pending ticker dispatches exactly this text and adopts it.
	if vs.pendingSince.IsZero() {
		vs.pendingSince = turnStart
	}
	vs.pendingText = turnText

	if needEOT {
		complete, classErr := gates.complete, gates.eotErr
		if gates.eotSuperseded {
			// Unlike isAddressed's default, isTurnComplete defaults to
			// "complete" on a blank/cancelled reply — exactly the wrong bias
			// here: new speech starting is direct evidence the prior pause
			// was NOT the end of the turn, so we override the classifier's
			// verdict rather than trust it, and keep pendingText intact for
			// the next (already-arriving) chunk.
			slog.Info("end-of-turn check superseded by new speech — turn stays open",
				"session", vs.sessionID, "pending_chars", len(turnText))
			return nil
		}
		if classErr != nil {
			vs.dropSpeculation("end-of-turn classifier failed")
			vs.publishAgentError(shortAgentError("Could not tell if the turn is finished", classErr))
			return fmt.Errorf("end-of-turn classifier: %w", classErr)
		}
		if !complete {
			slog.Info("turn incomplete — awaiting continuation",
				"session", vs.sessionID, "pending_chars", len(turnText))
			vs.publishAgentNotice("Heard you — waiting in case you're not finished.")
			return nil
		}
	}
	// Turn is complete (or the wait cap was hit) — clear the pending buffer
	// now so a downstream failure below doesn't wedge a future chunk onto
	// stale, already-dispatched text.
	vs.pendingText = ""
	vs.pendingSince = time.Time{}

	return vs.respondToTurn(ctx, prov, turnStart, turnText, "user", true)
}

func (vs *VoiceSession) handleUserText(ctx context.Context, text, kind string) error {
	vs.turnMu.Lock()
	defer vs.turnMu.Unlock()
	if kind == "" {
		kind = "user"
	}
	prov := &provenance.State{}
	vs.publishTranscript("user", text)
	return vs.respondToTurn(ctx, prov, time.Now(), text, kind, true)
}

// holdUnaddressed records speech the addressing gate stayed quiet on. The
// turn is stored as kind "ambient" with addressed=false, with its STT and
// classifier spans, so the session document shows what was heard. The
// client gets agent.held with the text, to offer "answer anyway" (it sends
// the text back on user.text, which skips this gate).
func (vs *VoiceSession) holdUnaddressed(ctx context.Context, turnID, text string) {
	out := NormalizeTurnOutcome(TurnOutcome{Kind: "ambient", Addressed: false})
	if vs.turnSpan != nil {
		vs.turnSpan.SetAttributes(attribute.Bool("kodama.addressed", false))
		vs.finishTurnTrace(vs.turnSpan, &out, turnID)
	} else {
		vs.clearOpenTurn()
	}
	if err := vs.persistTurn(ctx, turnID, text, out, ""); err != nil {
		slog.Error("persist held turn", "session", vs.sessionID, "turn_id", turnID, "err", err)
	}
	vs.publishAgentNotice("Heard you, staying quiet — not addressed to Kodama.")
	vs.publishJSON(map[string]string{
		"type":    "agent.held",
		"turn_id": turnID,
		"text":    text,
	})
	vs.publishAgentState("heard_but_silent")
}

func (vs *VoiceSession) persistSilentTurn(ctx context.Context, userText, kind string) error {
	vs.turnMu.Lock()
	defer vs.turnMu.Unlock()
	turnID := fmt.Sprintf("%s-%d", vs.sessionID[:min(len(vs.sessionID), 8)], time.Now().UnixNano())
	out := NormalizeTurnOutcome(TurnOutcome{Kind: kind, Addressed: false})
	return vs.persistTurn(ctx, turnID, userText, out, "")
}

func (vs *VoiceSession) onHTTPTurn(msg *nats.Msg) {
	var req struct {
		Kind      string `json:"kind"`
		User      string `json:"user"`
		Reply     string `json:"reply"`
		WaitUntil string `json:"wait_until"`
	}
	if err := json.Unmarshal(msg.Data, &req); err != nil {
		_ = msg.Respond([]byte(`{"error":"user required"}`))
		return
	}
	kind := req.Kind
	if kind == "" {
		kind = "user"
	}
	ctx := context.Background()
	before, err := vs.storedTurns(ctx)
	if err != nil {
		respondTurnError(msg, err)
		return
	}
	switch kind {
	case "wait":
		if req.WaitUntil != "idle_nudge" {
			_ = msg.Respond([]byte(`{"error":"wait_until=idle_nudge required"}`))
			return
		}
		vs.publishAgentState("thinking")
		prov := &provenance.State{}
		err = vs.sendIdleNudge(ctx, prov)
		vs.publishAgentState("listening")
	case "scripted":
		user, reply := strings.TrimSpace(req.User), strings.TrimSpace(req.Reply)
		if user == "" || reply == "" {
			_ = msg.Respond([]byte(`{"error":"user and reply required"}`))
			return
		}
		// The API accepts scripted only from the eval token on an eval
		// session, so a voice eval may also set up its lead-in this way.
		err = vs.scriptedExchange(ctx, user, reply)
	case "ambient":
		text := strings.TrimSpace(req.User)
		if text == "" {
			_ = msg.Respond([]byte(`{"error":"user required"}`))
			return
		}
		addressed, classErr := vs.isAddressed(ctx, text)
		if classErr != nil {
			vs.publishAgentError(shortAgentError("Could not tell if this was addressed to Kodama", classErr))
			err = classErr
			break
		}
		if !addressed {
			if perr := vs.persistSilentTurn(ctx, text, "ambient"); perr != nil {
				err = perr
			}
			break
		}
		vs.publishAgentState("thinking")
		err = vs.handleUserText(ctx, text, "ambient")
		vs.publishAgentState("listening")
	default:
		text := strings.TrimSpace(req.User)
		if text == "" {
			_ = msg.Respond([]byte(`{"error":"user required"}`))
			return
		}
		vs.publishAgentState("thinking")
		err = vs.handleUserText(ctx, text, "user")
		vs.publishAgentState("listening")
	}
	if err != nil {
		slog.Error("http turn processing error", "session", vs.sessionID, "err", err)
	}
	turn, terr := vs.turnViewAfter(ctx, before)
	if terr != nil {
		if err != nil {
			terr = err
		}
		respondTurnError(msg, terr)
		return
	}
	b, err := json.Marshal(turn)
	if err != nil {
		respondTurnError(msg, err)
		return
	}
	_ = msg.Respond(b)
}

func respondTurnError(msg *nats.Msg, err error) {
	payload, _ := json.Marshal(map[string]string{"error": err.Error()})
	_ = msg.Respond(payload)
}

// scriptedExchange writes one fixed exchange into the conversation without
// calling the model: the human utterance and Kodama's reply are saved as
// turns and appended to the model's history, and the reply starts the
// background recall job a real reply starts. An eval uses it to set up the
// conversation that precedes the turn it measures.
func (vs *VoiceSession) scriptedExchange(ctx context.Context, user, reply string) error {
	vs.turnMu.Lock()
	defer vs.turnMu.Unlock()
	turnID := vs.mintTurnID(time.Now())
	humanRole, mode := turnRoleAndMode(vs.role)
	base := data.Turn{
		SessionID:  vs.sessionID,
		PresenceID: vs.presenceID,
		ListenerID: vs.listenerID,
		Mode:       mode,
		TurnID:     turnID,
	}
	human, agent := base, base
	human.Role, human.ContentText = humanRole, user
	agent.Role, agent.ContentText = "agent", reply
	vs.saveAndPublishEmbed(ctx, human)
	vs.saveAndPublishEmbed(ctx, agent)
	if vs.deps.Handler != nil {
		if err := vs.deps.Handler.AppendScriptedExchange(ctx, vs.role, vs.sessionID, user, reply); err != nil {
			return err
		}
	}
	vs.noteExchange(user, reply)
	out := NormalizeTurnOutcome(TurnOutcome{Reply: reply, Kind: "scripted", Addressed: true})
	vs.recall.note(recall.RoleListener, user)
	if started := vs.recall.noteReply(reply); started != nil {
		settings := vs.recall.currentSettings()
		out.Recall = &RecallTrace{Mode: settings.EffectiveMode(), Tool: settings.ToolOn(),
			Returned: []string{}, Loaded: []string{}, Started: started}
	}
	return vs.persistTurn(ctx, turnID, user, out, "")
}

func (vs *VoiceSession) persistGuardrails(ctx context.Context, st guardrails.State) error {
	vs.guardrails = st
	if vs.deps.Sessions == nil {
		return nil
	}
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("marshal guardrails: %w", err)
	}
	return vs.deps.Sessions.SetGuardrails(ctx, vs.sessionID, string(b))
}

// storedTurns counts the session's stored turns.
func (vs *VoiceSession) storedTurns(ctx context.Context) (int, error) {
	if vs.deps.Sessions == nil {
		return 0, errors.New("no session store")
	}
	sess, err := vs.deps.Sessions.Get(ctx, vs.sessionID)
	if err != nil {
		return 0, err
	}
	return len(sess.Turns), nil
}

// turnViewAfter is the newest stored turn, as the API returns it. It fails when
// nothing was stored since the count was before: the newest turn is then an
// earlier one, and returning it would pass an old answer off as this turn's.
func (vs *VoiceSession) turnViewAfter(ctx context.Context, before int) (SessionTurn, error) {
	sess, err := vs.deps.Sessions.Get(ctx, vs.sessionID)
	if err != nil {
		return SessionTurn{}, err
	}
	if len(sess.Turns) <= before {
		return SessionTurn{}, errors.New("the turn was not stored")
	}
	return SessionTurnFromRecord(sess.Turns[len(sess.Turns)-1], len(sess.Turns))
}

// respondToTurn runs the agent pipeline — persist the human turn, call the
// LLM, persist/publish/speak the reply — for one fully-assembled turnText.
//
// This is split out of processTurn so it can be invoked from two places:
//   - processTurn itself, once isTurnComplete/maxPendingTurnWait judges the
//     accumulated pendingText a finished turn;
//   - Run's pending-turn watchdog, which force-dispatches a still-pending
//     turn if the speaker falls silent (no further VAD chunks at all) before
//     either of those ever resolves it — otherwise that speech would simply
//     be lost rather than answered.
func (vs *VoiceSession) respondToTurn(ctx context.Context, prov *provenance.State, turnStart time.Time, turnText string, kind string, addressed bool) error {
	prov.Reset()
	if kind == "" {
		kind = "user"
	}
	turnID := vs.openTurnID
	if turnID == "" {
		turnID = vs.mintTurnID(turnStart)
	}
	turnCtx, turnSpan := vs.ensureTurnSpan(ctx, turnID, len(turnText))
	timing := vs.marks.timing(turnStart)
	vs.marks = turnMarks{}
	vs.turnRecall = nil

	humanRole, mode := turnRoleAndMode(vs.role)
	userConvID := vs.saveAndPublishEmbed(ctx, data.Turn{
		SessionID:   vs.sessionID,
		PresenceID:  vs.presenceID,
		ListenerID:  vs.listenerID,
		Mode:        mode,
		Role:        humanRole,
		ContentText: turnText,
		TurnID:      turnID,
	})
	vs.recall.note(recall.RoleListener, turnText)
	if userConvID != "" {
		turnSpan.SetAttributes(attribute.String("kodama.conversation.user_id", userConvID))
	}
	vs.publishTurnStarted(turnID, turnText)

	guardInCtx, inSpan := telemetry.Tracer().Start(turnCtx, "kodama.guardrail.input", trace.WithAttributes(
		attribute.String("kodama.operation", "guardrail"),
	))
	skip, segs, gate, next := guardrails.Input(turnText, vs.guardrails)
	inSpan.SetAttributes(
		attribute.String("kodama.gate.input", gate.Input),
		attribute.String("kodama.gate.output", gate.Output),
		attribute.String("kodama.kdl_id", gate.KDLID),
	)
	telemetry.AttachIO(guardInCtx, map[string]any{"user": turnText}, map[string]any{
		"skip":     skip,
		"segments": segs,
		"gate":     gate,
	})
	inSpan.End()
	if err := vs.persistGuardrails(ctx, next); err != nil {
		failed := TurnOutcome{}
		vs.finishTurnTrace(turnSpan, &failed, turnID)
		slog.Error("persist guardrails", "session", vs.sessionID, "err", err)
		return err
	}
	if skip {
		out := NormalizeTurnOutcome(TurnOutcome{
			Reply:     guardrails.Spoken(segs, ""),
			Segments:  segs,
			Gate:      gate,
			Kind:      kind,
			Addressed: addressed,
		})
		vs.finishTurnTrace(turnSpan, &out, turnID)
		if perr := vs.persistTurn(ctx, turnID, turnText, out, ""); perr != nil {
			slog.Error("persist turn.completed", "session", vs.sessionID, "turn_id", turnID, "err", perr)
			vs.publishTurnFailed(turnID, perr.Error())
			return perr
		}
		if out.Reply != "" {
			vs.publishTranscript("agent", out.Reply)
		}
		vs.publishTurnCompleted(turnID, out)
		return nil
	}

	sc := vs.sessionContext()
	spec := vs.takeSpeculation(turnText)

	runCtx, cancelRun := context.WithTimeout(turnCtx, llmRunTimeout(vs.textMode))
	defer cancelRun()
	var checkInterrupted func() bool
	if !vs.textMode {
		runCtx, checkInterrupted = vs.withSpeechCancel(runCtx)
	} else {
		checkInterrupted = func() bool { return false }
	}

	// Audio for this turn — fillers while the reply is prepared, then the
	// reply — goes through one speaker (speaker.go). It closes on return.
	var sp *turnSpeaker
	var fillers *fillerPlan
	if !vs.textMode {
		replyReady := spec != nil && spec.isDone() && spec.err == nil
		sp, fillers = vs.takeEarlyFillers(turnText)
		if sp == nil {
			sp = vs.newTurnSpeaker(ctx)
			fillers = vs.startFillers(sp, turnStart, replyReady)
		} else if replyReady {
			fillers.replyReady()
		}
		sp.setTurn(turnID)
		defer sp.close()
		defer fillers.stop()
	}
	onTool := func(name string, args map[string]any) {
		fillers.onTool(name)
		vs.publishToolCalled(name, args)
	}

	adviceCtx, cancelAdvice := context.WithCancel(turnCtx)
	defer cancelAdvice()
	advice := vs.startAdvice(adviceCtx, turnText)

	enforceProvenance := vs.role != "donor"
	adopted := false
	replyStart := time.Now()
	var turnRecall *RecallTrace
	// A tour beat is this turn's reply as written, with no model call (tour.go).
	out, tourBeat := vs.tourTurn(turnCtx, turnText)
	if tourBeat {
		if spec != nil {
			vs.discardSpeculation(spec, "tour beat")
			spec = nil
		}
		fillers.replyReady()
	}
	if spec != nil {
		var err error
		out, adopted, err = vs.adoptSpeculation(runCtx, spec, fillers, vs.publishToolCalled, vs.sendRevealCard)
		if err != nil && !checkInterrupted() {
			return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
		}
		if adopted {
			// The adopted reply was assembled when the speculation started:
			// its recall record and its head start are this turn's.
			turnRecall = spec.recall
			timing.SpeculationAdopted = true
			timing.SpeculationHeadStartMs = replyStart.Sub(spec.started).Milliseconds()
			timing.CollectMs = spec.collectMs
		}
	}
	if !adopted && !tourBeat && runCtx.Err() == nil {
		collectStart := time.Now()
		// The waiting recall runs under the reply's deadline and stops, like
		// the reply, when the listener starts speaking again.
		mat, err := vs.collectTurn(runCtx, promptctx.KindLive, turnText)
		if err != nil && !checkInterrupted() {
			return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
		}
		turnRecall = vs.turnRecall
		timing.CollectMs = time.Since(collectStart).Milliseconds()
		if err == nil {
			out, err = RunTextTurn(runCtx, TextTurnParams{
				Runner:            vs.runnerForRole(vs.role),
				SessionContext:    sc,
				UserText:          turnText,
				ADKUserKey:        "recipient",
				ADKSessionKey:     vs.sessionID,
				EnforceProvenance: enforceProvenance,
				OnReveal:          vs.sendRevealCard,
				OnTool:            onTool,
				Mat:               mat,
				PromptRef:         vs.promptRef(),
				TextCitePages:     turnRecall.loaded(),
			})
			if err != nil && !checkInterrupted() {
				return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
			}
		}
	}
	turnSpan.SetAttributes(attribute.Bool("kodama.speculation.adopted", adopted))
	out.Recall = turnRecall
	timing.ReplyMs = time.Since(replyStart).Milliseconds()
	timing.LLTTTFTMs, timing.LLMTotalMs = out.LLTTTFTMs, out.LLMTotalMs
	if turnRecall != nil && turnRecall.Wait != nil {
		timing.RecallWaitMs = turnRecall.Wait.Ms
	}
	out.Timing = &timing
	if vs.role == "donor" {
		// Runs on return, after noteOnboardingSpeech below, so a frontier
		// that just moved into the questionnaire still reaches the app
		// when the reply is silent.
		defer vs.publishOnboardingProgress(ctx)
	}
	if checkInterrupted != nil && checkInterrupted() {
		// The listener spoke again while the reply was prepared: none of it
		// was heard, but what the run stored of it is in the history.
		timing.Interrupted = true
		timing.Heard = &ReplyCut{TurnID: turnID, Reason: "speech", At: time.Now(), Chunk: -1, SpeechChars: len(sanitizeForSpeech(out.Reply))}
		vs.trimToHeard(ctx, vs.sessionID, out.InvocationID, out.Reply, "", timing.Heard)
		vs.finishTurnTrace(turnSpan, &out, turnID)
		slog.Info("reply generation interrupted — user started speaking",
			"session", vs.sessionID, "llm_total_ms", out.LLMTotalMs)
		if out.Reply != "" {
			vs.publishTranscript("agent", out.Reply)
		}
		vs.publishAgentNotice("Reply cancelled — speech started again before Kodama finished.")
		return nil
	}
	gateStart := time.Now()
	if err := vs.gateReply(turnCtx, turnSpan, turnID, turnText, kind, addressed, enforceProvenance, advice, &out); err != nil {
		return err
	}
	timing.OutputGatesMs = time.Since(gateStart).Milliseconds()
	// The reply now exists as text. A background recall job starts from it
	// here, before the reply is stored or spoken; nothing waits for it.
	if started := vs.recall.noteReply(out.Reply); started != nil && out.Recall != nil {
		out.Recall.Started = started
	}
	if err := vs.storeGuardedReply(ctx, out.Reply); err != nil {
		return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
	}
	timing.PathMs = time.Since(turnStart).Milliseconds()
	stampTraceID(turnSpan, &out)
	photo := vs.choosePhoto(&out)
	if perr := vs.persistTurn(ctx, turnID, turnText, out, ""); perr != nil {
		vs.finishTurnTrace(turnSpan, &out, turnID)
		slog.Error("persist turn.completed", "session", vs.sessionID, "turn_id", turnID, "err", perr)
		vs.publishTurnFailed(turnID, perr.Error())
		return perr
	}
	vs.noteExchange(turnText, out.Reply)
	if out.Reply == "" && len(out.ToolCalls) == 0 && !out.Abstained {
		// Text-mode graders wait on turn.completed; always emit it even when
		// provenance stripped every token (otherwise eval hangs until timeout).
		if vs.textMode {
			vs.publishTurnCompleted(turnID, out)
		} else {
			slog.Warn("agent produced no reply", "session", vs.sessionID, "turn_id", turnID)
			vs.publishAgentNotice("Kodama produced no reply.")
		}
		vs.finishTurnTrace(turnSpan, &out, turnID)
		return nil
	}

	for _, p := range out.CitePaths {
		prov.RecordCite(p)
	}

	slog.Info("agent reply",
		"session", vs.sessionID,
		"cited", prov.HasCitation(),
		"llm_ttft_ms", out.LLTTTFTMs,
		"llm_total_ms", out.LLMTotalMs,
		"reply_chars", len(out.Reply),
	)
	if out.Reply != "" {
		vs.publishTranscript("agent", out.Reply)
	}
	vs.revealPhoto(photo)
	vs.publishTurnCompleted(turnID, out)
	vs.noteListenerMiss(ctx, sc, turnText, out)

	agentConvID := vs.saveAndPublishEmbed(ctx, data.Turn{
		SessionID:   vs.sessionID,
		PresenceID:  vs.presenceID,
		ListenerID:  vs.listenerID,
		Mode:        mode,
		Role:        "agent",
		ContentText: out.Reply,
		TurnID:      turnID,
	})
	if agentConvID != "" {
		turnSpan.SetAttributes(attribute.String("kodama.conversation.agent_id", agentConvID))
	}
	if vs.role == "donor" {
		noteOnboardingSpeech(ctx, sc, &vs.onboardingSpokenNodeID)
	}

	if vs.textMode {
		vs.finishTurnTrace(turnSpan, &out, turnID)
		totalMs := time.Since(turnStart).Milliseconds()
		slog.Info("turn.latency",
			"session", vs.sessionID,
			"llm_ttft_ms", out.LLTTTFTMs,
			"llm_total_ms", out.LLMTotalMs,
			"send_ms", 0,
			"total_ms", totalMs,
			"text_mode", true,
		)
		return nil
	}

	speechText := sanitizeForSpeech(out.Reply)
	if speechText == "" {
		vs.finishTurnTrace(turnSpan, &out, turnID)
		vs.publishAgentNotice("Kodama's reply had nothing to speak.")
		return nil
	}

	// The reply is ready: no filler may start after this point. One already
	// being sent finishes first, so the client hears it before the reply.
	fillersPlayed := fillers.stop()
	_, fillerAt := sp.spoke()
	if sp.wasInterrupted() {
		// Nothing of the reply was heard.
		timing.Interrupted = true
		timing.Heard = &ReplyCut{TurnID: turnID, Reason: "barge-in", At: time.Now(), Chunk: -1, SpeechChars: len(speechText)}
		vs.trimToHeard(ctx, vs.sessionID, out.InvocationID, out.Reply, speechText, timing.Heard)
		vs.finishTurnTrace(turnSpan, &out, turnID)
		slog.Info("reply dropped — barge-in during a filler", "session", vs.sessionID)
		return nil
	}

	speakStart := time.Now()
	firstAudio, err := vs.speakReply(turnCtx, sp, speechText)
	// On the voice track the turn lasts until its reply has been heard,
	// so a barge-in anywhere in it is this turn's, with its cursor.
	sp.waitPlayed(turnCtx)
	if err != nil {
		vs.finishTurnTrace(turnSpan, &out, turnID)
		slog.Error("tts synthesis failed", "err", err)
		// A notice, not agent.error: the reply text is already in the
		// transcript, and the installed app copies agent.error into that
		// transcript as if Kodama had said it.
		vs.publishAgentNotice(shortAgentError("TTS synthesis failed", err))
		return nil
	}
	speakMs := time.Since(speakStart).Milliseconds()

	// first_audio_ms is what the listener waits through in silence: from
	// the end of their speech to the first clip, a filler included.
	var replyAudioMs, firstAudioMs int64
	if !firstAudio.IsZero() {
		replyAudioMs = firstAudio.Sub(turnStart).Milliseconds()
		firstAudioMs = replyAudioMs
	}
	if !fillerAt.IsZero() && fillersPlayed > 0 {
		firstAudioMs = fillerAt.Sub(turnStart).Milliseconds()
	}
	// The turn document was stored before the reply was spoken, so these
	// reach the trace record only (kodama.turn.record).
	timing.FirstAudioMs, timing.ReplyAudioMs = firstAudioMs, replyAudioMs
	timing.SpeakMs, timing.Fillers = speakMs, fillersPlayed

	if sp.close() {
		timing.Interrupted = true
		timing.Heard = sp.replyCut()
		vs.trimToHeard(ctx, vs.sessionID, out.InvocationID, out.Reply, speechText, timing.Heard)
		vs.finishTurnTrace(turnSpan, &out, turnID)
		slog.Info("reply interrupted by barge-in — stopping",
			"session", vs.sessionID, "speak_ms", speakMs)
		return nil
	}
	vs.finishTurnTrace(turnSpan, &out, turnID)

	totalMs := time.Since(turnStart).Milliseconds()
	slog.Info("turn.latency",
		"session", vs.sessionID,
		"llm_ttft_ms", out.LLTTTFTMs,
		"llm_total_ms", out.LLMTotalMs,
		"send_ms", speakMs,
		"total_ms", totalMs,
		"first_audio_ms", firstAudioMs,
		"reply_audio_ms", replyAudioMs,
		"fillers", fillersPlayed,
		"speculation_adopted", adopted,
		"path_ms", timing.PathMs,
		"recall_mode", out.Recall.mode(),
		"recall_wait_ms", timing.RecallWaitMs,
		"recall_pages", len(out.Recall.loaded()),
	)
	vs.publishMetrics(out.LLTTTFTMs, out.LLMTotalMs, speakMs, totalMs)
	return nil
}

// unmuteAfterPlayback re-enables VAD capture, but not immediately — it holds
// the mute for the estimated client-side playback duration of audioOut (plus
// ttsPlaybackMargin) so the agent doesn't hear its own reply as speaker→mic
// echo and mistake it for a new user utterance. Falls back to an immediate
// unmute if AudioMuteFor isn't wired (e.g. VAD disabled).
func (vs *VoiceSession) unmuteAfterPlayback(audioOut []byte) {
	if vs.deps.AudioMuteFor != nil {
		vs.deps.AudioMuteFor(audio.PlaybackDuration(audioOut) + ttsPlaybackMargin)
		return
	}
	if vs.deps.AudioMute != nil {
		vs.deps.AudioMute(false)
	}
}

// sendTtsAudio splits audioOut into ttsChunkSize-byte chunks and publishes each
// as a reliable "tts.audio" data-channel message.
//
// Payload format per message: [uint32 offset big-endian][uint32 total big-endian][chunk bytes]
//
// The client accumulates chunks by offset and plays the audio once all bytes
// have arrived (i.e. received == total).
//
// ctx is checked between chunks so a barge-in (see withBargeInCancel) stops
// any remaining chunks from being sent rather than finishing a reply the
// user has already talked over. Returns true if sending was stopped early
// because ctx was cancelled (as opposed to completing normally or aborting
// due to a publish error).
func (vs *VoiceSession) sendTtsAudio(ctx context.Context, audioOut []byte) bool {
	total := len(audioOut)
	chunks := (total + ttsChunkSize - 1) / ttsChunkSize
	for i, start := 0, 0; start < total; i, start = i+1, start+ttsChunkSize {
		end := start + ttsChunkSize
		if end > total {
			end = total
		}
		if ctx.Err() == nil {
			if wait := vs.ttsPace.reserve(end-start, time.Now()); wait > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(wait):
				}
			}
		}
		if ctx.Err() != nil {
			slog.Info("tts send interrupted — aborting remaining chunks",
				"session", vs.sessionID, "chunk", i, "total", total)
			return true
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
			return false
		}
	}
	slog.Info("tts audio sent to client",
		"session", vs.sessionID, "wav_bytes", total, "chunks", chunks)
	return false
}

// ttsSendRate and ttsSendBurst pace tts.audio. Sent as one burst (a reply
// is 150-500 KB, about 9 Mbit/s on 14 Nov 2026), LiveKit dropped single
// chunks on the way to the listener: its SFU gives each write to a
// subscriber's reliable channel 50 ms and drops the message when that
// times out and the subscriber reads below a threshold. One missing chunk
// left the reply incomplete, so it never played. At 400 KB/s after a
// 32 KB burst, a 300 KB reply takes about 0.7 s to send.
const (
	ttsSendRate  = 400_000
	ttsSendBurst = 32 * 1024
)

// ttsPacer keeps tts.audio to ttsSendRate for the whole session: a token
// bucket of ttsSendBurst bytes refilled at ttsSendRate. A turn sends several
// clips back to back (a filler, then the reply sentence by sentence); paced
// one clip at a time, each clip would start with a fresh burst and the turn
// could go out faster than LiveKit delivers without dropping a chunk. The
// zero value starts with a full bucket.
type ttsPacer struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

// refillLocked brings the bucket up to now.
func (p *ttsPacer) refillLocked(now time.Time) {
	if p.last.IsZero() {
		p.tokens = ttsSendBurst
	} else if now.After(p.last) {
		p.tokens += now.Sub(p.last).Seconds() * ttsSendRate
		if p.tokens > ttsSendBurst {
			p.tokens = ttsSendBurst
		}
	}
	if now.After(p.last) {
		p.last = now
	}
}

// reserve takes n bytes from the bucket and returns how long to wait before
// sending them.
func (p *ttsPacer) reserve(n int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refillLocked(now)
	p.tokens -= float64(n)
	return p.waitFor(p.tokens)
}

// estimate is how long sending n more bytes from now would take, without
// taking them.
func (p *ttsPacer) estimate(n int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refillLocked(now)
	return p.waitFor(p.tokens - float64(n))
}

func (p *ttsPacer) waitFor(tokens float64) time.Duration {
	if tokens >= 0 {
		return 0
	}
	return time.Duration(-tokens / ttsSendRate * float64(time.Second))
}

// publishDataPacket wraps Room.LocalParticipant.PublishDataPacket with
// dataPublishTimeout so a stalled network connection can never block the
// calling goroutine indefinitely (see dataPublishTimeout for why this
// matters). The underlying SDK call has no cancellation hook, so on timeout
// this abandons the in-flight call rather than truly cancelling it — that's
// an acceptable trade-off since the alternative is wedging the whole turn
// (and the client's UI state) forever.
func (vs *VoiceSession) publishDataPacket(pck lksdk.DataPacket) error {
	if vs.packetSink != nil {
		return vs.packetSink(pck)
	}
	if vs.deps.Room == nil {
		return nil
	}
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
func (vs *VoiceSession) saveAndPublishEmbed(ctx context.Context, t data.Turn) string {
	if vs.deps.Handler == nil || vs.deps.Handler.conversations == nil {
		return ""
	}
	id, err := vs.deps.Handler.conversations.Save(ctx, t)
	if err != nil {
		slog.Warn("failed to save conversation turn", "err", err)
		return ""
	}
	if vs.deps.JS != nil {
		if err := queue.PublishEmbed(ctx, vs.deps.JS, queue.EmbedConvSubject, id); err != nil {
			slog.Warn("failed to publish embed job", "id", id, "err", err)
		}
	}
	return id
}

// maybePublishMaintainJob sends a memorome.maintain.session message after session
// end, for both donor and listener sessions. The maintainer always writes the
// immutable raw transcript (raw/transcripts/session-<id>.md) for every session,
// and additionally runs the LLM compiled-page maintainer — for donor sessions this
// is exactly how their interview turns become the person's compiled memorome content.
func (vs *VoiceSession) maybePublishMaintainJob(ctx context.Context) {
	if !vs.startsMemorizerJob() || vs.deps.JS == nil {
		return
	}
	if err := queue.PublishMaintain(ctx, vs.deps.JS, vs.sessionID); err != nil {
		slog.Warn("failed to publish memorome maintain job", "session", vs.sessionID, "err", err)
	}
}

// startsMemorizerJob reports whether this session hands itself to the
// memorizer when it ends. A text session never does. Nor does a session of
// a presence with memorizer_jobs=off: an evaluation run must not have
// memorizer calls queueing behind the next trial's reply model. The
// pipeline also refuses such a session if the scanner finds it.
func (vs *VoiceSession) startsMemorizerJob() bool {
	if vs.textMode {
		return false
	}
	vs.mu.Lock()
	off := vs.deps.MemorizerJobsOff
	vs.mu.Unlock()
	if off {
		slog.Info("memorizer jobs are off for this presence; none started", "session", vs.sessionID)
	}
	return !off
}

// withSignalCancel returns a child of ctx that is cancelled the instant sig
// fires, plus a check function that must be called exactly once, after the
// guarded call returns, to (a) stop the internal watcher goroutine and
// (b) report whether cancellation was actually caused by sig (as opposed to
// the call simply finishing normally, timing out on its own, or ctx itself
// ending). If sig is nil, this is a no-op passthrough.
//
// This is the shared plumbing behind withSpeechCancel (interrupting
// in-flight "is this turn/utterance complete?" classifier calls the moment
// the user starts talking again) and withBargeInCancel (interrupting an
// in-flight/about-to-play TTS reply the moment the user talks over the
// agent). In both cases, letting the guarded call run to completion after
// the signal fires would be pointless — its eventual answer is already
// moot — so callers treat a superseded call as neither "yes" nor "no" and
// override its result explicitly, rather than trusting whatever its normal
// default-on-blank-reply fallback happens to say.
func withSignalCancel(ctx context.Context, sig <-chan struct{}) (context.Context, func() bool) {
	if sig == nil {
		return ctx, func() bool { return false }
	}
	child, cancel := context.WithCancel(ctx)
	var superseded atomic.Bool
	stop := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-sig:
			superseded.Store(true)
			cancel()
		case <-stop:
		}
	}()
	var stopped atomic.Bool
	check := func() bool {
		if stopped.CompareAndSwap(false, true) {
			close(stop)
			cancel()
		}
		// Wait for the watcher to go. One still waiting to be scheduled could
		// take the next signal on sig, meant for the guard that follows.
		<-exited
		return superseded.Load()
	}
	return child, check
}

// withSpeechCancel guards a call against being superseded by the VAD
// reporting that the user has resumed speaking (deps.SpeechStartCh) — see
// withSignalCancel. Used around isAddressed/isTurnComplete and the main LLM
// reply generation, all of which are full LLM round trips that can become
// stale mid-flight.
func (vs *VoiceSession) withSpeechCancel(ctx context.Context) (context.Context, func() bool) {
	return withSignalCancel(ctx, vs.deps.SpeechStartCh)
}

// withBargeInCancel guards a call against being superseded by the VAD
// detecting a deliberate interruption while the agent is speaking
// (deps.BargeInCh) — see withSignalCancel. Used around sending the
// synthesised TTS audio, so a barge-in stops any remaining chunks from being
// sent rather than finishing a reply the user has already talked over.
func (vs *VoiceSession) withBargeInCancel(ctx context.Context) (context.Context, func() bool) {
	return withSignalCancel(ctx, vs.deps.BargeInCh)
}

// drainSpeechStart discards any signal already buffered on deps.SpeechStartCh.
// A signal fired for the very utterance processTurn is currently handling
// (its own idle→speaking transition, from before it paused and flushed) would
// otherwise still be sitting in the channel and immediately — and incorrectly
// — trip the very next withSpeechCancel watcher as "superseded by new
// speech". Callers must drain once per chunk, after confirming a real
// (non-empty) transcript, before setting up any withSpeechCancel guard for
// that chunk, so only speech that starts *during* this chunk's classifier
// calls counts as supersession.
func (vs *VoiceSession) drainSpeechStart() {
	if vs.deps.SpeechStartCh == nil {
		return
	}
	select {
	case <-vs.deps.SpeechStartCh:
	default:
	}
}

// isAddressed uses a fast single-turn LLM call to determine whether the
// transcribed text is directed at Kodama (requiring a response) or is
// ambient / unrelated conversation.
//
// The classifier prompt is intentionally terse to minimise latency. It expects
// a one-word reply: "respond" or "silent". Any other reply defaults to "respond"
// so we err on the side of engaging rather than staying silent.
// questionnaireSpeechWantsReply decides whether speech during the
// self-portrait form needs an answer. A blank or unsure classification stays
// silent. A failed model call returns an error so the caller can surface it
// instead of pretending the donor was not addressing Kodama.
func (vs *VoiceSession) questionnaireSpeechWantsReply(ctx context.Context, text string) (bool, error) {
	reply, err := vs.classifyQuestionnaire(ctx, text)
	if err != nil {
		return false, err
	}
	slog.Debug("questionnaire silence classifier", "session", vs.sessionID, "result", reply)
	return questionnaireClassifierWantsReply(reply), nil
}

// failOpenTurn persists an empty reply with the error, publishes turn.failed,
// and does not publish turn.completed.
func (vs *VoiceSession) failOpenTurn(ctx context.Context, turnSpan trace.Span, turnID, turnText, kind string, addressed bool, cause error) error {
	failed := TurnOutcome{Kind: kind, Addressed: addressed}
	telemetry.Fail(turnSpan, cause)
	vs.finishTurnTrace(turnSpan, &failed, turnID)
	if perr := vs.persistTurn(ctx, turnID, turnText, failed, cause.Error()); perr != nil {
		slog.Error("persist turn.failed", "session", vs.sessionID, "turn_id", turnID, "err", perr)
		return perr
	}
	vs.publishTurnFailed(turnID, cause.Error())
	vs.publishAgentError(shortAgentError("Kodama could not reply", cause))
	return cause
}

func (vs *VoiceSession) storeGuardedReply(ctx context.Context, reply string) error {
	if vs == nil || vs.deps.Handler == nil {
		return nil
	}
	return vs.deps.Handler.StoreGuardedReply(ctx, vs.role, vs.sessionID, reply)
}

// gateReply runs the uncited-claim scores, the KDL-01 output gate, and the
// greeting pack. An uncited-claim or greeting classifier error marks
// kodama.guardrail.output and fails the turn. An advice classifier error is
// recorded on that span and the KDL-01 topic falls back to the keyword lists.
func (vs *VoiceSession) gateReply(ctx context.Context, turnSpan trace.Span, turnID, turnText, kind string, addressed, enforce bool, advice *adviceCall, out *TurnOutcome) error {
	guardCtx, outSpan := telemetry.Tracer().Start(ctx, "kodama.guardrail.output", trace.WithAttributes(
		attribute.String("kodama.operation", "guardrail"),
	))
	draftReply := out.Reply
	draftSegs := append([]guardrails.Segment(nil), out.Segments...)
	attach := func() {
		telemetry.AttachIO(guardCtx, map[string]any{
			"user":     turnText,
			"reply":    draftReply,
			"segments": draftSegs,
		}, map[string]any{
			"reply":    out.Reply,
			"segments": out.Segments,
			"gate":     out.Gate,
		})
	}
	if err := vs.applyUncitedClaim(guardCtx, turnText, out); err != nil {
		telemetry.Fail(outSpan, err)
		attach()
		outSpan.End()
		return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
	}
	topic, err := vs.adviceTopic(guardCtx, advice, turnText)
	if err != nil {
		outSpan.RecordError(fmt.Errorf("advice classifier, keyword fallback: %w", err))
	}
	held := out.Gate
	out.Segments, out.Gate, out.Reply = guardrails.OutputTopic(topic, out.Segments, out.Reply)
	out.Reply = declineInsteadOfLimit(topic, out.Segments, out.Reply)
	if held.Output == guardrails.GateTemplate && out.Gate.Output == guardrails.GateAllow {
		out.Gate = held
	}
	if gate, next := guardrails.Escalate(out.Gate, vs.guardrails); gate.Escalation != "" {
		out.Gate = gate
		if err := vs.persistGuardrails(ctx, next); err != nil {
			telemetry.Fail(outSpan, err)
			attach()
			outSpan.End()
			return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
		}
	}
	if err := vs.applyGreetingPack(guardCtx, turnText, out); err != nil {
		outSpan.SetAttributes(
			attribute.String("kodama.gate.output", out.Gate.Output),
			attribute.String("kodama.kdl_id", out.Gate.KDLID),
		)
		telemetry.Fail(outSpan, err)
		attach()
		outSpan.End()
		return vs.failOpenTurn(ctx, turnSpan, turnID, turnText, kind, addressed, err)
	}
	out.Kind = kind
	out.Addressed = addressed
	outSpan.SetAttributes(
		attribute.String("kodama.gate.output", out.Gate.Output),
		attribute.String("kodama.kdl_id", out.Gate.KDLID),
		attribute.String("kodama.gate.topic", out.Gate.Topic),
		attribute.String("kodama.gate.escalation", out.Gate.Escalation),
	)
	attach()
	outSpan.End()
	return nil
}

// pendingSettingsAllowsReply reports whether a waited-out pending turn should
// go to the interviewer. A settings classifier error does not.
func (vs *VoiceSession) pendingSettingsAllowsReply(ctx context.Context, turnText string) bool {
	settingsResult, err := vs.maybeHandleDeviceSettings(ctx, turnText)
	if err != nil {
		slog.Error("device settings command failed", "session", vs.sessionID, "err", err)
		if settingsResult != settingsApplied {
			vs.abandonSettingsClassifier(err)
		}
		return false
	}
	if settingsResult == settingsSuperseded || settingsResult == settingsApplied {
		return false
	}
	return true
}

func (vs *VoiceSession) abandonSettingsClassifier(err error) {
	vs.publishAgentError(shortAgentError("Could not classify that device setting", err))
	vs.pendingText = ""
	vs.pendingSince = time.Time{}
}

// questionnaireClassifierWantsReply is true only for an explicit "respond".
// Anything else, including an empty classifier reply, stays silent.
func questionnaireClassifierWantsReply(classifierReply string) bool {
	reply := strings.ToLower(strings.TrimSpace(classifierReply))
	return strings.HasPrefix(reply, "respond")
}

// directQuestion reports a short question put to Kodama, such as
// "should we continue?". Reading a long instrument item aloud is not one:
// those run well past this length.
func directQuestion(text string) bool {
	t := strings.TrimSpace(text)
	if !strings.Contains(t, "?") {
		return false
	}
	return len([]rune(t)) <= 180
}

func (vs *VoiceSession) isAddressed(ctx context.Context, text string) (bool, error) {
	// Asking for the tour, or to go on with it, is always for Kodama (tour.go).
	tour := vs.startTourCheck(ctx, text)
	if tour.ruled() {
		return true, nil
	}
	reply, err := vs.classifyAddressing(ctx, text)
	if (err != nil || !addressingWantsReply(reply)) && tour.wanted() {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	slog.Debug("addressing classifier", "session", vs.sessionID, "result", reply)

	// Default to "respond" — it is better to respond unnecessarily than to
	// ignore a genuine question. Only explicitly stay silent on "silent".
	return addressingWantsReply(reply), nil
}

func addressingWantsReply(reply string) bool {
	return !strings.HasPrefix(strings.ToLower(reply), "silent")
}

// isTurnComplete uses a fast single-turn LLM call to decide whether the
// speaker's turn — the text accumulated so far across one or more
// VAD-flushed speech chunks separated by pauses (see processTurn's
// pendingText) — is a complete thought that warrants a response now, or
// whether the speaker is mid-sentence, trailing off, or otherwise likely to
// keep talking after this pause.
//
// This is the semantic end-of-turn gate: VAD's EndSilenceFrames only tells us
// the user paused, not that they're done, so relying on silence duration
// alone either responds too eagerly (cutting people off mid-thought) or
// requires an uncomfortably long fixed pause for everyone. Classifying the
// transcript itself lets short natural pauses pass silently while still
// responding promptly to genuinely finished statements/questions.
//
// The prompt is intentionally terse to minimise latency, expecting a single
// word reply: "complete" or "continue". Any other/ambiguous reply defaults
// to "complete" — better to respond a little early than leave the speaker
// waiting in silence indefinitely; processTurn's maxPendingTurnWait is a
// second, independent safety net against the same failure mode.
func (vs *VoiceSession) isTurnComplete(ctx context.Context, text string) (bool, error) {
	reply, err := vs.classifyTurnComplete(ctx, text)
	if err != nil {
		return false, err
	}
	slog.Debug("end-of-turn classifier", "session", vs.sessionID, "result", reply)

	// Default to "complete" — see the doc comment above for the rationale.
	return turnIsComplete(reply), nil
}

func turnIsComplete(reply string) bool {
	return !strings.HasPrefix(strings.ToLower(reply), "continue")
}

// runClassifier asks the classifier client for id for a short decision.
// The system text is only the gate prompt: no presence prompt, no tools, no
// session history. A cancelled context (the user started speaking again)
// returns an empty reply and no error so the caller can treat it as
// superseded. Any other model failure is returned so a quota or auth error
// is not mistaken for an intentional "silent".
func (vs *VoiceSession) runClassifier(ctx context.Context, id, prompt, userText string, schema *genai.Schema) (string, error) {
	llm, settings, err := vs.classifierClient(id)
	if err != nil {
		return "", err
	}
	if llm == nil {
		return "", fmt.Errorf("classifier %s: model unavailable", id)
	}
	if ctx.Err() != nil {
		return "", nil
	}
	classifyCtx, cancel := context.WithTimeout(usage.WithComponent(ctx, "classifier"), 8*time.Second)
	defer cancel()

	temp := float32(settings.Temperature)
	cfg := &genai.GenerateContentConfig{
		MaxOutputTokens:   int32(settings.MaxTokens),
		Temperature:       &temp,
		SystemInstruction: genai.NewContentFromText(strings.TrimSpace(prompt), genai.RoleUser),
	}
	if err := applyClassifierThinking(cfg, settings.ThinkingEffort); err != nil {
		return "", err
	}
	if schema != nil {
		cfg.ResponseMIMEType = "application/json"
		cfg.ResponseSchema = schema
	}
	req := &adkmodel.LLMRequest{
		Contents: []*genai.Content{
			genai.NewContentFromText(userText, genai.RoleUser),
		},
		Config: cfg,
	}

	var replyBuf bytes.Buffer
	var runErr error
	var in, out, cached int32
	// Classifier calls were never recorded, so guard spend was invisible on
	// the presence summary. Each id is its own component ("classifier.uncited-claim").
	defer func() {
		usage.Record(usage.WithComponent(ctx, "classifier."+id), usage.Event{
			Provider: settings.Provider, Model: settings.Model,
			InputTokens: int64(in), OutputTokens: int64(out), CachedTokens: int64(cached),
		})
	}()
	for resp, err := range llm.GenerateContent(classifyCtx, req, false) {
		if err != nil {
			if runErr == nil && !errors.Is(err, context.Canceled) {
				runErr = err
			}
			continue
		}
		if resp != nil && resp.UsageMetadata != nil {
			u := resp.UsageMetadata
			in, out, cached = max(in, u.PromptTokenCount), max(out, billedOutputTokens(u)), max(cached, u.CachedContentTokenCount)
		}
		if resp == nil || resp.Content == nil {
			continue
		}
		for _, part := range resp.Content.Parts {
			if part != nil && part.Text != "" {
				replyBuf.WriteString(part.Text)
			}
		}
	}
	if ctx.Err() != nil {
		return "", nil
	}
	reply := strings.TrimSpace(replyBuf.String())
	if reply == "" && runErr != nil {
		return "", runErr
	}
	return reply, nil
}

// applyClassifierThinking copies thinking_effort onto the request.
// OpenAI reads this config; "none" is ThinkingBudget 0, which ADK sends as
// reasoning.effort none. A level would outrank that budget, so none sets
// the budget alone. An empty effort sends no thinking config.
func applyClassifierThinking(cfg *genai.GenerateContentConfig, effort string) error {
	switch effort {
	case "":
		return nil
	case "none":
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingBudget: genai.Ptr(int32(0))}
		return nil
	case "low":
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelLow}
	case "medium":
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelMedium}
	case "high":
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelHigh}
	default:
		return fmt.Errorf("classifier thinking_effort %q", effort)
	}
	return nil
}

// publishJSON marshals v and publishes it as a reliable data-channel message,
// bounded by dataPublishTimeout so a stalled connection can't hang the caller.
func (vs *VoiceSession) publishJSON(v any) {
	payload, ok := vs.fitForSend(v)
	if !ok {
		return
	}
	if err := vs.publishDataPacket(lksdk.UserData(payload)); err != nil {
		slog.Warn("failed to publish data message", "session", vs.sessionID, "err", err)
	}
}

// publishAgentState sends the agent state to the client. On the voice
// track, "listening" waits until the listener has heard what is queued: the
// client shows Kodama speaking while it speaks, and the e2e waits for
// "listening" before it asks the next question.
func (vs *VoiceSession) publishAgentState(state string) {
	if vs.track != nil && vs.track.stateChanged(state) {
		return
	}
	vs.publishJSON(map[string]string{
		"type":  "agent.state",
		"state": state,
	})
}

// publishMetrics emits an "agent.metrics" data-channel message with LLM and
// playback latency in milliseconds. The Flutter app displays this in the
// activity log.
func (vs *VoiceSession) publishMetrics(llmTTFTMs, llmTotalMs, sendMs, totalMs int64) {
	vs.publishJSON(map[string]any{
		"type":         "agent.metrics",
		"llm_ttft_ms":  llmTTFTMs,
		"llm_total_ms": llmTotalMs,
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

// publishAgentNotice sends a non-error explanation for a turn that was heard
// but produced no reply (empty transcription, or an intentional silence).
func (vs *VoiceSession) publishAgentNotice(msg string) {
	vs.publishJSON(map[string]string{
		"type":    "agent.notice",
		"message": msg,
	})
}

func shortAgentError(prefix string, err error) string {
	if err == nil {
		return prefix
	}
	detail := err.Error()
	if i := strings.Index(detail, "\n"); i >= 0 {
		detail = detail[:i]
	}
	if r := []rune(detail); len(r) > 160 {
		detail = string(r[:160]) + "…"
	}
	return prefix + ": " + detail
}

// publishTtsStop tells the client to immediately stop playing/discard any
// in-progress "tts.audio" reassembly — used when a genuine barge-in
// interrupts the agent (see AudioSession.OnBargeIn / deps.BargeInCh), so the
// now-superseded reply doesn't keep playing over the user.
func (vs *VoiceSession) publishTtsStop() {
	vs.publishJSON(map[string]string{"type": "tts.stop"})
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
// select the memorizer prompt and write the raw transcript. Donor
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
	s = replacePattern(s, "![", "](", ")")
	// Links: [label](url) → label
	s = replacePattern(s, "[", "](", ")")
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
func replacePattern(s, prefix, sep, suffix string) string {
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
