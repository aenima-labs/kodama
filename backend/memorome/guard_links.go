package memorome

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aenimalabs/kodama/memorome/store"
)

// CheckLinkTargets refuses a write that adds a links: entry pointing at no
// page. content is the page CheckWrite has accepted. A link the existing page
// already carries is left alone, so an old broken link does not stop the page
// being updated. Hyperlinks in the body are not checked.
func CheckLinkTargets(ctx context.Context, pages store.MemoromePageStore, presenceID, donorRoot, relPath, content string, existing *ExistingPage) error {
	meta, _, err := splitFrontmatter(content)
	if err != nil {
		return fmt.Errorf("unparseable frontmatter: %w", err)
	}
	var held []string
	if existing != nil {
		held = linkTargets(existing.Metadata)
	}
	var missing []string
	for i, to := range linkTargets(meta) {
		switch {
		case to == "":
			return fmt.Errorf("link %d has no to: field. Give the path of the page it points at, or remove the link", i+1)
		case to == relPath || slices.Contains(held, to) || slices.Contains(missing, to):
			continue
		}
		found, err := pageExists(ctx, pages, presenceID, donorRoot, to)
		if err != nil {
			return err
		}
		if !found {
			missing = append(missing, to)
		}
	}
	if len(missing) == 0 {
		return CheckClaimPages(ctx, pages, presenceID, donorRoot, content, existing)
	}
	return fmt.Errorf("link to a missing page: %s. A link's to: is the full path of a page that exists, such as compiled/entities/some-name.md; memorome_list shows them. If you are writing that page too, write it first and then send this one again. If two new pages link to each other, send one without the link and add it with memorome_write once both exist. Otherwise leave the link out", strings.Join(missing, ", "))
}

// linkTargets returns the to: of each links: entry, "" where there is none.
func linkTargets(meta map[string]any) []string {
	links, _ := meta["links"].([]any)
	out := make([]string, 0, len(links))
	for _, entry := range links {
		link, _ := entry.(map[string]any)
		to, _ := link["to"].(string)
		out = append(out, strings.TrimSpace(to))
	}
	return out
}

// pageExists looks in the store and then on disk, where a page may not have
// been indexed yet.
func pageExists(ctx context.Context, pages store.MemoromePageStore, presenceID, donorRoot, relPath string) (bool, error) {
	if !plainPagePath(relPath) || !strings.HasSuffix(relPath, ".md") {
		return false, nil
	}
	_, err := pages.Get(ctx, presenceID, relPath)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, store.ErrPageNotFound) {
		return false, fmt.Errorf("look up linked page %s: %w", relPath, err)
	}
	info, err := os.Stat(filepath.Join(donorRoot, filepath.FromSlash(relPath)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up linked page %s: %w", relPath, err)
	}
	return info.Mode().IsRegular(), nil
}
