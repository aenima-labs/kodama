package scaffold

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// TemplateVoids writes one void page per onboarding/voids.yaml entry into
// {memoromeRoot}/{slug}/compiled/voids/<id>.md, origin: template,
// lifecycle: open (docs/14-memorome.md §5), and returns the paths it wrote.
//
// It never overwrites and never brings a page back:
//   - a page that exists is left as it is, whatever its content (the
//     memorizer or a fixture may have written it, as a deferral or a
//     declined void, or changed its lifecycle);
//   - a page the presence's compiled/log.md names was there once and the
//     memorizer has since moved or removed it, so it is not written again;
//   - each page is created with O_EXCL, so a concurrent writer wins.
//
// Each page written is logged in compiled/log.md, which is also what makes
// a second call a no-op, and the donor index is refreshed so the catalog
// lists the new pages. The indexer derives memorome_voids rows from the
// files like any other page write.
func TemplateVoids(memoromeRoot, slug, displayName string, voids []onboarding.VoidTemplate, now time.Time) ([]string, error) {
	if len(voids) == 0 {
		return nil, nil
	}
	slugDir := filepath.Join(memoromeRoot, slug)
	voidsDir := filepath.Join(slugDir, "compiled", "voids")
	if err := os.MkdirAll(voidsDir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(slugDir, filepath.FromSlash(memorome.DonorLogMD))
	logged, err := os.ReadFile(logPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	date := now.UTC().Format("2006-01-02")

	var written []string
	var logLines strings.Builder
	for _, v := range voids {
		rel := "compiled/voids/" + v.ID + ".md"
		if strings.Contains(string(logged), rel) {
			continue
		}
		page, err := templateVoidPage(v, displayName, now)
		if err != nil {
			return written, fmt.Errorf("scaffold void %q: %w", v.ID, err)
		}
		f, err := os.OpenFile(filepath.Join(voidsDir, v.ID+".md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return written, err
		}
		_, writeErr := f.Write(page)
		closeErr := f.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return written, err
		}
		written = append(written, rel)
		fmt.Fprintf(&logLines, "## [%s] create | %s | Template void: %s\n", date, rel, v.Title)
	}
	if len(written) == 0 {
		return nil, nil
	}
	if err := appendLog(logPath, logged, logLines.String()); err != nil {
		return written, err
	}
	if err := memorome.RefreshCatalog(slugDir, memorome.SubjectDonor, displayName); err != nil {
		return written, fmt.Errorf("scaffold voids: refresh index: %w", err)
	}
	return written, nil
}

// templateVoidFront is the frontmatter of a template void page, in the
// field order of the fixture voids under data/memorome-starter.
type templateVoidFront struct {
	Covers    []string `yaml:"covers"`
	Cues      []string `yaml:"cues"`
	FilledBy  []string `yaml:"filled_by"`
	Lifecycle string   `yaml:"lifecycle"`
	Origin    string   `yaml:"origin"`
	Priority  string   `yaml:"priority"`
	Sources   []string `yaml:"sources"`
	Status    string   `yaml:"status"`
	Tags      []string `yaml:"tags"`
	Title     string   `yaml:"title"`
	Updated   string   `yaml:"updated"`
}

func templateVoidPage(v onboarding.VoidTemplate, displayName string, now time.Time) ([]byte, error) {
	front, err := yaml.Marshal(templateVoidFront{
		Covers:    v.Covers,
		Cues:      []string{},
		FilledBy:  []string{},
		Lifecycle: onboarding.VoidOpen,
		Origin:    "template",
		Priority:  v.Priority,
		Sources:   []string{},
		Status:    "unverified",
		Tags:      []string{"void", "template"},
		Title:     v.Title,
		Updated:   now.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = "this person"
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(front)
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", v.Title)
	fmt.Fprintf(&b, "Nothing about this has been recorded yet. It is a part of %s's life the memorome is expected to cover: a gap, not a claim about it.\n\n", name)
	fmt.Fprintf(&b, "A way in: %q\n", v.Elicitation)
	return []byte(b.String()), nil
}

// appendLog adds lines to log.md, creating the file when it is missing.
func appendLog(logPath string, existing []byte, lines string) error {
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	prefix := ""
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		prefix = "\n"
	}
	_, writeErr := f.WriteString(prefix + lines)
	return errors.Join(writeErr, f.Close())
}
