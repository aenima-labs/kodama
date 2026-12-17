package store

import (
	"fmt"
	"strings"
)

// CompiledPrefix is the donor compiled-memorome tree. Existing cite paths
// (compiled/events/…, compiled/entities/…) stay here; do not nest them
// under compiled/donor/.
const CompiledPrefix = "compiled/"

// KodamaCompiledPrefix is Kodama's own compiled memory of listener
// conversations, nested under compiled/ so the indexer still sweeps it,
// but excluded from default (donor) search so listener pages are never
// cited as the donor's biography.
const KodamaCompiledPrefix = "compiled/kodama/"

// PageFilter scopes MemoromePageStore.Search to one compiled subject, and
// filters on the page facets (page_facets.go). Every filter narrows the
// subject; none widens it.
//
// Zero prefixes are treated as DonorCompiledFilter (donor pages only). The
// zero Superseded leaves superseded pages out. A non-zero During keeps only
// pages whose validity (valid_from..valid_to, an unknown end open) overlaps
// it; a page that states no validity is kept.
//
// Tags keeps pages whose metadata tags: hold every listed tag, ignoring case
// and extra white space. Folder keeps pages under one compiled folder
// (compiled/events/), matched as written. MinImportance keeps pages of at
// least that importance (1 low, 2 medium, 3 high); a page that states none is
// kept only when it is 0.
type PageFilter struct {
	IncludePrefix string
	ExcludePrefix string
	Superseded    SupersededPolicy
	During        Period
	Tags          []string
	Folder        string
	MinImportance int
}

// IsDonorSubject reports whether f searches the donor subject, whatever its
// facet filters.
func (f PageFilter) IsDonorSubject() bool {
	r, donor := ResolvePageFilter(f), DonorCompiledFilter()
	return r.IncludePrefix == donor.IncludePrefix && r.ExcludePrefix == donor.ExcludePrefix
}

// DonorCompiledFilter is default recall: the donor's life, never
// compiled/kodama/.
func DonorCompiledFilter() PageFilter {
	return PageFilter{
		IncludePrefix: CompiledPrefix,
		ExcludePrefix: KodamaCompiledPrefix,
	}
}

// KodamaCompiledFilter is all of Kodama's compiled memory of conversations,
// every listener's. Operator and eval tooling only; a live session reads
// ListenerCompiledFilter.
func KodamaCompiledFilter() PageFilter {
	return PageFilter{IncludePrefix: KodamaCompiledPrefix}
}

// KodamaListenersPrefix holds one compiled memory per listener.
const KodamaListenersPrefix = KodamaCompiledPrefix + "listeners/"

// ListenerCompiledPrefix is the folder that holds Kodama's memory of one
// listener's conversations. No listener ever reads another's folder. Ids
// with other characters than a-z, 0-9, "-" and "_" can share a folder, so
// CheckClientListenerID refuses them from a client.
func ListenerCompiledPrefix(listenerID string) string {
	var b strings.Builder
	for _, r := range listenerID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	id := b.String()
	if id == "" {
		id = "unknown"
	}
	return KodamaListenersPrefix + id + "/"
}

// ListenerCompiledFilter scopes search to one listener's compiled memory.
func ListenerCompiledFilter(listenerID string) PageFilter {
	return PageFilter{IncludePrefix: ListenerCompiledPrefix(listenerID)}
}

// ListenerOfPath returns the listener folder name of a path under
// KodamaListenersPrefix, or "".
func ListenerOfPath(path string) string {
	p := strings.ReplaceAll(path, "\\", "/")
	if !strings.HasPrefix(p, KodamaListenersPrefix) {
		return ""
	}
	rest := strings.TrimPrefix(p, KodamaListenersPrefix)
	if i := strings.Index(rest, "/"); i > 0 {
		return rest[:i]
	}
	return ""
}

// InListenerMemory reports whether path is inside listenerID's compiled memory.
func InListenerMemory(path, listenerID string) bool {
	p := strings.ReplaceAll(path, "\\", "/")
	return strings.HasPrefix(p, ListenerCompiledPrefix(listenerID))
}

// IsKodamaPath reports whether path lives in Kodama's compiled subtree.
func IsKodamaPath(path string) bool {
	p := strings.ReplaceAll(path, "\\", "/")
	return strings.HasPrefix(p, KodamaCompiledPrefix)
}

// NormalizeCompiledPath slash-normalizes a relative memorome path and
// rejects empty paths and ".." segments.
func NormalizeCompiledPath(path string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	p = strings.TrimPrefix(p, "/")
	if p == "" || strings.Contains(p, "..") {
		return "", fmt.Errorf("invalid memorome path")
	}
	return p, nil
}

// ResolvePageFilter returns filter, treating a zero value as donor-only.
func ResolvePageFilter(filter PageFilter) PageFilter {
	if filter.IncludePrefix == "" && filter.ExcludePrefix == "" {
		d := DonorCompiledFilter()
		filter.IncludePrefix, filter.ExcludePrefix = d.IncludePrefix, d.ExcludePrefix
	}
	return filter
}

// hasPrefixSQL is the condition that col starts with the bound argument, as
// strings.HasPrefix would have it: literal text, matched with case, and every
// value when the argument is "". Every prefix query over memorome paths uses
// it. LIKE would read "_" and "%" in a listener id or a folder as wildcards
// and ignore ASCII case, and so reach another listener's folder.
func hasPrefixSQL(col string) string {
	return "instr(" + col + ", ?) = 1"
}

// PathFilterSQL returns a parameterized AND clause on col (e.g. "path" or
// "w.path") and the bind args. A zero filter still applies the donor default.
// Prefixes are matched as hasPrefixSQL matches them.
func PathFilterSQL(filter PageFilter, col string) (clause string, args []any) {
	if col == "" {
		col = "path"
	}
	f := ResolvePageFilter(filter)
	if f.IncludePrefix != "" {
		clause += " AND " + hasPrefixSQL(col)
		args = append(args, f.IncludePrefix)
	}
	if f.ExcludePrefix != "" {
		clause += " AND NOT " + hasPrefixSQL(col)
		args = append(args, f.ExcludePrefix)
	}
	return clause, args
}
