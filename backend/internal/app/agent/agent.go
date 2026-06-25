// Package agent runs the Kodama voice agent worker.
package agent

import (
	"context"
	"encoding/json"
	"log/slog"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	"github.com/aenimalabs/kodama/internal/model/piper"
	"github.com/aenimalabs/kodama/internal/model/whisper"
	"github.com/aenimalabs/kodama/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the voice agent worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, nc *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(pool)
	wikiRepo := data.NewWikiPageRepo(pool)
	wikiLogRepo := data.NewWikiLogRepo(pool)
	presenceRepo := data.NewPresenceRepo(pool)

	embedder := ollamamodel.NewEmbedder(cfg.Ollama.BaseURL, cfg.Ollama.EmbedModel)

	wikiRoot := config.WikiRoot()

	slog.Info("agent worker starting",
		"livekit", cfg.LK.URL,
		"ollama", cfg.Ollama.BaseURL,
		"model", cfg.Ollama.Model,
		"embed_model", cfg.Ollama.EmbedModel,
		"wiki_root", wikiRoot,
	)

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
		return err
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

	sub, err := nc.Subscribe("sessions.start", func(msg *nats.Msg) {
		go startVoiceSession(ctx, msg.Data, sessionHandler, whisperClient, piperClient, lkCfg, js, vadCfg)
	})
	if err != nil {
		return err
	}
	defer sub.Unsubscribe()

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
	Role         string `json:"role"`
}

func startVoiceSession(
	ctx context.Context,
	rawMsg []byte,
	handler *harness.SessionHandler,
	whisperClient *whisper.Client,
	piperClient *piper.Client,
	lkCfg kodamalivekit.RoomConfig,
	js jetstream.JetStream,
	vadCfg kodamalivekit.VADConfig,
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
		role = "listener"
	}

	var audioMute func(bool)
	if as != nil {
		audioMute = as.SetMuted
	}

	vs := harness.NewVoiceSession(payload.SessionID, payload.PresenceID, payload.ListenerID, role,
		harness.VoiceSessionDeps{
			Room:      room,
			AudioCh:   audioCh,
			Whisper:   whisperClient,
			Piper:     piperClient,
			Handler:   handler,
			JS:        js,
			AudioMute: audioMute,
		},
	)

	if err := vs.Run(ctx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
}
