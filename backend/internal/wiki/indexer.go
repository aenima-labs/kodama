// Package wiki provides the wiki indexer that keeps the wiki_pages DB table
// in sync with the markdown files on disk.
//
// The indexer runs inside agent-worker:
//
//  1. On startup, it performs a full sweep of all wiki directories.
//  2. It then watches for file changes via fsnotify and re-indexes changed pages.
//
// Indexing only writes the content row (embedding=NULL). The embed worker in
// pipeline-worker handles the Ollama embed and updates the embedding column.
package wiki

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/fsnotify/fsnotify"
	"github.com/nats-io/nats.go/jetstream"
)

// Indexer keeps wiki_pages in sync with the on-disk markdown wiki.
type Indexer struct {
	wikiRoot   string                // e.g. /wikis
	pages      data.WikiPageStore
	presences  data.PresenceStore
	js         jetstream.JetStream
}

// NewIndexer creates an Indexer.
// wikiRoot is the volume mount point (KODAMA_WIKI_ROOT).
func NewIndexer(
	wikiRoot string,
	pages data.WikiPageStore,
	presences data.PresenceStore,
	js jetstream.JetStream,
) *Indexer {
	return &Indexer{
		wikiRoot:  wikiRoot,
		pages:     pages,
		presences: presences,
		js:        js,
	}
}

// Run performs an initial full sweep and then watches for file changes.
// It returns when ctx is cancelled.
func (idx *Indexer) Run(ctx context.Context) error {
	if err := idx.fullSweep(ctx); err != nil {
		slog.Warn("wiki indexer: full sweep error", "err", err)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("wiki indexer: create watcher: %w", err)
	}
	defer watcher.Close()

	// Watch all donor wiki subdirectories
	if err := idx.watchAll(ctx, watcher); err != nil {
		slog.Warn("wiki indexer: watch setup error", "err", err)
	}

	slog.Info("wiki indexer watching for changes", "root", idx.wikiRoot)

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
						slog.Warn("wiki indexer: index file", "path", event.Name, "err", err)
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
						slog.Warn("wiki indexer: remove file", "path", event.Name, "err", err)
					}
				}
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			slog.Warn("wiki indexer: watcher error", "err", err)
		}
	}
}

// SweepPresence indexes all wiki markdown under {wikiRoot}/{slug}/wiki for
// the given presence. Used by eval trial creation to sync a freshly cloned tree.
func (idx *Indexer) SweepPresence(ctx context.Context, presenceID, slug string) error {
	wikiDir := filepath.Join(idx.wikiRoot, slug, "wiki")
	return idx.sweepDir(ctx, presenceID, slug, wikiDir)
}

// fullSweep indexes all wiki pages for all known donors.
func (idx *Indexer) fullSweep(ctx context.Context) error {
	entries, err := os.ReadDir(idx.wikiRoot)
	if err != nil {
		if os.IsNotExist(err) {
			slog.Info("wiki indexer: root not found, skipping sweep", "root", idx.wikiRoot)
			return nil
		}
		return fmt.Errorf("read wiki root: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		presenceID, err := idx.presences.ResolveSlug(ctx, slug)
		if err != nil {
			slog.Debug("wiki indexer: unknown slug, skipping", "slug", slug)
			continue
		}
		wikiDir := filepath.Join(idx.wikiRoot, slug, "wiki")
		if err := idx.sweepDir(ctx, presenceID, slug, wikiDir); err != nil {
			slog.Warn("wiki indexer: sweep dir", "slug", slug, "err", err)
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
	// Determine slug from path: /wikis/<slug>/wiki/...
	rel, err := filepath.Rel(idx.wikiRoot, absPath)
	if err != nil {
		return err
	}
	parts := strings.SplitN(rel, string(filepath.Separator), 2)
	if len(parts) < 2 {
		return nil
	}
	slug := parts[0]
	if !strings.HasPrefix(parts[1], "wiki/") {
		return nil // only index wiki/ not raw/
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
	fi, err := os.Stat(absPath)
	if err != nil {
		return err
	}
	mtime := fi.ModTime().UTC()

	// Skip if up to date
	indexed, err := idx.pages.GetMtime(ctx, presenceID, idx.relPath(slug, absPath))
	if err == nil && !indexed.IsZero() && !mtime.After(indexed) {
		return nil
	}

	content, err := os.ReadFile(absPath)
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}

	relPath := idx.relPath(slug, absPath)
	title := extractTitle(string(content), relPath)

	pageID, err := idx.pages.Upsert(ctx, presenceID, relPath, title, string(content), mtime)
	if err != nil {
		return fmt.Errorf("upsert page: %w", err)
	}

	// Publish embed job
	msgID := fmt.Sprintf("wiki:%s:%s", slug, pageID)
	if err := queue.PublishEmbed(ctx, idx.js, queue.EmbedWikiSubject, pageID); err != nil {
		slog.Warn("wiki indexer: publish embed job", "page", relPath, "err", err)
	}

	slog.Debug("wiki indexer: indexed", "path", relPath, "msg_id", msgID)
	return nil
}

func (idx *Indexer) removeFile(ctx context.Context, absPath string) error {
	rel, err := filepath.Rel(idx.wikiRoot, absPath)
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
	entries, err := os.ReadDir(idx.wikiRoot)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		wikiDir := filepath.Join(idx.wikiRoot, entry.Name(), "wiki")
		_ = filepath.WalkDir(wikiDir, func(path string, d os.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = watcher.Add(path)
			}
			return nil
		})
	}
	return nil
}

// relPath returns the page path relative to the donor root: "wiki/entities/foo.md"
func (idx *Indexer) relPath(slug, absPath string) string {
	donorRoot := filepath.Join(idx.wikiRoot, slug)
	rel, err := filepath.Rel(donorRoot, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}

// extractTitle returns the first H1 heading from the markdown, or a fallback.
func extractTitle(content, fallbackPath string) string {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	// Fallback: use filename without extension
	base := filepath.Base(fallbackPath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}
