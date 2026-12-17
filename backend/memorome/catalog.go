package memorome

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/memorome/store"
	"gopkg.in/yaml.v3"
)

// RefreshCatalog rewrites the subject index.md so every compiled page
// (except log.md and the index itself) appears as a relative markdown
// link. Existing one-line summaries are preserved. LLM index edits are
// a hint; this pass is the source of truth for catalog completeness.
func RefreshCatalog(memoromeRoot string, subject Subject, displayName string) error {
	indexRel := DonorIndexMD
	prefix := store.CompiledPrefix
	if subject == SubjectKodama {
		indexRel = KodamaIndexMD
		prefix = store.KodamaCompiledPrefix
	}
	return refreshCatalog(memoromeRoot, subject, prefix, indexRel, displayName)
}

// RefreshListenerCatalog rewrites one listener's index.md under
// compiled/kodama/listeners/<id>/.
func RefreshListenerCatalog(memoromeRoot, listenerID, displayName string) error {
	return refreshCatalog(memoromeRoot, SubjectKodama, store.ListenerCompiledPrefix(listenerID), KodamaIndexFor(listenerID), displayName)
}

func refreshCatalog(memoromeRoot string, subject Subject, prefix, indexRel, displayName string) error {

	compiledAbs := filepath.Join(memoromeRoot, filepath.FromSlash(strings.TrimSuffix(prefix, "/")))
	if _, err := os.Stat(compiledAbs); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	indexAbs := filepath.Join(memoromeRoot, filepath.FromSlash(indexRel))
	old, _ := os.ReadFile(indexAbs)
	summaries := parseIndexSummaries(string(old), prefix)

	pages, err := collectCatalogPages(memoromeRoot, subject, prefix, indexRel)
	if err != nil {
		return err
	}

	name := strings.TrimSpace(displayName)
	if name == "" {
		name = displayNameFromIndex(string(old), subject)
	}

	body := renderIndex(subject, name, pages, summaries)
	return atomicWriteFile(indexAbs, []byte(body))
}

type catalogPage struct {
	Path    string // presence-root, slash-separated
	Section string // first folder under the subject prefix; "" for root files
	Slug    string
	Title   string
	Summary string
	Href    string // relative to the index file
}

var mdLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

func collectCatalogPages(memoromeRoot string, subject Subject, prefix, indexRel string) ([]catalogPage, error) {
	walkRoot := filepath.Join(memoromeRoot, filepath.FromSlash(strings.TrimSuffix(prefix, "/")))

	var pages []catalogPage
	err := filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(memoromeRoot, path)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if subject == SubjectDonor && relSlash == strings.TrimSuffix(store.KodamaCompiledPrefix, "/") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(relSlash, ".md") {
			return nil
		}
		base := filepath.Base(relSlash)
		if base == "index.md" || base == "log.md" {
			return nil
		}
		if relSlash == indexRel {
			return nil
		}

		title, summary := pageTitleSummary(path, relSlash)
		href := strings.TrimPrefix(relSlash, prefix)
		section := ""
		if i := strings.Index(href, "/"); i >= 0 {
			section = href[:i]
		}
		pages = append(pages, catalogPage{
			Path:    relSlash,
			Section: section,
			Slug:    strings.TrimSuffix(base, ".md"),
			Title:   title,
			Summary: summary,
			Href:    href,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(pages, func(i, j int) bool {
		if pages[i].Section != pages[j].Section {
			return sectionRank(pages[i].Section) < sectionRank(pages[j].Section)
		}
		return pages[i].Href < pages[j].Href
	})
	return pages, nil
}

func pageTitleSummary(absPath, relSlash string) (title, summary string) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return fallbackTitle(relSlash), ""
	}
	fm, _, err := splitFrontmatter(string(raw))
	if err != nil {
		return fallbackTitle(relSlash), ""
	}
	title = strings.TrimSpace(stringField(fm, "title"))
	if title == "" {
		title = fallbackTitle(relSlash)
	}
	return title, title
}

func fallbackTitle(relSlash string) string {
	base := filepath.Base(relSlash)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func splitFrontmatter(content string) (map[string]any, string, error) {
	s := strings.TrimPrefix(content, "\ufeff")
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return nil, content, nil
	}
	rest := s
	if strings.HasPrefix(s, "---\r\n") {
		rest = s[len("---\r\n"):]
	} else {
		rest = s[len("---\n"):]
	}
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return nil, "", fmt.Errorf("front matter is not closed")
	}
	yamlBytes := rest[:idx]
	body := rest[idx+len("\n---"):]
	body = strings.TrimPrefix(body, "\r")
	body = strings.TrimPrefix(body, "\n")
	var m map[string]any
	if err := yaml.Unmarshal([]byte(yamlBytes), &m); err != nil {
		return nil, "", fmt.Errorf("front matter: %w", err)
	}
	return m, body, nil
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func parseIndexSummaries(indexContent, prefix string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(indexContent, "\n") {
		loc := mdLinkRe.FindStringSubmatchIndex(line)
		if loc == nil {
			continue
		}
		href := line[loc[4]:loc[5]]
		if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
			continue
		}
		href = strings.TrimSuffix(href, "/")
		if href == "" || href == "kodama" || href == "kodama/index.md" {
			continue
		}
		path := href
		if !strings.HasPrefix(path, "compiled/") && !strings.HasPrefix(path, "raw/") {
			path = prefix + strings.TrimPrefix(href, "./")
		}
		after := strings.TrimSpace(line[loc[1]:])
		after = strings.TrimLeft(after, "|")
		after = strings.TrimSpace(after)
		for _, p := range []string{"—", "–", "-"} {
			after = strings.TrimPrefix(after, p)
			after = strings.TrimSpace(after)
		}
		after = strings.TrimSuffix(after, "|")
		after = strings.TrimSpace(after)
		if after != "" {
			out[path] = after
		}
	}
	return out
}

func displayNameFromIndex(indexContent string, subject Subject) string {
	for _, line := range strings.Split(indexContent, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			h := strings.TrimPrefix(line, "# ")
			h = strings.TrimSuffix(h, " — Memorome Index")
			h = strings.TrimSuffix(h, " — compiled memory of conversations")
			if i := strings.Index(h, " about "); i >= 0 && subject == SubjectKodama {
				return strings.TrimSpace(h[i+len(" about "):])
			}
			if h != "" && h != "Kodama" {
				return h
			}
		}
	}
	if subject == SubjectKodama {
		return "this person"
	}
	return "Memorome"
}

var sectionOrder = []string{
	"synthesis", "entities", "events", "themes", "voids", "voice", "implications", "listeners",
}

func sectionRank(section string) string {
	for i, s := range sectionOrder {
		if s == section {
			return fmt.Sprintf("%02d-%s", i, s)
		}
	}
	if section == "" {
		return fmt.Sprintf("%02d-%s", len(sectionOrder)+1, "other")
	}
	return fmt.Sprintf("%02d-%s", len(sectionOrder), section)
}

func sectionHeading(section string) string {
	if section == "" {
		return "Other"
	}
	if section == "kodama" {
		return "Kodama compiled"
	}
	return strings.ToUpper(section[:1]) + section[1:]
}

func renderIndex(subject Subject, displayName string, pages []catalogPage, summaries map[string]string) string {
	today := time.Now().UTC().Format("2006-01-02")
	var b strings.Builder
	if subject == SubjectKodama {
		b.WriteString("---\n")
		b.WriteString("title: Kodama compiled index\n")
		b.WriteString("tags: [index, kodama]\n")
		b.WriteString("updated: " + today + "\n")
		b.WriteString("---\n\n")
		b.WriteString("# Kodama — compiled memory of conversations about " + displayName + "\n\n")
		b.WriteString("*One corpus for all listeners. Auto-updated after each session.*\n\n")
	} else {
		b.WriteString("---\n")
		b.WriteString("title: Index\n")
		b.WriteString("tags: [index]\n")
		b.WriteString("updated: " + today + "\n")
		b.WriteString("---\n\n")
		b.WriteString("# " + displayName + " — Memorome Index\n\n")
		b.WriteString("*Auto-updated after each session.*\n\n")
	}

	current := "\x00"
	for _, p := range pages {
		if p.Section != current {
			if current != "\x00" {
				b.WriteString("\n")
			}
			current = p.Section
			b.WriteString("## " + sectionHeading(p.Section) + "\n\n")
		}
		summary := summaries[p.Path]
		if summary == "" {
			summary = p.Summary
		}
		label := p.Title
		if label == "" || strings.ContainsAny(label, "[]") {
			label = p.Slug
		}
		label = strings.NewReplacer("—", "-", "–", "-").Replace(label)
		b.WriteString("[" + label + "](" + p.Href + ")")
		if summary != "" && !strings.EqualFold(summary, label) {
			summary = strings.NewReplacer("—", "-", "–", "-").Replace(summary)
			b.WriteString(" - " + summary)
		}
		b.WriteString("\n")
	}
	if len(pages) == 0 {
		b.WriteString("No other pages yet.\n")
	}

	if subject == SubjectDonor {
		b.WriteString("\n## Kodama compiled\n\n")
		b.WriteString("Kodama's memory of listener conversations lives under [kodama/](kodama/index.md). It is a separate subject - never cite those pages as " + displayName + "'s life.\n")
	}
	return b.String()
}

func atomicWriteFile(path string, fileData []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, fileData, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
