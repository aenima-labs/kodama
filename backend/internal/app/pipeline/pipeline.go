// Package pipeline runs the Kodama async pipeline worker (embeddings + memorome maintenance).
package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	adkagent "google.golang.org/adk/v2/agent"
	adksession "google.golang.org/adk/v2/session"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/busy"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/adapt"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/usage"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Run starts the pipeline worker. It blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config, db *data.DB, _ *nats.Conn, js jetstream.JetStream) error {
	convRepo := data.NewConversationRepo(db)
	memoromeRepo := data.NewMemoromePageRepo(db)
	memoromeLogRepo := data.NewMemoromeLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)

	embedder, err := provider.BuildEmbedder(cfg)
	if err != nil {
		return fmt.Errorf("pipeline: build embedder: %w", err)
	}
	memoromeRoot := config.MemoromeRoot()

	if n, err := db.ClearStaleEmbeddings(ctx, embedder.Model()); err != nil {
		return fmt.Errorf("pipeline: clear stale embeddings: %w", err)
	} else if n > 0 {
		slog.Info("pipeline: cleared stale embeddings", "rows", n)
	}
	slog.Info("pipeline worker starting",
		"embed_provider", cfg.Models.EmbedProvider,
		"embed_model", embedder.Model(),
		"memorome_root", memoromeRoot,
	)

	g, ctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedConvConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedConversation(ctx, id, convRepo, embedder)
			})
	})

	g.Go(func() error {
		return runEmbedConsumer(ctx, js, queue.EmbedMemoromeConsumer, queue.EmbeddingsStream,
			func(ctx context.Context, id string) error {
				return embedMemoromePage(ctx, id, memoromeRepo, embedder)
			})
	})

	g.Go(func() error {
		return runMemorizerConsumer(ctx, js, cfg, memoromeRoot,
			convRepo, memoromeRepo, memoromeLogRepo, presenceRepo, embedder)
	})

	// The continuously-running memorizer ingest: independent of the session-end
	// NATS trigger above, this scanner periodically looks for any session
	// that has gone quiet but was never maintained (missed trigger, dropped
	// message, process restart) and folds it into the compiled memorome. See
	// runMemorizerScanner for details.
	g.Go(func() error {
		return runMemorizerScanner(ctx, cfg, memoromeRoot,
			convRepo, memoromeRepo, memoromeLogRepo, presenceRepo, embedder, js)
	})

	// The contradiction pass: a periodic look over recently changed donor
	// pages for claims that cannot both be true, filed as contradiction voids.
	g.Go(func() error {
		return runContradictionScanner(ctx, cfg, memoromeRoot, db, presenceRepo, embedder, js)
	})

	g.Go(func() error {
		return RunMediaAnalyzeConsumer(ctx, js, cfg, db, memoromeRoot)
	})

	// Backfill: pages/turns whose embedding BLOB is still NULL (failed
	// jobs, pre-cloud-embedder writes). Publishes the same embed subjects
	// the live writers use; not a full historical re-embed.
	g.Go(func() error {
		return runEmbedBackfillScanner(ctx, cfg, convRepo, memoromeRepo, js)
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
	msgs, err := queue.Consume(ctx, js, streamName, consumerName, "embed consumer")
	if err != nil {
		return err
	}
	defer msgs.Stop()
	slog.Info("embed consumer running", "consumer", consumerName)

	for {
		msg, err := msgs.Next(ctx)
		if err != nil {
			return nil // ctx is done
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
			delivered := embedDeliveryCount(msg)
			if delivered >= embedMaxDeliver {
				slog.Error("embed consumer: dropping after MaxDeliver",
					"consumer", consumerName, "id", payload.ID,
					"delivered", delivered, "err", err)
				embedGaveUp.Store(payload.ID, struct{}{})
			} else {
				slog.Warn("embed consumer: handler error",
					"consumer", consumerName, "id", payload.ID, "err", err)
			}
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

// embedConversation embeds a turn that has no vector. A turn longer than
// one chunk is embedded chunk by chunk and stored as their mean
// (memorome.EmbedText), so no request exceeds the embedder's context.
func embedConversation(ctx context.Context, id string, repo *data.ConversationRepo, emb model.Embedder) error {
	var text string
	err := repo.DB().QueryRow(ctx,
		`SELECT content_text FROM conversations WHERE id = ? AND embedding IS NULL`, id,
	).Scan(&text)
	if err != nil {
		return nil // already embedded or not found
	}
	vec, err := memorome.EmbedText(ctx, emb, text)
	if err != nil {
		return fmt.Errorf("embed conversation: %w", err)
	}
	if vec == nil {
		return nil // no text to embed
	}
	return repo.UpdateEmbedding(ctx, id, emb.Model(), vec)
}

// embedMemoromePage gives every chunk of a page a vector and marks the page
// complete (memorome.EmbedPage). Chunks stored by an earlier, interrupted
// job are not embedded again. A page rewritten meanwhile is left to the job
// its rewrite queued.
func embedMemoromePage(ctx context.Context, id string, repo *data.MemoromePageRepo, emb model.Embedder) error {
	page, err := repo.PageToEmbed(ctx, id)
	if errors.Is(err, data.ErrPageNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("embed memorome page: %w", err)
	}
	if page.Complete(emb.Model()) {
		return nil
	}
	if _, err := memorome.EmbedPage(ctx, repo, emb, page, false); err != nil {
		return fmt.Errorf("embed memorome page: %w", err)
	}
	return nil
}

const embedMaxDeliver = 5

func embedDeliveryCount(msg jetstream.Msg) uint64 {
	meta, err := msg.Metadata()
	if err != nil {
		return 0
	}
	return meta.NumDelivered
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
	msgs, err := queue.Consume(ctx, js, queue.MaintainStream, queue.MaintainConsumer, "memorizer")
	if err != nil {
		return err
	}
	defer msgs.Stop()
	slog.Info("memorizer consumer running")

	for {
		msg, err := msgs.Next(ctx)
		if err != nil {
			return nil // ctx is done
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

		if errors.Is(err, errNoPages) || errors.Is(err, errLostCalls) {
			// Acked, not redelivered at once: the scanner retries on its interval.
			slog.Warn("memorizer: session left unmaintained", "session_id", payload.SessionID, "err", err)
			_ = msg.Ack()
			continue
		}
		if err != nil {
			slog.Error("memorizer: session error", "session_id", payload.SessionID, "err", err)
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

// ---- Continuous maintenance scanner (memorizer ingest) -----------------------

// runMemorizerScanner is the continuously-running background process the
// compiled memorome depends on for staying current: on a fixed interval it looks for any
// session whose turns have gone quiet (settled) but that was never
// maintained — e.g. the process crashed before the session-end NATS message
// was published, the message was dropped, or the client disconnected
// uncleanly. It runs the exact same memorizerIngest path as the fast,
// event-triggered route in runMemorizerConsumer, so the compiled memorome converges
// eventually even without a clean session-end signal, not just when one
// arrives.
func runMemorizerScanner(
	ctx context.Context,
	cfg *config.Config,
	memoromeRoot string,
	convRepo *data.ConversationRepo,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	presenceRepo *data.PresenceRepo,
	embedder model.Embedder,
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
			ids, err := sessionsNeedingMemorizer(ctx, convRepo.DB(), settle)
			if err != nil {
				slog.Warn("maintenance scanner: list error", "err", err)
				continue
			}
			for _, id := range ids {
				release := busy.Hold("memorizer scan")
				scanCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				if err := memorizerIngest(scanCtx, id, cfg, memoromeRoot,
					convRepo, memoromeRepo, memoromeLogRepo, presenceRepo, embedder, js); err != nil {
					slog.Warn("maintenance scanner: session error", "session_id", id, "err", err)
				}
				cancel()
				release()
			}
		}
	}
}

// runEmbedBackfillScanner republishes embed jobs for conversation turns
// whose embedding BLOB is still NULL and memorome pages that are not
// complete (no complete marker). Live writers publish
// on upsert; this catches jobs that NAK'd before a working cloud embedder,
// or pages written before embed-on-write. Bounded per tick so it cannot
// flood JetStream.
func runEmbedBackfillScanner(
	ctx context.Context,
	cfg *config.Config,
	convRepo *data.ConversationRepo,
	memoromeRepo *data.MemoromePageRepo,
	js jetstream.JetStream,
) error {
	interval := cfg.Pipeline.MaintainInterval()
	slog.Info("embed backfill scanner running", "interval", interval)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			n, err := publishNullEmbeddings(ctx, convRepo.DB(), js)
			if err != nil {
				slog.Warn("embed backfill: scan error", "err", err)
				continue
			}
			if n > 0 {
				slog.Info("embed backfill: republished", "jobs", n)
			}
		}
	}
}

const embedBackfillBatch = 32

// embedGaveUp holds the embed jobs this process dropped after MaxDeliver.
// The backfill skips them: a page that can never embed (one longer than
// the model's input limit) was republished every minute, failing five
// times each round and keeping the instance from ever scaling to zero.
// A restart tries each of them once more.
var embedGaveUp sync.Map

func embedGaveUpCount() int {
	n := 0
	embedGaveUp.Range(func(any, any) bool {
		n++
		return true
	})
	return n
}

func publishNullEmbeddings(ctx context.Context, db *data.DB, js jetstream.JetStream) (int, error) {
	n := 0
	convIDs, err := listNullEmbeddingIDs(ctx, db, `SELECT id FROM conversations WHERE embedding IS NULL LIMIT ?`)
	if err != nil {
		return 0, err
	}
	for _, id := range convIDs {
		if err := queue.PublishEmbed(ctx, js, queue.EmbedConvSubject, id); err != nil {
			slog.Warn("embed backfill: publish conversation", "id", id, "err", err)
			continue
		}
		n++
	}
	pageIDs, err := listNullEmbeddingIDs(ctx, db, `SELECT id FROM memorome_pages WHERE embedding_model = '' LIMIT ?`)
	if err != nil {
		return n, err
	}
	for _, id := range pageIDs {
		if err := queue.PublishEmbed(ctx, js, queue.EmbedMemoromeSubject, id); err != nil {
			slog.Warn("embed backfill: publish page", "id", id, "err", err)
			continue
		}
		n++
	}
	return n, nil
}

// listNullEmbeddingIDs returns up to embedBackfillBatch ids from q (which
// takes a LIMIT), leaving out jobs this process gave up on.
func listNullEmbeddingIDs(ctx context.Context, db *data.DB, q string) ([]string, error) {
	rows, err := db.Query(ctx, q, embedBackfillBatch+embedGaveUpCount())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if _, skip := embedGaveUp.Load(id); skip {
			continue
		}
		if len(ids) < embedBackfillBatch {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// sessionsNeedingMemorizer returns session IDs that have conversation
// turns, are not yet maintained, and whose most recent turn is older than
// settle — so an in-progress conversation is never grabbed mid-session.
func sessionsNeedingMemorizer(ctx context.Context, db *data.DB, settle time.Duration) ([]string, error) {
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

// claimSessionForMemorizer atomically marks a session maintained,
// returning true only if this call performed the claim — i.e. no other
// caller (the event-triggered consumer or a previous scan tick) had already
// maintained it. A caller that fails after claiming must call
// releaseSessionClaim so the session is retried on the next pass.
func claimSessionForMemorizer(ctx context.Context, db *data.DB, sessionID string) (bool, error) {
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

// memorizerJobsOff reports whether the presence's active settings turn the
// memorizer off (provider.ProfileSettings.MemorizerJobs). A presence with
// no settings, or settings that cannot be read, is ingested as usual.
func memorizerJobsOff(ctx context.Context, presenceRepo *data.PresenceRepo, presenceID string) bool {
	row, err := presenceRepo.GetActiveSettings(ctx, presenceID)
	if err != nil {
		return false
	}
	doc, err := settingsutil.Unmarshal(row.Document)
	if err != nil {
		return false
	}
	return doc.Models.MemorizerJobsOff()
}

// memorizerIngest is the memorizer ingest itself: it folds one session's
// turns into the compiled memorome. It is called from two places — the fast, event-
// triggered path (runMemorizerConsumer, on session end) and the
// continuously-running backstop (runMemorizerScanner, on a timer) — so it
// claims the session via sessions.maintained_at before doing any work,
// guaranteeing a session is only ever maintained once regardless of which
// path (or how many concurrent ticks) reach it first. A donation session
// whose pass wrote no page, or lost tool calls, is released again; see
// maxIncompletePasses.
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
) (err error) {
	if incompletePasses.exhausted(sessionID) {
		return nil
	}
	slog.Info("memorizer: starting session maintenance", "session_id", sessionID)

	turns, ferr := convRepo.BySession(ctx, sessionID)
	if ferr != nil {
		return fmt.Errorf("fetch session turns: %w", ferr)
	}
	if len(turns) == 0 {
		slog.Info("memorizer: no turns found, skipping", "session_id", sessionID)
		return nil
	}

	// memorizer_jobs=off on the presence (an evaluation run): the session is
	// closed without being compiled. It is claimed, so the scanner does not
	// bring it back every minute, and it is not compiled later either: the
	// memorome must stay as it was for the next trial.
	if memorizerJobsOff(ctx, presenceRepo, turns[0].PresenceID) {
		if _, cerr := claimSessionForMemorizer(ctx, convRepo.DB(), sessionID); cerr != nil {
			return fmt.Errorf("claim session: %w", cerr)
		}
		slog.Info("memorizer: jobs are off for this presence; session closed without ingest",
			"session_id", sessionID, "presence_id", turns[0].PresenceID)
		return nil
	}

	claimed, cerr := claimSessionForMemorizer(ctx, convRepo.DB(), sessionID)
	if cerr != nil {
		return fmt.Errorf("claim session: %w", cerr)
	}
	if !claimed {
		slog.Info("memorizer: session already maintained, skipping", "session_id", sessionID)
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
		return fmt.Errorf("memorizer: no slug for presence %s", presenceID)
	}

	// The memorizer uses its own independently-selected
	// LLM slot — see provider.ProfileSettings.Memorizer — rather than the
	// realtime voice reasoning slot, since it can afford a larger/slower
	// model with higher reasoning effort. Falls back to the deployment
	// default (zero LLMSettings) if the profile has no saved settings.
	var memorizerSettings provider.LLMSettings
	if row, serr := presenceRepo.GetActiveSettings(ctx, presenceID); serr != nil {
		slog.Warn("memorizer: failed to load presence settings, using deployment default", "presence_id", presenceID, "err", serr)
	} else if doc, uerr := settingsutil.Unmarshal(row.Document); uerr != nil {
		slog.Warn("memorizer: failed to parse presence settings, using deployment default", "presence_id", presenceID, "err", uerr)
	} else {
		memorizerSettings = doc.Models.Memorizer
	}

	donorMemoromeRoot := filepath.Join(memoromeRoot, slug)

	transcriptPath := filepath.Join(donorMemoromeRoot, "raw", "transcripts", "session-"+sessionID+".md")
	if err := writeTranscript(transcriptPath, sessionID, turns); err != nil {
		return fmt.Errorf("write transcript: %w", err)
	}

	usageCtx, flushUsage := BindMemorizerUsage(ctx, convRepo, presenceRepo, presenceID, sessionID)
	defer flushUsage()
	var written atomic.Int32
	runErr := runMemorizerAgent(usageCtx, cfg, memorizerPass{
		donorMemoromeRoot: donorMemoromeRoot,
		presenceID:        presenceID,
		displayName:       displayName,
		sessionID:         sessionID,
		turns:             turns,
		settings:          memorizerSettings,
		embedPage: func(ctx context.Context, pageID string) error {
			written.Add(1) // called once for every page a tool has written
			return queue.PublishEmbed(ctx, js, queue.EmbedMemoromeSubject, pageID)
		},
	}, convRepo, memoromeRepo, memoromeLogRepo, embedder)
	lost := errors.Is(runErr, errLostCalls)
	if runErr != nil && !lost {
		return runErr
	}
	// A listener's conversation may hold nothing to remember, and its pass
	// stands even when calls were lost.
	if turns[0].Mode == "interaction" {
		if lost {
			slog.Error("memorizer: listener session maintained although tool calls were lost", "session_id", sessionID, "err", runErr)
		}
		return nil
	}
	if !lost && written.Load() == 0 {
		runErr = errNoPages
	}
	if runErr != nil {
		incompletePasses.record(sessionID)
	}
	return runErr
}

// memorizerPass is one run of the memorizer agent over a session's turns.
// The session's transcript is already under raw/transcripts/ when it starts.
type memorizerPass struct {
	donorMemoromeRoot string
	presenceID        string
	displayName       string
	sessionID         string
	turns             []data.Turn
	settings          provider.LLMSettings
	// promptPreamble is put before the transcript in the user message. A
	// spoken session has none; a transcript file passes its header (date,
	// place), which the turns do not carry.
	promptPreamble string
	// embedPage gives a written page its embedding: the pipeline worker
	// queues it, a command without NATS embeds it in place.
	embedPage func(ctx context.Context, pageID string) error
	// onEvent, when set, sees every event of the agent run.
	onEvent func(*adksession.Event)
	// task, when set, replaces the text after "## Your task": a pass that is
	// not a session ingest (the contradiction pass) says what it is for.
	task string
	// userMessage, when set, is the whole first user message, and the turns
	// are not formatted into it.
	userMessage string
	// allowWrite, when set, is asked about every path memorome_write and
	// memorome_append are given; an error refuses the call.
	allowWrite func(path string) error
}

// runMemorizerAgent builds the memorizer from SCHEMA.md and the six memorome
// tools, runs it once over the pass's turns, and rebuilds the catalog.
func runMemorizerAgent(
	ctx context.Context,
	cfg *config.Config,
	pass memorizerPass,
	convRepo *data.ConversationRepo,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	embedder model.Embedder,
) error {
	sessionID, presenceID, turns := pass.sessionID, pass.presenceID, pass.turns
	donorMemoromeRoot := pass.donorMemoromeRoot

	schemaPath := filepath.Join(donorMemoromeRoot, "SCHEMA.md")
	schemaBytes, readErr := os.ReadFile(schemaPath)
	if readErr != nil {
		return fmt.Errorf("memorizer: SCHEMA.md: %w", readErr)
	}
	mode, listenerID := "", ""
	if len(turns) > 0 {
		mode, listenerID = turns[0].Mode, turns[0].ListenerID
	}

	task := "You have just received a session transcript. Read it, then update the appropriate compiled memorome pages.\n\n" + IngestTaskForMode(mode, listenerID)
	if pass.task != "" {
		task = pass.task
	}
	systemPrompt := string(schemaBytes) + "\n\n## Your task\n\n" + task

	sc := tools.SessionContext{
		PresenceID:    presenceID,
		ListenerID:    listenerID,
		Embedder:      embedder,
		Conversations: convRepo,
		MemoromePages: memoromeRepo,
		Role:          ingestRole(mode),
		SearchSubject: ingestSearchSubject(mode),
	}

	var written atomic.Int32
	embedPage := func(ctx context.Context, pageID string) error {
		written.Add(1) // called once for every page a tool has written
		return pass.embedPage(ctx, pageID)
	}
	toolset, err := buildMemorizerTools(ctx, sc, donorMemoromeRoot, presenceID, sessionID, mode, listenerID, memoromeRepo, memoromeLogRepo, embedPage, pass.allowWrite)
	if err != nil {
		return fmt.Errorf("build memorizer tools: %w", err)
	}

	runner, err := harness.RunnerForMemorizer(ctx, cfg, pass.settings, toolset, systemPrompt)
	if err != nil {
		return fmt.Errorf("build memorizer runner: %w", err)
	}

	prompt := pass.promptPreamble + formatTranscriptPrompt(sessionID, turns)
	if pass.userMessage != "" {
		prompt = pass.userMessage
	}
	agentCtx := tools.WithSessionContext(ctx, sc)

	// One run of the agent, then, while calls Ollama dropped are still owed,
	// another in the same session asking for them again. They are owed until a
	// run drops nothing and writes a page: an answer without a write does not
	// make up for them.
	lost, message := 0, prompt
	for resend := 0; resend <= maxResends; resend++ {
		dropped, before := 0, written.Load()
		var runFailed error
		for ev, runErr := range runner.Run(agentCtx, "memorizer", sessionID, genai.NewContentFromText(message, genai.RoleUser), adkagent.RunConfig{}) {
			if runErr != nil {
				slog.Warn("memorizer: runner event error", "err", runErr)
				runFailed = runErr
			}
			if ev == nil {
				continue
			}
			dropped += adapt.DroppedToolCalls(ev.LLMResponse)
			if pass.onEvent != nil {
				pass.onEvent(ev)
			}
		}
		if runFailed != nil {
			if resend == 0 {
				return fmt.Errorf("memorizer runner: %w", runFailed)
			}
			break // the calls asked for again are still lost
		}
		switch {
		case dropped > 0:
			lost = dropped
		case written.Load() > before:
			lost = 0
		}
		if lost == 0 {
			break
		}
		slog.Warn("memorizer: tool calls were lost", "session_id", sessionID, "lost", lost, "resends", resend)
		message = fmt.Sprintf(resendPrompt, lost)
	}

	refresh := memorome.RefreshCatalog(donorMemoromeRoot, memorome.SubjectDonor, pass.displayName)
	if mode == "interaction" {
		refresh = memorome.RefreshListenerCatalog(donorMemoromeRoot, listenerID, pass.displayName)
	}
	if cerr := refresh; cerr != nil {
		slog.Warn("memorizer: catalog refresh failed", "session_id", sessionID, "err", cerr)
	}

	if lost > 0 {
		return fmt.Errorf("%w: %d still missing after asking again", errLostCalls, lost)
	}
	slog.Info("memorizer: session maintenance complete", "session_id", sessionID)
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

// IngestTaskForMode is the memorizer's task for one session: donation mode
// writes donor pages; interaction mode writes only that listener's folder.
func IngestTaskForMode(mode, listenerID string) string {
	if mode == "interaction" {
		dir := data.ListenerCompiledPrefix(listenerID)
		return "This session is **interaction mode** (a listener talking with Kodama). Write only under `" + dir + "`, this listener's own memory (same inner taxonomy: entities, events, themes, synthesis, voids). Never write about this listener anywhere else, and never under another listener's folder. Use `memorome_search` with `subject=kodama` (that is the default for this pass; it searches only this listener's folder). You may `memorome_search` with `subject=donor` to see what is already known about the person — never copy listener-said facts into donor compiled pages. Refresh `" + dir + "synthesis/current.md`. " + engineOwnedPages
	}
	return "This session is **donation mode**. Write into the donor compiled memorome (`compiled/entities/`, `events/`, `themes/`, `voice/`, `voids/`, `synthesis/`). Do not write under `compiled/kodama/`. " + engineOwnedPages
}

// engineOwnedPages overrides the steps in an older SCHEMA.md that ask for the
// index and the change log: a presence keeps the schema version it has pinned,
// and the write guard refuses both files.
const engineOwnedPages = "Never write an `index.md` or `log.md` with `memorome_write` or `memorome_append`, whatever the steps above say: the engine rebuilds the index after this pass and logs every write."

func buildMemorizerTools(
	ctx context.Context,
	sc tools.SessionContext,
	donorMemoromeRoot, presenceID, sessionID, sessionMode, listenerID string,
	memoromeRepo *data.MemoromePageRepo,
	memoromeLogRepo *data.MemoromeLogRepo,
	embedPage func(ctx context.Context, pageID string) error,
	allowWrite func(path string) error, // nil: any path the mode allows
) ([]adktool.Tool, error) {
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

	// ADK runs the tool calls of one reply side by side. The writing tools take
	// turns, so the guard judges the page its write will replace.
	var writing sync.Mutex

	memoromeWriteTool, err := tools.New(tools.Config{
		Name:        "memorome_write",
		Description: "Create or overwrite a compiled memorome page. Prefix path with compiled/ (donor pages) or compiled/kodama/listeners/<listener>/ (this listener's conversation memory). Do not mix subjects. content is the whole page: one frontmatter block as SCHEMA.md shows, then the page's text. A new file name is a lower-case-hyphen slug ending in .md. An existing page keeps its fields and what it says: a rewrite of a donor page that removes or rewords a sentence of its body, or adds a \"not\" to one, must add a revisions: entry (date, session, from, to, why) and keep the old entries, and is refused otherwise; new detail goes around the old sentences or in memorome_append. A new link must point at a page that exists, so write that page first. index.md, log.md, voice/identity.md and voice/persona-spec.md are refused.",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode, listenerID); err != nil {
			return nil, err
		}
		if allowWrite != nil {
			if err := allowWrite(args.Path); err != nil {
				return nil, err
			}
		}
		writing.Lock()
		defer writing.Unlock()
		existing, err := memorome.LoadExistingPage(ctx, memoromeRepo, presenceID, donorMemoromeRoot, args.Path)
		if err != nil {
			return nil, err
		}
		if err := memorome.CheckWrite(args.Path, args.Content, existing); err != nil {
			return nil, err
		}
		if err := memorome.CheckLinkTargets(ctx, memoromeRepo, presenceID, donorMemoromeRoot, args.Path, args.Content, existing); err != nil {
			return nil, err
		}
		absPath := filepath.Join(donorMemoromeRoot, args.Path)
		pageID, exported, err := memorome.StorePage(ctx, memoromeRepo, presenceID, args.Path, args.Content, time.Now())
		if err != nil {
			return nil, err
		}
		if err := atomicWrite(absPath, []byte(exported)); err != nil {
			return nil, err
		}
		if err := memoromeLogRepo.Append(ctx, presenceID, sessionID, "update", args.Path, "memorizer wrote"); err != nil {
			return nil, err
		}
		if err := appendLogMD(donorMemoromeRoot, "update", args.Path, "memorizer wrote"); err != nil {
			return nil, err
		}
		if err := embedPage(ctx, pageID); err != nil {
			return nil, fmt.Errorf("publish embed job: %w", err)
		}
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	memoromeAppendTool, err := tools.New(tools.Config{
		Name:        "memorome_append",
		Description: "Append body text, without frontmatter, to an existing compiled memorome page. If the page does not exist, content must be a whole page as for memorome_write. index.md, log.md, voice/identity.md and voice/persona-spec.md are refused.",
	}, func(ctx adkagent.Context, args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode, listenerID); err != nil {
			return nil, err
		}
		if allowWrite != nil {
			if err := allowWrite(args.Path); err != nil {
				return nil, err
			}
		}
		writing.Lock()
		defer writing.Unlock()
		existing, err := memorome.LoadExistingPage(ctx, memoromeRepo, presenceID, donorMemoromeRoot, args.Path)
		if err != nil {
			return nil, err
		}
		if err := memorome.CheckAppend(args.Path, args.Content, existing); err != nil {
			return nil, err
		}
		if existing == nil { // the append creates the page, links and all
			if err := memorome.CheckLinkTargets(ctx, memoromeRepo, presenceID, donorMemoromeRoot, args.Path, args.Content, nil); err != nil {
				return nil, err
			}
		}
		absPath := filepath.Join(donorMemoromeRoot, args.Path)
		pageID, exported, err := memorome.AppendPage(ctx, memoromeRepo, presenceID, args.Path, args.Content, time.Now())
		if err != nil {
			return nil, err
		}
		if err := atomicWrite(absPath, []byte(exported)); err != nil {
			return nil, err
		}
		if err := memoromeLogRepo.Append(ctx, presenceID, sessionID, "append", args.Path, "memorizer appended"); err != nil {
			return nil, err
		}
		if err := appendLogMD(donorMemoromeRoot, "append", args.Path, "memorizer appended"); err != nil {
			return nil, err
		}
		if err := embedPage(ctx, pageID); err != nil {
			return nil, fmt.Errorf("publish embed job: %w", err)
		}
		return map[string]string{"status": "ok", "path": args.Path}, nil
	})
	if err != nil {
		return nil, err
	}

	logAppendTool, err := tools.New(tools.Config{
		Name:        "log_append",
		Description: "Add a note about a change to the memorome maintenance log. Each page write is logged already, so call this only to say something more.",
	}, func(ctx adkagent.Context, args struct {
		Op      string `json:"op"`
		Path    string `json:"path"`
		Summary string `json:"summary"`
	}) (map[string]string, error) {
		if err := memorome.AssertWriteForMode(args.Path, sessionMode, listenerID); err != nil {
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
		sb.WriteString(fmt.Sprintf("**%s** (%s) turn_id=%s: %s\n\n", strings.ToUpper(t.Role), t.CreatedAt.Format("15:04:05"), t.TurnID, t.ContentText))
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

func appendLogMD(donorMemoromeRoot, op, path, summary string) error {
	logPath := filepath.Join(donorMemoromeRoot, memorome.LogMDRelPath(path))
	entry := fmt.Sprintf("## [%s] %s | %s | %s\n",
		time.Now().Format("2006-01-02"), op, path, summary)
	return appendFileBytes(logPath, []byte(entry))
}

func formatTranscriptPrompt(sessionID string, turns []data.Turn) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Session ID: %s\n\n", sessionID))
	mode, listenerID := "", ""
	if len(turns) > 0 {
		mode, listenerID = turns[0].Mode, turns[0].ListenerID
	}
	if mode != "" {
		sb.WriteString(fmt.Sprintf("Mode: %s\n\n", mode))
	}
	sb.WriteString("Transcript:\n\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n\n", t.CreatedAt.Format("15:04:05"), strings.ToUpper(t.Role), t.ContentText))
	}
	sb.WriteString("\nBased on this transcript, update the appropriate compiled memorome pages. Follow the SCHEMA.md conventions.\n")
	sb.WriteString(IngestTaskForMode(mode, listenerID))
	return sb.String()
}

// BindMemorizerUsage attributes the memorizer's model calls to the real
// presence and writes the totals onto the session when the ingest returns.
func BindMemorizerUsage(ctx context.Context, conv *data.ConversationRepo, presences *data.PresenceRepo, presenceID, sessionID string) (context.Context, func()) {
	kind := data.PresenceKindReal
	if presences != nil {
		if k, err := presences.GetKind(ctx, presenceID); err == nil && k != "" {
			kind = k
		}
	}
	label := presenceID
	if kind == data.PresenceKindEval && conv != nil {
		var source string
		_ = conv.DB().QueryRow(ctx, `SELECT COALESCE(source_presence_id,'') FROM presences WHERE id = ?`, presenceID).Scan(&source)
		if source != "" {
			label = source
		}
	}
	bound, flush := usage.Bind(ctx, usage.Meta{
		PresenceID: label, Kind: kind, Component: "memorizer", SessionID: sessionID,
	})
	return bound, func() {
		if conv == nil {
			return
		}
		flush(func(delta data.UsageDelta) {
			_ = data.NewSessionRepo(conv.DB()).MergeUsage(context.Background(), sessionID, delta)
		})
	}
}
