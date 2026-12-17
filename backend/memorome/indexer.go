// The indexer keeps memorome_pages in sync with compiled memorome markdown.
// In Kodama it runs inside agent-worker:
//
//  1. On startup, it performs a full sweep of all compiled-memorome directories.
//  2. It then watches for file changes via fsnotify and re-indexes changed pages.
//
// Indexing writes the body and metadata row (embedding=NULL) and calls the
// OnPage hook; Kodama's hook queues an embed job for the pipeline worker.
// The markdown file is an export of that row. A file is imported only when it
// has no row yet, or when the stored body still begins with front matter and
// metadata is empty. Later file edits are not read back onto metadata.

package memorome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/memorome/store"
	"github.com/fsnotify/fsnotify"
)

// Indexer keeps memorome_pages in sync with on-disk compiled markdown.
type Indexer struct {
	memoromeRoot string // e.g. /memoromes
	pages        store.MemoromePageStore
	presences    SlugResolver
	onPage       func(ctx context.Context, pageID string) error
}

// SlugResolver maps a presence's folder name (its slug) to its id.
type SlugResolver interface {
	ResolveSlug(ctx context.Context, slug string) (presenceID string, err error)
}

// NewIndexer creates an Indexer.
// memoromeRoot holds one folder per presence (KODAMA_MEMOROME_ROOT in
// Kodama). onPage, when not nil, is called with each page the indexer
// writes, for instance to queue its embedding; its error is logged.
func NewIndexer(
	memoromeRoot string,
	pages store.MemoromePageStore,
	presences SlugResolver,
	onPage func(ctx context.Context, pageID string) error,
) *Indexer {
	return &Indexer{
		memoromeRoot: memoromeRoot,
		pages:        pages,
		presences:    presences,
		onPage:       onPage,
	}
}

// Run performs an initial full sweep and then watches for file changes.
// It returns when ctx is cancelled.
func (idx *Indexer) Run(ctx context.Context) error {
	if err := MigrateRoot(idx.memoromeRoot); err != nil {
		slog.Warn("memorome indexer: layout migrate error", "err", err)
	}
	if err := idx.fullSweep(ctx); err != nil {
		slog.Warn("memorome indexer: full sweep error", "err", err)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("memorome indexer: create watcher: %w", err)
	}
	defer watcher.Close()

	// Watch all donor compiled-memorome subdirectories
	if err := idx.watchAll(ctx, watcher); err != nil {
		slog.Warn("memorome indexer: watch setup error", "err", err)
	}

	slog.Info("memorome indexer watching for changes", "root", idx.memoromeRoot)

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if event.Has(fsnotify.Create) || event.Has(fsnotify.Write) {
				if strings.HasSuffix(event.Name, ".md") {
					// Debounce: small sleep to let the write complete
					time.Sleep(100 * time.Millisecond)
					if err := idx.indexFile(ctx, event.Name); err != nil {
						slog.Warn("memorome indexer: index file", "path", event.Name, "err", err)
					}
					// Watch new directories
					fi, err := os.Stat(event.Name)
					if err == nil && fi.IsDir() {
						_ = watcher.Add(event.Name)
					}
				}
			} else if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
				if strings.HasSuffix(event.Name, ".md") {
					if err := idx.removeFile(ctx, event.Name); err != nil {
						slog.Warn("memorome indexer: remove file", "path", event.Name, "err", err)
					}
				}
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			slog.Warn("memorome indexer: watcher error", "err", err)
		}
	}
}

// SweepPresence indexes all compiled markdown under {memoromeRoot}/{slug}/compiled for
// the given presence. Used by eval trial creation to sync a freshly cloned tree.
func (idx *Indexer) SweepPresence(ctx context.Context, presenceID, slug string) error {
	if err := MigrateSlug(idx.memoromeRoot, slug); err != nil {
		slog.Warn("memorome indexer: slug migrate", "slug", slug, "err", err)
	}
	compiledDir := filepath.Join(idx.memoromeRoot, slug, "compiled")
	return idx.sweepDir(ctx, presenceID, slug, compiledDir)
}

// fullSweep indexes all compiled pages for all known donors.
func (idx *Indexer) fullSweep(ctx context.Context) error {
	entries, err := os.ReadDir(idx.memoromeRoot)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Info("memorome indexer: root not found, skipping sweep", "root", idx.memoromeRoot)
			return nil
		}
		return fmt.Errorf("read memorome root: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		presenceID, err := idx.presences.ResolveSlug(ctx, slug)
		if err != nil {
			slog.Debug("memorome indexer: unknown slug, skipping", "slug", slug)
			continue
		}
		compiledDir := filepath.Join(idx.memoromeRoot, slug, "compiled")
		if err := idx.sweepDir(ctx, presenceID, slug, compiledDir); err != nil {
			slog.Warn("memorome indexer: sweep dir", "slug", slug, "err", err)
		}
	}
	return nil
}

func (idx *Indexer) sweepDir(ctx context.Context, presenceID, slug, dir string) error {
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		// Skip index.md and log.md — they're navigation, not knowledge
		base := filepath.Base(path)
		if base == "index.md" || base == "log.md" {
			return nil
		}
		return idx.indexFileForPresence(ctx, presenceID, slug, path)
	})
}

func (idx *Indexer) indexFile(ctx context.Context, absPath string) error {
	// Determine slug from path: /memoromes/<slug>/compiled/...
	rel, err := filepath.Rel(idx.memoromeRoot, absPath)
	if err != nil {
		return err
	}
	parts := strings.SplitN(rel, string(filepath.Separator), 2)
	if len(parts) < 2 {
		return nil
	}
	slug := parts[0]
	if !strings.HasPrefix(parts[1], "compiled/") {
		return nil // only index compiled/ not raw/
	}
	base := filepath.Base(absPath)
	if base == "index.md" || base == "log.md" {
		return nil
	}
	presenceID, err := idx.presences.ResolveSlug(ctx, slug)
	if err != nil {
		return nil // unknown donor, skip
	}
	return idx.indexFileForPresence(ctx, presenceID, slug, absPath)
}

func (idx *Indexer) indexFileForPresence(ctx context.Context, presenceID, slug, absPath string) error {
	relPath := idx.relPath(slug, absPath)
	page, err := idx.pages.Get(ctx, presenceID, relPath)
	if err != nil && !errors.Is(err, store.ErrPageNotFound) {
		return err
	}
	if err == nil && !pageNeedsImport(page) {
		return nil
	}

	fi, err := os.Stat(absPath)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}
	meta, body, err := ImportPage(string(raw))
	if err != nil {
		return fmt.Errorf("import %s: %w", relPath, err)
	}
	EnsureTitle(meta, body, relPath)
	blob, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode page metadata: %w", err)
	}
	pageID, err := idx.pages.Upsert(ctx, presenceID, relPath, body, string(blob), fi.ModTime().UTC())
	if err != nil {
		return fmt.Errorf("upsert page: %w", err)
	}
	exported, err := ExportPage(meta, body)
	if err != nil {
		return err
	}
	if string(raw) != exported {
		if err := atomicWriteFile(absPath, []byte(exported)); err != nil {
			return fmt.Errorf("export page: %w", err)
		}
	}

	// Without a hook the page still has its FTS row; until it is embedded,
	// hybrid search ranks it by BM25 alone.
	if idx.onPage != nil {
		if err := idx.onPage(ctx, pageID); err != nil {
			slog.Warn("memorome indexer: page hook", "page", relPath, "err", err)
		}
	}

	slog.Debug("memorome indexer: indexed", "path", relPath, "presence", slug)
	return nil
}

func pageNeedsImport(page *store.MemoromePage) bool {
	if page == nil {
		return true
	}
	if strings.TrimSpace(page.Metadata) != "" {
		return false
	}
	s := strings.TrimPrefix(page.Content, "\ufeff")
	return strings.HasPrefix(s, "---")
}

func (idx *Indexer) removeFile(ctx context.Context, absPath string) error {
	rel, err := filepath.Rel(idx.memoromeRoot, absPath)
	if err != nil {
		return err
	}
	parts := strings.SplitN(rel, string(filepath.Separator), 2)
	if len(parts) < 2 {
		return nil
	}
	slug := parts[0]
	presenceID, err := idx.presences.ResolveSlug(ctx, slug)
	if err != nil {
		return nil
	}
	relPath := idx.relPath(slug, absPath)
	return idx.pages.DeleteByPath(ctx, presenceID, relPath)
}

func (idx *Indexer) watchAll(ctx context.Context, watcher *fsnotify.Watcher) error {
	entries, err := os.ReadDir(idx.memoromeRoot)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		compiledDir := filepath.Join(idx.memoromeRoot, entry.Name(), "compiled")
		_ = filepath.WalkDir(compiledDir, func(path string, d os.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = watcher.Add(path)
			}
			return nil
		})
	}
	return nil
}

// relPath returns the page path relative to the donor root: "compiled/entities/foo.md"
func (idx *Indexer) relPath(slug, absPath string) string {
	donorRoot := filepath.Join(idx.memoromeRoot, slug)
	rel, err := filepath.Rel(donorRoot, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}
