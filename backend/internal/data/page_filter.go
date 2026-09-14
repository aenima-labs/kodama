package data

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

// PageFilter scopes MemoromePageStore.Search to one compiled subject.
// A zero value is treated as DonorCompiledFilter (donor pages only).
type PageFilter struct {
	IncludePrefix string
	ExcludePrefix string
}

// DonorCompiledFilter is default recall: the donor's life, never
// compiled/kodama/.
func DonorCompiledFilter() PageFilter {
	return PageFilter{
		IncludePrefix: CompiledPrefix,
		ExcludePrefix: KodamaCompiledPrefix,
	}
}

// KodamaCompiledFilter is Kodama's compiled memory of conversations
// (one corpus for all listeners; no per-listener profile).
func KodamaCompiledFilter() PageFilter {
	return PageFilter{IncludePrefix: KodamaCompiledPrefix}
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
		return DonorCompiledFilter()
	}
	return filter
}

// PathFilterSQL returns a parameterized AND clause on col (e.g. "path" or
// "w.path") and the bind args. A zero filter still applies the donor default.
func PathFilterSQL(filter PageFilter, col string) (clause string, args []any) {
	if col == "" {
		col = "path"
	}
	f := ResolvePageFilter(filter)
	if f.IncludePrefix != "" {
		clause += " AND " + col + " LIKE ?"
		args = append(args, f.IncludePrefix+"%")
	}
	if f.ExcludePrefix != "" {
		clause += " AND " + col + " NOT LIKE ?"
		args = append(args, f.ExcludePrefix+"%")
	}
	return clause, args
}
