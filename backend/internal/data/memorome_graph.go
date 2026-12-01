package data

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

// Link directions, from the page asked about.
const (
	LinkOut = "out" // the page links to the neighbour
	LinkIn  = "in"  // the neighbour links to the page
)

// Neighbor is a page one link away from another.
type Neighbor struct {
	Path              string   `json:"path"`
	Title             string   `json:"title"`
	Via               string   `json:"via"` // the page it is a neighbour of
	Direction         string   `json:"direction"`
	Kind              string   `json:"kind"`
	Importance        int      `json:"importance"`      // the link's, 0 unset
	PageImportance    int      `json:"page_importance"` // the neighbour page's, 0 unset
	ImportanceContext string   `json:"importance_context,omitempty"`
	StatedBy          string   `json:"stated_by,omitempty"`
	Cues              []string `json:"cues,omitempty"`
	Status            string   `json:"status,omitempty"`
}

// Neighbors returns the pages one link away from each of paths, in both
// directions. kind, when set, keeps links of that kind only. A neighbour is
// returned only when it has a page row that passes filter (subject, status,
// validity), so a walk never leaves the subject a search could see. Results
// are grouped by Via, strongest link first.
func (r *MemoromePageRepo) Neighbors(ctx context.Context, presenceID string, paths []string, kind string, filter PageFilter) ([]Neighbor, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	pathClause, pathArgs := PathFilterSQL(filter, "p.path")
	facetClause, facetArgs := FacetFilterSQL(filter, "p")
	in := placeholders(len(paths))
	var out []Neighbor
	for _, dir := range []string{LinkOut, LinkIn} {
		// out: l.from_path is the asked page, the neighbour is l.to_path.
		viaCol, nbCol := "l.from_path", "l.to_path"
		if dir == LinkIn {
			viaCol, nbCol = "l.to_path", "l.from_path"
		}
		args := []any{presenceID}
		for _, p := range paths {
			args = append(args, p)
		}
		q := `
			SELECT ` + viaCol + `, p.path, p.title, l.kind, l.importance, p.importance,
			       l.importance_context, l.stated_by, l.cues, p.status
			FROM memorome_links l
			JOIN memorome_pages p ON p.presence_id = l.presence_id AND p.path = ` + nbCol + `
			WHERE l.presence_id = ? AND ` + viaCol + ` IN (` + in + `)`
		if kind != "" {
			q += ` AND l.kind = ?`
			args = append(args, kind)
		}
		q += pathClause + facetClause
		args = append(args, pathArgs...)
		args = append(args, facetArgs...)
		rows, err := r.d.Query(ctx, q, args...)
		if err != nil {
			return nil, fmt.Errorf("memorome neighbors: %w", err)
		}
		for rows.Next() {
			n := Neighbor{Direction: dir}
			var cues string
			if err := rows.Scan(&n.Via, &n.Path, &n.Title, &n.Kind, &n.Importance, &n.PageImportance,
				&n.ImportanceContext, &n.StatedBy, &cues, &n.Status); err != nil {
				rows.Close()
				return nil, fmt.Errorf("memorome neighbors: %w", err)
			}
			_ = json.Unmarshal([]byte(cues), &n.Cues)
			if n.Path != n.Via {
				out = append(out, n)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("memorome neighbors: %w", err)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Via != b.Via {
			return a.Via < b.Via
		}
		if a.Importance != b.Importance {
			return a.Importance > b.Importance
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Direction > b.Direction // out before in
	})
	return out, nil
}

// CueHit is a page a cue of a link points to.
type CueHit struct {
	Path       string `json:"path"` // the link's target
	FromPath   string `json:"from"` // the page that carries the link
	Cue        string `json:"cue"`
	Importance int    `json:"importance"`
}

// SearchCues returns the target pages of the link cues that query fires,
// best first, each once. A cue fires when every word of it is in query
// (cueFires), so "a waltz" does not fire on "a radio". The page carrying the
// link and the target must both pass filter: a listener's cue never seeds a
// donor search.
func (r *MemoromePageRepo) SearchCues(ctx context.Context, presenceID, query string, limit int, filter PageFilter) ([]CueHit, error) {
	match, err := r.d.ftsOrQuery(ctx, query)
	if err != nil || match == "" {
		return nil, err
	}
	words := cueWords(query)
	pathClause, pathArgs := PathFilterSQL(filter, "p.path")
	fromClause, fromArgs := PathFilterSQL(filter, "c.from_path")
	facetClause, facetArgs := FacetFilterSQL(filter, "p")
	args := []any{match, presenceID}
	args = append(args, pathArgs...)
	args = append(args, fromArgs...)
	args = append(args, facetArgs...)
	rows, err := r.d.Query(ctx, `
		SELECT c.to_path, c.from_path, c.cue, c.importance
		FROM (
		    SELECT rowid, rank FROM memorome_cues_fts WHERE memorome_cues_fts MATCH ?
		) AS fts
		JOIN memorome_cues c ON c.rowid = fts.rowid
		JOIN memorome_pages p ON p.presence_id = c.presence_id AND p.path = c.to_path
		WHERE c.presence_id = ?`+pathClause+fromClause+facetClause+`
		ORDER BY fts.rank, c.importance DESC, c.to_path`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("memorome cues: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []CueHit
	for rows.Next() {
		var h CueHit
		if err := rows.Scan(&h.Path, &h.FromPath, &h.Cue, &h.Importance); err != nil {
			return nil, fmt.Errorf("memorome cues: %w", err)
		}
		if seen[h.Path] || !cueFires(h.Cue, words) {
			continue
		}
		seen[h.Path] = true
		out = append(out, h)
		if len(out) == limit {
			break
		}
	}
	return out, rows.Err()
}

// Revisions returns a page's revisions, oldest first as written.
func (r *MemoromePageRepo) Revisions(ctx context.Context, presenceID, path string) ([]Revision, error) {
	rows, err := r.d.Query(ctx, `
		SELECT path, date, session, from_text, to_text, why
		FROM memorome_revisions WHERE presence_id = ? AND path = ? ORDER BY ord`,
		presenceID, path)
	if err != nil {
		return nil, fmt.Errorf("memorome revisions: %w", err)
	}
	defer rows.Close()
	var out []Revision
	for rows.Next() {
		var v Revision
		if err := rows.Scan(&v.Path, &v.Date, &v.Session, &v.From, &v.To, &v.Why); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Voids returns a presence's void pages under prefix (empty: every one),
// highest priority first. lifecycle, when set, keeps that state only.
func (r *MemoromePageRepo) Voids(ctx context.Context, presenceID, prefix, lifecycle string) ([]Void, error) {
	q := `SELECT path, title, origin, lifecycle, priority, covers, filled_by, cues
		FROM memorome_voids WHERE presence_id = ? AND ` + hasPrefixSQL("path")
	args := []any{presenceID, prefix}
	if lifecycle != "" {
		q += ` AND lifecycle = ?`
		args = append(args, lifecycle)
	}
	q += ` ORDER BY priority DESC, path`
	rows, err := r.d.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("memorome voids: %w", err)
	}
	defer rows.Close()
	var out []Void
	for rows.Next() {
		var v Void
		var covers, filled, cues string
		if err := rows.Scan(&v.Path, &v.Title, &v.Origin, &v.Lifecycle, &v.Priority, &covers, &filled, &cues); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(covers), &v.Covers)
		_ = json.Unmarshal([]byte(filled), &v.FilledBy)
		_ = json.Unmarshal([]byte(cues), &v.Cues)
		out = append(out, v)
	}
	return out, rows.Err()
}

// PageHead is a page's title, metadata and the leading window of its body.
type PageHead struct {
	ID       string
	Path     string
	Title    string
	Excerpt  string
	Metadata string
}

// Heads reads pages by path, with the leading excerpt of each body.
func (r *MemoromePageRepo) Heads(ctx context.Context, presenceID string, paths []string) (map[string]PageHead, error) {
	out := make(map[string]PageHead, len(paths))
	if len(paths) == 0 {
		return out, nil
	}
	args := []any{presenceID}
	for _, p := range paths {
		args = append(args, p)
	}
	rows, err := r.d.Query(ctx, `
		SELECT id, path, title, content, COALESCE(metadata,'')
		FROM memorome_pages WHERE presence_id = ? AND path IN (`+placeholders(len(paths))+`)`,
		args...)
	if err != nil {
		return nil, fmt.Errorf("memorome heads: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var h PageHead
		var body string
		if err := rows.Scan(&h.ID, &h.Path, &h.Title, &body, &h.Metadata); err != nil {
			return nil, err
		}
		h.Excerpt, _, _ = ExcerptSpan(body, "")
		out[h.Path] = h
	}
	return out, rows.Err()
}

// cueWords is the set of lower-case words of text.
func cueWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		out[w] = true
	}
	return out
}

// cueFires reports whether every word of cue is in words. A word of the
// conversation that is the cue word plus up to three letters counts
// ("radios", "waltzes"), as the stemmed index would have matched it.
func cueFires(cue string, words map[string]bool) bool {
	need := cueWords(cue)
	if len(need) == 0 {
		return false
	}
	// Words of one or two letters ("a", "of") are not what makes a cue,
	// unless the cue has nothing else.
	long := map[string]bool{}
	for w := range need {
		if len([]rune(w)) > 2 {
			long[w] = true
		}
	}
	if len(long) > 0 {
		need = long
	}
	for w := range need {
		if words[w] {
			continue
		}
		found := false
		for have := range words {
			if strings.HasPrefix(have, w) && len(have)-len(w) <= 3 && len(w) >= 3 {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// DonorVoids lists the presence's donor void pages (compiled/voids/, never
// a listener's compiled/kodama/voids/), any lifecycle, for the onboarding
// engine's voids contribution and growth nodes.
func (r *MemoromePageRepo) DonorVoids(ctx context.Context, presenceID string) ([]onboarding.VoidPage, error) {
	voids, err := r.Voids(ctx, presenceID, CompiledPrefix+"voids/", "")
	if err != nil {
		return nil, err
	}
	out := make([]onboarding.VoidPage, 0, len(voids))
	for _, v := range voids {
		out = append(out, onboarding.VoidPage{
			ID:        strings.TrimSuffix(path.Base(v.Path), ".md"),
			Path:      v.Path,
			Title:     v.Title,
			Origin:    v.Origin,
			Lifecycle: v.Lifecycle,
			Priority:  v.Priority,
			Covers:    v.Covers,
			Cues:      v.Cues,
		})
	}
	return out, nil
}
