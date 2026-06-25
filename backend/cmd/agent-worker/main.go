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

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/whisper"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/wiki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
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

	// Database
	pool, err := data.NewPool(ctx, cfg.DB.URL)
	if err != nil {
		return fmt.Errorf("db connect: %w", err)
	}
	defer pool.Close()

	convRepo := data.NewConversationRepo(pool)
	wikiRepo := data.NewWikiPageRepo(pool)
	wikiLogRepo := data.NewWikiLogRepo(pool)
	presenceRepo := data.NewPresenceRepo(pool)

	// Embedder
	embedder := ollamamodel.NewEmbedder(cfg.Ollama.BaseURL, cfg.Ollama.EmbedModel)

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

	wikiRoot := config.WikiRoot()

	slog.Info("agent worker starting",
		"nats", cfg.NATS.URL,
		"livekit", cfg.LK.URL,
		"ollama", cfg.Ollama.BaseURL,
		"model", cfg.Ollama.Model,
		"embed_model", cfg.Ollama.EmbedModel,
		"wiki_root", wikiRoot,
	)

	// Session handler (voice agent)
	sessionHandler, err := harness.NewSessionHandler(ctx, harness.Deps{
		Config:        cfg,
		NATS:          nc,
		JS:            js,
		Conversations: convRepo,
		WikiPages:     wikiRepo,
		WikiLog:       wikiLogRepo,
		Embedder:      embedder,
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
		go startVoiceSession(ctx, msg.Data, sessionHandler, whisperClient, piperClient, lkCfg, js, vadCfg)
	})
	if err != nil {
		return fmt.Errorf("nats subscribe: %w", err)
	}
	defer sub.Unsubscribe()

	// Wiki indexer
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

type sessionPayload struct {
	SessionID    string `json:"session_id"`
	Room         string `json:"room"`
	PresenceID   string `json:"presence_id"`
	PresenceSlug string `json:"presence_slug"`
	ListenerID   string `json:"listener_id"`
	Role         string `json:"role"` // "donor" or "listener"
}

func startVoiceSession(
	ctx context.Context,
	data []byte,
	handler *harness.SessionHandler,
	whisperClient *whisper.Client,
	piperClient *piper.Client,
	lkCfg kodamalivekit.RoomConfig,
	js jetstream.JetStream,
	vadCfg kodamalivekit.VADConfig,
) {
	var payload sessionPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		slog.Error("invalid session payload", "err", err)
		return
	}
	slog.Info("starting voice session",
		"session_id", payload.SessionID,
		"room", payload.Room,
		"listener_id", payload.ListenerID,
	)

	audioCh := make(chan []byte, 8)
	cb, as := kodamalivekit.NewAgentCallback(audioCh, vadCfg)

	room, err := kodamalivekit.JoinRoom(lkCfg, payload.Room, "agent-"+payload.SessionID[:8], cb)
	if err != nil {
		slog.Error("failed to join livekit room", "err", err)
		return
	}
	defer room.Disconnect()

	role := payload.Role
	if role == "" {
		role = "listener" // default to listener for backward compat
	}

	var audioMute func(bool)
	if as != nil {
		audioMute = as.SetMuted
	}

	vs := harness.NewVoiceSession(payload.SessionID, payload.PresenceID, payload.ListenerID, role,
		harness.VoiceSessionDeps{
			Room:      room,
			AudioCh:   audioCh,
			STT:       whisperClient,
			TTS:       piperClient,
			Handler:   handler,
			JS:        js,
			AudioMute: audioMute,
		},
	)

	if err := vs.Run(ctx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
}
