package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

// The memorizer writes a page in two tool calls: memorome_write_fields
// with its frontmatter and memorome_write with its body. Each call has one
// long string, and neither string has to start with the page's own "---"
// line.
//
// That is for gemma4 behind Ollama. Ollama expects every string in a gemma4
// tool call between <|"|> delimiters, and drops a call it cannot parse
// with a warning in its own log only, so the write never reaches Kodama.
// Asked for the whole page as one string, gemma4:e4b often starts writing
// the page itself ("---" or a "##" heading) where the opening delimiter
// belongs: at that point the delimiter had probability 0.36 against 0.38
// for "---". A string that starts with a field name ("title: ...") or with
// a sentence it opens with the delimiter.

// FieldsArgs are the arguments of memorome_write_fields.
type FieldsArgs struct {
	Path   string `json:"path"`
	Fields string `json:"fields" jsonschema:"The page's YAML frontmatter: one field per line, without the --- lines."`
}

// BodyArgs are the arguments of memorome_write and memorome_append.
type BodyArgs struct {
	Path     string `json:"path"`
	Markdown string `json:"markdown" jsonschema:"The page's markdown body, after the frontmatter. Begin with a sentence, not a heading."`
}

// MemorizerPageTools are memorome_write_fields, memorome_write and
// memorome_append on w. pathRule says where pages of this pass belong.
func MemorizerPageTools(w *PageWriter, pathRule string) ([]adktool.Tool, error) {
	return memorizerPageTools(w, pathRule)
}

func memorizerPageTools(w *PageWriter, pathRule string) ([]adktool.Tool, error) {
	fieldsTool, err := tools.New(tools.Config{
		Name: "memorome_write_fields",
		Description: "Set the YAML frontmatter of a compiled memorome page (title, tags, status, sources, ...). " +
			"Every page needs it. A new page is saved when memorome_write gives its body, so call that next. " + pathRule,
	}, func(ctx adkagent.Context, args FieldsArgs) (map[string]string, error) {
		return w.WriteFields(ctx, args)
	})
	if err != nil {
		return nil, err
	}
	writeTool, err := tools.New(tools.Config{
		Name: "memorome_write",
		Description: "Create or overwrite a compiled memorome page with this body. " +
			"Every page needs frontmatter: give it with memorome_write_fields for the same path. " + pathRule,
	}, func(ctx adkagent.Context, args BodyArgs) (map[string]string, error) {
		return w.WriteBody(ctx, args)
	})
	if err != nil {
		return nil, err
	}
	appendTool, err := tools.New(tools.Config{
		Name:        "memorome_append",
		Description: "Append markdown to the body of a compiled memorome page. Creates the page if it does not exist.",
	}, func(ctx adkagent.Context, args BodyArgs) (map[string]string, error) {
		return w.Append(ctx, args)
	})
	if err != nil {
		return nil, err
	}
	return []adktool.Tool{fieldsTool, writeTool, appendTool}, nil
}

// lineBreakSeparator is an HTML line break or a written-out "\n" where the
// next frontmatter field's name follows; semicolonSeparator is a semicolon
// there.
var (
	lineBreakSeparator = regexp.MustCompile(`(?:<br\s*/?>|\\n)\s*([A-Za-z_][A-Za-z0-9_]*:)`)
	semicolonSeparator = regexp.MustCompile(`;\s*([A-Za-z_][A-Za-z0-9_]*:)`)
)

// normalizeFields returns frontmatter fields as YAML lines without the ---
// lines. Fields that come with their own --- lines keep none. gemma4
// sometimes writes the fields on one line, with "<br>", a written-out "\n"
// or a semicolon between them ("title: Quince jelly;status: unverified");
// those are put one per line. A semicolon counts only when the fields are
// all on one line.
func normalizeFields(fields string) string {
	fields = strings.TrimSpace(fields)
	fields = strings.TrimSpace(strings.TrimPrefix(fields, "---"))
	fields = strings.TrimSpace(strings.TrimSuffix(fields, "---"))
	fields = lineBreakSeparator.ReplaceAllString(fields, "\n$1")
	if !strings.Contains(fields, "\n") {
		fields = semicolonSeparator.ReplaceAllString(fields, "\n$1")
	}
	return fields
}

// parseFields parses normalized frontmatter fields.
func parseFields(fields string) (map[string]any, error) {
	if fields == "" {
		return map[string]any{}, nil
	}
	meta, _, err := memorome.ImportPage("---\n" + fields + "\n---\n")
	if err != nil {
		return nil, err
	}
	return meta, nil
}

// keyedLocks hands out one lock per key. Lock waits until the key is free
// or ctx is done.
type keyedLocks struct {
	mu   sync.Mutex
	held map[string]chan struct{}
}

func (k *keyedLocks) Lock(ctx context.Context, key string) (unlock func(), err error) {
	for {
		k.mu.Lock()
		if k.held == nil {
			k.held = map[string]chan struct{}{}
		}
		ch, busy := k.held[key]
		if !busy {
			ch = make(chan struct{})
			k.held[key] = ch
			k.mu.Unlock()
			return func() {
				k.mu.Lock()
				delete(k.held, key)
				k.mu.Unlock()
				close(ch)
			}, nil
		}
		k.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// pageLocks serialize writes to one page. ADK runs the tool calls of one
// model reply concurrently, so a reply that writes and appends the same
// page would otherwise race; so would two memorizer passes.
var pageLocks keyedLocks

// presencePasses queue the memorizer passes of one presence: the event
// consumer and the backstop scanner run in separate goroutines and would
// otherwise fold two sessions of the same presence into its pages at once.
// The lock is per process; hosted Kodama runs a single instance.
var presencePasses keyedLocks

// LockPresencePass waits until no other memorizer pass of presenceID runs
// in this process, and returns the function that lets the next one go.
func LockPresencePass(ctx context.Context, presenceID string) (func(), error) {
	return presencePasses.Lock(ctx, presenceID)
}

// PageWriter does one memorizer pass's page writes. Each write is applied
// whole or not at all: the page row, the page file and the memorome log
// row are written together, and if one of them fails the page and its
// file are put back as they were. Frontmatter given for a page waits for
// that page's body; Finish settles what is still waiting when the pass
// ends.
type PageWriter struct {
	Root, PresenceID, SessionID, Mode, ListenerID string
	Pages                                         *data.MemoromePageRepo
	Log                                           *data.MemoromeLogRepo
	// Publish queues the embedding of a written page. Nil queues nothing.
	// A failure is logged and left to the embed backfill scanner, which
	// picks up pages without an embedding.
	Publish func(ctx context.Context, pageID string) error

	mu     sync.Mutex
	staged map[string]string // path → normalized fields not yet saved
}

func (w *PageWriter) key(path string) string { return w.PresenceID + "\x00" + path }

// WriteFields takes a page's frontmatter. A page that exists gets it at
// once. For a new page it waits for the page's body (WriteBody); Finish
// drops it if the body never comes.
func (w *PageWriter) WriteFields(ctx context.Context, args FieldsArgs) (map[string]string, error) {
	if err := memorome.AssertWriteForMode(args.Path, w.Mode, w.ListenerID); err != nil {
		return nil, err
	}
	fields := normalizeFields(args.Fields)
	if _, err := parseFields(fields); err != nil {
		return nil, fmt.Errorf("fields are not YAML, nothing was kept: %w", err)
	}
	switch _, err := w.Pages.Get(ctx, w.PresenceID, args.Path); {
	case err == nil:
		err := w.saveFields(ctx, args.Path, fields)
		if err == nil {
			return map[string]string{"status": "ok", "path": args.Path}, nil
		}
		if !errors.Is(err, errNoBody) {
			return nil, err
		}
	case !errors.Is(err, data.ErrPageNotFound):
		return nil, err
	}
	w.mu.Lock()
	if w.staged == nil {
		w.staged = map[string]string{}
	}
	w.staged[args.Path] = fields
	w.mu.Unlock()
	return map[string]string{
		"status": "not saved yet",
		"path":   args.Path,
		"next":   "Now call memorome_write with path " + args.Path + " and the page's body. The page is saved only then.",
	}, nil
}

// saveFields puts fields on the page at path, keeping its body. It fails
// with errNoBody when there is no such page.
func (w *PageWriter) saveFields(ctx context.Context, path, fields string) error {
	return w.commit(ctx, path, "update", "memorizer wrote fields", func(prev *data.MemoromePage) (string, error) {
		if prev == nil {
			return "", errNoBody
		}
		meta, err := parseFields(fields)
		if err != nil {
			return "", err
		}
		return memorome.ExportPage(meta, prev.Content)
	})
}

// takeStaged removes and returns the fields kept for path.
func (w *PageWriter) takeStaged(path string) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fields, ok := w.staged[path]
	delete(w.staged, path)
	return fields, ok
}

// WriteBody creates or overwrites a page with this body. Its frontmatter
// is the one given with WriteFields; else one the body starts with; else
// the page's current one.
func (w *PageWriter) WriteBody(ctx context.Context, args BodyArgs) (map[string]string, error) {
	if err := memorome.AssertWriteForMode(args.Path, w.Mode, w.ListenerID); err != nil {
		return nil, err
	}
	fields, hasFields := w.takeStaged(args.Path)
	bare := false
	err := w.commit(ctx, args.Path, "update", "memorizer wrote", func(prev *data.MemoromePage) (string, error) {
		bodyMeta, body, err := memorome.ImportPage(args.Markdown)
		if err != nil {
			return "", err
		}
		meta := map[string]any{}
		switch {
		case hasFields:
			if meta, err = parseFields(fields); err != nil {
				return "", err
			}
			for k, v := range bodyMeta {
				if _, set := meta[k]; !set {
					meta[k] = v
				}
			}
		case len(bodyMeta) > 0:
			meta = bodyMeta
		case prev != nil:
			if meta, err = data.ParsePageMetadata(prev.Metadata); err != nil {
				return "", err
			}
		}
		bare = len(meta) == 0
		return memorome.ExportPage(meta, body)
	})
	if err != nil {
		if hasFields {
			w.restage(args.Path, fields)
		}
		return nil, err
	}
	out := map[string]string{"status": "ok", "path": args.Path}
	if bare {
		out["next"] = "This page has no frontmatter yet: call memorome_write_fields with path " + args.Path + "."
	}
	return out, nil
}

// restage puts fields back for path unless newer ones came meanwhile.
func (w *PageWriter) restage(path, fields string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, newer := w.staged[path]; !newer {
		w.staged[path] = fields
	}
}

// Append adds markdown to the end of a page's body, creating the page when
// it does not exist.
func (w *PageWriter) Append(ctx context.Context, args BodyArgs) (map[string]string, error) {
	if err := memorome.AssertWriteForMode(args.Path, w.Mode, w.ListenerID); err != nil {
		return nil, err
	}
	err := w.commitWith(ctx, args.Path, "append", "memorizer appended", func(context.Context, *data.MemoromePage) (string, string, error) {
		return memorome.AppendPage(ctx, w.Pages, w.PresenceID, args.Path, args.Markdown, time.Now())
	})
	if err != nil {
		return nil, err
	}
	return map[string]string{"status": "ok", "path": args.Path}, nil
}

// Finish settles the frontmatter still waiting when the pass ends. When
// the pass went well, fields whose page now exists (its body came in the
// same reply, after them) are saved on it; fields of a page that never got
// a body are dropped, so that no page is left without a body. When the
// pass failed, all are dropped.
func (w *PageWriter) Finish(ctx context.Context, passOK bool) (saved, dropped []string) {
	w.mu.Lock()
	staged := w.staged
	w.staged = nil
	w.mu.Unlock()
	paths := make([]string, 0, len(staged))
	for p := range staged {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if !passOK {
			dropped = append(dropped, path)
			continue
		}
		err := w.saveFields(ctx, path, staged[path])
		switch {
		case err == nil:
			saved = append(saved, path)
		case errors.Is(err, errNoBody):
			dropped = append(dropped, path)
		default:
			slog.Warn("memorizer: saving fields at the end of the pass failed", "path", path, "err", err)
			dropped = append(dropped, path)
		}
	}
	return saved, dropped
}

var errNoBody = errors.New("page has no body")

// commit writes the page that build makes from the current one (nil when
// there is none) and records the write.
func (w *PageWriter) commit(ctx context.Context, path, op, summary string, build func(prev *data.MemoromePage) (string, error)) error {
	return w.commitWith(ctx, path, op, summary, func(ctx context.Context, prev *data.MemoromePage) (string, string, error) {
		raw, err := build(prev)
		if err != nil {
			return "", "", err
		}
		return memorome.StorePage(ctx, w.Pages, w.PresenceID, path, raw, time.Now())
	})
}

// commitWith runs store under the page's lock, then writes the page file
// and the memorome log row. If either fails, the page row and the file are
// put back as they were before store. log.md and the embedding job come
// after and only log their failures.
func (w *PageWriter) commitWith(ctx context.Context, path, op, summary string, store func(ctx context.Context, prev *data.MemoromePage) (pageID, exported string, err error)) error {
	unlock, err := pageLocks.Lock(ctx, w.key(path))
	if err != nil {
		return err
	}
	defer unlock()

	prev, err := w.Pages.Get(ctx, w.PresenceID, path)
	switch {
	case errors.Is(err, data.ErrPageNotFound):
		prev = nil
	case err != nil:
		return err
	}
	absPath := filepath.Join(w.Root, path)
	prevFile, readErr := os.ReadFile(absPath)
	hadFile := readErr == nil

	pageID, exported, err := store(ctx, prev)
	if err != nil {
		return err
	}
	fileWritten := false
	rollback := func(cause error) error {
		// The put-back must run even when ctx is what failed.
		restoreCtx := context.WithoutCancel(ctx)
		var errs []error
		if prev != nil {
			if _, err := w.Pages.Upsert(restoreCtx, w.PresenceID, path, prev.Content, prev.Metadata, prev.FileMtime); err != nil {
				errs = append(errs, fmt.Errorf("restore page: %w", err))
			}
		} else if err := w.Pages.DeleteByPath(restoreCtx, w.PresenceID, path); err != nil {
			errs = append(errs, fmt.Errorf("remove page: %w", err))
		}
		switch {
		case !fileWritten:
		case hadFile:
			if err := atomicWrite(absPath, prevFile); err != nil {
				errs = append(errs, fmt.Errorf("restore file: %w", err))
			}
		default:
			if err := os.Remove(absPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("remove file: %w", err))
			}
		}
		if len(errs) > 0 {
			slog.Error("memorizer: putting a page back failed", "path", path, "cause", cause, "err", errors.Join(errs...))
			return fmt.Errorf("%w (putting the page back failed too: %v)", cause, errors.Join(errs...))
		}
		return fmt.Errorf("%w; the page was left as it was", cause)
	}
	if err := atomicWrite(absPath, []byte(exported)); err != nil {
		return rollback(fmt.Errorf("write page file: %w", err))
	}
	fileWritten = true
	if err := w.Log.Append(ctx, w.PresenceID, w.SessionID, op, path, summary); err != nil {
		return rollback(fmt.Errorf("memorome log: %w", err))
	}
	if err := appendLogMD(w.Root, op, path, summary); err != nil {
		slog.Warn("memorizer: log.md entry not written", "path", path, "err", err)
	}
	if w.Publish != nil {
		if err := w.Publish(ctx, pageID); err != nil {
			slog.Warn("memorizer: embed job not queued; the backfill scanner will", "path", path, "err", err)
		}
	}
	return nil
}
