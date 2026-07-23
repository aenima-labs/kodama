// Package agent runs the Kodama voice agent worker.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	lksdk "github.com/livekit/server-sdk-go/v2"
	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/wiki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the voice agent worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, nc *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(db)
	wikiRepo := data.NewWikiPageRepo(db)
	wikiLogRepo := data.NewWikiLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	embedder := provider.BuildEmbedder(cfg)

	wikiRoot := config.WikiRoot()

	slog.Info("agent worker starting",
		"livekit", cfg.LK.URL,
		"stt_provider", cfg.Models.STTProvider,
		"tts_provider", cfg.Models.TTSProvider,
		"llm_provider", cfg.Models.LLMProvider,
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

	sttClient, err := provider.BuildSTT(cfg)
	if err != nil {
		return fmt.Errorf("agent: build STT: %w", err)
	}
	ttsClient, err := provider.BuildTTS(cfg)
	if err != nil {
		return fmt.Errorf("agent: build TTS: %w", err)
	}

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
		go startVoiceSession(ctx, msg.Data, sessionHandler, sttClient, ttsClient, lkCfg, js, vadCfg)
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
	sttClient model.BatchSttClient,
	ttsClient model.BatchTtsClient,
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

	// A session's room holds exactly one remote participant (the donor/listener
	// client). Once that participant leaves — or the agent itself gets
	// disconnected from the room for any reason — there is no one left to talk
	// to, so cancel this session's context to stop the Run loop.
	// Without this, sessionCtx would stay open on the worker's top-level ctx
	// (which only ends at process shutdown), leaking a goroutine per session
	// that keeps firing idle nudges into an empty, abandoned room forever.
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	audioCh := make(chan []byte, 8)
	cb, as := kodamalivekit.NewAgentCallback(audioCh, vadCfg)
	origOnDisconnected := cb.OnDisconnected
	cb.OnDisconnected = func() {
		if origOnDisconnected != nil {
			origOnDisconnected()
		}
		cancel()
	}
	origOnParticipantDisconnected := cb.OnParticipantDisconnected
	cb.OnParticipantDisconnected = func(rp *lksdk.RemoteParticipant) {
		if origOnParticipantDisconnected != nil {
			origOnParticipantDisconnected(rp)
		}
		cancel()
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
			Room:      room,
			AudioCh:   audioCh,
			STT:       sttClient,
			TTS:       ttsClient,
			Handler:   handler,
			JS:        js,
			AudioMute: audioMute,
		},
	)

	if err := vs.Run(sessionCtx); err != nil {
		slog.Error("voice session error", "session_id", payload.SessionID, "err", err)
	}
}
