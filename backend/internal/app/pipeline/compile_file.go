package pipeline

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	adksession "google.golang.org/adk/v2/session"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/adapt"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/usage"
)

// CompileFileOptions says which transcript file to compile into which presence.
type CompileFileOptions struct {
	// MemoromeRoot holds one folder per presence slug.
	MemoromeRoot string
	Slug         string
	// DisplayName names the presence when its row is created here.
	DisplayName string
	// Path is a transcript ("**Speaker:** text" paragraphs) or a letter.
	Path string
	// Settings selects the memorizer model, as a presence's models.memorizer does.
	Settings provider.LLMSettings
	// Timeout bounds the pass. The pipeline worker allows 5 minutes.
	Timeout time.Duration
	// Force compiles a file again though an earlier pass finished.
	Force bool
	// AllowEmpty accepts a pass that wrote no page. By default such a pass
	// fails and runs again on the next call: a transcript always has
	// something to file, and Ollama drops a tool call it cannot parse
	// without an error, so the model's writes can vanish.
	AllowEmpty bool
}

// CompileCall is one model call of a pass.
type CompileCall struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// CompileToolCall is one tool call the memorizer made, in order.
type CompileToolCall struct {
	Name  string `json:"name"`
	Arg   string `json:"arg,omitempty"` // the path, folder or query
	Error string `json:"error,omitempty"`
}

// CompileFileResult is the measurement of one pass.
type CompileFileResult struct {
	File      string    `json:"file"`
	SessionID string    `json:"session_id"`
	Source    string    `json:"source"` // path under the presence folder
	Model     string    `json:"model"`
	NumCtx    int       `json:"num_ctx"`
	Think     string    `json:"think"`
	Status    string    `json:"status"` // compiled | skipped | failed
	StartedAt time.Time `json:"started_at"`
	Seconds   float64   `json:"seconds"`
	HitLimit  bool      `json:"hit_limit"`
	Error     string    `json:"error,omitempty"`

	Turns           int `json:"turns"`
	TranscriptWords int `json:"transcript_words"`

	ModelCalls      int           `json:"model_calls"`
	EmbedCalls      int           `json:"embed_calls"`
	InputTokens     int64         `json:"input_tokens"`
	OutputTokens    int64         `json:"output_tokens"`
	MaxPromptTokens int64         `json:"max_prompt_tokens"`
	Calls           []CompileCall `json:"calls"`

	ToolCalls []CompileToolCall `json:"tool_calls"`
	// DroppedToolCalls counts the calls Ollama could not parse, over the whole
	// pass. The model is asked for them again, and the pass fails if calls are
	// still lost after that.
	DroppedToolCalls int `json:"dropped_tool_calls"`
	// TextReplies are the model's replies that carried text and no tool
	// call. A small model sometimes writes its tool call there as text.
	TextReplies []string `json:"text_replies,omitempty"`

	PagesCreated []string `json:"pages_created"`
	PagesUpdated []string `json:"pages_updated"`
}

var errNoPages = errors.New("memorizer wrote no page")

var (
	// "**Interviewer:** text", the form of the interview transcripts.
	speakerLine = regexp.MustCompile(`^\*\*([^*:]{1,40}):\*\*\s*(.*)$`)
	// "**DONOR** (15:04:05) turn_id=x: text", the form writeTranscript produces.
	pipelineLine = regexp.MustCompile(`^\*\*([A-Z]+)\*\* \([0-9:]+\)[^:]*:\s*(.*)$`)
)

// ParseTranscriptFile splits a transcript file into its header and turns.
// A file with no speaker lines (a letter) becomes one donor turn.
func ParseTranscriptFile(raw string) (header string, turns []data.Turn) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	firstTurn := -1
	for i, ln := range lines {
		if speakerLine.MatchString(ln) || pipelineLine.MatchString(ln) {
			firstTurn = i
			break
		}
	}
	if firstTurn < 0 {
		// A letter: the header ends at the first "---" rule after the title.
		body := raw
		for i, ln := range lines {
			if i > 0 && strings.TrimSpace(ln) == "---" {
				header = strings.TrimSpace(strings.Join(lines[:i], "\n"))
				body = strings.Join(lines[i+1:], "\n")
				break
			}
		}
		return header, []data.Turn{{Role: "donor", ContentText: strings.TrimSpace(body)}}
	}
	header = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.Join(lines[:firstTurn], "\n")), "---"))
	var cur *data.Turn
	flush := func() {
		if cur != nil {
			cur.ContentText = strings.TrimSpace(cur.ContentText)
			turns = append(turns, *cur)
		}
	}
	for _, ln := range lines[firstTurn:] {
		m := speakerLine.FindStringSubmatch(ln)
		if m == nil {
			m = pipelineLine.FindStringSubmatch(ln)
		}
		if m == nil {
			if cur != nil {
				cur.ContentText += "\n" + ln
			}
			continue
		}
		flush()
		cur = &data.Turn{Role: speakerRole(m[1]), ContentText: m[2]}
	}
	flush()
	return header, turns
}

func speakerRole(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "interviewer", "agent", "kodama", "listener", "system":
		return "agent"
	}
	return "donor"
}

// CompileTranscriptFile runs the memorizer over one transcript file, with no
// spoken session and no NATS: a written page is embedded in place. The file
// is kept under raw/transcripts/ as session-<name>.md, unless it already
// lies under the presence's raw/ folder. A sessions row named after the file
// records that the pass finished, so a second call skips it and a failed
// pass runs again.
func CompileTranscriptFile(ctx context.Context, cfg *config.Config, db *data.DB, embedder model.Embedder, opts CompileFileOptions) (res CompileFileResult, err error) {
	res = CompileFileResult{File: opts.Path, StartedAt: time.Now().UTC(), NumCtx: cfg.Ollama.NumCtx, Think: cfg.Ollama.Think, Status: "failed"}
	res.Model = opts.Settings.Model
	if res.Model == "" {
		res.Model = cfg.Ollama.Model
	}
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
	raw, err := os.ReadFile(opts.Path)
	if err != nil {
		return res, fmt.Errorf("read transcript: %w", err)
	}
	header, turns := ParseTranscriptFile(string(raw))
	res.Turns = len(turns)
	for _, t := range turns {
		res.TranscriptWords += len(strings.Fields(t.ContentText))
	}

	presenceID, err := presenceRepo.ResolveSlug(ctx, opts.Slug)
	if err != nil {
		name := opts.DisplayName
		if name == "" {
			name = opts.Slug
		}
		if presenceID, err = presenceRepo.Create(ctx, name, opts.Slug); err != nil {
			return res, fmt.Errorf("create presence %s: %w", opts.Slug, err)
		}
	}
	displayName, _ := presenceRepo.GetDisplayName(ctx, presenceID)

	stem := strings.TrimSuffix(filepath.Base(opts.Path), filepath.Ext(opts.Path))
	sessionID := strings.TrimPrefix(stem, "session-")
	res.SessionID = sessionID
	source, err := keepRawCopy(donorRoot, opts.Path, sessionID, raw)
	if err != nil {
		return res, err
	}
	res.Source = source

	sessions := data.NewSessionRepo(db)
	if _, getErr := sessions.Get(ctx, sessionID); getErr != nil {
		if cerr := sessions.Create(ctx, data.SessionCreate{ID: sessionID, PresenceID: presenceID, Role: "donor", TextMode: true}); cerr != nil {
			return res, cerr
		}
	}
	if opts.Force {
		releaseSessionClaim(ctx, db, sessionID)
	}
	claimed, err := claimSessionForMemorizer(ctx, db, sessionID)
	if err != nil {
		return res, err
	}
	if !claimed {
		res.Status = "skipped"
		return res, nil
	}
	defer func() {
		if err != nil {
			releaseSessionClaim(context.Background(), db, sessionID)
		}
	}()

	// Pages on disk that the index does not hold yet (a seeded starter),
	// and pages a failed pass left without an embedding.
	if err := memorome.NewIndexer(opts.MemoromeRoot, memoromeRepo, presenceRepo, nil).SweepPresence(ctx, presenceID, opts.Slug); err != nil {
		return res, fmt.Errorf("index compiled pages: %w", err)
	}
	if err := embedMissingPages(ctx, presenceID, memoromeRepo, embedder); err != nil {
		slog.Warn("compile: embedding pages failed, search falls back to BM25", "err", err)
	}
	before, err := pageHashes(ctx, presenceID, memoromeRepo)
	if err != nil {
		return res, err
	}

	for i := range turns {
		turns[i].SessionID, turns[i].PresenceID, turns[i].Mode = sessionID, presenceID, "donation"
		turns[i].CreatedAt = res.StartedAt.Add(time.Duration(i) * time.Second)
	}

	passCtx := ctx
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		passCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	usageCtx, flush := usage.Bind(passCtx, usage.Meta{PresenceID: presenceID, Kind: data.PresenceKindReal, Component: "memorizer", SessionID: sessionID})

	pending := map[string]int{} // function call id -> index in res.ToolCalls
	runErr := runMemorizerAgent(usageCtx, cfg, memorizerPass{
		donorMemoromeRoot: donorRoot,
		presenceID:        presenceID,
		displayName:       displayName,
		sessionID:         sessionID,
		turns:             turns,
		settings:          opts.Settings,
		promptPreamble:    "Source file: " + source + "\n\n" + header + "\n\n",
		embedPage: func(ctx context.Context, pageID string) error {
			if err := embedMemoromePage(ctx, pageID, memoromeRepo, embedder); err != nil {
				slog.Warn("compile: embed page", "id", pageID, "err", err)
			}
			return nil
		},
		onEvent: func(ev *adksession.Event) { recordEvent(&res, pending, ev) },
	}, convRepo, memoromeRepo, memoromeLogRepo, embedder)

	flush(func(delta data.UsageDelta) {
		// The accumulator also holds the embedding calls of memorome_search
		// and of each written page; only the memorizer's own calls count here.
		for _, b := range delta.Buckets {
			if b.Component != "memorizer" {
				res.EmbedCalls++
				continue
			}
			res.ModelCalls++
			res.InputTokens += b.InputTokens
			res.OutputTokens += b.OutputTokens
			res.Calls = append(res.Calls, CompileCall{InputTokens: b.InputTokens, OutputTokens: b.OutputTokens})
			if b.InputTokens > res.MaxPromptTokens {
				res.MaxPromptTokens = b.InputTokens
			}
		}
	})
	res.HitLimit = errors.Is(passCtx.Err(), context.DeadlineExceeded)

	after, herr := pageHashes(ctx, presenceID, memoromeRepo)
	if herr == nil {
		for path, h := range after {
			old, existed := before[path]
			switch {
			case !existed:
				res.PagesCreated = append(res.PagesCreated, path)
			case old != h:
				res.PagesUpdated = append(res.PagesUpdated, path)
			}
		}
		sort.Strings(res.PagesCreated)
		sort.Strings(res.PagesUpdated)
	}
	if runErr != nil {
		return res, runErr
	}
	if herr == nil && !opts.AllowEmpty && len(res.PagesCreated)+len(res.PagesUpdated) == 0 {
		return res, errNoPages
	}
	res.Status = "compiled"
	return res, nil
}

// keepRawCopy returns the file's path under the presence folder, copying it
// to raw/transcripts/session-<id>.md when it lies elsewhere. raw/ is
// immutable: an existing copy is never overwritten.
func keepRawCopy(donorRoot, path, sessionID string, content []byte) (string, error) {
	absRoot, err := filepath.Abs(filepath.Join(donorRoot, "raw"))
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if rel, rerr := filepath.Rel(absRoot, absPath); rerr == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(filepath.Join("raw", rel)), nil
	}
	rel := filepath.Join("raw", "transcripts", "session-"+sessionID+".md")
	dst := filepath.Join(donorRoot, rel)
	if _, err := os.Stat(dst); err == nil {
		return filepath.ToSlash(rel), nil
	}
	if err := atomicWrite(dst, content); err != nil {
		return "", fmt.Errorf("keep raw transcript: %w", err)
	}
	return filepath.ToSlash(rel), nil
}

func embedMissingPages(ctx context.Context, presenceID string, repo *data.MemoromePageRepo, emb model.Embedder) error {
	rows, err := repo.DB().Query(ctx, `SELECT id FROM memorome_pages WHERE presence_id = ? AND embedding_model = ''`, presenceID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := embedMemoromePage(ctx, id, repo, emb); err != nil {
			return err
		}
	}
	return nil
}

func pageHashes(ctx context.Context, presenceID string, repo *data.MemoromePageRepo) (map[string][32]byte, error) {
	rows, err := repo.DB().Query(ctx, `SELECT path, content, metadata FROM memorome_pages WHERE presence_id = ?`, presenceID)
	if err != nil {
		return nil, fmt.Errorf("list pages: %w", err)
	}
	defer rows.Close()
	out := map[string][32]byte{}
	for rows.Next() {
		var path, content, meta string
		if err := rows.Scan(&path, &content, &meta); err != nil {
			return nil, err
		}
		out[path] = sha256.Sum256([]byte(meta + "\x00" + content))
	}
	return out, rows.Err()
}

func recordEvent(res *CompileFileResult, pending map[string]int, ev *adksession.Event) {
	res.DroppedToolCalls += adapt.DroppedToolCalls(ev.LLMResponse)
	if ev.Content == nil || ev.Partial {
		return
	}
	var text strings.Builder
	calls := 0
	for _, part := range ev.Content.Parts {
		if part == nil {
			continue
		}
		switch {
		case part.FunctionCall != nil:
			calls++
			tc := CompileToolCall{Name: part.FunctionCall.Name}
			for _, key := range []string{"path", "folder", "query"} {
				if v, ok := part.FunctionCall.Args[key].(string); ok && v != "" {
					tc.Arg = v
					break
				}
			}
			res.ToolCalls = append(res.ToolCalls, tc)
			pending[part.FunctionCall.ID+"/"+part.FunctionCall.Name] = len(res.ToolCalls) - 1
		case part.FunctionResponse != nil:
			idx, ok := pending[part.FunctionResponse.ID+"/"+part.FunctionResponse.Name]
			if !ok {
				continue
			}
			if e, bad := part.FunctionResponse.Response["error"]; bad && e != nil {
				res.ToolCalls[idx].Error = fmt.Sprint(e)
			}
		case part.Text != "":
			text.WriteString(part.Text)
		}
	}
	if calls == 0 && ev.Content.Role == "model" && strings.TrimSpace(text.String()) != "" {
		res.TextReplies = append(res.TextReplies, text.String())
	}
}
