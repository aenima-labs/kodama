package platform

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// copyMemorome copies a presence's memorome folder from its old slug to its
// new one on the shared volume, so kodama-api finds the pages under the new
// slug. The old folder stays as a backup; delete it by hand once the renamed
// presence is checked. It reports false when there was no folder to copy.
func copyMemorome(root, from, to string) (bool, error) {
	if root == "" {
		return false, nil
	}
	src := filepath.Join(root, from)
	dst := filepath.Join(root, to)
	if _, err := os.Stat(dst); err == nil {
		return false, fmt.Errorf("memorome folder %s already exists", to)
	}
	st, err := os.Stat(src)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, fmt.Errorf("memorome %s is not a folder", from)
	}
	if err := copyTree(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return false, fmt.Errorf("copy memorome %s to %s: %w", from, to, err)
	}
	return true, nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
