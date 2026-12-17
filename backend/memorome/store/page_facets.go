package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Page facets are the page fields search filters and ranks on, copied out of
// the metadata JSON into columns of memorome_pages when the row is written:
//
//	status      metadata.status ("superseded", "verified", …)
//	valid_from  first day metadata.valid_from can mean, as YYYYMMDD; 0 = unknown
//	valid_to    last day metadata.valid_to can mean, as YYYYMMDD; 0 = unknown
//	importance  metadata.importance: 0 none, 1 low, 2 medium, 3 high
//	tags        metadata.tags, normalised (see tagColumn)
//
// derived_v is the version of this derivation (and of the derived tables in
// page_derived.go) the row was written with. OpenSQLite derives again every
// row with an older version, so a change here reaches existing stores.
const derivedVersion = 3

// StatusSuperseded marks a page replaced by a newer one (docs/14-memorome.md §4).
const StatusSuperseded = "superseded"

// PageFacets are the derived fields of one page.
type PageFacets struct {
	Status     string
	ValidFrom  int    // YYYYMMDD, 0 = unknown
	ValidTo    int    // YYYYMMDD, 0 = unknown
	Importance int    // 0..3
	Tags       string // normalised tags, each between newlines (tagColumn)
}

// Period is a span of days, both ends included, as YYYYMMDD. A zero Period
// is no restriction.
type Period struct {
	From int
	To   int
}

// IsZero reports whether p restricts nothing.
func (p Period) IsZero() bool { return p.From == 0 && p.To == 0 }

// Overlaps reports whether a page valid from..to (0 = open) held at some day
// of p.
func (p Period) Overlaps(from, to int) bool {
	if p.IsZero() {
		return true
	}
	if from != 0 && p.To != 0 && from > p.To {
		return false
	}
	if to != 0 && p.From != 0 && to < p.From {
		return false
	}
	return true
}

// YearPeriod is the period of whole years first..last.
func YearPeriod(first, last int) Period {
	return Period{From: first*10000 + 101, To: last*10000 + 1231}
}

// FacetsOf derives the facets of a metadata object.
func FacetsOf(meta map[string]any) PageFacets {
	var f PageFacets
	if s, ok := meta["status"].(string); ok {
		f.Status = strings.ToLower(strings.TrimSpace(s))
	}
	f.ValidFrom = dateBound(meta["valid_from"], false)
	f.ValidTo = dateBound(meta["valid_to"], true)
	f.Importance = ImportanceRank(meta["importance"])
	f.Tags = tagColumn(metadataTags(meta["tags"]))
	return f
}

// metadataTags reads metadata.tags: a list, or one tag on its own. A number
// (a year written without quotes) is a tag as written.
func metadataTags(v any) []string {
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	var out []string
	for _, item := range list {
		switch x := item.(type) {
		case string:
			out = append(out, x)
		case float64:
			out = append(out, strconv.FormatFloat(x, 'f', -1, 64))
		}
	}
	return out
}

// normalizeTag is the form a tag is stored and matched in: lower case, with
// every run of white space as one space, so it holds no newline. "" is not a
// tag.
func normalizeTag(tag string) string {
	return strings.ToLower(strings.Join(strings.Fields(tag), " "))
}

// tagColumn is memorome_pages.tags: each tag normalised, once, between
// newlines ("\nfamily\nwork\n"), or "" for none. A page carries tag t when
// the column contains "\n"+t+"\n", one substring test in SQL and in Go.
func tagColumn(tags []string) string {
	var b strings.Builder
	for _, tag := range tags {
		t := normalizeTag(tag)
		if t == "" || strings.Contains(b.String(), "\n"+t+"\n") {
			continue
		}
		if b.Len() == 0 {
			b.WriteByte('\n')
		}
		b.WriteString(t)
		b.WriteByte('\n')
	}
	return b.String()
}

// tagNeedles is what the tags column of a page must contain to pass f.Tags.
func (f PageFilter) tagNeedles() []string {
	var out []string
	for _, tag := range f.Tags {
		if t := normalizeTag(tag); t != "" {
			out = append(out, "\n"+t+"\n")
		}
	}
	return out
}

// folderPrefix is f.Folder as a literal path prefix that ends in "/", so
// compiled/events does not take in compiled/events-old/. "" is no folder.
func (f PageFilter) folderPrefix() string {
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(f.Folder), "\\", "/"), "/")
	if p == "" {
		return ""
	}
	return p + "/"
}

// ImportanceRank maps low | medium | high to 1 | 2 | 3, anything else to 0.
func ImportanceRank(v any) int {
	s, _ := v.(string)
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	}
	return 0
}

var (
	dateDay    = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})`)
	dateMonth  = regexp.MustCompile(`^(\d{4})-(\d{2})$`)
	dateYear   = regexp.MustCompile(`^(\d{4})$`)
	dateDecade = regexp.MustCompile(`^(\d{3})0s$`)
)

// dateBound reads a frontmatter date as the first (upper=false) or last
// (upper=true) day it can mean: "2009" is 20090101 or 20091231, "2009-03"
// is 20090301 or 20090331, "1990s" is 19900101 or 19991231. A date with a
// day, with or without a time ("1986-01-01T00:00:00Z", which YAML dates
// become), is that day. A placeholder or anything else is 0, unknown.
func dateBound(v any, upper bool) int {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && x >= 1000 && x <= 2999 {
			return yearBound(int(x), upper)
		}
		return 0
	case string:
		s := strings.TrimSpace(x)
		if m := dateDay.FindStringSubmatch(s); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			if mo < 1 || mo > 12 || d < 1 || d > 31 {
				return 0
			}
			return y*10000 + mo*100 + d
		}
		if m := dateMonth.FindStringSubmatch(s); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			if mo < 1 || mo > 12 {
				return 0
			}
			if upper {
				return y*10000 + mo*100 + 31
			}
			return y*10000 + mo*100 + 1
		}
		if m := dateYear.FindStringSubmatch(s); m != nil {
			y, _ := strconv.Atoi(m[1])
			return yearBound(y, upper)
		}
		if m := dateDecade.FindStringSubmatch(s); m != nil {
			d, _ := strconv.Atoi(m[1])
			if upper {
				return yearBound(d*10+9, true)
			}
			return yearBound(d*10, false)
		}
	}
	return 0
}

func yearBound(y int, upper bool) int {
	if upper {
		return y*10000 + 1231
	}
	return y*10000 + 101
}

// SupersededPolicy says which superseded pages a search keeps.
type SupersededPolicy int

const (
	// SupersededExcluded leaves superseded pages out. It is the default.
	SupersededExcluded SupersededPolicy = iota
	// SupersededIncluded keeps them, as search did before the filter.
	SupersededIncluded
	// SupersededInPeriod keeps a superseded page only when the filter has a
	// During, the page states at least one end of its validity, and that
	// validity overlaps During: what held then, though it no longer holds.
	SupersededInPeriod
)

// keepFacets reports whether a page with these facets passes the filter.
func (f PageFilter) keepFacets(status string, from, to int) bool {
	if !f.During.Overlaps(from, to) {
		return false
	}
	if status != StatusSuperseded {
		return true
	}
	switch f.Superseded {
	case SupersededIncluded:
		return true
	case SupersededInPeriod:
		return !f.During.IsZero() && (from != 0 || to != 0)
	default:
		return false
	}
}

// pathMatcher returns the test of the path filter alone on a cached row.
func (f PageFilter) pathMatcher() func(*embedRow) bool {
	paths := ResolvePageFilter(f)
	return func(row *embedRow) bool {
		return strings.HasPrefix(row.path, paths.IncludePrefix) &&
			(paths.ExcludePrefix == "" || !strings.HasPrefix(row.path, paths.ExcludePrefix))
	}
}

// rowMatcher returns the test of the path and facet filters on a cached row.
// It keeps the pages PathFilterSQL and FacetFilterSQL keep.
func (f PageFilter) rowMatcher() func(*embedRow) bool {
	folder, tags := f.folderPrefix(), f.tagNeedles()
	paths := ResolvePageFilter(f)
	return func(row *embedRow) bool {
		if !strings.HasPrefix(row.path, paths.IncludePrefix) ||
			(paths.ExcludePrefix != "" && strings.HasPrefix(row.path, paths.ExcludePrefix)) ||
			!f.keepFacets(row.status, row.from, row.to) ||
			(f.MinImportance > 0 && row.importance < f.MinImportance) ||
			!strings.HasPrefix(row.path, folder) {
			return false
		}
		for _, tag := range tags {
			if !strings.Contains(row.tags, tag) {
				return false
			}
		}
		return true
	}
}

// FacetFilterSQL is the AND clause of the facet filters on the columns of the
// table alias (e.g. "w" or ""), with its bind args.
func FacetFilterSQL(f PageFilter, alias string) (string, []any) {
	col := func(c string) string {
		if alias == "" {
			return c
		}
		return alias + "." + c
	}
	var clause string
	var args []any
	if !f.During.IsZero() {
		if f.During.To != 0 {
			clause += " AND (" + col("valid_from") + " = 0 OR " + col("valid_from") + " <= ?)"
			args = append(args, f.During.To)
		}
		if f.During.From != 0 {
			clause += " AND (" + col("valid_to") + " = 0 OR " + col("valid_to") + " >= ?)"
			args = append(args, f.During.From)
		}
	}
	switch f.Superseded {
	case SupersededIncluded:
	case SupersededInPeriod:
		if f.During.IsZero() {
			clause += " AND " + col("status") + " != ?"
			args = append(args, StatusSuperseded)
		} else {
			clause += " AND (" + col("status") + " != ? OR " + col("valid_from") + " != 0 OR " + col("valid_to") + " != 0)"
			args = append(args, StatusSuperseded)
		}
	default:
		clause += " AND " + col("status") + " != ?"
		args = append(args, StatusSuperseded)
	}
	// instr, not LIKE: a folder and a tag are literal text, matched with case,
	// as rowMatcher matches them.
	if folder := f.folderPrefix(); folder != "" {
		clause += " AND instr(" + col("path") + ", ?) = 1"
		args = append(args, folder)
	}
	for _, tag := range f.tagNeedles() {
		clause += " AND instr(" + col("tags") + ", ?) > 0"
		args = append(args, tag)
	}
	if f.MinImportance > 0 {
		clause += " AND " + col("importance") + " >= ?"
		args = append(args, f.MinImportance)
	}
	return clause, args
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// writeDerived stores everything derived from a page's metadata: the facet
// columns and the derived tables. canon is the canonical metadata JSON.
func writeDerived(ctx context.Context, ex execer, id, presenceID, path, canon string) error {
	meta, err := ParsePageMetadata(canon)
	if err != nil {
		return err
	}
	f := FacetsOf(meta)
	if _, err := ex.ExecContext(ctx, `
		UPDATE memorome_pages
		SET status = ?, valid_from = ?, valid_to = ?, importance = ?, tags = ?, derived_v = ?
		WHERE id = ?`,
		f.Status, f.ValidFrom, f.ValidTo, f.Importance, f.Tags, derivedVersion, id,
	); err != nil {
		return fmt.Errorf("page facets: %w", err)
	}
	return writeDerivedTables(ctx, ex, id, presenceID, path, meta)
}

// DeriveStale derives again every row written with an older derivation.
func DeriveStale(db *sql.DB) error {
	ctx := context.Background()
	rows, err := db.QueryContext(ctx,
		`SELECT id, presence_id, path, metadata FROM memorome_pages WHERE derived_v < ?`, derivedVersion)
	if err != nil {
		return err
	}
	type row struct{ id, presenceID, path, meta string }
	var stale []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.presenceID, &r.path, &r.meta); err != nil {
			rows.Close()
			return err
		}
		stale = append(stale, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(stale) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range stale {
		canon, _, err := canonicalMetadata(r.meta)
		if err != nil {
			// Metadata that does not parse derives nothing; it is not
			// retried on every open.
			canon = "{}"
		}
		if err := writeDerived(ctx, tx, r.id, r.presenceID, r.path, canon); err != nil {
			return fmt.Errorf("derive %s: %w", r.path, err)
		}
	}
	return tx.Commit()
}
