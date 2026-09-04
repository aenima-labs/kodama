// Package agent runs the Kodama voice agent worker.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/wiki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the voice agent worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, nc *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(db)
	sessionRepo := data.NewSessionRepo(db)
	wikiRepo := data.NewWikiPageRepo(db)
	wikiLogRepo := data.NewWikiLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	embedder := provider.BuildEmbedder(cfg)

	wikiRoot := config.WikiRoot()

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
		data.NewOnboardingFactRepo(db), data.NewOnboardingVisitRepo(db), data.NewOnboardingResponseRepo(db))
	onboardingEngine.SetIdentityHooks(onboarding.IdentityHooks{
		WikiRoot:          wikiRoot,
		ResolveSlug:       presenceRepo.GetSlug,
		UpdateDisplayName: presenceRepo.UpdateDisplayName,
	})

	slog.Info("agent worker starting",
		"livekit", cfg.LK.URL,
		"stt_provider", cfg.Models.STTProvider,
		"tts_provider", cfg.Models.TTSProvider,
		"llm_provider", cfg.Models.LLMProvider,
		"wiki_root", wikiRoot,
		"onboarding_root", onboardingRoot,
		"onboarding_version", onboardingDef.Version,
	)

	sessionHandler, err := harness.NewSessionHandler(ctx, harness.Deps{
		Config:        cfg,
		NATS:          nc,
		JS:            js,
		Conversations: convRepo,
		Sessions:      sessionRepo,
		WikiPages:     wikiRepo,
		WikiLog:       wikiLogRepo,
		Presences:     presenceRepo,
		Embedder:      embedder,
		Onboarding:    onboardingEngine,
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

	sub, err := nc.Subscribe("sessions.start", func(msg *nats.Msg) {
		go startVoiceSession(ctx, msg.Data, sessionHandler, cfg, lkCfg, js, vadCfg, reg)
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

	indexer := wiki.NewIndexer(wikiRoot, wikiRepo, presenceRepo, js)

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
	Role         string `json:"role"`
	// TextMode, when true, runs a text-only session (eval): no speak-first,
	// idle nudge, or TTS — user turns arrive on the user.text data channel.
	TextMode bool `json:"text_mode"`
	// ModelSettings is the profile's fully-resolved settings — the API
	// server has already merged the presence's persisted document with any
	// per-request debug override (see api.go's POST /v1/sessions handler
	// and provider.ProfileSettings.Overlay) before publishing this message,
	// so the agent worker never needs to load presence settings itself.
	ModelSettings provider.ProfileSettings `json:"model_settings"`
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
		"model_settings", payload.ModelSettings,
	)

	// Build this session's STT/TTS clients and LLM/runner set from the merged
	// (deployment defaults + per-session overrides) settings. Building these
	// is cheap local construction (no network I/O), so doing it per session
	// rather than once at worker startup is not a meaningful cost.
	sttClient, err := provider.BuildSTT(cfg, payload.ModelSettings.STT)
	if err != nil {
		slog.Error("failed to build STT client for session", "session_id", payload.SessionID, "err", err)
		return
	}
	ttsClient, err := provider.BuildTTS(cfg, payload.ModelSettings.TTS)
	if err != nil {
		slog.Error("failed to build TTS client for session", "session_id", payload.SessionID, "err", err)
		return
	}
	interviewerRunner, friendRunner, err := handler.RunnersForSettings(payload.ModelSettings.Realtime)
	if err != nil {
		slog.Error("failed to resolve runners for session", "session_id", payload.SessionID, "err", err)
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

	// A session's room holds exactly one remote participant (the donor/listener
	// client). Once that participant leaves, a short grace period lets them
	// reconnect (phone call, ICE blip) without wiping in-memory conversation
	// history. If they do not return, cancel this session's context so the
	// Run loop stops. The agent disconnecting from the room still cancels
	// immediately — there is no one left to talk to.
	// Without this, sessionCtx would stay open on the worker's top-level ctx
	// (which only ends at process shutdown), leaking a goroutine per session
	// that keeps firing idle nudges into an empty, abandoned room forever.
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Buffer sized generously above the expected steady-state of "one utterance
	// in flight" so a slow STT/LLM/TTS turn doesn't cause the VAD to silently
	// drop the next utterance while the previous one is still being processed.
	audioCh := make(chan audio.Utterance, 16)
	textCh := make(chan string, 8)
	controlCh := make(chan bool, 4)
	focusCh := make(chan kodamalivekit.ClientFocus, 4)
	cb, as := kodamalivekit.NewAgentCallback(audioCh, textCh, sessionVadCfg, controlCh, focusCh)
	origOnDisconnected := cb.OnDisconnected
	cb.OnDisconnected = func() {
		if origOnDisconnected != nil {
			origOnDisconnected()
		}
		cancel()
	}

	grace := newParticipantGrace(cancel, participantDisconnectGrace)
	defer grace.stop()

	sendControl := func(pause bool) {
		select {
		case controlCh <- pause:
		default:
		}
	}

	origOnParticipantDisconnected := cb.OnParticipantDisconnected
	cb.OnParticipantDisconnected = func(rp *lksdk.RemoteParticipant) {
		if origOnParticipantDisconnected != nil {
			origOnParticipantDisconnected(rp)
		}
		// Don't tear down immediately: a phone call often drops the LiveKit
		// participant for a few seconds. Freeze the session and wait for
		// reconnect (or the grace period).
		sendControl(true)
		grace.onDisconnected()
	}

	room, err := kodamalivekit.JoinRoom(lkCfg, payload.Room, "agent-"+payload.SessionID[:8], cb)
	if err != nil {
		slog.Error("failed to join livekit room", "err", err)
		return
	}
	defer room.Disconnect()

	role := payload.Role
	if role == "" {
		role = "listener"
	}

	var audioMute func(bool)
	if as != nil {
		audioMute = as.SetMuted
	}

	vs := harness.NewVoiceSession(payload.SessionID, payload.PresenceID, payload.ListenerID, role,
		harness.VoiceSessionDeps{
			Room:              room,
			AudioCh:           audioCh,
			TextCh:            textCh,
			STT:               sttClient,
			TTS:               ttsClient,
			Handler:           handler,
			InterviewerRunner: interviewerRunner,
			FriendRunner:      friendRunner,
			JS:                js,
			AudioMute:         audioMute,
			PresenceSlug:      payload.PresenceSlug,
			ControlCh:         controlCh,
			FocusCh:           focusCh,
			Sessions:          handler.Sessions(),
		},
	)
	vs.SetTextMode(payload.TextMode)

	// Re-publish session.ready when the eval/listener joins — the initial
	// ready is often sent before any remote participant is in the room.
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

	reg.register(payload.PresenceID, payload.SessionID, &liveSession{
		vs:      vs,
		audio:   as,
		vadBase: vadCfg,
	})
	defer reg.unregister(payload.PresenceID, payload.SessionID)

	if err := vs.Run(sessionCtx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
}
