package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	adksession "google.golang.org/adk/v2/session"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/aenimalabs/kodama/internal/usage"
	"github.com/aenimalabs/kodama/memorome"
	"github.com/aenimalabs/kodama/memorome/compile"
	"github.com/nats-io/nats.go/jetstream"
)

// The contradiction pass: a small memorizer files a correction as a new page
// and leaves the old claim on the old page, so the clash sits across two pages
// and session ingest never sees it. This pass runs the memorizer over the donor
// pages changed since the last pass, with no session, and lets it write only
// contradiction voids (compiled/voids/conflict-<topic>.md).

const (
	// contradictionOp is the memorome_log op that records a finished pass.
	contradictionOp = "contradiction_pass"
	// maxContradictionPages caps the pages one pass is asked to look at.
	maxContradictionPages = 25
	// contradictionVoidPrefix is where a pass may write.
	contradictionVoidPrefix = memorome.ContradictionsFolder + "conflict-"
)

// contradictionTask is the text after "## Your task" in a contradiction pass.
const contradictionTask = "This is a **contradiction pass**, not a session: there is no transcript. Follow the Contradiction pass section of SCHEMA.md if it has one. " +
	"The user message lists donor pages that changed since the last pass. For each, `memorome_read` it, then `memorome_search` for pages about the same people, events and years, and compare what the donor said. " +
	"Where two donor pages state things that cannot both be true, and no `revisions:` entry already settles it, and no open contradiction void already covers it (`memorome_list` `compiled/voids/`), write `compiled/voids/conflict-<topic>.md` with `origin: contradiction`, `lifecycle: open`, `priority: medium`, a one-line `question:` to put to the donor, and `claims:` (`page`, `said`, `session` from each page's sources). " +
	"Do not file differences of detail or wording, only claims that cannot both be true. " +
	"Write nothing else: never change a donor page. If nothing clashes, write nothing. " + compile.EngineOwnedPages

// ContradictionPassOptions says which presence to run a pass over.
type ContradictionPassOptions struct {
	// MemoromeRoot holds one folder per presence slug.
	MemoromeRoot string
	PresenceID   string
	Slug         string
	DisplayName  string
	// Settings selects the memorizer model, as a presence's models.memorizer does.
	Settings provider.LLMSettings
	// EmbedPage gives a written page its embedding. Nil embeds it in place.
	EmbedPage func(ctx context.Context, pageID string) error
	// SweepIndex indexes pages on disk the index does not hold yet and embeds
	// pages missing an embedding before the pass, as CompileTranscriptFile does.
	// The pipeline worker's indexer already keeps them current.
	SweepIndex bool
	// Now is the clock; zero means time.Now.
	Now time.Time
}

// ContradictionPassResult is the measurement of one pass.
type ContradictionPassResult struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"` // done | nothing_changed | failed
	// Pages are the donor pages the pass was asked to compare.
	Pages []string `json:"pages"`
	// VoidsWritten are the contradiction voids the pass created or added to.
	VoidsWritten     []string          `json:"voids_written"`
	ModelCalls       int               `json:"model_calls"`
	InputTokens      int64             `json:"input_tokens"`
	OutputTokens     int64             `json:"output_tokens"`
	ToolCalls        []CompileToolCall `json:"tool_calls"`
	DroppedToolCalls int               `json:"dropped_tool_calls"`
	Seconds          float64           `json:"seconds"`
	Error            string            `json:"error,omitempty"`
}

// changedPage is a donor page a pass looks at.
type changedPage struct {
	Path    string
	Title   string
	Changed time.Time
}

// contradictionCandidate reports whether a page is a donor page the pass
// compares: under compiled/, not Kodama's, and not one of the engine-owned or
// derived pages.
func contradictionCandidate(p string) bool {
	if !strings.HasPrefix(p, data.CompiledPrefix) || data.IsKodamaPath(p) {
		return false
	}
	for _, skip := range []string{"voids/", "synthesis/", "implications/"} {
		if strings.HasPrefix(p, data.CompiledPrefix+skip) {
			return false
		}
	}
	switch path.Base(p) {
	case "index.md", "log.md", "open-questions.md":
		return false
	}
	return true
}

// changedDonorPages lists the donor pages written after since (all of them for
// a zero since), most recent first, at most limit (0: all).
func changedDonorPages(ctx context.Context, db *data.DB, presenceID string, since time.Time, limit int) ([]changedPage, error) {
	rows, err := db.Query(ctx,
		`SELECT path, COALESCE(title,''), file_mtime FROM memorome_pages
		 WHERE presence_id = ? AND file_mtime > ?
		 ORDER BY file_mtime DESC, path`,
		presenceID, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("list changed pages: %w", err)
	}
	defer rows.Close()
	var out []changedPage
	for rows.Next() {
		var p changedPage
		var mtime int64
		if err := rows.Scan(&p.Path, &p.Title, &mtime); err != nil {
			return nil, err
		}
		if !contradictionCandidate(p.Path) {
			continue
		}
		p.Changed = time.Unix(mtime, 0)
		out = append(out, p)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// lastContradictionPass is when the presence's last finished pass was
// recorded; zero if there was none.
func lastContradictionPass(ctx context.Context, db *data.DB, presenceID string) (time.Time, error) {
	var at int64
	err := db.QueryRow(ctx,
		`SELECT COALESCE(MAX(occurred_at), 0) FROM memorome_log WHERE presence_id = ? AND op = ?`,
		presenceID, contradictionOp).Scan(&at)
	if err != nil {
		return time.Time{}, fmt.Errorf("last contradiction pass: %w", err)
	}
	if at == 0 {
		return time.Time{}, nil
	}
	return time.Unix(at, 0), nil
}

// recordContradictionPass records a finished pass as of cut, the moment its
// page list was read, a second early: a page the memorizer stores while the
// pass runs is then still newer than the record, and the next pass reads it.
func recordContradictionPass(ctx context.Context, db *data.DB, presenceID, sessionID, summary string, cut time.Time) error {
	_, err := db.Exec(ctx,
		`INSERT INTO memorome_log (presence_id, session_id, op, path, summary, occurred_at) VALUES (?, ?, ?, '', ?, ?)`,
		presenceID, sessionID, contradictionOp, summary, cut.Add(-time.Second).Unix())
	return err
}

// contradictionWriteAllowed is the write restriction of the pass: only
// compiled/voids/conflict-<topic>.md.
func contradictionWriteAllowed(p string) error {
	n, err := data.NormalizeCompiledPath(p)
	if err == nil && strings.HasPrefix(n, contradictionVoidPrefix) && strings.HasSuffix(n, ".md") &&
		!strings.Contains(strings.TrimPrefix(n, memorome.ContradictionsFolder), "/") {
		return nil
	}
	return fmt.Errorf("refused: this pass only files contradictions under %s<topic>.md and never changes donor pages (%s)", contradictionVoidPrefix, p)
}

func contradictionUserMessage(pages []changedPage) string {
	var sb strings.Builder
	sb.WriteString("Donor pages changed since the last contradiction pass:\n\n")
	for _, p := range pages {
		title := p.Title
		if title == "" {
			title = "(untitled)"
		}
		fmt.Fprintf(&sb, "- %s: %s\n", p.Path, title)
	}
	sb.WriteString("\nLook for claims that cannot both be true. File only contradiction voids.")
	return sb.String()
}

func conflictPageHashes(ctx context.Context, presenceID string, repo *data.MemoromePageRepo) (map[string][32]byte, error) {
	all, err := pageHashes(ctx, presenceID, repo)
	if err != nil {
		return nil, err
	}
	for p := range all {
		if !strings.HasPrefix(p, contradictionVoidPrefix) {
			delete(all, p)
		}
	}
	return all, nil
}

// RunContradictionPass runs the memorizer over the donor pages changed since
// the presence's last pass and lets it file contradiction voids. A pass that
// writes nothing is a success; it is recorded in memorome_log, and the next
// pass looks only at pages changed after it. With no page changed it returns
// without a model call and records nothing.
func RunContradictionPass(
	ctx context.Context,
	cfg *config.Config,
	db *data.DB,
	embedder model.Embedder,
	opts ContradictionPassOptions,
) (res ContradictionPassResult, err error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	res = ContradictionPassResult{SessionID: fmt.Sprintf("contradiction-pass-%d", now.Unix()), Status: "failed"}
	started := time.Now()
	defer func() {
		res.Seconds = time.Since(started).Seconds()
		if err != nil {
			res.Error = err.Error()
		}
	}()

	convRepo := data.NewConversationRepo(db)
	memoromeRepo := data.NewMemoromePageRepo(db)
	memoromeLogRepo := data.NewMemoromeLogRepo(db)
	presenceRepo := data.NewPresenceRepo(db)
	donorRoot := filepath.Join(opts.MemoromeRoot, opts.Slug)

	if opts.SweepIndex {
		if err := memorome.NewIndexer(opts.MemoromeRoot, memoromeRepo, presenceRepo, nil).SweepPresence(ctx, opts.PresenceID, opts.Slug); err != nil {
			return res, fmt.Errorf("index compiled pages: %w", err)
		}
		if err := embedMissingPages(ctx, opts.PresenceID, memoromeRepo, embedder); err != nil {
			slog.Warn("contradiction pass: embedding pages failed, search falls back to BM25", "err", err)
		}
	}

	cut := time.Now()
	since, err := lastContradictionPass(ctx, db, opts.PresenceID)
	if err != nil {
		return res, err
	}
	pages, err := changedDonorPages(ctx, db, opts.PresenceID, since, maxContradictionPages)
	if err != nil {
		return res, err
	}
	if len(pages) == 0 {
		res.Status = "nothing_changed"
		return res, nil
	}
	for _, p := range pages {
		res.Pages = append(res.Pages, p.Path)
	}

	before, err := conflictPageHashes(ctx, opts.PresenceID, memoromeRepo)
	if err != nil {
		return res, err
	}

	kind := data.PresenceKindReal
	if k, kerr := presenceRepo.GetKind(ctx, opts.PresenceID); kerr == nil && k != "" {
		kind = k
	}
	usageCtx, flush := usage.Bind(ctx, usage.Meta{PresenceID: opts.PresenceID, Kind: kind, Component: "memorizer", SessionID: res.SessionID})

	embedPage := opts.EmbedPage
	if embedPage == nil {
		embedPage = func(ctx context.Context, pageID string) error {
			if err := embedMemoromePage(ctx, pageID, memoromeRepo, embedder); err != nil {
				slog.Warn("contradiction pass: embed page", "id", pageID, "err", err)
			}
			return nil
		}
	}
	rec := CompileFileResult{}
	pending := map[string]int{}
	runErr := runMemorizerAgent(usageCtx, cfg, memorizerPass{
		donorMemoromeRoot: donorRoot,
		presenceID:        opts.PresenceID,
		displayName:       opts.DisplayName,
		sessionID:         res.SessionID,
		settings:          opts.Settings,
		task:              contradictionTask,
		userMessage:       contradictionUserMessage(pages),
		allowWrite:        contradictionWriteAllowed,
		embedPage:         embedPage,
		onEvent:           func(ev *adksession.Event) { recordEvent(&rec, pending, ev) },
	}, convRepo, memoromeRepo, memoromeLogRepo, embedder)
	flush(func(delta data.UsageDelta) {
		for _, b := range delta.Buckets {
			if b.Component != "memorizer" {
				continue
			}
			res.ModelCalls++
			res.InputTokens += b.InputTokens
			res.OutputTokens += b.OutputTokens
		}
	})
	res.ToolCalls, res.DroppedToolCalls = rec.ToolCalls, rec.DroppedToolCalls

	if after, herr := conflictPageHashes(ctx, opts.PresenceID, memoromeRepo); herr == nil {
		for p, h := range after {
			if old, existed := before[p]; !existed || old != h {
				res.VoidsWritten = append(res.VoidsWritten, p)
			}
		}
		sort.Strings(res.VoidsWritten)
	}
	if runErr != nil {
		return res, runErr
	}
	summary := fmt.Sprintf("%d page(s) compared, %d contradiction(s) filed", len(pages), len(res.VoidsWritten))
	if err := recordContradictionPass(ctx, db, opts.PresenceID, res.SessionID, summary, cut); err != nil {
		return res, fmt.Errorf("record contradiction pass: %w", err)
	}
	res.Status = "done"
	return res, nil
}

// contradictionDue is a presence the scheduler runs a pass for.
type contradictionDue struct {
	Presence data.Presence
	Pages    int
}

// contradictionPresencesDue lists the presences with donor pages changed since
// their last pass, skipping those with memorizer jobs off and those whose last
// pass is younger than interval.
func contradictionPresencesDue(ctx context.Context, db *data.DB, presenceRepo *data.PresenceRepo, interval time.Duration, now time.Time) ([]contradictionDue, error) {
	presences, err := presenceRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	var due []contradictionDue
	for _, p := range presences {
		if p.Slug == "" || memorizerJobsOff(ctx, presenceRepo, p.ID) {
			continue
		}
		last, err := lastContradictionPass(ctx, db, p.ID)
		if err != nil {
			return nil, err
		}
		if !last.IsZero() && now.Sub(last) < interval {
			continue
		}
		pages, err := changedDonorPages(ctx, db, p.ID, last, maxContradictionPages)
		if err != nil {
			return nil, err
		}
		if len(pages) > 0 {
			due = append(due, contradictionDue{Presence: p, Pages: len(pages)})
		}
	}
	return due, nil
}

// runContradictionScanner runs a contradiction pass for each presence with
// changed donor pages, at most once per interval. A negative
// pipeline.contradiction_interval_ms turns it off.
func runContradictionScanner(
	ctx context.Context,
	cfg *config.Config,
	memoromeRoot string,
	db *data.DB,
	presenceRepo *data.PresenceRepo,
	embedder model.Embedder,
	js jetstream.JetStream,
) error {
	interval := cfg.Pipeline.ContradictionInterval()
	if interval <= 0 {
		slog.Info("contradiction scanner disabled")
		return nil
	}
	// Tick more often than the interval: a pass is recorded when it ends, so
	// a tick one interval after the last would find it a little too young.
	tick := max(interval/4, time.Second)
	slog.Info("contradiction scanner running", "interval", interval, "tick", tick)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			due, err := contradictionPresencesDue(ctx, db, presenceRepo, interval, time.Now())
			if err != nil {
				slog.Warn("contradiction scanner: list error", "err", err)
				continue
			}
			for _, d := range due {
				passCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				res, err := runContradictionFor(passCtx, cfg, memoromeRoot, db, presenceRepo, embedder, js, d.Presence)
				cancel()
				if err != nil {
					slog.Warn("contradiction scanner: pass error", "presence_id", d.Presence.ID, "err", err)
					continue
				}
				slog.Info("contradiction scanner: pass done", "presence_id", d.Presence.ID,
					"pages", len(res.Pages), "voids", res.VoidsWritten, "model_calls", res.ModelCalls)
			}
		}
	}
}

// runContradictionFor runs one pass with the presence's memorizer settings,
// loaded as memorizerIngest loads them, and embeds written pages by queue.
func runContradictionFor(
	ctx context.Context,
	cfg *config.Config,
	memoromeRoot string,
	db *data.DB,
	presenceRepo *data.PresenceRepo,
	embedder model.Embedder,
	js jetstream.JetStream,
	p data.Presence,
) (ContradictionPassResult, error) {
	var settings provider.LLMSettings
	if row, serr := presenceRepo.GetActiveSettings(ctx, p.ID); serr != nil {
		slog.Warn("contradiction pass: failed to load presence settings, using deployment default", "presence_id", p.ID, "err", serr)
	} else if doc, uerr := settingsutil.Unmarshal(row.Document); uerr != nil {
		slog.Warn("contradiction pass: failed to parse presence settings, using deployment default", "presence_id", p.ID, "err", uerr)
	} else {
		settings = doc.Models.Memorizer
	}
	return RunContradictionPass(ctx, cfg, db, embedder, ContradictionPassOptions{
		MemoromeRoot: memoromeRoot,
		PresenceID:   p.ID,
		Slug:         p.Slug,
		DisplayName:  p.DisplayName,
		Settings:     settings,
		EmbedPage: func(ctx context.Context, pageID string) error {
			return queue.PublishEmbed(ctx, js, queue.EmbedMemoromeSubject, pageID)
		},
	})
}
