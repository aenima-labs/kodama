// Package tools is how a model reads the memorome: memorome_search,
// memorome_read and memorome_list over one presence's pages, limited to what
// a Scope may see. A donor session never sees compiled/kodama/; a listener
// session sees only its own listener's folder there.
package tools

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/memorome"
	"github.com/aenimalabs/kodama/memorome/chunk"
	"github.com/aenimalabs/kodama/memorome/store"
)

// QueryEmbedder embeds a search query and names its model.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Model() string
}

// Scope is what one session's tools may see of a presence's memorome.
type Scope struct {
	PresenceID string
	ListenerID string
	// Role is "donor" or "listener". Donor search and read never see
	// compiled/kodama/. Empty for tests.
	Role string
	// SearchSubject is the default memorome_search subject when the call
	// omits one: "kodama" searches the listener's own folder.
	SearchSubject string
	// SessionOnlyMemory keeps a listener session out of compiled/kodama/
	// altogether (a presence that remembers nothing between sessions).
	SessionOnlyMemory bool
	// Embedder embeds search queries; nil searches by keywords only.
	Embedder QueryEmbedder
	Pages    store.MemoromePageStore
}

type SearchInput struct {
	Query string `json:"query"`
	K     int    `json:"k,omitempty"`
	// Subject is "donor" (default) or "kodama". Donor-role sessions ignore
	// "kodama" so listener compiled never leaks into an interview.
	Subject string `json:"subject,omitempty"`
	// Tags keeps pages that carry every one of these tags.
	Tags []string `json:"tags,omitempty"`
	// Folder keeps pages under one compiled folder of the subject searched.
	Folder string `json:"folder,omitempty"`
	// MinImportance keeps pages of at least this importance: 1 low, 2 medium,
	// 3 high. 0 is no filter.
	MinImportance int `json:"min_importance,omitempty"`
}

type SearchOutput struct {
	Results []SearchResult `json:"results"`
}

type SearchResult struct {
	Path         string         `json:"path"`
	Excerpt      string         `json:"excerpt"`
	ExcerptStart int            `json:"excerpt_start"`
	ExcerptEnd   int            `json:"excerpt_end"`
	Score        float64        `json:"score"`
	Metadata     map[string]any `json:"metadata"`
	// ChunkStart and ChunkEnd are the byte span of the page's chunk that
	// matched the query best by meaning; absent when only keywords found it.
	ChunkStart *int `json:"chunk_start,omitempty"`
	ChunkEnd   *int `json:"chunk_end,omitempty"`
}

// Search is memorome_search: the pages of the scope's subject that match
// the query, best first, by the store's hybrid search.
func Search(ctx context.Context, sc Scope, input SearchInput) (SearchOutput, error) {
	if input.K == 0 {
		input.K = 5
	}
	folder, err := searchFolder(sc, input.Folder)
	if err != nil {
		return SearchOutput{}, fmt.Errorf("memorome_search: %w", err)
	}
	if input.MinImportance < 0 || input.MinImportance > 3 {
		return SearchOutput{}, fmt.Errorf("memorome_search: min_importance must be 1 (low), 2 (medium) or 3 (high)")
	}

	var queryVec []float32
	var embedModel string
	if sc.Embedder != nil && input.Query != "" {
		v, err := sc.Embedder.EmbedQuery(ctx, chunk.FitTail(input.Query))
		if err != nil {
			slog.Warn("memorome_search: embedding failed, using BM25 only", "err", err)
		} else {
			queryVec = v
			embedModel = sc.Embedder.Model()
		}
	}

	filter := memorome.SearchFilter(sc.Role, input.Subject, sc.SearchSubject, sc.ListenerID)
	if sc.SessionOnlyMemory && !filter.IsDonorSubject() {
		return SearchOutput{Results: []SearchResult{}}, nil
	}
	filter.Tags, filter.Folder, filter.MinImportance = input.Tags, folder, input.MinImportance
	hits, err := sc.Pages.Search(ctx, sc.PresenceID, input.Query, queryVec, embedModel, input.K, filter)
	if err != nil {
		return SearchOutput{}, fmt.Errorf("memorome_search: %w", err)
	}

	out := SearchOutput{Results: make([]SearchResult, 0, len(hits))}
	for _, h := range hits {
		meta, err := store.ParsePageMetadata(h.Metadata)
		if err != nil {
			return SearchOutput{}, fmt.Errorf("memorome_search: %s: %w", h.Path, err)
		}
		r := SearchResult{
			Path:         h.Path,
			Excerpt:      h.Excerpt,
			ExcerptStart: h.ExcerptStart,
			ExcerptEnd:   h.ExcerptEnd,
			Score:        h.Score,
			Metadata:     meta,
		}
		if h.Chunk != nil {
			start, end := h.Chunk.Start, h.Chunk.End
			r.ChunkStart, r.ChunkEnd = &start, &end
		}
		out.Results = append(out.Results, r)
	}
	slog.Debug("memorome_search", "query", input.Query, "results", len(out.Results))
	return out, nil
}

// searchFolder checks the folder a search is narrowed to: a folder under
// compiled/ that the session may read. "" is no folder. The subject filter
// still applies, so a folder never adds pages to a search.
func searchFolder(sc Scope, folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", nil
	}
	p, err := store.NormalizeCompiledPath(folder)
	if err != nil {
		return "", err
	}
	p = strings.TrimRight(p, "/") + "/"
	if !strings.HasPrefix(p, store.CompiledPrefix) {
		return "", fmt.Errorf("folder must be a compiled folder, such as compiled/events/")
	}
	if err := denyKodamaAccess(sc, p); err != nil {
		return "", err
	}
	return p, nil
}

type ReadInput struct {
	Path string `json:"path"`
}

type ReadOutput struct {
	Path     string         `json:"path"`
	Content  string         `json:"content"`
	Metadata map[string]any `json:"metadata"`
}

// Read is memorome_read: one page the scope may read, by path.
func Read(ctx context.Context, sc Scope, input ReadInput) (ReadOutput, error) {
	if err := denyKodamaAccess(sc, input.Path); err != nil {
		return ReadOutput{}, err
	}
	page, err := sc.Pages.Get(ctx, sc.PresenceID, input.Path)
	if err != nil {
		return ReadOutput{}, fmt.Errorf("memorome_read: %w", err)
	}
	meta, err := store.ParsePageMetadata(page.Metadata)
	if err != nil {
		return ReadOutput{}, fmt.Errorf("memorome_read: %w", err)
	}
	return ReadOutput{
		Path:     page.Path,
		Content:  page.Content,
		Metadata: meta,
	}, nil
}

type ListInput struct {
	Folder string `json:"folder"`
}

type ListOutput struct {
	Paths []string `json:"paths"`
}

// List is memorome_list: the page paths under a folder that the scope may
// read.
func List(ctx context.Context, sc Scope, input ListInput) (ListOutput, error) {
	if err := denyKodamaAccess(sc, input.Folder); err != nil {
		return ListOutput{}, err
	}
	paths, err := sc.Pages.List(ctx, sc.PresenceID, input.Folder)
	if err != nil {
		return ListOutput{}, fmt.Errorf("memorome_list: %w", err)
	}
	filtered := paths[:0]
	for _, p := range paths {
		if denyKodamaAccess(sc, p) == nil {
			filtered = append(filtered, p)
		}
	}
	return ListOutput{Paths: filtered}, nil
}

// CheckRead returns an error when the scope may not read path (a page or a
// folder): see denyKodamaAccess.
func CheckRead(sc Scope, path string) error { return denyKodamaAccess(sc, path) }

// denyKodamaAccess keeps donor sessions out of compiled/kodama/ (KDL-08) and
// keeps every other session inside its own listener's folder there. A folder
// that contains the listener's folder (compiled/, compiled/kodama/) is
// allowed; List filters what comes back.
func denyKodamaAccess(sc Scope, path string) error {
	p := strings.TrimSuffix(strings.ReplaceAll(path, "\\", "/"), "/") + "/"
	if !store.IsKodamaPath(p) {
		return nil
	}
	if sc.Role == "donor" {
		return fmt.Errorf("donor sessions cannot access compiled/kodama/")
	}
	if sc.SessionOnlyMemory {
		return fmt.Errorf("this presence keeps no listener memory between sessions")
	}
	own := store.ListenerCompiledPrefix(sc.ListenerID)
	if strings.HasPrefix(p, own) || strings.HasPrefix(own, p) {
		return nil
	}
	return fmt.Errorf("this session can only read its own listener's memory under %s", own)
}
