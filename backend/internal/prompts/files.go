package prompts

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WriteOptions controls deploy/scaffold writes.
type WriteOptions struct {
	// SkipSchemaIfExists leaves an existing SCHEMA.md in place (auto-deploy
	// onto a memorome that already has content, e.g. the Elias fixture).
	SkipSchemaIfExists bool
}

// RelPath is the file under {root}/{slug}/ for a template name.
func RelPath(name string) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	if name == SchemaDefault {
		return "SCHEMA.md", nil
	}
	return filepath.Join("prompts", name+".md"), nil
}

func slugDir(root, slug string) string {
	return filepath.Join(root, slug)
}

func absUnderSlug(root, slug, rel string) (string, error) {
	base := filepath.Clean(slugDir(root, slug))
	abs := filepath.Clean(filepath.Join(base, filepath.FromSlash(rel)))
	sep := string(os.PathSeparator)
	if abs != base && !strings.HasPrefix(abs, base+sep) {
		return "", fmt.Errorf("path outside allowed directory")
	}
	return abs, nil
}

// Read loads the deployed markdown body for name. Missing files return
// a wrapped fs.ErrNotExist.
func Read(root, slug, name string) (string, error) {
	rel, err := RelPath(name)
	if err != nil {
		return "", err
	}
	abs, err := absUnderSlug(root, slug, rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", fmt.Errorf("read prompt %s: %w", name, err)
	}
	return strings.TrimSpace(string(b)), nil
}

// Write stores body as the presence's live markdown for name. schema_default
// is filled with donorName and written as SCHEMA.md.
func Write(root, slug, name, body, donorName string, opts WriteOptions) error {
	rel, err := RelPath(name)
	if err != nil {
		return err
	}
	abs, err := absUnderSlug(root, slug, rel)
	if err != nil {
		return err
	}
	if name == SchemaDefault {
		if opts.SkipSchemaIfExists {
			if _, err := os.Stat(abs); err == nil {
				return nil
			}
		}
		filled, ferr := FillSchemaMD(body, donorName)
		if ferr != nil {
			return ferr
		}
		body = filled
	} else {
		body = strings.TrimSpace(body)
	}
	if body == "" {
		return fmt.Errorf("write prompt %s: empty body", name)
	}
	data := []byte(body + "\n")
	// Hosted, /memoromes is GCS FUSE: every write is an object upload, and
	// kodama-api rewrites every presence's prompts at boot. Skip a file that
	// already holds this text, so a cold start does not wait on the uploads.
	if cur, err := os.ReadFile(abs); err == nil && bytes.Equal(cur, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return fmt.Errorf("write prompt %s mkdir: %w", name, err)
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		return fmt.Errorf("write prompt %s: %w", name, err)
	}
	return nil
}

// WriteFiles writes each name→body pair. Partial maps are allowed.
func WriteFiles(root, slug, donorName string, files map[string]string, opts WriteOptions) error {
	for name, body := range files {
		if err := Write(root, slug, name, body, donorName, opts); err != nil {
			return err
		}
	}
	return nil
}

// WriteFactory writes factory bodies for every template name.
func WriteFactory(root, slug, donorName string, opts WriteOptions) error {
	files := make(map[string]string, len(Names))
	for _, name := range Names {
		files[name] = Factory(name)
	}
	return WriteFiles(root, slug, donorName, files, opts)
}

// EnsureRoleFiles writes factory friend.md and interviewer.md when missing.
// It never creates or overwrites SCHEMA.md.
func EnsureRoleFiles(root, slug string) error {
	for _, name := range []string{Friend, Interviewer} {
		_, err := Read(root, slug, name)
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := Write(root, slug, name, Factory(name), "", WriteOptions{}); err != nil {
			return err
		}
	}
	return nil
}

// ReadLive returns the on-disk bodies for every template that exists.
func ReadLive(root, slug string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range Names {
		body, err := Read(root, slug, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		out[name] = body
	}
	return out, nil
}
