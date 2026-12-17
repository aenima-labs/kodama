package memorome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/memorome/store"
	"gopkg.in/yaml.v3"
)

// ImportPage splits a markdown file into metadata and body. A file with no
// front matter returns an empty metadata object and the original text as the
// body. A leading --- block that is not valid YAML is an error.
func ImportPage(raw string) (map[string]any, string, error) {
	meta, body, err := splitFrontmatter(raw)
	if err != nil {
		return nil, "", err
	}
	if meta == nil {
		meta = map[string]any{}
	}
	return meta, body, nil
}

// ExportPage renders metadata as YAML front matter followed by the body.
func ExportPage(metadata map[string]any, body string) (string, error) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	raw, err := yaml.Marshal(metadata)
	if err != nil {
		return "", fmt.Errorf("export page metadata: %w", err)
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(strings.TrimSpace(string(raw)))
	b.WriteString("\n---\n")
	b.WriteString(body)
	return b.String(), nil
}

// EnsureTitle stores a title in metadata when the object has none. The value
// is the first H1 in body, or the filename stem of path.
func EnsureTitle(metadata map[string]any, body, path string) {
	if metadata == nil {
		return
	}
	if s, ok := metadata["title"].(string); ok && strings.TrimSpace(s) != "" {
		return
	}
	metadata["title"] = headingOrFilename(body, path)
}

// StorePage parses a write payload, upserts the body and metadata, and
// returns the markdown export of that row.
func StorePage(ctx context.Context, pages store.MemoromePageStore, presenceID, relPath, raw string, mtime time.Time) (string, string, error) {
	meta, body, err := ImportPage(raw)
	if err != nil {
		return "", "", err
	}
	return upsertBody(ctx, pages, presenceID, relPath, body, meta, mtime)
}

// AppendPage appends addition to the stored body and re-exports the row.
// A missing page is stored as a new page from addition.
func AppendPage(ctx context.Context, pages store.MemoromePageStore, presenceID, relPath, addition string, mtime time.Time) (string, string, error) {
	page, err := pages.Get(ctx, presenceID, relPath)
	if err != nil {
		if errors.Is(err, store.ErrPageNotFound) {
			return StorePage(ctx, pages, presenceID, relPath, addition, mtime)
		}
		return "", "", err
	}
	meta, err := store.ParsePageMetadata(page.Metadata)
	if err != nil {
		return "", "", err
	}
	return upsertBody(ctx, pages, presenceID, relPath, page.Content+addition, meta, mtime)
}

func upsertBody(ctx context.Context, pages store.MemoromePageStore, presenceID, relPath, body string, meta map[string]any, mtime time.Time) (string, string, error) {
	EnsureTitle(meta, body, relPath)
	blob, err := json.Marshal(meta)
	if err != nil {
		return "", "", fmt.Errorf("encode page metadata: %w", err)
	}
	id, err := pages.Upsert(ctx, presenceID, relPath, body, string(blob), mtime)
	if err != nil {
		return "", "", err
	}
	exported, err := ExportPage(meta, body)
	if err != nil {
		return "", "", err
	}
	return id, exported, nil
}

func headingOrFilename(body, path string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	if ext := strings.LastIndex(base, "."); ext >= 0 {
		base = base[:ext]
	}
	return base
}
