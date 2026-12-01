package memorome

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
)

// A contradiction is a void in the donor's own tree (docs/14-memorome.md §5):
// two things the donor said that cannot both be true, which only the donor can
// settle. The memorizer files one when a session disagrees with a page and the
// donor did not say they were correcting it, and the contradiction pass files
// the ones ingest missed. The interviewer raises the open ones with the donor;
// the memorizer closes one when it compiles the answer.
//
//	origin: contradiction
//	lifecycle: open
//	question: Was it two looms or three at the 1986 auction?
//	claims:
//	  - page: compiled/events/founding-1986.md
//	    said: bought two second-hand looms at an auction
//	    session: raw/transcripts/session-aina-l3-1.md
//	  - page: compiled/events/initial-loom-purchase.md
//	    said: she bought three
//	    session: raw/transcripts/session-aina-l3-6.md

// OriginContradiction marks a void as two clashing donor claims.
const OriginContradiction = "contradiction"

// ContradictionsFolder is where contradictions live: the donor's voids.
const ContradictionsFolder = data.CompiledPrefix + "voids/"

// Claim is one side of a contradiction.
type Claim struct {
	Page    string `json:"page"`
	Said    string `json:"said"`
	Session string `json:"session,omitempty"`
}

// Contradiction is an open contradiction as the interviewer sees it.
type Contradiction struct {
	Path      string
	Title     string
	Question  string
	Lifecycle string
	Claims    []Claim
}

// parseClaims reads a claims: list. An entry that is not a mapping is kept
// empty, so the guard can say which one is wrong.
func parseClaims(meta map[string]any) []Claim {
	raw, _ := meta["claims"].([]any)
	out := make([]Claim, 0, len(raw))
	for _, entry := range raw {
		m, _ := entry.(map[string]any)
		c := Claim{}
		c.Page, _ = m["page"].(string)
		c.Said, _ = m["said"].(string)
		c.Session, _ = m["session"].(string)
		c.Page, c.Said, c.Session = strings.TrimSpace(c.Page), strings.TrimSpace(c.Said), strings.TrimSpace(c.Session)
		out = append(out, c)
	}
	return out
}

// checkContradiction refuses a contradiction that the interviewer could not
// put to the donor: one outside the donor's voids/, with fewer than two
// claims, a claim with no page or words, claims that say the same thing, or a
// void closed as filled with nothing in filled_by.
func checkContradiction(relPath string, meta map[string]any) error {
	if origin, _ := meta["origin"].(string); origin != OriginContradiction {
		return nil
	}
	if !strings.HasPrefix(relPath, ContradictionsFolder) || strings.HasPrefix(relPath, data.KodamaCompiledPrefix) {
		return fmt.Errorf("origin: contradiction is filed only in %s, the donor's own voids, as %s. Do not write it at %s", ContradictionsFolder, ContradictionsFolder+"conflict-<topic>.md", relPath)
	}
	claims := parseClaims(meta)
	if len(claims) < 2 {
		return errors.New("a contradiction needs a claims: list with at least two entries, one for each thing the donor said, each with page: (the page that holds it), said: (the donor's words, short) and session: (the transcript it came from)")
	}
	var said []string
	for i, c := range claims {
		switch {
		case c.Page == "":
			return fmt.Errorf("claim %d has no page:. Give the path of the page that holds it, such as compiled/events/some-event.md", i+1)
		case !strings.HasPrefix(c.Page, data.CompiledPrefix) || strings.HasPrefix(c.Page, data.KodamaCompiledPrefix):
			return fmt.Errorf("claim %d points at %s: a contradiction is between donor pages under %s, not Kodama's memory of listeners", i+1, c.Page, data.CompiledPrefix)
		case c.Said == "":
			return fmt.Errorf("claim %d has no said:. Quote or closely paraphrase what the donor said there", i+1)
		}
		key := strings.Join(claimWords(c.Said), " ")
		if slices.Contains(said, key) {
			return fmt.Errorf("claim %d says the same as an earlier one. A contradiction is two different things the donor said; if they agree, there is nothing to ask", i+1)
		}
		said = append(said, key)
	}
	lifecycle, _ := meta["lifecycle"].(string)
	if strings.EqualFold(strings.TrimSpace(lifecycle), "filled") && len(metaStrings(meta["filled_by"])) == 0 {
		return errors.New("a contradiction closed as filled needs filled_by: the page or pages that now say what the donor settled on, with the revision recorded there")
	}
	return nil
}

// CheckClaimPages refuses a contradiction whose new claims point at no page.
// A claim the existing page already carries is left alone, so a merged or
// renamed page does not stop the void being closed.
func CheckClaimPages(ctx context.Context, pages data.MemoromePageStore, presenceID, donorRoot, content string, existing *ExistingPage) error {
	meta, _, err := splitFrontmatter(content)
	if err != nil {
		return fmt.Errorf("unparseable frontmatter: %w", err)
	}
	if origin, _ := meta["origin"].(string); origin != OriginContradiction {
		return nil
	}
	var held []string
	if existing != nil {
		for _, c := range parseClaims(existing.Metadata) {
			held = append(held, c.Page)
		}
		held = append(held, metaStrings(existing.Metadata["filled_by"])...)
	}
	targets := []string{}
	for _, c := range parseClaims(meta) {
		targets = append(targets, c.Page)
	}
	targets = append(targets, metaStrings(meta["filled_by"])...)
	var missing []string
	for _, p := range targets {
		if p == "" || slices.Contains(held, p) || slices.Contains(missing, p) {
			continue
		}
		found, err := pageExists(ctx, pages, presenceID, donorRoot, p)
		if err != nil {
			return err
		}
		if !found {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("a contradiction points at a missing page: %s. Each claim's page: and each filled_by entry is the full path of a page that exists; memorome_list shows them", strings.Join(missing, ", "))
}

// voidLister is the part of the page repo OpenContradictions reads.
type voidLister interface {
	Voids(ctx context.Context, presenceID, prefix, lifecycle string) ([]data.Void, error)
	Get(ctx context.Context, presenceID, path string) (*data.MemoromePage, error)
}

// OpenContradictions returns the donor's unsettled contradictions, open or
// scheduled, highest priority first, at most limit (0: all). A page that no
// longer has two claims is skipped: there is nothing to ask.
func OpenContradictions(ctx context.Context, pages voidLister, presenceID string, limit int) ([]Contradiction, error) {
	voids, err := pages.Voids(ctx, presenceID, ContradictionsFolder, "")
	if err != nil {
		return nil, err
	}
	var out []Contradiction
	for _, v := range voids {
		if v.Origin != OriginContradiction || (v.Lifecycle != "open" && v.Lifecycle != "scheduled") {
			continue
		}
		page, err := pages.Get(ctx, presenceID, v.Path)
		if errors.Is(err, data.ErrPageNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		meta, err := data.ParsePageMetadata(page.Metadata)
		if err != nil {
			continue
		}
		claims := parseClaims(meta)
		if len(claims) < 2 {
			continue
		}
		question, _ := meta["question"].(string)
		out = append(out, Contradiction{Path: v.Path, Title: v.Title, Question: strings.TrimSpace(question), Lifecycle: v.Lifecycle, Claims: claims})
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

// metaStrings reads a list of strings, or one string, from a field.
func metaStrings(v any) []string {
	switch t := v.(type) {
	case string:
		if s := strings.TrimSpace(t); s != "" {
			return []string{s}
		}
	case []any:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}
