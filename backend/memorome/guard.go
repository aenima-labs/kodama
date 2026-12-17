package memorome

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/memorome/store"
)

// The guard on the memorizer's write tools. A model's write replaces a page in
// the donor's only compiled memory, so a malformed one is refused before it is
// stored. Every error is returned to the model as the tool result, so each one
// says what to send instead.

// LinkKinds are the link kinds SCHEMA.md allows. A test holds this list to the
// factory prompt, internal/prompts/schema_default.md.
var LinkKinds = []string{
	"before", "after", "during",
	"led_to", "because_of",
	"part_of", "turning_point_for", "contrasts_with",
	"about", "mentions", "same_as",
	"recalled_with", "reminds_of",
	"supersedes", "contradicts",
}

// renamedLinkKinds are names SCHEMA.md retired, with their replacements.
var renamedLinkKinds = map[string]string{"involves": "mentions", "chapter_of": "part_of"}

// A rewrite may not shrink a body of at least shrinkGuardWords words to less
// than half of them. Shorter pages (placeholders, stubs) are rewritten freely.
const shrinkGuardWords = 40

// SCHEMA.md keeps a synthesis/current.md brief to 300-400 words and rewrites
// it every time, so one that has grown longer is measured as this long, and its
// associations may go: the schema's own template for it has empty lists.
const briefWords = 400

// The engine renders these pages from structured stores (onboarding facts, L1
// scores) and rewrites them, so the memorizer may read and link to them only.
var enginePages = []string{store.CompiledPrefix + "voice/identity.md", store.CompiledPrefix + "voice/persona-spec.md"}

// keptFields carry a page's provenance, associations and history. A rewrite
// may change them but may not drop or empty one the page has.
var keptFields = []string{"status", "sources", "links", "revisions", "origin", "lifecycle", "asked", "claims"}

var (
	slugName  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	fieldName = regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	// Top-level frontmatter keys SCHEMA.md uses. In a body they mean the
	// frontmatter ended up in the wrong place.
	frontmatterKeys = `(?:title|tags|status|importance|importance_context|asserted|valid_from|valid_to|sources|links|revisions|updated|origin|lifecycle|priority|covers|filled_by|cues|confidence|claims)`
	// A second "---" block anywhere in a body.
	fencedKeys = regexp.MustCompile(`(?m)^[ \t]*---[ \t]*\r?\n(?:[ \t]*\r?\n)*` + frontmatterKeys + `:`)
	// Fields at the top of a body with no "---" line before them.
	bareKeys    = regexp.MustCompile(`^\s*` + frontmatterKeys + `:`)
	headingLine = regexp.MustCompile(`^#{1,6}(\s|$)`)
	ruleLine    = regexp.MustCompile(`^(-{3,}|\*{3,}|_{3,})$`)
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// ExistingPage is the page a memorizer write would change.
type ExistingPage struct {
	Metadata map[string]any
	Body     string
}

// LoadExistingPage returns the page at relPath, or nil when there is none. A
// file under donorRoot that the store does not hold yet (a seeded page the
// indexer has not swept) is imported first: without that, a write would
// replace it unseen and an append would start the page afresh.
func LoadExistingPage(ctx context.Context, pages store.MemoromePageStore, presenceID, donorRoot, relPath string) (*ExistingPage, error) {
	if err := checkPagePath(relPath); err != nil {
		return nil, err
	}
	page, err := pages.Get(ctx, presenceID, relPath)
	if errors.Is(err, store.ErrPageNotFound) {
		abs := filepath.Join(donorRoot, filepath.FromSlash(relPath))
		raw, rerr := os.ReadFile(abs)
		if errors.Is(rerr, fs.ErrNotExist) {
			return nil, nil
		}
		if rerr != nil {
			return nil, fmt.Errorf("read existing page %s: %w", relPath, rerr)
		}
		if _, _, parseErr := ImportPage(string(raw)); parseErr != nil {
			return nil, fmt.Errorf("the file %s exists but cannot be read as a page, so it is left alone; write to another path: %w", relPath, parseErr)
		}
		_, _, serr := StorePage(ctx, pages, presenceID, relPath, string(raw), time.Now())
		// The indexer may have stored the same file meanwhile; its row serves.
		if page, err = pages.Get(ctx, presenceID, relPath); err != nil && serr != nil {
			err = serr
		}
	}
	if err != nil {
		return nil, fmt.Errorf("load existing page %s: %w", relPath, err)
	}
	meta, err := store.ParsePageMetadata(page.Metadata)
	if err != nil {
		return nil, err
	}
	body := page.Content
	// A row indexed before metadata had its own column holds the whole file.
	if len(meta) == 0 {
		if m, b, parseErr := ImportPage(body); parseErr == nil {
			meta, body = m, b
		}
	}
	return &ExistingPage{Metadata: meta, Body: body}, nil
}

// CheckWrite refuses a memorome_write that would damage the compiled memory.
// content is the whole page; existing is nil for a new page.
func CheckWrite(relPath, content string, existing *ExistingPage) error {
	if err := checkPagePath(relPath); err != nil {
		return err
	}
	if existing == nil {
		if err := checkSlugs(relPath); err != nil {
			return err
		}
	}
	meta, body, hasBlock, err := parseWrite(content)
	if err != nil {
		return err
	}
	if !hasText(body) {
		return fmt.Errorf("empty body: %s has no text. Send the whole page: the frontmatter between --- lines, then the page's text under it (headings alone are not text)", relPath)
	}
	if fencedKeys.MatchString(body) {
		return errors.New("doubled frontmatter: the body holds a second --- block of page fields. Send exactly one frontmatter block, at the very start, and merge the fields into it")
	}
	if bareKeys.MatchString(body) {
		return errors.New("frontmatter outside the --- lines: the page's fields must sit in one block that starts with a line --- on the first byte and ends with a line ---")
	}
	if err := checkLinkKinds(meta); err != nil {
		return err
	}
	if err := checkListenerMissOrigin(relPath, meta); err != nil {
		return err
	}
	if err := checkContradiction(relPath, meta); err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	return checkRewrite(relPath, meta, body, hasBlock, existing)
}

// CheckAppend refuses a memorome_append that would damage the compiled memory.
// An append to a missing page creates it, so it is checked as a write.
func CheckAppend(relPath, addition string, existing *ExistingPage) error {
	if existing == nil {
		return CheckWrite(relPath, addition, nil)
	}
	if err := checkPagePath(relPath); err != nil {
		return err
	}
	if strings.TrimSpace(addition) == "" {
		return errors.New("empty body: there is nothing to append. Send the text to add")
	}
	start := strings.TrimLeft(addition, "\ufeff \t\r\n")
	meta, _, err := splitFrontmatter(start)
	opensBlock := strings.HasPrefix(start, "---") && err == nil && len(meta) > 0
	// A rule, a line of prose with a colon and another rule parse as YAML too.
	for key := range meta {
		opensBlock = opensBlock && fieldName.MatchString(key)
	}
	if opensBlock || fencedKeys.MatchString(addition) || bareKeys.MatchString(addition) {
		return fmt.Errorf("doubled frontmatter: %s already has its fields, and memorome_append adds body text only. Send the text alone, or change fields by reading the page and sending all of it with memorome_write", relPath)
	}
	return nil
}

// plainPagePath reports whether p is a clean relative path under compiled/.
func plainPagePath(p string) bool {
	clean := path.Clean(strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "/"))
	return p == clean && !strings.Contains(p, "..") && strings.HasPrefix(clean, store.CompiledPrefix)
}

// checkPagePath accepts a plain path to a page the memorizer owns.
func checkPagePath(relPath string) error {
	if !plainPagePath(relPath) {
		return fmt.Errorf("invalid path %q: use a plain relative path under %s, such as compiled/entities/some-name.md", relPath, store.CompiledPrefix)
	}
	for _, own := range enginePages {
		if strings.EqualFold(relPath, own) {
			return fmt.Errorf("%s may not be written: the engine renders it from what the person entered. Put what this session says about them in a page under compiled/entities/ or in compiled/synthesis/", relPath)
		}
	}
	switch base := path.Base(relPath); {
	case strings.EqualFold(base, "index.md"):
		return fmt.Errorf("%s may not be written: the engine rebuilds the index after this pass. Write the pages themselves", relPath)
	case strings.EqualFold(base, "log.md"):
		return fmt.Errorf("%s may not be written: the change log is append-only. Writes are logged for you; to add a note, call log_append with the path of the page you changed", relPath)
	}
	return nil
}

// checkSlugs applies to new pages only, so a page that already has another
// kind of name can still be updated.
func checkSlugs(relPath string) error {
	rest := strings.TrimPrefix(relPath, store.CompiledPrefix)
	// A listener's folder is named after the listener id, which is not a slug.
	if id := store.ListenerOfPath(relPath); id != "" {
		rest = strings.TrimPrefix(relPath, store.KodamaListenersPrefix+id+"/")
	}
	parts := strings.Split(rest, "/")
	name, isPage := strings.CutSuffix(parts[len(parts)-1], ".md")
	ok := isPage && slugName.MatchString(name)
	for _, dir := range parts[:len(parts)-1] {
		ok = ok && slugName.MatchString(dir)
	}
	if ok {
		return nil
	}
	for i := range parts[:len(parts)-1] {
		parts[i] = slugify(parts[i])
	}
	parts[len(parts)-1] = slugify(name) + ".md"
	suggestion := strings.TrimSuffix(relPath, rest) + strings.Join(parts, "/")
	return fmt.Errorf("%q is not a slug: folder and file names are lower-case a-z and 0-9 joined by single hyphens, and a page ends in .md. Use %q, after checking with memorome_list that the page does not exist already", relPath, suggestion)
}

var asciiFold = strings.NewReplacer("ä", "a", "å", "a", "á", "a", "à", "a", "ö", "o", "ø", "o", "ó", "o", "é", "e", "è", "e", "ü", "u", "í", "i", "æ", "ae")

func slugify(s string) string {
	words := strings.FieldsFunc(asciiFold.Replace(strings.ToLower(s)), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	if len(words) == 0 {
		return "page"
	}
	return strings.Join(words, "-")
}

// parseWrite splits a write payload, refusing frontmatter that would not be
// stored as frontmatter.
func parseWrite(content string) (meta map[string]any, body string, hasBlock bool, err error) {
	const form = "Send one block that starts with a line --- on the first byte and ends with a line ---, each field once, with values that contain a colon in quotes"
	text := strings.TrimPrefix(content, "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, "", false, errors.New("empty body: content is empty. Send the whole page: frontmatter, then text")
	}
	opens := strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n")
	if !opens && strings.HasPrefix(strings.TrimSpace(text), "---") {
		return nil, "", false, fmt.Errorf("unparseable frontmatter: it is not at the start of the content. %s", form)
	}
	meta, body, err = splitFrontmatter(content)
	if err != nil {
		return nil, "", false, fmt.Errorf("unparseable frontmatter: %w. %s", err, form)
	}
	if opens && len(meta) == 0 {
		return nil, "", false, fmt.Errorf("unparseable frontmatter: the block holds no fields. %s", form)
	}
	if t, ok := meta["title"]; ok && t != nil {
		if _, isString := t.(string); !isString {
			return nil, "", false, fmt.Errorf("unparseable frontmatter: title must be text; put it in quotes. %s", form)
		}
	}
	return meta, body, opens, nil
}

// hasText reports whether a body says anything beyond headings, rules and
// comments.
func hasText(body string) bool {
	for _, line := range strings.Split(htmlComment.ReplaceAllString(body, ""), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !headingLine.MatchString(line) && !ruleLine.MatchString(line) {
			return true
		}
	}
	return false
}

func checkLinkKinds(meta map[string]any) error {
	raw, ok := meta["links"]
	if !ok || raw == nil {
		return nil
	}
	links, ok := raw.([]any)
	if !ok {
		return errors.New("unparseable frontmatter: links must be a list, each entry with to: and kind:, or links: []")
	}
	allowed := strings.Join(LinkKinds, ", ")
	var bad []string
	for i, entry := range links {
		link, ok := entry.(map[string]any)
		if !ok {
			return fmt.Errorf("unparseable frontmatter: link %d must have to: and kind: fields", i+1)
		}
		kind, _ := link["kind"].(string)
		switch {
		case slices.Contains(LinkKinds, kind):
			continue
		case kind == "":
			bad = append(bad, fmt.Sprintf("link %d has no kind", i+1))
		case renamedLinkKinds[kind] != "":
			bad = append(bad, fmt.Sprintf("%q is now %q", kind, renamedLinkKinds[kind]))
		default:
			bad = append(bad, fmt.Sprintf("%q is not a link kind", kind))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("unknown link kind: %s. Use only these, as SCHEMA.md lists them: %s", strings.Join(bad, "; "), allowed)
	}
	return nil
}

func checkRewrite(relPath string, meta map[string]any, body string, hasBlock bool, existing *ExistingPage) error {
	const advice = "Read the page with memorome_read and send all of it with your changes, or add new text with memorome_append"
	if !hasBlock && hasFields(existing.Metadata) {
		return fmt.Errorf("this rewrite would drop the frontmatter of %s. %s", relPath, advice)
	}
	was, now := len(strings.Fields(existing.Body)), len(strings.Fields(body))
	kept := keptFields
	if isBrief(relPath) {
		kept, was = []string{"status"}, min(was, briefWords)
	}
	var lost []string
	for _, key := range kept {
		if !emptyValue(existing.Metadata[key]) && emptyValue(meta[key]) {
			lost = append(lost, key)
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("this rewrite would drop frontmatter fields %s has: %s. %s", relPath, strings.Join(lost, ", "), advice)
	}
	if was >= shrinkGuardWords && now*2 < was {
		return fmt.Errorf("this rewrite would shrink %s to %d words and lose what it says. Keep what the page already holds, in at least %d words. %s", relPath, now, (was+1)/2, advice)
	}
	return checkRevisions(relPath, meta, body, existing)
}

func isBrief(relPath string) bool {
	return relPath == DonorCurrentMD || relPath == KodamaCurrentMD ||
		(store.ListenerOfPath(relPath) != "" && strings.HasSuffix(relPath, "/synthesis/current.md"))
}

// hasFields reports whether a page has frontmatter beyond the title that
// storing a page adds by itself.
func hasFields(meta map[string]any) bool {
	for key, v := range meta {
		if key != "title" && !emptyValue(v) {
			return true
		}
	}
	return false
}

func emptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}
