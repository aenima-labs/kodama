// Package compile is the memorizer: one model run that reads a transcript
// and writes the presence's compiled memorome pages through six tools
// (memorome_search, memorome_read, memorome_list, memorome_write,
// memorome_append, log_append). The system prompt is the presence's
// SCHEMA.md and the task; the write tools hold every write to the memorome's
// guards (subject, revisions, links); each write is stored, exported to
// markdown, logged and handed to the OnPage hook.
//
// The caller builds the model (any ADK model.LLM) and decides what happens
// around a pass: queues, claims, usage.
package compile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	adkrunner "google.golang.org/adk/v2/runner"
	adksession "google.golang.org/adk/v2/session"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/memorome"
	"github.com/aenimalabs/kodama/memorome/store"
	"github.com/aenimalabs/kodama/memorome/tools"
)

// Modes of a pass.
const (
	// ModeDonation writes the donor's compiled pages.
	ModeDonation = "donation"
	// ModeInteraction writes only one listener's folder under
	// compiled/kodama/listeners/.
	ModeInteraction = "interaction"
)

// MaxResends is how many times one pass asks again for tool calls the model
// lost (DroppedToolCalls).
const MaxResends = 2

const resendPrompt = "%d of your tool calls could not be read, so they changed nothing: what they would have written is missing. Send those memorome_write and memorome_append calls again now, one call per reply, each with its path and its content as complete quoted strings. Do not repeat a call that returned ok."

// ErrLostCalls is a pass whose lost tool calls were still missing after
// asking again MaxResends times.
var ErrLostCalls = errors.New("memorizer lost tool calls")

// Utterance is one turn of the transcript.
type Utterance struct {
	Role string // e.g. "user", "assistant"; printed upper-case
	Text string
	At   time.Time
}

// Pass is one run of the memorizer.
type Pass struct {
	// Root is the presence's folder: SCHEMA.md, compiled/, the log.
	Root        string
	PresenceID  string
	SessionID   string
	DisplayName string // for the catalog page
	// Mode is ModeDonation (or empty) or ModeInteraction; ListenerID is the
	// listener an interaction pass writes for.
	Mode       string
	ListenerID string
	Transcript []Utterance
	// Preamble is put before the transcript in the user message, such as a
	// transcript file's header (date, place).
	Preamble string
	// Task, when set, replaces the text after "## Your task": a pass that is
	// not a transcript ingest says what it is for.
	Task string
	// UserMessage, when set, is the whole first user message; the transcript
	// is not formatted into it.
	UserMessage string
	// AllowWrite, when set, is asked about every path memorome_write and
	// memorome_append are given; an error refuses the call.
	AllowWrite func(path string) error
}

// Compiler runs passes over one store.
type Compiler struct {
	// LLM is the memorizer's model. The caller builds and instruments it.
	LLM   adkmodel.LLM
	Pages *store.MemoromePageRepo
	Log   *store.MemoromeLogRepo
	// Embedder embeds memorome_search queries; nil searches by keywords.
	Embedder tools.QueryEmbedder
	// OnPage, when set, is called with every page a tool writes, such as
	// to embed it. Its error fails that tool call.
	OnPage func(ctx context.Context, pageID string) error
	// OnEvent, when set, sees every event of the run.
	OnEvent func(*adksession.Event)
	// DroppedToolCalls, when set, counts the tool calls a model response
	// lost (a local model can drop malformed ones); the pass then asks for
	// them again.
	DroppedToolCalls func(adkmodel.LLMResponse) int
	// Observe, when set, wraps every tool call, for tracing: it must call
	// run once and return what run returned.
	Observe Observer
}

// Observer wraps one tool call: name is the tool's, in its arguments.
type Observer func(ctx context.Context, name string, in any, run func() (any, error)) (any, error)

// Run runs the memorizer once over the pass, asking again for lost tool
// calls, then rebuilds the catalog. It returns ErrLostCalls (wrapped) when
// calls were still lost.
func (c *Compiler) Run(ctx context.Context, p Pass) error {
	if c.LLM == nil {
		return errors.New("memorizer: no model")
	}
	schema, err := os.ReadFile(filepath.Join(p.Root, "SCHEMA.md"))
	if err != nil {
		return fmt.Errorf("memorizer: SCHEMA.md: %w", err)
	}
	task := "You have just received a session transcript. Read it, then update the appropriate compiled memorome pages.\n\n" + IngestTask(p.Mode, p.ListenerID)
	if p.Task != "" {
		task = p.Task
	}
	systemPrompt := string(schema) + "\n\n## Your task\n\n" + task

	var written atomic.Int32
	onPage := func(ctx context.Context, pageID string) error {
		written.Add(1) // once for every page a tool has written
		if c.OnPage == nil {
			return nil
		}
		return c.OnPage(ctx, pageID)
	}
	toolset, err := c.tools(p, onPage)
	if err != nil {
		return fmt.Errorf("build memorizer tools: %w", err)
	}
	agent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-memorizer",
		Description: "Memorizer agent — reads sessions, updates compiled memorome pages",
		Model:       c.LLM,
		Instruction: systemPrompt,
		Tools:       toolset,
	})
	if err != nil {
		return fmt.Errorf("building memorizer agent: %w", err)
	}
	runner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-memorizer",
		Agent:             agent,
		SessionService:    adksession.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return fmt.Errorf("building memorizer runner: %w", err)
	}

	prompt := p.Preamble + TranscriptPrompt(p.SessionID, p.Mode, p.ListenerID, p.Transcript)
	if p.UserMessage != "" {
		prompt = p.UserMessage
	}

	// One run of the agent, then, while lost calls are still owed, another
	// in the same session asking for them again. They are owed until a run
	// loses nothing and writes a page: an answer without a write does not
	// make up for them.
	lost, message := 0, prompt
	for resend := 0; resend <= MaxResends; resend++ {
		dropped, before := 0, written.Load()
		var runFailed error
		for ev, runErr := range runner.Run(ctx, "memorizer", p.SessionID, genai.NewContentFromText(message, genai.RoleUser), adkagent.RunConfig{}) {
			if runErr != nil {
				slog.Warn("memorizer: runner event error", "err", runErr)
				runFailed = runErr
			}
			if ev == nil {
				continue
			}
			if c.DroppedToolCalls != nil {
				dropped += c.DroppedToolCalls(ev.LLMResponse)
			}
			if c.OnEvent != nil {
				c.OnEvent(ev)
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
		slog.Warn("memorizer: tool calls were lost", "session_id", p.SessionID, "lost", lost, "resends", resend)
		message = fmt.Sprintf(resendPrompt, lost)
	}

	refresh := memorome.RefreshCatalog(p.Root, memorome.SubjectDonor, p.DisplayName)
	if p.Mode == ModeInteraction {
		refresh = memorome.RefreshListenerCatalog(p.Root, p.ListenerID, p.DisplayName)
	}
	if refresh != nil {
		slog.Warn("memorizer: catalog refresh failed", "session_id", p.SessionID, "err", refresh)
	}
	if lost > 0 {
		return fmt.Errorf("%w: %d still missing after asking again", ErrLostCalls, lost)
	}
	slog.Info("memorizer: session maintenance complete", "session_id", p.SessionID)
	return nil
}

// IngestTask is the memorizer's task for one transcript: donation mode
// writes donor pages; interaction mode writes only that listener's folder.
func IngestTask(mode, listenerID string) string {
	if mode == ModeInteraction {
		dir := store.ListenerCompiledPrefix(listenerID)
		return "This session is **interaction mode** (a listener talking with Kodama). Write only under `" + dir + "`, this listener's own memory (same inner taxonomy: entities, events, themes, synthesis, voids). Never write about this listener anywhere else, and never under another listener's folder. Use `memorome_search` with `subject=kodama` (that is the default for this pass; it searches only this listener's folder). You may `memorome_search` with `subject=donor` to see what is already known about the person — never copy listener-said facts into donor compiled pages. Refresh `" + dir + "synthesis/current.md`. " + EngineOwnedPages
	}
	return "This session is **donation mode**. Write into the donor compiled memorome (`compiled/entities/`, `events/`, `themes/`, `voice/`, `voids/`, `synthesis/`). Do not write under `compiled/kodama/`. " + EngineOwnedPages
}

// EngineOwnedPages overrides the steps in an older SCHEMA.md that ask for the
// index and the change log: a presence keeps the schema version it has pinned,
// and the write guard refuses both files.
const EngineOwnedPages = "Never write an `index.md` or `log.md` with `memorome_write` or `memorome_append`, whatever the steps above say: the engine rebuilds the index after this pass and logs every write."

// TranscriptPrompt is the user message for a transcript ingest.
func TranscriptPrompt(sessionID, mode, listenerID string, turns []Utterance) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Session ID: %s\n\n", sessionID))
	if mode != "" {
		sb.WriteString(fmt.Sprintf("Mode: %s\n\n", mode))
	}
	sb.WriteString("Transcript:\n\n")
	for _, t := range turns {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s\n\n", t.At.Format("15:04:05"), strings.ToUpper(t.Role), t.Text))
	}
	sb.WriteString("\nBased on this transcript, update the appropriate compiled memorome pages. Follow the SCHEMA.md conventions.\n")
	sb.WriteString(IngestTask(mode, listenerID))
	return sb.String()
}

func (c *Compiler) tools(p Pass, onPage func(ctx context.Context, pageID string) error) ([]adktool.Tool, error) {
	scope := tools.Scope{
		PresenceID: p.PresenceID,
		ListenerID: p.ListenerID,
		Role:       "donor",
		Pages:      c.Pages,
	}
	if p.Mode == ModeInteraction {
		scope.Role, scope.SearchSubject = "listener", "kodama"
	}
	if c.Embedder != nil {
		scope.Embedder = c.Embedder
	}
	root, presenceID, sessionID, mode, listenerID := p.Root, p.PresenceID, p.SessionID, p.Mode, p.ListenerID

	search, err := newTool(c.Observe, "memorome_search", "Search the compiled memorome for relevant pages.",
		func(ctx adkagent.Context, in tools.SearchInput) (tools.SearchOutput, error) {
			return tools.Search(ctx, scope, in)
		})
	if err != nil {
		return nil, err
	}
	read, err := newTool(c.Observe, "memorome_read", "Read a compiled memorome page by path.",
		func(ctx adkagent.Context, in tools.ReadInput) (tools.ReadOutput, error) {
			return tools.Read(ctx, scope, in)
		})
	if err != nil {
		return nil, err
	}
	list, err := newTool(c.Observe, "memorome_list", "List pages under a folder prefix.",
		func(ctx adkagent.Context, in tools.ListInput) (tools.ListOutput, error) {
			return tools.List(ctx, scope, in)
		})
	if err != nil {
		return nil, err
	}

	// ADK runs the tool calls of one reply side by side. The writing tools take
	// turns, so the guard judges the page its write will replace.
	var writing sync.Mutex
	type pageArgs struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	allowed := func(path string) error {
		if err := memorome.AssertWriteForMode(path, mode, listenerID); err != nil {
			return err
		}
		if p.AllowWrite != nil {
			return p.AllowWrite(path)
		}
		return nil
	}
	finish := func(ctx context.Context, path, pageID, exported, op, summary string) (map[string]string, error) {
		if err := atomicWrite(filepath.Join(root, path), []byte(exported)); err != nil {
			return nil, err
		}
		if err := c.Log.Append(ctx, presenceID, sessionID, op, path, summary); err != nil {
			return nil, err
		}
		if err := appendLogMD(root, op, path, summary); err != nil {
			return nil, err
		}
		if err := onPage(ctx, pageID); err != nil {
			return nil, fmt.Errorf("publish embed job: %w", err)
		}
		return map[string]string{"status": "ok", "path": path}, nil
	}

	write, err := newTool(c.Observe, "memorome_write", "Create or overwrite a compiled memorome page. Prefix path with compiled/ (donor pages) or compiled/kodama/listeners/<listener>/ (this listener's conversation memory). Do not mix subjects. content is the whole page: one frontmatter block as SCHEMA.md shows, then the page's text. A new file name is a lower-case-hyphen slug ending in .md. An existing page keeps its fields and what it says: a rewrite of a donor page that removes or rewords a sentence of its body, or adds a \"not\" to one, must add a revisions: entry (date, session, from, to, why) and keep the old entries, and is refused otherwise; new detail goes around the old sentences or in memorome_append. A new link must point at a page that exists, so write that page first. index.md, log.md, voice/identity.md and voice/persona-spec.md are refused.",
		func(ctx adkagent.Context, args pageArgs) (map[string]string, error) {
			if err := allowed(args.Path); err != nil {
				return nil, err
			}
			writing.Lock()
			defer writing.Unlock()
			existing, err := memorome.LoadExistingPage(ctx, c.Pages, presenceID, root, args.Path)
			if err != nil {
				return nil, err
			}
			if err := memorome.CheckWrite(args.Path, args.Content, existing); err != nil {
				return nil, err
			}
			if err := memorome.CheckLinkTargets(ctx, c.Pages, presenceID, root, args.Path, args.Content, existing); err != nil {
				return nil, err
			}
			pageID, exported, err := memorome.StorePage(ctx, c.Pages, presenceID, args.Path, args.Content, time.Now())
			if err != nil {
				return nil, err
			}
			return finish(ctx, args.Path, pageID, exported, "update", "memorizer wrote")
		})
	if err != nil {
		return nil, err
	}

	appendTool, err := newTool(c.Observe, "memorome_append", "Append body text, without frontmatter, to an existing compiled memorome page. If the page does not exist, content must be a whole page as for memorome_write. index.md, log.md, voice/identity.md and voice/persona-spec.md are refused.",
		func(ctx adkagent.Context, args pageArgs) (map[string]string, error) {
			if err := allowed(args.Path); err != nil {
				return nil, err
			}
			writing.Lock()
			defer writing.Unlock()
			existing, err := memorome.LoadExistingPage(ctx, c.Pages, presenceID, root, args.Path)
			if err != nil {
				return nil, err
			}
			if err := memorome.CheckAppend(args.Path, args.Content, existing); err != nil {
				return nil, err
			}
			if existing == nil { // the append creates the page, links and all
				if err := memorome.CheckLinkTargets(ctx, c.Pages, presenceID, root, args.Path, args.Content, nil); err != nil {
					return nil, err
				}
			}
			pageID, exported, err := memorome.AppendPage(ctx, c.Pages, presenceID, args.Path, args.Content, time.Now())
			if err != nil {
				return nil, err
			}
			return finish(ctx, args.Path, pageID, exported, "append", "memorizer appended")
		})
	if err != nil {
		return nil, err
	}

	logAppend, err := newTool(c.Observe, "log_append", "Add a note about a change to the memorome maintenance log. Each page write is logged already, so call this only to say something more.",
		func(ctx adkagent.Context, args struct {
			Op      string `json:"op"`
			Path    string `json:"path"`
			Summary string `json:"summary"`
		}) (map[string]string, error) {
			if err := memorome.AssertWriteForMode(args.Path, mode, listenerID); err != nil {
				return nil, err
			}
			_ = c.Log.Append(ctx, presenceID, sessionID, args.Op, args.Path, args.Summary)
			_ = appendLogMD(root, args.Op, args.Path, args.Summary)
			return map[string]string{"status": "ok"}, nil
		})
	if err != nil {
		return nil, err
	}

	return []adktool.Tool{search, read, list, write, appendTool, logAppend}, nil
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

func appendLogMD(root, op, path, summary string) error {
	logPath := filepath.Join(root, memorome.LogMDRelPath(path))
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "## [%s] %s | %s | %s\n", time.Now().Format("2006-01-02"), op, path, summary)
	return err
}
