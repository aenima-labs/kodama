package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Link is one entry of a page's links: frontmatter (docs/14-memorome.md §3).
type Link struct {
	FromPath          string   `json:"from"`
	ToPath            string   `json:"to"`
	Kind              string   `json:"kind"`
	Importance        int      `json:"importance"` // 0 unset, 1 low, 2 medium, 3 high
	ImportanceContext string   `json:"importance_context,omitempty"`
	StatedBy          string   `json:"stated_by,omitempty"`
	Sources           []string `json:"sources,omitempty"`
	Cues              []string `json:"cues,omitempty"`
}

// Revision is one entry of a page's revisions: frontmatter (§4).
type Revision struct {
	Path    string `json:"path"`
	Date    string `json:"date"`
	Session string `json:"session,omitempty"`
	From    string `json:"from"`
	To      string `json:"to"`
	Why     string `json:"why,omitempty"`
}

// Void is one void page (§5).
type Void struct {
	Path      string   `json:"path"`
	Title     string   `json:"title"`
	Origin    string   `json:"origin"`
	Lifecycle string   `json:"lifecycle"`
	Priority  int      `json:"priority"`
	Covers    []string `json:"covers,omitempty"`
	FilledBy  []string `json:"filled_by,omitempty"`
	Cues      []string `json:"cues,omitempty"`
}

// ParseLinks reads the links: list of a page's metadata. An entry without a
// target is skipped. A target is slash-normalised; a relative target
// ("../entities/x.md") is resolved against the page's folder.
func ParseLinks(fromPath string, meta map[string]any) []Link {
	list, _ := meta["links"].([]any)
	var out []Link
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		to := resolveLinkTarget(fromPath, stringField(m, "to"))
		if to == "" {
			continue
		}
		out = append(out, Link{
			FromPath:          fromPath,
			ToPath:            to,
			Kind:              strings.ToLower(strings.TrimSpace(stringField(m, "kind"))),
			Importance:        ImportanceRank(m["importance"]),
			ImportanceContext: stringField(m, "importance_context"),
			StatedBy:          stringField(m, "stated_by"),
			Sources:           stringList(m["sources"]),
			Cues:              stringList(m["cues"]),
		})
	}
	return out
}

// ParseRevisions reads the revisions: list of a page's metadata.
func ParseRevisions(path string, meta map[string]any) []Revision {
	list, _ := meta["revisions"].([]any)
	var out []Revision
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		r := Revision{
			Path:    path,
			Date:    dateText(m["date"]),
			Session: stringField(m, "session"),
			From:    stringField(m, "from"),
			To:      stringField(m, "to"),
			Why:     stringField(m, "why"),
		}
		if r.From == "" && r.To == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// IsVoidPath reports whether a page is a void: it lives in a voids/ folder,
// the donor's (compiled/voids/) or a listener's.
func IsVoidPath(path string) bool {
	return strings.HasPrefix(path, CompiledPrefix+"voids/") || strings.Contains(path, "/voids/")
}

// ParseVoid reads a void page's fields. A void without a lifecycle is open.
func ParseVoid(path string, meta map[string]any) Void {
	v := Void{
		Path:      path,
		Title:     stringField(meta, "title"),
		Origin:    stringField(meta, "origin"),
		Lifecycle: strings.ToLower(strings.TrimSpace(stringField(meta, "lifecycle"))),
		Priority:  ImportanceRank(meta["priority"]),
		Covers:    stringList(meta["covers"]),
		FilledBy:  stringList(meta["filled_by"]),
		Cues:      stringList(meta["cues"]),
	}
	if v.Lifecycle == "" {
		v.Lifecycle = "open"
	}
	return v
}

func resolveLinkTarget(fromPath, to string) string {
	to = strings.ReplaceAll(strings.TrimSpace(to), "\\", "/")
	if to == "" {
		return ""
	}
	if i := strings.IndexAny(to, "#?"); i >= 0 {
		to = to[:i]
	}
	if strings.HasPrefix(to, "./") || strings.HasPrefix(to, "../") {
		dir := fromPath
		if i := strings.LastIndex(dir, "/"); i >= 0 {
			dir = dir[:i]
		} else {
			dir = ""
		}
		parts := strings.Split(dir, "/")
		for _, seg := range strings.Split(to, "/") {
			switch seg {
			case ".", "":
			case "..":
				if len(parts) > 0 {
					parts = parts[:len(parts)-1]
				}
			default:
				parts = append(parts, seg)
			}
		}
		to = strings.Join(parts, "/")
	}
	return strings.TrimPrefix(to, "/")
}

func stringField(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64, bool:
		return fmt.Sprint(v)
	}
	return ""
}

func stringList(v any) []string {
	switch x := v.(type) {
	case string:
		if s := strings.TrimSpace(x); s != "" {
			return []string{s}
		}
	case []any:
		var out []string
		for _, item := range x {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

// dateText is a frontmatter date as written: "2026-03-15" for a YAML date,
// which arrives as "2026-03-15T00:00:00Z".
func dateText(v any) string {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if strings.HasSuffix(s, "T00:00:00Z") {
			s = strings.TrimSuffix(s, "T00:00:00Z")
		}
		return s
	case float64:
		return fmt.Sprint(x)
	}
	return ""
}

func jsonList(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// writeDerivedTables rebuilds the derived tables of one page from its metadata.
func writeDerivedTables(ctx context.Context, ex execer, id, presenceID, path string, meta map[string]any) error {
	for _, table := range []string{"memorome_links", "memorome_cues", "memorome_revisions", "memorome_voids"} {
		if _, err := ex.ExecContext(ctx, `DELETE FROM `+table+` WHERE page_id = ?`, id); err != nil {
			return fmt.Errorf("derived %s: %w", table, err)
		}
	}
	for i, l := range ParseLinks(path, meta) {
		if _, err := ex.ExecContext(ctx, `
			INSERT INTO memorome_links
			    (page_id, presence_id, ord, from_path, to_path, kind, importance, importance_context, stated_by, sources, cues)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, presenceID, i, path, l.ToPath, l.Kind, l.Importance, l.ImportanceContext, l.StatedBy,
			jsonList(l.Sources), jsonList(l.Cues),
		); err != nil {
			return fmt.Errorf("derived links: %w", err)
		}
		for _, cue := range l.Cues {
			if _, err := ex.ExecContext(ctx, `
				INSERT INTO memorome_cues (page_id, presence_id, from_path, to_path, cue, importance)
				VALUES (?, ?, ?, ?, ?, ?)`,
				id, presenceID, path, l.ToPath, cue, l.Importance,
			); err != nil {
				return fmt.Errorf("derived cues: %w", err)
			}
		}
	}
	for i, r := range ParseRevisions(path, meta) {
		if _, err := ex.ExecContext(ctx, `
			INSERT INTO memorome_revisions (page_id, presence_id, ord, path, date, session, from_text, to_text, why)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, presenceID, i, path, r.Date, r.Session, r.From, r.To, r.Why,
		); err != nil {
			return fmt.Errorf("derived revisions: %w", err)
		}
	}
	if IsVoidPath(path) {
		v := ParseVoid(path, meta)
		if _, err := ex.ExecContext(ctx, `
			INSERT INTO memorome_voids (page_id, presence_id, path, title, origin, lifecycle, priority, covers, filled_by, cues)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, presenceID, path, v.Title, v.Origin, v.Lifecycle, v.Priority,
			jsonList(v.Covers), jsonList(v.FilledBy), jsonList(v.Cues),
		); err != nil {
			return fmt.Errorf("derived voids: %w", err)
		}
	}
	return nil
}
