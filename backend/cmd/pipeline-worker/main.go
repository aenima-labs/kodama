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
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/aenimalabs/kodama/internal/app/pipeline"
	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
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
		metricsAddr = ":9092"
	}
	if metricsAddr != "off" {
		telemetry.ServeMetrics(ctx, metricsAddr)
	}

	// Database
	db, err := data.OpenSQLite(cfg.DB.Path)
	if err != nil {
		return fmt.Errorf("db open: %w", err)
	}
	defer db.Close()

	convRepo := data.NewConversationRepo(db)
	memoromeRepo := data.NewMemoromePageRepo(db)
	memoromeLogRepo := data.NewMemoromeLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	// Embedder
	embedder, err := provider.BuildEmbedder(cfg)
	if err != nil {
		return fmt.Errorf("build embedder: %w", err)
	}
	if n, err := db.ClearStaleEmbeddings(ctx, embedder.Model()); err != nil {
		return fmt.Errorf("clear stale embeddings: %w", err)
	} else if n > 0 {
		slog.Info("cleared stale embeddings", "rows", n)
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

	slog.Info("pipeline worker starting",
		"nats", cfg.NATS.URL,
		"ollama", cfg.Ollama.BaseURL,
		"embed_model", cfg.Ollama.EmbedModel,
		"memorome_root", memoromeRoot,
	)

	g, ctx := errgroup.WithContext(ctx)

	// Embed consumer for conversations
	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedConvConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedConversation(ctx, id, convRepo, embedder)
			})
	})

	// Embed consumer for compiled memorome pages
	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedMemoromeConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedMemoromePage(ctx, id, memoromeRepo, embedder)
			})
	})

	// Memorizer consumer (serial)
	g.Go(func() error {
		return runMemorizerConsumer(ctx, js, cfg, memoromeRoot,
			convRepo, memoromeRepo, memoromeLogRepo, presenceRepo, embedder)
	})

	g.Go(func() error {
		return pipeline.RunMediaAnalyzeConsumer(ctx, js, cfg, db, memoromeRoot)
	})

	slog.Info("pipeline worker ready")
	return g.Wait()
}

// ---- Embed consumers --------------------------------------------------------

func runEmbedConsumer(
	ctx context.Context,
	js jetstream.JetStream,
	consumerName, streamName string,
	handler func(ctx context.Context, id string) error,
) error {
	cons, err := js.Consumer(ctx, streamName, consumerName)
	if err != nil {
		return fmt.Errorf("get consumer %s: %w", consumerName, err)
	}
	slog.Info("embed consumer running", "consumer", consumerName)

	msgCtx, err := cons.Messages()
	if err != nil {
		return fmt.Errorf("messages iter %s: %w", consumerName, err)
	}
	defer msgCtx.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		msg, err := msgCtx.Next()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("embed consumer: next message error", "consumer", consumerName, "err", err)
			time.Sleep(time.Second)
			continue
		}

		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(msg.Data(), &payload); err != nil || payload.ID == "" {
			slog.Warn("embed consumer: invalid payload", "consumer", consumerName)
			_ = msg.Ack()
			continue
		}

		handleCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = handler(handleCtx, payload.ID)
		cancel()

		if err != nil {
			slog.Warn("embed consumer: handler error", "consumer", consumerName, "id", payload.ID, "err", err)
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

func embedConversation(ctx context.Context, id string, repo *data.ConversationRepo, emb model.Embedder) error {
	var text string
	err := repo.DB().QueryRow(ctx,
		`SELECT content_text FROM conversations WHERE id = ? AND embedding IS NULL`, id,
	).Scan(&text)
	if err != nil {
		return nil // already embedded or not found — skip
	}
	vec, err := emb.EmbedDocument(ctx, text)
	if err != nil {
		return fmt.Errorf("embed conversation: %w", err)
	}
	return repo.UpdateEmbedding(ctx, id, emb.Model(), vec)
}

func embedMemoromePage(ctx context.Context, id string, repo *data.MemoromePageRepo, emb model.Embedder) error {
	var content string
	err := repo.DB().QueryRow(ctx,
		`SELECT content FROM memorome_pages WHERE id = ? AND embedding IS NULL`, id,
	).Scan(&content)
	if err != nil {
		return nil // already embedded or not found
	}
	vec, err := emb.EmbedDocument(ctx, content)
	if err != nil {
		return fmt.Errorf("embed memorome page: %w", err)
	}
	return repo.UpdateEmbedding(ctx, id, emb.Model(), vec)
}

// ---- Maintainer consumer ----------------------------------------------------

func runMemorizerConsumer(
	ctx context.Context,
	js jetstream.JetStream,
	cfg *config.Config,
	memoromeRoot string,
	convRepo *data.ConversationRepo,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder model.Embedder,
) error {
	cons, err := js.Consumer(ctx, queue.MaintainStream, queue.MaintainConsumer)
	if err != nil {
		return fmt.Errorf("get memorizer consumer: %w", err)
	}
	slog.Info("memorizer consumer running")

	msgCtx, err := cons.Messages()
	if err != nil {
		return fmt.Errorf("messages iter memorizer: %w", err)
	}
	defer msgCtx.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		msg, err := msgCtx.Next()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("memorizer: next message error", "err", err)
			time.Sleep(time.Second)
			continue
		}

		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(msg.Data(), &payload); err != nil || payload.SessionID == "" {
			slog.Warn("memorizer: invalid payload")
			_ = msg.Ack()
			continue
		}

		maintainCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err = memorizerIngest(maintainCtx, payload.SessionID, cfg, memoromeRoot,
			convRepo, memoromeRepo, memoromeLogRepo, presenceRepo, embedder, js)
		cancel()

		if err != nil {
			slog.Error("memorizer: session error", "session_id", payload.SessionID, "err", err)
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

func memorizerIngest(
	ctx context.Context,
	sessionID string,
	cfg *config.Config,
	memoromeRoot string,
	convRepo *data.ConversationRepo,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder model.Embedder,
	js jetstream.JetStream,
) error {
	slog.Info("memorizer: starting session maintenance", "session_id", sessionID)

	// Fetch all turns for the session
	turns, err := convRepo.BySession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("fetch session turns: %w", err)
	}
	if len(turns) == 0 {
		slog.Info("memorizer: no turns found, skipping", "session_id", sessionID)
		return nil
	}

	presenceID := turns[0].PresenceID

	// Determine donor slug from presence UUID
	var slug, displayName string
	_ = presenceRepo.DB().QueryRow(ctx, `SELECT COALESCE(slug,''), COALESCE(display_name,'') FROM presences WHERE id = ?`, presenceID).Scan(&slug, &displayName)
	if slug == "" {
		slog.Warn("memorizer: no slug for presence, skipping", "presence_id", presenceID)
		return nil
	}

	// The memorizer uses its own independently-selected
	// LLM slot (see provider.ProfileSettings.Memorizer) rather than the
	// realtime voice reasoning slot. Falls back to the deployment default
	// (zero LLMSettings) if the profile has no saved settings.
	var memorizerSettings provider.LLMSettings
	if row, serr := presenceRepo.GetActiveSettings(ctx, presenceID); serr != nil {
		slog.Warn("memorizer: failed to load presence settings, using deployment default", "presence_id", presenceID, "err", serr)
	} else if doc, uerr := settingsutil.Unmarshal(row.Document); uerr != nil {
		slog.Warn("memorizer: failed to parse presence settings, using deployment default", "presence_id", presenceID, "err", uerr)
	} else {
		memorizerSettings = doc.Models.Memorizer
	}

	donorMemoromeRoot := filepath.Join(memoromeRoot, slug)

	// Write immutable transcript
	transcriptPath := filepath.Join(donorMemoromeRoot, "raw", "transcripts", "session-"+sessionID+".md")
	if err := writeTranscript(transcriptPath, sessionID, turns); err != nil {
		return fmt.Errorf("write transcript: %w", err)
	}

	// Load SCHEMA.md as the memorizer's system prompt
	schemaPath := filepath.Join(donorMemoromeRoot, "SCHEMA.md")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("memorizer: SCHEMA.md: %w", err)
	}
	mode := ""
	if len(turns) > 0 {
		mode = turns[0].Mode
	}
	systemPrompt := string(schemaBytes) + "\n\n## Your task\n\nYou have just received a session transcript. Read it, then update the appropriate compiled memorome pages.\n\n" + ingestTaskForMode(mode)

	// Build memorizer tool set
	sc := tools.SessionContext{
		PresenceID:    presenceID,
		Embedder:      embedder,
		Conversations: convRepo,
		MemoromePages: memoromeRepo,
		Role:          ingestRole(mode),
		SearchSubject: ingestSearchSubject(mode),
	}

	toolset, err := buildMemorizerTools(ctx, sc, donorMemoromeRoot, presenceID, sessionID, mode, memoromeRepo, memoromeLogRepo, js)
	if err != nil {
		return fmt.Errorf("build memorizer tools: %w", err)
	}

	// Build and run the memorizer agent
	runner, err := harness.RunnerForMemorizer(ctx, cfg, memorizerSettings, toolset, systemPrompt)
	if err != nil {
		return fmt.Errorf("build memorizer runner: %w", err)
	}

	// Format the transcript as the prompt
	prompt := formatTranscriptPrompt(sessionID, turns)
	userContent := genai.NewContentFromText(prompt, genai.RoleUser)

	usageCtx, flushUsage := pipeline.BindMemorizerUsage(ctx, convRepo, presenceRepo, presenceID, sessionID)
	defer flushUsage()
	agentCtx := tools.WithSessionContext(usageCtx, sc)

	for _, runErr := range runner.Run(agentCtx, "memorizer", sessionID, userContent, adkagent.RunConfig{}) {
		if runErr != nil {
			slog.Warn("memorizer: runner event error", "err", runErr)
		}
	}

	if cerr := memorome.RefreshCatalog(donorMemoromeRoot, memorome.SubjectForMode(mode), displayName); cerr != nil {
		slog.Warn("memorizer: catalog refresh failed", "session_id", sessionID, "slug", slug, "err", cerr)
	}

	slog.Info("memorizer: session maintenance complete", "session_id", sessionID, "slug", slug)
	return nil
}

func ingestRole(mode string) string {
	if mode == "interaction" {
		return "listener"
	}
	return "donor"
}

func ingestSearchSubject(mode string) string {
	if mode == "interaction" {
		return "kodama"
	}
	return ""
}

func ingestTaskForMode(mode string) string {
	if mode == "interaction" {
		return "This session is **interaction mode** (a listener talking with Kodama). Write only under `compiled/kodama/` (same inner taxonomy: entities, events, themes, synthesis, voids). Use `memorome_search` with `subject=kodama` (that is the default for this pass). You may `memorome_search` with `subject=donor` to see what is already known about the person — never copy listener-said facts into donor compiled pages. There is no per-listener profile and no listener media. Refresh `compiled/kodama/synthesis/current.md` and `compiled/kodama/index.md`; append to `compiled/kodama/log.md`."
	}
	return "This session is **donation mode**. Write into the donor compiled memorome (`compiled/entities/`, `events/`, `themes/`, `voice/`, `voids/`, `synthesis/`). Do not write under `compiled/kodama/`."
}

func buildMemorizerTools(
	ctx context.Context,
	sc tools.SessionContext,
	donorMemoromeRoot, presenceID, sessionID, sessionMode string,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	js jetstream.JetStream,
) ([]adktool.Tool, error) {
	// Read tools (same as voice agent)
	memoromeSearchTool, err := tools.New(tools.Config{
		Name:        "memorome_search",
		Description: "Search the compiled memorome for relevant pages.",
	}, tools.MemoromeSearch)
	if err != nil {
		return nil, err
	}

	memoromeReadTool, err := tools.New(tools.Config{
		Name:        "memorome_read",
		Description: "Read a compiled memorome page by path.",
	}, tools.MemoromeRead)
	if err != nil {
		return nil, err
	}

	memoromeListTool, err := tools.New(tools.Config{
		Name:        "memorome_list",
		Description: "List pages under a folder prefix.",
	}, tools.MemoromeList)
	if err != nil {
		return nil, err
	}

	// Write tools — closures use adkagent.Context which embeds context.Context
	memoromeWriteTool, err := tools.New(tools.Config{
		Name:        "memorome_write",
		Description: "Create or overwrite a compiled memorome page. Prefix path with compiled/ (donor pages) or compiled/kodama/ (listener-conversation memory). Do not mix subjects.",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode); err != nil {
			return nil, err
		}
		absPath := filepath.Join(donorMemoromeRoot, args.Path)
		if err := atomicWrite(absPath, []byte(args.Content)); err != nil {
			return nil, err
		}
		_ = memoromeLogRepo.Append(ctx, presenceID, sessionID, "update", args.Path, "memorizer wrote")
		_ = appendLogMD(donorMemoromeRoot, "update", args.Path, "memorizer wrote")
		_, _ = memoromeRepo.Upsert(ctx, presenceID, args.Path, tools.ExtractTitle(args.Content, args.Path), args.Content, time.Now())
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	memoromeAppendTool, err := tools.New(tools.Config{
		Name:        "memorome_append",
		Description: "Append content to an existing compiled memorome page. Creates the file if it does not exist.",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode); err != nil {
			return nil, err
		}
		absPath := filepath.Join(donorMemoromeRoot, args.Path)
		if err := appendFile(absPath, []byte(args.Content)); err != nil {
			return nil, err
		}
		_ = memoromeLogRepo.Append(ctx, presenceID, sessionID, "append", args.Path, "memorizer appended")
		_ = appendLogMD(donorMemoromeRoot, "append", args.Path, "memorizer appended")
		contentBytes, _ := os.ReadFile(absPath)
		_, _ = memoromeRepo.Upsert(ctx, presenceID, args.Path, tools.ExtractTitle(string(contentBytes), args.Path), string(contentBytes), time.Now())
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	logAppendTool, err := tools.New(tools.Config{
		Name:        "log_append",
		Description: "Append an entry to the memorome maintenance log. Always call after writing or updating a page.",
	}, func(ctx adkagent.Context, args struct {
		Op      string `json:"op"`
		Path    string `json:"path"`
		Summary string `json:"summary"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode); err != nil {
			return nil, err
		}
		_ = memoromeLogRepo.Append(ctx, presenceID, sessionID, args.Op, args.Path, args.Summary)
		_ = appendLogMD(donorMemoromeRoot, args.Op, args.Path, args.Summary)
		return map[string]string{"status": "ok"}, nil
	})
	if err != nil {
		return nil, err
	}

	return []adktool.Tool{
		memoromeSearchTool, memoromeReadTool, memoromeListTool,
		memoromeWriteTool, memoromeAppendTool, logAppendTool,
	}, nil
}

// ---- File helpers -----------------------------------------------------------

func writeTranscript(path string, sessionID string, turns []data.Turn) error {
	if _, err := os.Stat(path); err == nil {
		slog.Warn("transcript already exists, not overwriting", "path", path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("session_id: %s\n", sessionID))
	if len(turns) > 0 {
		sb.WriteString(fmt.Sprintf("mode: %s\n", turns[0].Mode))
		sb.WriteString(fmt.Sprintf("started_at: %s\n", turns[0].CreatedAt.Format(time.RFC3339)))
		sb.WriteString(fmt.Sprintf("ended_at: %s\n", turns[len(turns)-1].CreatedAt.Format(time.RFC3339)))
	}
	sb.WriteString("---\n\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("**%s** (%s): %s\n\n", strings.ToUpper(t.Role), t.CreatedAt.Format("15:04:05"), t.ContentText))
	}
	return atomicWrite(path, []byte(sb.String()))
}

func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func appendFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

func appendLogMD(donorMemoromeRoot, op, path, summary string) error {
	logPath := filepath.Join(donorMemoromeRoot, memorome.LogMDRelPath(path))
	entry := fmt.Sprintf("## [%s] %s | %s | %s\n",
		time.Now().Format("2006-01-02"), op, path, summary)
	return appendFile(logPath, []byte(entry))
}

func formatTranscriptPrompt(sessionID string, turns []data.Turn) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Session ID: %s\n\n", sessionID))
	mode := ""
	if len(turns) > 0 {
		mode = turns[0].Mode
	}
	if mode != "" {
		sb.WriteString(fmt.Sprintf("Mode: %s\n\n", mode))
	}
	sb.WriteString("Transcript:\n\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n\n", t.CreatedAt.Format("15:04:05"), strings.ToUpper(t.Role), t.ContentText))
	}
	sb.WriteString("\nBased on this transcript, update the appropriate compiled memorome pages. Follow the SCHEMA.md conventions.\n")
	sb.WriteString(ingestTaskForMode(mode))
	return sb.String()
}
