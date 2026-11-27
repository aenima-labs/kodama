package memorome

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// SyncFolder makes dst hold exactly the files of src, except that dst's
// staging/ folder is left alone. A file whose bytes are already right is not
// touched, and a file is replaced by a rename, never removed first.
//
// It is how a memorome folder is replaced while the indexer watches it.
// Removing the folder and copying it again sends the watcher a remove event
// for every page, and such an event deletes the page's row whenever it is
// handled, also after the new row was written. Here only files that are gone
// from src are removed.
func SyncFolder(src, dst string) (written, removed int, err error) {
	want := map[string]bool{}
	err = filepath.WalkDir(src, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, abs)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "staging" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		want[rel] = true
		body, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if old, err := os.ReadFile(target); err == nil && bytes.Equal(old, body) {
			return nil
		}
		written++
		return atomicWriteFile(target, body)
	})
	if err != nil {
		return written, removed, err
	}

	var stale, dirs []string
	err = filepath.WalkDir(dst, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(dst, abs)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == "staging" {
				return filepath.SkipDir
			}
			if rel != "." {
				dirs = append(dirs, abs)
			}
			return nil
		}
		if !want[rel] {
			stale = append(stale, abs)
		}
		return nil
	})
	if err != nil {
		return written, removed, err
	}
	for _, abs := range stale {
		if err := os.Remove(abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return written, removed, err
		}
		removed++
	}
	// Deepest first, so a folder emptied by the removals goes too.
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err == nil && len(entries) == 0 {
			_ = os.Remove(dir)
		}
	}
	return written, removed, nil
}
