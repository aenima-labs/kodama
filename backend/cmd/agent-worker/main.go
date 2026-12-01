package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/app/agent"
	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/model/whisper"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/telemetry"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	adkmodel "google.golang.org/adk/v2/model"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Config
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
	configDir := filepath.Join(repoRoot, "config")
	if d := os.Getenv("KODAMA_CONFIG_DIR"); d != "" {
		configDir = d
	}

	cfg, err := config.Load(configDir)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	slog.SetDefault(config.NewLogger(cfg.Log))
	slog.Info("logging configured", "level", cfg.Log.Level, "format", cfg.Log.Format)
	otelShutdown, err := telemetry.Install(ctx, telemetry.Config{
		Enabled:               cfg.OTEL.Enabled,
		CaptureMessageContent: cfg.OTEL.CaptureMessageContent,
		Exporter:              cfg.OTEL.Exporter,
		Instruments:           cfg.OTEL.Instruments,
	})
	if err != nil {
		return fmt.Errorf("installing otel: %w", err)
	}
	defer func() { _ = otelShutdown(context.Background()) }()
	metricsAddr := os.Getenv("KODAMA_METRICS_ADDR")
	if metricsAddr == "" {
		metricsAddr = ":9091"
	}
	if metricsAddr != "off" {
		telemetry.ServeMetrics(ctx, metricsAddr)
	}

	// Database
	db, err := data.OpenSQLite(cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("db connect: %w", err)
	}
	defer db.Close()

	convRepo := data.NewConversationRepo(db)
	sessionRepo := data.NewSessionRepo(db)
	memoromeRepo := data.NewMemoromePageRepo(db)
	memoromeLogRepo := data.NewMemoromeLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	// Embedder
	embedder, err := provider.BuildEmbedder(cfg)
	if err != nil {
		return fmt.Errorf("build embedder: %w", err)
	}

	// NATS + JetStream
	nc, err := nats.Connect(cfg.NATS.URL)
	if err != nil {
		return fmt.Errorf("nats connect: %w", err)
	}
	defer nc.Drain()

	js, err := queue.EnsureStreams(ctx, nc)
	if err != nil {
		return fmt.Errorf("jetstream setup: %w", err)
	}

	memoromeRoot := config.MemoromeRoot()

	slog.Info("agent worker starting",
		"nats", cfg.NATS.URL,
		"livekit", cfg.LK.URL,
		"ollama", cfg.Ollama.BaseURL,
		"model", cfg.Ollama.Model,
		"embed_model", cfg.Ollama.EmbedModel,
		"memorome_root", memoromeRoot,
	)

	// Session handler (voice agent)
	sessionHandler, err := harness.NewSessionHandler(ctx, harness.Deps{
		Config:        cfg,
		NATS:          nc,
		JS:            js,
		Conversations: convRepo,
		Sessions:      sessionRepo,
		Traces:        harness.TraceStoreFor(cfg, sessionRepo),
		MemoromePages: memoromeRepo,
		MemoromeLog:   memoromeLogRepo,
		Embedder:      embedder,
		RecallLevels: agent.RecallLevels(memoromeRepo, embedder, memoromeRoot, func(s provider.LLMSettings) (adkmodel.LLM, error) {
			return provider.BuildLLM(cfg, s)
		}),
	})
	if err != nil {
		return fmt.Errorf("building session handler: %w", err)
	}

	lkCfg := kodamalivekit.RoomConfig{
		ServerURL: cfg.LK.URL,
		APIKey:    cfg.LK.APIKey,
		APISecret: cfg.LK.APISecret,
	}

	whisperClient := whisper.New(cfg.Whisper.BaseURL, cfg.Whisper.Model, cfg.Whisper.Language)
	piperClient := piper.New(cfg.Piper.BaseURL, cfg.Piper.Voice)

	vadCfg := kodamalivekit.VADConfig{
		SpeechThreshold:  cfg.VAD.SpeechThreshold,
		StartFrames:      cfg.VAD.StartFrames,
		EndSilenceFrames: cfg.VAD.EndSilenceFrames,
		PreRollFrames:    cfg.VAD.PreRollFrames,
	}
	if vadCfg.SpeechThreshold == 0 {
		vadCfg = kodamalivekit.DefaultVADConfig()
	}

	// NATS subscription for session starts
	sub, err := nc.Subscribe("sessions.start", func(msg *nats.Msg) {
		go startVoiceSession(ctx, msg.Data, sessionHandler, whisperClient, piperClient, lkCfg, js, vadCfg, nc)
	})
	if err != nil {
		return fmt.Errorf("nats subscribe: %w", err)
	}
	defer sub.Unsubscribe()

	// Memorome indexer
	indexer := memorome.NewIndexer(memoromeRoot, memoromeRepo, presenceRepo, js)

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

type sessionPayload struct {
	SessionID     string                   `json:"session_id"`
	Room          string                   `json:"room"`
	PresenceID    string                   `json:"presence_id"`
	PresenceSlug  string                   `json:"presence_slug"`
	ListenerID    string                   `json:"listener_id"`
	Role          string                   `json:"role"` // "donor" or "listener"
	TextMode      bool                     `json:"text_mode"`
	Quiet         bool                     `json:"quiet"`
	ModelSettings provider.ProfileSettings `json:"model_settings"`
	PromptVersion string                   `json:"prompt_version"`
}

func startVoiceSession(
	ctx context.Context,
	raw []byte,
	handler *harness.SessionHandler,
	whisperClient *whisper.Client,
	piperClient *piper.Client,
	lkCfg kodamalivekit.RoomConfig,
	js jetstream.JetStream,
	vadCfg kodamalivekit.VADConfig,
	nc *nats.Conn,
) {
	var payload sessionPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		slog.Error("invalid session payload", "err", err)
		return
	}
	slog.Info("starting voice session",
		"session_id", payload.SessionID,
		"room", payload.Room,
		"listener_id", payload.ListenerID,
		"text_mode", payload.TextMode,
		"quiet", payload.Quiet,
	)

	interviewerRunner, friendRunner, err := handler.RunnersForSettings(payload.ModelSettings.Realtime)
	if err != nil {
		slog.Error("failed to resolve runners for session", "session_id", payload.SessionID, "err", err)
		return
	}

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer harness.WatchStop(nc, payload.SessionID, cancel)()

	role := payload.Role
	if role == "" {
		role = "listener" // default to listener for backward compat
	}

	var (
		room          *lksdk.Room
		as            *kodamalivekit.AudioSession
		cb            *lksdk.RoomCallback
		audioCh       <-chan audio.Utterance
		textCh        <-chan string
		audioMute     func(bool)
		audioMuteFor  func(time.Duration)
		speechStartCh <-chan struct{}
		bargeInCh     <-chan struct{}
		deviceCh      <-chan kodamalivekit.ListenDevice
	)

	if payload.TextMode {
		slog.Info("text-mode session: skipping livekit", "session_id", payload.SessionID)
	} else {
		aCh := make(chan audio.Utterance, 8)
		tCh := make(chan string, 8)
		dCh := make(chan kodamalivekit.ListenDevice, 4)
		cb, as = kodamalivekit.NewAgentCallback(aCh, tCh, vadCfg, nil, nil, dCh)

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
		}

		var err error
		room, err = kodamalivekit.JoinRoom(lkCfg, payload.Room, "agent-"+payload.SessionID[:8], cb)
		if err != nil {
			slog.Error("failed to join livekit room", "err", err)
			if sessions := handler.Sessions(); sessions != nil {
				if cerr := sessions.Close(context.Background(), payload.SessionID); cerr != nil {
					slog.Warn("close session after join failure", "session_id", payload.SessionID, "err", cerr)
				}
			}
			return
		}
		defer room.Disconnect()

		audioCh = aCh
		textCh = tCh
		deviceCh = dCh
		speechStartCh = startCh
		bargeInCh = bargeCh
		if as != nil {
			audioMute = as.SetMuted
			audioMuteFor = as.MuteFor
		}
	}

	deps := harness.VoiceSessionDeps{
		Room:              room,
		AudioCh:           audioCh,
		TextCh:            textCh,
		STT:               whisperClient,
		TTS:               piperClient,
		STTModel:          payload.ModelSettings.STT.Model,
		STTProvider:       payload.ModelSettings.STT.Provider,
		TTSModel:          ttsModelName(payload.ModelSettings),
		TTSProvider:       payload.ModelSettings.TTS.Provider,
		Handler:           handler,
		InterviewerRunner: interviewerRunner,
		FriendRunner:      friendRunner,
		JS:                js,
		AudioMute:         audioMute,
		AudioMuteFor:      audioMuteFor,
		SpeechStartCh:     speechStartCh,
		BargeInCh:         bargeInCh,
		DeviceCh:          deviceCh,
		PresenceSlug:      payload.PresenceSlug,
		PromptVersion:     payload.PromptVersion,
		Sessions:          handler.Sessions(),
		Traces:            handler.Traces(),
		NATS:              nc,
	}
	deps.SetPresenceSettings(payload.ModelSettings)
	vs := harness.NewVoiceSession(payload.SessionID, payload.PresenceID, payload.ListenerID, role, deps)
	vs.SetTextMode(payload.TextMode)
	vs.SetQuiet(payload.Quiet)

	if cb != nil {
		origOnParticipantConnected := cb.OnParticipantConnected
		cb.OnParticipantConnected = func(rp *lksdk.RemoteParticipant) {
			if origOnParticipantConnected != nil {
				origOnParticipantConnected(rp)
			}
			vs.NotifyParticipantJoined(rp.Identity())
		}
	}

	if err := vs.Run(sessionCtx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
}

func ttsModelName(s provider.ProfileSettings) string {
	if s.TTS.Model != "" {
		return s.TTS.Model
	}
	return s.TTS.Voice
}
