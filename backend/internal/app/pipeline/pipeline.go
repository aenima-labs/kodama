// Package pipeline runs the Kodama async pipeline worker (embeddings + wiki maintenance).
package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the pipeline worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, _ *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(db)
	wikiRepo := data.NewWikiPageRepo(db)
	wikiLogRepo := data.NewWikiLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	embedder := ollamamodel.NewEmbedder(cfg.Ollama.BaseURL, cfg.Ollama.EmbedModel)
	wikiRoot := config.WikiRoot()

	slog.Info("pipeline worker starting",
		"ollama", cfg.Ollama.BaseURL,
		"embed_model", cfg.Ollama.EmbedModel,
		"wiki_root", wikiRoot,
	)

	g, ctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedConvConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedConversation(ctx, id, convRepo, embedder)
			})
	})

	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedWikiConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedWikiPage(ctx, id, wikiRepo, embedder)
			})
	})

	g.Go(func() error {
		return runMaintainerConsumer(ctx, js, cfg, wikiRoot,
			convRepo, wikiRepo, wikiLogRepo, presenceRepo, embedder)
	})

	// The continuously-running "slow thinker": independent of the session-end
	// NATS trigger above, this scanner periodically looks for any session
	// that has gone quiet but was never maintained (missed trigger, dropped
	// message, process restart) and folds it into the wiki. See
	// runMaintenanceScanner for details.
	g.Go(func() error {
		return runMaintenanceScanner(ctx, cfg, wikiRoot,
			convRepo, wikiRepo, wikiLogRepo, presenceRepo, embedder, js)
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

func embedConversation(ctx context.Context, id string, repo *data.ConversationRepo, emb *ollamamodel.Embedder) error {
	var text string
	err := repo.DB().QueryRow(ctx,
		`SELECT content_text FROM conversations WHERE id = ? AND embedding IS NULL`, id,
	).Scan(&text)
	if err != nil {
		return nil // already embedded or not found
	}
	vec, err := emb.EmbedText(ctx, text)
	if err != nil {
		return fmt.Errorf("embed conversation: %w", err)
	}
	return repo.UpdateEmbedding(ctx, id, vec)
}

func embedWikiPage(ctx context.Context, id string, repo *data.WikiPageRepo, emb *ollamamodel.Embedder) error {
	var content string
	err := repo.DB().QueryRow(ctx,
		`SELECT content FROM wiki_pages WHERE id = ? AND embedding IS NULL`, id,
	).Scan(&content)
	if err != nil {
		return nil // already embedded or not found
	}
	vec, err := emb.EmbedText(ctx, content)
	if err != nil {
		return fmt.Errorf("embed wiki page: %w", err)
	}
	return repo.UpdateEmbedding(ctx, id, vec)
}

// ---- Maintainer consumer ----------------------------------------------------

func runMaintainerConsumer(
	ctx context.Context,
	js jetstream.JetStream,
	cfg *config.Config,
	wikiRoot string,
	convRepo *data.ConversationRepo,
	wikiRepo *data.WikiPageRepo,
	wikiLogRepo *data.WikiLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder *ollamamodel.Embedder,
) error {
	cons, err := js.Consumer(ctx, queue.MaintainStream, queue.MaintainConsumer)
	if err != nil {
		return fmt.Errorf("get maintainer consumer: %w", err)
	}
	slog.Info("maintainer consumer running")

	msgCtx, err := cons.Messages()
	if err != nil {
		return fmt.Errorf("messages iter maintainer: %w", err)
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
			slog.Warn("maintainer: next message error", "err", err)
			time.Sleep(time.Second)
			continue
		}

		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(msg.Data(), &payload); err != nil || payload.SessionID == "" {
			slog.Warn("maintainer: invalid payload")
			_ = msg.Ack()
			continue
		}

		maintainCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err = maintainSession(maintainCtx, payload.SessionID, cfg, wikiRoot,
			convRepo, wikiRepo, wikiLogRepo, presenceRepo, embedder, js)
		cancel()

		if err != nil {
			slog.Error("maintainer: session error", "session_id", payload.SessionID, "err", err)
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

// ---- Continuous maintenance scanner ("slow thinker") -----------------------

// runMaintenanceScanner is the continuously-running background process the
// wiki depends on for staying current: on a fixed interval it looks for any
// session whose turns have gone quiet (settled) but that was never
// maintained — e.g. the process crashed before the session-end NATS message
// was published, the message was dropped, or the client disconnected
// uncleanly. It runs the exact same maintainSession path as the fast,
// event-triggered route in runMaintainerConsumer, so the wiki converges
// eventually even without a clean session-end signal, not just when one
// arrives.
func runMaintenanceScanner(
	ctx context.Context,
	cfg *config.Config,
	wikiRoot string,
	convRepo *data.ConversationRepo,
	wikiRepo *data.WikiPageRepo,
	wikiLogRepo *data.WikiLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder *ollamamodel.Embedder,
	js jetstream.JetStream,
) error {
	interval := cfg.Pipeline.MaintainInterval()
	settle := cfg.Pipeline.MaintainSettle()
	slog.Info("maintenance scanner running", "interval", interval, "settle", settle)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			ids, err := sessionsNeedingMaintenance(ctx, convRepo.DB(), settle)
			if err != nil {
				slog.Warn("maintenance scanner: list error", "err", err)
				continue
			}
			for _, id := range ids {
				scanCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				if err := maintainSession(scanCtx, id, cfg, wikiRoot,
					convRepo, wikiRepo, wikiLogRepo, presenceRepo, embedder, js); err != nil {
					slog.Warn("maintenance scanner: session error", "session_id", id, "err", err)
				}
				cancel()
			}
		}
	}
}

// sessionsNeedingMaintenance returns session IDs that have conversation
// turns, are not yet maintained, and whose most recent turn is older than
// settle — so an in-progress conversation is never grabbed mid-session.
func sessionsNeedingMaintenance(ctx context.Context, db *data.DB, settle time.Duration) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT s.id
		FROM sessions s
		JOIN conversations c ON c.session_id = s.id
		JOIN presences p ON p.id = s.presence_id
		WHERE s.maintained_at IS NULL
		  AND COALESCE(p.kind, 'real') != 'eval'
		GROUP BY s.id
		HAVING MAX(c.created_at) <= unixepoch('now') - ?`,
		int64(settle/time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("sessions needing maintenance: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// claimSessionForMaintenance atomically marks a session maintained,
// returning true only if this call performed the claim — i.e. no other
// caller (the event-triggered consumer or a previous scan tick) had already
// maintained it. A caller that fails after claiming must call
// releaseSessionClaim so the session is retried on the next pass.
func claimSessionForMaintenance(ctx context.Context, db *data.DB, sessionID string) (bool, error) {
	res, err := db.Exec(ctx,
		`UPDATE sessions SET maintained_at = unixepoch('now') WHERE id = ? AND maintained_at IS NULL`,
		sessionID,
	)
	if err != nil {
		return false, fmt.Errorf("claim session: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim session: %w", err)
	}
	return n > 0, nil
}

// releaseSessionClaim clears maintained_at so a failed maintenance attempt
// is retried by a later scan tick or NATS redelivery instead of silently
// leaving the session un-maintained forever.
func releaseSessionClaim(ctx context.Context, db *data.DB, sessionID string) {
	if _, err := db.Exec(ctx, `UPDATE sessions SET maintained_at = NULL WHERE id = ?`, sessionID); err != nil {
		slog.Warn("failed to release session maintenance claim", "session_id", sessionID, "err", err)
	}
}

// maintainSession is the "slow thinker" itself: it folds one session's
// turns into the wiki. It is called from two places — the fast, event-
// triggered path (runMaintainerConsumer, on session end) and the
// continuously-running backstop (runMaintenanceScanner, on a timer) — so it
// claims the session via sessions.maintained_at before doing any work,
// guaranteeing a session is only ever maintained once regardless of which
// path (or how many concurrent ticks) reach it first.
func maintainSession(
	ctx context.Context,
	sessionID string,
	cfg *config.Config,
	wikiRoot string,
	convRepo *data.ConversationRepo,
	wikiRepo *data.WikiPageRepo,
	wikiLogRepo *data.WikiLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder *ollamamodel.Embedder,
	js jetstream.JetStream,
) (err error) {
	slog.Info("maintainer: starting session maintenance", "session_id", sessionID)

	turns, ferr := convRepo.BySession(ctx, sessionID)
	if ferr != nil {
		return fmt.Errorf("fetch session turns: %w", ferr)
	}
	if len(turns) == 0 {
		slog.Info("maintainer: no turns found, skipping", "session_id", sessionID)
		return nil
	}

	claimed, cerr := claimSessionForMaintenance(ctx, convRepo.DB(), sessionID)
	if cerr != nil {
		return fmt.Errorf("claim session: %w", cerr)
	}
	if !claimed {
		slog.Info("maintainer: session already maintained, skipping", "session_id", sessionID)
		return nil
	}
	// If anything below fails, release the claim so a later delivery/scan
	// retries this session instead of silently leaving it un-maintained.
	defer func() {
		if err != nil {
			releaseSessionClaim(context.Background(), convRepo.DB(), sessionID)
		}
	}()

	presenceID := turns[0].PresenceID

	var slug, displayName string
	_ = presenceRepo.DB().QueryRow(ctx,
		`SELECT COALESCE(slug,''), COALESCE(display_name,'') FROM presences WHERE id = ?`, presenceID,
	).Scan(&slug, &displayName)
	if slug == "" {
		slog.Warn("maintainer: no slug for presence, skipping", "presence_id", presenceID)
		return nil
	}

	// The maintainer ("slow thinker") uses its own independently-selected
	// LLM slot — see provider.ProfileSettings.Thinker — rather than the
	// realtime voice reasoning slot, since it can afford a larger/slower
	// model with higher reasoning effort. Falls back to the deployment
	// default (zero LLMSettings) if the profile has no saved settings.
	var thinkerSettings provider.LLMSettings
	if rawSettings, serr := presenceRepo.GetSettings(ctx, presenceID); serr != nil {
		slog.Warn("maintainer: failed to load presence settings, using deployment default", "presence_id", presenceID, "err", serr)
	} else if rawSettings != "" {
		var profile provider.ProfileSettings
		if uerr := json.Unmarshal([]byte(rawSettings), &profile); uerr != nil {
			slog.Warn("maintainer: failed to parse presence settings, using deployment default", "presence_id", presenceID, "err", uerr)
		} else {
			thinkerSettings = profile.Thinker
		}
	}

	donorWikiRoot := filepath.Join(wikiRoot, slug)

	transcriptPath := filepath.Join(donorWikiRoot, "raw", "transcripts", "session-"+sessionID+".md")
	if err := writeTranscript(transcriptPath, sessionID, turns); err != nil {
		return fmt.Errorf("write transcript: %w", err)
	}

	schemaPath := filepath.Join(donorWikiRoot, "SCHEMA.md")
	schemaBytes, readErr := os.ReadFile(schemaPath)
	if readErr != nil {
		slog.Warn("maintainer: SCHEMA.md not found, using default schema", "err", readErr)
		name := displayName
		if name == "" {
			name = slug
		}
		schemaBytes = []byte(harness.DefaultSchemaMD(name))
	}
	systemPrompt := string(schemaBytes) + "\n\n## Your task\n\nYou have just received a session transcript. Read it, then update the appropriate wiki pages."

	sc := tools.SessionContext{
		PresenceID:    presenceID,
		Embedder:      embedder,
		Conversations: convRepo,
		WikiPages:     wikiRepo,
	}

	toolset, err := buildMaintainerTools(ctx, sc, donorWikiRoot, presenceID, sessionID, wikiRepo, wikiLogRepo, js)
	if err != nil {
		return fmt.Errorf("build maintainer tools: %w", err)
	}

	runner, err := harness.RunnerForMaintainer(ctx, cfg, thinkerSettings, toolset, systemPrompt)
	if err != nil {
		return fmt.Errorf("build maintainer runner: %w", err)
	}

	prompt := formatTranscriptPrompt(sessionID, turns)
	userContent := genai.NewContentFromText(prompt, genai.RoleUser)
	agentCtx := tools.WithSessionContext(ctx, sc)

	for _, runErr := range runner.Run(agentCtx, "maintainer", sessionID, userContent, adkagent.RunConfig{}) {
		if runErr != nil {
			slog.Warn("maintainer: runner event error", "err", runErr)
		}
	}

	slog.Info("maintainer: session maintenance complete", "session_id", sessionID, "slug", slug)
	return nil
}

func buildMaintainerTools(
	ctx context.Context,
	sc tools.SessionContext,
	donorWikiRoot, presenceID, sessionID string,
	wikiRepo *data.WikiPageRepo,
	wikiLogRepo *data.WikiLogRepo,
	js jetstream.JetStream,
) ([]adktool.Tool, error) {
	wikiSearchTool, err := functiontool.New(functiontool.Config{
		Name:        "wiki_search",
		Description: "Search the wiki for relevant pages.",
	}, tools.WikiSearch)
	if err != nil {
		return nil, err
	}

	wikiReadTool, err := functiontool.New(functiontool.Config{
		Name:        "wiki_read",
		Description: "Read a wiki page by path.",
	}, tools.WikiRead)
	if err != nil {
		return nil, err
	}

	wikiListTool, err := functiontool.New(functiontool.Config{
		Name:        "wiki_list",
		Description: "List pages under a folder prefix.",
	}, tools.WikiList)
	if err != nil {
		return nil, err
	}

	wikiWriteTool, err := functiontool.New(functiontool.Config{
		Name:        "wiki_write",
		Description: "Create or overwrite a wiki page. Use for new pages or complete rewrites. Prefix path with 'wiki/' (e.g. wiki/listeners/some-uuid.md).",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		absPath := filepath.Join(donorWikiRoot, args.Path)
		if err := atomicWrite(absPath, []byte(args.Content)); err != nil {
			return nil, err
		}
		_ = wikiLogRepo.Append(ctx, presenceID, sessionID, "update", args.Path, "maintainer wrote")
		_ = appendLogMD(donorWikiRoot, "update", args.Path, "maintainer wrote")
		_, _ = wikiRepo.Upsert(ctx, presenceID, args.Path, tools.ExtractTitle(args.Content, args.Path), args.Content, time.Now())
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	wikiAppendTool, err := functiontool.New(functiontool.Config{
		Name:        "wiki_append",
		Description: "Append content to an existing wiki page. Creates the file if it does not exist.",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		absPath := filepath.Join(donorWikiRoot, args.Path)
		if err := appendFileBytes(absPath, []byte(args.Content)); err != nil {
			return nil, err
		}
		_ = wikiLogRepo.Append(ctx, presenceID, sessionID, "append", args.Path, "maintainer appended")
		_ = appendLogMD(donorWikiRoot, "append", args.Path, "maintainer appended")
		contentBytes, _ := os.ReadFile(absPath)
		_, _ = wikiRepo.Upsert(ctx, presenceID, args.Path, tools.ExtractTitle(string(contentBytes), args.Path), string(contentBytes), time.Now())
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	logAppendTool, err := functiontool.New(functiontool.Config{
		Name:        "log_append",
		Description: "Append an entry to the wiki maintenance log. Always call after writing or updating a page.",
	}, func(ctx adkagent.Context, args struct {
		Op      string `json:"op"`
		Path    string `json:"path"`
		Summary string `json:"summary"`
	}) (map[string]string, error) {
		_ = wikiLogRepo.Append(ctx, presenceID, sessionID, args.Op, args.Path, args.Summary)
		_ = appendLogMD(donorWikiRoot, args.Op, args.Path, args.Summary)
		return map[string]string{"status": "ok"}, nil
	})
	if err != nil {
		return nil, err
	}

	return []adktool.Tool{
		wikiSearchTool, wikiReadTool, wikiListTool,
		wikiWriteTool, wikiAppendTool, logAppendTool,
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

func atomicWrite(path string, fileData []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, fileData, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func appendFileBytes(path string, fileData []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(fileData)
	return err
}

func appendLogMD(donorWikiRoot, op, path, summary string) error {
	logPath := filepath.Join(donorWikiRoot, "wiki", "log.md")
	entry := fmt.Sprintf("## [%s] %s | %s | %s\n",
		time.Now().Format("2006-01-02"), op, path, summary)
	return appendFileBytes(logPath, []byte(entry))
}

func formatTranscriptPrompt(sessionID string, turns []data.Turn) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Session ID: %s\n\n", sessionID))
	sb.WriteString("Transcript:\n\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n\n", t.CreatedAt.Format("15:04:05"), strings.ToUpper(t.Role), t.ContentText))
	}
	sb.WriteString("\nBased on this transcript, update the appropriate wiki pages. Follow the SCHEMA.md conventions.")
	return sb.String()
}
