package memorome

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// MigrateRoot rewrites every presence under root from the pre-memorome
// on-disk layout (`wiki/`) to `compiled/`. Safe to call on an already-migrated
// tree. Must run before the indexer sweep so paths and FTS stay in sync.
func MigrateRoot(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if err := MigrateSlug(root, e.Name()); err != nil {
			slog.Warn("memorome migrate: slug failed", "slug", e.Name(), "err", err)
		}
	}
	return nil
}

// MigrateSlug renames `{root}/{slug}/wiki` to `compiled/` if needed, then
// rewrites `wiki/` path prefixes inside compiled markdown (frontmatter refs,
// index, log, synthesis). `sources: [raw/...]` are left alone.
func MigrateSlug(root, slug string) error {
	slugDir := filepath.Join(root, slug)
	oldDir := filepath.Join(slugDir, "wiki")
	newDir := filepath.Join(slugDir, "compiled")

	if st, err := os.Stat(oldDir); err == nil && st.IsDir() {
		if _, err := os.Stat(newDir); os.IsNotExist(err) {
			if err := os.Rename(oldDir, newDir); err != nil {
				// GCS FUSE cannot always rename directories; copy then remove.
				if err := copyDir(oldDir, newDir); err != nil {
					return err
				}
				if err := os.RemoveAll(oldDir); err != nil {
					return err
				}
			}
			slog.Info("memorome migrate: renamed wiki/ to compiled/", "slug", slug)
		}
	}

	if _, err := os.Stat(newDir); err != nil {
		return nil
	}
	return filepath.Walk(newDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rewritten := rewriteWikiPaths(string(body))
		if rewritten == string(body) {
			return nil
		}
		return os.WriteFile(path, []byte(rewritten), info.Mode())
	})
}

func rewriteWikiPaths(s string) string {
	// Path prefixes only — do not touch "Karpathy LLM-wiki" citations.
	s = strings.ReplaceAll(s, "wiki/synthesis/", "compiled/synthesis/")
	s = strings.ReplaceAll(s, "wiki/voice/", "compiled/voice/")
	s = strings.ReplaceAll(s, "wiki/listeners/", "compiled/listeners/")
	s = strings.ReplaceAll(s, "wiki/implications/", "compiled/implications/")
	s = strings.ReplaceAll(s, "wiki/entities/", "compiled/entities/")
	s = strings.ReplaceAll(s, "wiki/events/", "compiled/events/")
	s = strings.ReplaceAll(s, "wiki/themes/", "compiled/themes/")
	s = strings.ReplaceAll(s, "wiki/index.md", "compiled/index.md")
	s = strings.ReplaceAll(s, "wiki/log.md", "compiled/log.md")
	s = strings.ReplaceAll(s, "wiki/open-questions.md", "compiled/open-questions.md")
	return s
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}
