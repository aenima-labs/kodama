// Package agent runs the Kodama voice agent worker.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/busy"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/memorome"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the voice agent worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, nc *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(db)
	sessionRepo := data.NewSessionRepo(db)
	memoromeRepo := data.NewMemoromePageRepo(db)
	memoromeLogRepo := data.NewMemoromeLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)
	factRepo := data.NewOnboardingFactRepo(db)

	embedder, err := provider.BuildEmbedder(cfg)
	if err != nil {
		return fmt.Errorf("agent: build embedder: %w", err)
	}

	memoromeRoot := config.MemoromeRoot()

	// The onboarding graph definitions (kodama/onboarding/) are loaded from
	// the filesystem, not go:embed — see onboarding.DefaultRoot's doc
	// comment for why. A definition failing to load or validate is a
	// deploy-blocking config error, same severity as a bad STT/TTS/LLM
	// provider config below, so it fails worker startup rather than
	// degrading silently into "onboarding just never runs."
	onboardingRoot := onboarding.DefaultRoot()
	onboardingDef, err := onboarding.Load(onboardingRoot)
	if err != nil {
		return fmt.Errorf("agent: load onboarding definitions from %q: %w", onboardingRoot, err)
	}
	if err := onboarding.Validate(onboardingDef); err != nil {
		return fmt.Errorf("agent: onboarding definitions failed validation: %w", err)
	}
	onboardingEngine := onboarding.NewEngine(onboardingDef,
		data.NewOnboardingStateRepo(db), data.NewOnboardingStackRepo(db),
		factRepo, data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))
	onboardingEngine.SetIdentityHooks(onboarding.IdentityHooks{
		MemoromeRoot: memoromeRoot,
		ResolveSlug:  presenceRepo.GetSlug,
	})
	onboardingEngine.SetVoidSource(data.VoidSource(memoromeRepo))

	slog.Info("agent worker starting",
		"livekit", cfg.LK.URL,
		"stt_provider", cfg.Models.STTProvider,
		"tts_provider", cfg.Models.TTSProvider,
		"llm_provider", cfg.Models.LLMProvider,
		"embed_provider", cfg.Models.EmbedProvider,
		"memorome_root", memoromeRoot,
		"onboarding_root", onboardingRoot,
		"onboarding_version", onboardingDef.Version,
	)

	sessionHandler, err := harness.NewSessionHandler(ctx, harness.Deps{
		Config:        cfg,
		NATS:          nc,
		JS:            js,
		Conversations: convRepo,
		Sessions:      sessionRepo,
		Traces:        harness.TraceStoreFor(cfg, sessionRepo),
		MemoromePages: memoromeRepo,
		MemoromeLog:   memoromeLogRepo,
		Presences:     presenceRepo,
		Embedder:      embedder,
		Onboarding:    onboardingEngine,
		RecallLevels:  recallLevels(memoromeRepo, factRepo, embedder, memoromeRoot, readerModel(cfg, provider.BuildLLM)),
	})
	if err != nil {
		return err
	}

	lkCfg := kodamalivekit.RoomConfig{
		ServerURL: cfg.LK.URL,
		APIKey:    cfg.LK.APIKey,
		APISecret: cfg.LK.APISecret,
	}

	// Fail fast at startup if the deployment-default providers are
	// misconfigured, even though STT/TTS/LLM are actually (re)built per
	// session below so that a session's model_settings overrides take effect.
	if _, err := provider.BuildSTT(cfg, provider.STTSettings{}); err != nil {
		return fmt.Errorf("agent: build STT: %w", err)
	}
	if _, err := provider.BuildTTS(cfg, provider.TTSSettings{}); err != nil {
		return fmt.Errorf("agent: build TTS: %w", err)
	}

	vadCfg := kodamalivekit.VADConfig{
		SpeechThreshold:      cfg.VAD.SpeechThreshold,
		StartFrames:          cfg.VAD.StartFrames,
		EndSilenceFrames:     cfg.VAD.EndSilenceFrames,
		PreRollFrames:        cfg.VAD.PreRollFrames,
		MaxUtteranceFrames:   cfg.VAD.MaxUtteranceFrames,
		MinUtteranceFrames:   cfg.VAD.MinUtteranceFrames,
		InterruptThreshold:   cfg.VAD.InterruptThreshold,
		InterruptStartFrames: cfg.VAD.InterruptStartFrames,
	}
	if vadCfg.SpeechThreshold == 0 {
		vadCfg = kodamalivekit.DefaultVADConfig()
	}

	reg := newSessionRegistry()

	// Sessions run on their own goroutines; track them so Run returns only
	// after they have ended and written their last rows.
	var sessions sessionTracker
	defer sessions.closeAndWait(sessionDrain)

	sub, err := nc.Subscribe("sessions.start", func(msg *nats.Msg) {
		// A session sends no HTTP while it runs; hold the instance until it ends.
		release := busy.Hold("voice session")
		if !sessions.start(func() {
			defer release()
			startVoiceSession(ctx, msg.Data, sessionHandler, cfg, lkCfg, js, vadCfg, reg, nc)
		}) {
			release()
			slog.Warn("agent: shutting down; session start dropped")
		}
	})
	if err != nil {
		return err
	}
	defer sub.Unsubscribe()

	settingsSub, err := nc.Subscribe("sessions.settings", func(msg *nats.Msg) {
		var payload settingsPayload
		if err := json.Unmarshal(msg.Data, &payload); err != nil {
			slog.Error("invalid sessions.settings payload", "err", err)
			return
		}
		if payload.PresenceID == "" {
			return
		}
		reg.apply(cfg, payload.PresenceID, payload.ModelSettings)
	})
	if err != nil {
		return err
	}
	defer settingsSub.Unsubscribe()

	indexer := memorome.NewIndexer(memoromeRoot, memoromeRepo, presenceRepo, queue.MemoromePageEmbeds(js))

	g, gCtx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return indexer.Run(gCtx)
	})
	g.Go(func() error {
		slog.Info("agent worker ready")
		<-gCtx.Done()
		return nil
	})

	return g.Wait()
}

type settingsPayload struct {
	PresenceID    string                   `json:"presence_id"`
	ModelSettings provider.ProfileSettings `json:"model_settings"`
}

type sessionPayload struct {
	SessionID    string `json:"session_id"`
	Room         string `json:"room"`
	PresenceID   string `json:"presence_id"`
	PresenceSlug string `json:"presence_slug"`
	ListenerID   string `json:"listener_id"`
	// ListenerName and ListenerRelationship come from the passkey's listener.
	ListenerName         string `json:"listener_name"`
	ListenerRelationship string `json:"listener_relationship"`
	Role                 string `json:"role"`
	// TextMode, when true, runs a text-only session (eval): no LiveKit, no
	// speak-first, idle nudge, or TTS. Turns arrive on sessions.{id}.turn.
	TextMode bool `json:"text_mode"`
	// Quiet skips speak-first (in-app drop reconnect).
	Quiet bool `json:"quiet"`
	// ModelSettings is the profile's fully-resolved settings — the API
	// server has already merged the presence's persisted document with any
	// per-request debug override (see api.go's POST /v1/sessions handler
	// and provider.ProfileSettings.Overlay) before publishing this message,
	// so the agent worker never needs to load presence settings itself.
	ModelSettings provider.ProfileSettings `json:"model_settings"`
	PromptVersion string                   `json:"prompt_version"`
}

func startVoiceSession(
	ctx context.Context,
	rawMsg []byte,
	handler *harness.SessionHandler,
	cfg *config.Config,
	lkCfg kodamalivekit.RoomConfig,
	js jetstream.JetStream,
	vadCfg kodamalivekit.VADConfig,
	reg *sessionRegistry,
	nc *nats.Conn,
) {
	var payload sessionPayload
	if err := json.Unmarshal(rawMsg, &payload); err != nil {
		slog.Error("invalid session payload", "err", err)
		return
	}
	slog.Info("starting voice session",
		"session_id", payload.SessionID,
		"room", payload.Room,
		"listener_id", payload.ListenerID,
		"text_mode", payload.TextMode,
		"quiet", payload.Quiet,
		"model_settings", payload.ModelSettings,
	)

	// A session that cannot start is closed, so the client's join answers at
	// once instead of waiting for its timeout.
	abandon := func(msg string, err error) {
		slog.Error(msg, "session_id", payload.SessionID, "err", err)
		sessions := handler.Sessions()
		if sessions == nil {
			return
		}
		if cerr := sessions.Close(context.WithoutCancel(ctx), payload.SessionID); cerr != nil {
			slog.Error("close session that did not start", "session_id", payload.SessionID, "err", cerr)
		}
	}

	// Build this session's STT/TTS clients and LLM/runner set from the merged
	// (deployment defaults + per-session overrides) settings. Building these
	// is cheap local construction (no network I/O), so doing it per session
	// rather than once at worker startup is not a meaningful cost.
	sttClient, err := provider.BuildSTT(cfg, payload.ModelSettings.STT)
	if err != nil {
		abandon("failed to build STT client for session", err)
		return
	}
	ttsClient, err := provider.BuildTTS(cfg, payload.ModelSettings.TTS)
	if err != nil {
		abandon("failed to build TTS client for session", err)
		return
	}
	interviewerRunner, friendRunner, err := handler.RunnersForSettings(provider.CascadeRealtime(payload.ModelSettings.Realtime))
	if err != nil {
		abandon("failed to resolve runners for session", err)
		return
	}

	// Layer any per-session VAD overrides onto the deployment-default config.
	sessionVadCfg := vadCfg
	if payload.ModelSettings.VAD.EndSilenceFrames > 0 {
		sessionVadCfg.EndSilenceFrames = payload.ModelSettings.VAD.EndSilenceFrames
	}
	if payload.ModelSettings.VAD.SpeechThreshold > 0 {
		sessionVadCfg.SpeechThreshold = payload.ModelSettings.VAD.SpeechThreshold
	}

	// Voice sessions cancel when the LiveKit participant leaves (at once on a
	// hang-up or lock, after a grace period otherwise) or the agent
	// disconnects. Text-mode eval has no room; DELETE /v1/eval/trials
	// publishes sessions.{id}.stop so Run exits instead of leaking until
	// process shutdown.
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer harness.WatchStop(nc, payload.SessionID, cancel)()

	role := payload.Role
	if role == "" {
		role = "listener"
	}
	// Gemini Live replaces the whole voice cascade, so it runs listener voice
	// sessions only. Text-mode (eval) and donor sessions of a Live presence
	// use the deployment's default realtime model.
	useLive := provider.IsGeminiLive(payload.ModelSettings.Realtime) && role == "listener" && !payload.TextMode
	if provider.IsGeminiLive(payload.ModelSettings.Realtime) && !useLive {
		slog.Info("gemini-live is for listener voice sessions; using the default realtime model",
			"session_id", payload.SessionID, "role", role, "text_mode", payload.TextMode)
	}
	var live *harness.LiveDeps

	var (
		room      *lksdk.Room
		as        *kodamalivekit.AudioSession
		cb        *lksdk.RoomCallback
		grace     *participantGrace
		audioCh   <-chan audio.Utterance
		textCh    <-chan string
		controlCh <-chan bool
		focusCh   <-chan kodamalivekit.ClientFocus
		deviceCh  <-chan kodamalivekit.ListenDevice
		micCh     <-chan struct{}
		audioMute func(bool)
		// audioMuteFor holds capture muted for the client's playback, not
		// just until the bytes are sent; speechStartCh and bargeInCh let a
		// turn drop work the user has already talked over. All three come
		// from the AudioSession.
		audioMuteFor  func(time.Duration)
		speechStartCh <-chan struct{}
		bargeInCh     <-chan struct{}
		// voiceTrack publishes the agent's voice track for the cascade's
		// speech (voice.audio: track); extendMute goes with it.
		voiceTrack func() (harness.VoiceTrack, error)
		extendMute func(time.Duration)
	)

	if payload.TextMode {
		slog.Info("text-mode session: skipping livekit", "session_id", payload.SessionID)
	} else {
		aCh := make(chan audio.Utterance, 16)
		tCh := make(chan string, 8)
		cCh := make(chan bool, 4)
		fCh := make(chan kodamalivekit.ClientFocus, 4)
		dCh := make(chan kodamalivekit.ListenDevice, 4)
		cb, as = kodamalivekit.NewAgentCallback(aCh, tCh, sessionVadCfg, cCh, fCh, dCh)
		micCh = kodamalivekit.SignalFirstAudioTrack(cb)
		startCh := make(chan struct{}, 1)
		bargeCh := make(chan struct{}, 1)
		if as != nil {
			as.OnSpeechStart = func() {
				select {
				case startCh <- struct{}{}:
				default:
				}
			}
			as.OnBargeIn = func() {
				select {
				case bargeCh <- struct{}{}:
				default:
				}
			}
			speechStartCh = startCh
			bargeInCh = bargeCh
			if useLive {
				live = newLiveDeps(cfg, payload.ModelSettings.Realtime, as)
			}
		}
		origOnDisconnected := cb.OnDisconnected
		cb.OnDisconnected = func() {
			if origOnDisconnected != nil {
				origOnDisconnected()
			}
			cancel()
		}

		grace = newParticipantGrace(cancel, participantDisconnectGrace)
		defer grace.stop()

		sendControl := func(pause bool) {
			select {
			case cCh <- pause:
			default:
			}
		}

		origOnParticipantDisconnected := cb.OnParticipantDisconnected
		cb.OnParticipantDisconnected = func(rp *lksdk.RemoteParticipant) {
			if origOnParticipantDisconnected != nil {
				origOnParticipantDisconnected(rp)
			}
			// A hang-up or lock ends the session at once. Anything else may be
			// transient (a phone call often drops the LiveKit participant for a
			// few seconds): freeze the session and wait for reconnect (or the
			// grace period).
			reason := rp.DisconnectReason()
			slog.Info("participant left", "session_id", payload.SessionID,
				"participant", rp.Identity(), "reason", reason.String(),
				"ends_session", leftOnPurpose(reason))
			if !leftOnPurpose(reason) {
				sendControl(true)
			}
			grace.onDisconnected(reason)
		}

		room, err = kodamalivekit.JoinRoom(lkCfg, payload.Room, "agent-"+payload.SessionID[:8], cb)
		if err != nil {
			abandon("failed to join livekit room", err)
			return
		}
		defer room.Disconnect()
		if live != nil && provider.GeminiLiveVoiceTrack(cfg) {
			live.VoiceTrack = func() (harness.VoiceTrack, error) {
				v, err := kodamalivekit.PublishAgentVoice(room)
				if err != nil {
					return nil, err
				}
				return v, nil
			}
			if as != nil {
				live.ExtendMute = as.ExtendMute
			}
		}

		if live == nil && cfg.Voice.VoiceTrack() {
			voiceTrack = func() (harness.VoiceTrack, error) {
				v, err := kodamalivekit.PublishAgentVoice(room)
				if err != nil {
					return nil, err
				}
				return v, nil
			}
			if as != nil {
				extendMute = as.ExtendMute
			}
		}

		audioCh = aCh
		textCh = tCh
		controlCh = cCh
		focusCh = fCh
		deviceCh = dCh
		if as != nil {
			audioMute = as.SetMuted
			audioMuteFor = as.MuteFor
		}
	}

	deps := harness.VoiceSessionDeps{
		Room:                 room,
		AudioCh:              audioCh,
		TextCh:               textCh,
		STT:                  sttClient,
		TTS:                  ttsClient,
		STTModel:             payload.ModelSettings.STT.Model,
		STTProvider:          payload.ModelSettings.STT.Provider,
		TTSModel:             ttsModelName(payload.ModelSettings),
		TTSProvider:          payload.ModelSettings.TTS.Provider,
		Handler:              handler,
		InterviewerRunner:    interviewerRunner,
		FriendRunner:         friendRunner,
		JS:                   js,
		AudioMute:            audioMute,
		AudioMuteFor:         audioMuteFor,
		SpeechStartCh:        speechStartCh,
		BargeInCh:            bargeInCh,
		Voice:                cfg.Voice,
		PresenceSlug:         payload.PresenceSlug,
		ListenerName:         payload.ListenerName,
		ListenerRelationship: payload.ListenerRelationship,
		Live:                 live,
		VoiceTrack:           voiceTrack,
		ExtendMute:           extendMute,
		PromptVersion:        payload.PromptVersion,
		ControlCh:            controlCh,
		FocusCh:              focusCh,
		DeviceCh:             deviceCh,
		ListenerMic:          micCh,
		Sessions:             handler.Sessions(),
		Traces:               handler.Traces(),
		NATS:                 nc,
	}
	deps.SetPresenceSettings(payload.ModelSettings)
	vs := harness.NewVoiceSession(payload.SessionID, payload.PresenceID, payload.ListenerID, role, deps)
	vs.SetTextMode(payload.TextMode)
	vs.SetQuiet(payload.Quiet)

	if cb != nil && grace != nil {
		origOnParticipantConnected := cb.OnParticipantConnected
		cb.OnParticipantConnected = func(rp *lksdk.RemoteParticipant) {
			if origOnParticipantConnected != nil {
				origOnParticipantConnected(rp)
			}
			// Abort the teardown timer. Do not auto-resume: the client may still
			// be interrupted (e.g. still on the call while LiveKit reconnects)
			// and will send session.resume when the OS returns the audio session.
			grace.onConnected()
			vs.NotifyParticipantJoined(rp.Identity())
		}
	}

	reg.register(payload.PresenceID, payload.SessionID, &liveSession{
		vs:      vs,
		audio:   as,
		vadBase: vadCfg,
	})
	defer reg.unregister(payload.PresenceID, payload.SessionID)

	if err := vs.Run(sessionCtx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
	if err := handler.ForgetSession(context.WithoutCancel(ctx), role, payload.SessionID); err != nil {
		slog.Warn("forget session history", "session_id", payload.SessionID, "err", err)
	}
}

// newLiveDeps points the room's decoded microphone frames at the Gemini Live
// engine. Frames go to Live instead of the energy VAD; a full buffer drops
// a frame rather than stall the track.
func newLiveDeps(cfg *config.Config, realtime provider.LLMSettings, as *kodamalivekit.AudioSession) *harness.LiveDeps {
	model := realtime.Model
	if model == "" {
		model = provider.GeminiLiveModel
	}
	frames := make(chan []int16, 250) // 5 s of 20 ms frames
	as.SetFrameSink(func(frame []int16) {
		select {
		case frames <- frame:
		default:
		}
	})
	deps := &harness.LiveDeps{
		Model:     model,
		Voice:     provider.GeminiLiveVoice(cfg),
		SilenceMs: provider.GeminiLiveSilenceMs(cfg),
		Frames:    frames,
		Dial:      harness.VertexLiveDialer(cfg.Models.GeminiProject, provider.GeminiLiveLocation(cfg), model),
	}
	if provider.GeminiLiveKodamaTurns(cfg) {
		// One channel keeps start and end in order. The hooks run with the
		// AudioSession locked, so a full channel drops the mark.
		activity := make(chan bool, 16)
		mark := func(start bool) {
			select {
			case activity <- start:
			default:
				slog.Warn("live: activity mark dropped", "start", start)
			}
		}
		prevStart := as.OnSpeechStart
		as.OnSpeechStart = func() {
			if prevStart != nil {
				prevStart()
			}
			mark(true)
		}
		as.OnSpeechEnd = func() { mark(false) }
		deps.Activity = activity
	}
	return deps
}

func ttsModelName(s provider.ProfileSettings) string {
	if s.TTS.Model != "" {
		return s.TTS.Model
	}
	return s.TTS.Voice
}
