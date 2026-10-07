package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// memoromeReader is the slice of MemoromePageStore the eval MCP tools use.
type memoromeReader interface {
	Search(ctx context.Context, presenceID, query string, queryVec []float32, embedModel string, k int, filter data.PageFilter) ([]data.MemoromeHit, error)
	Get(ctx context.Context, presenceID, path string) (*data.MemoromePage, error)
	List(ctx context.Context, presenceID, folderPrefix string) ([]string, error)
}

type textEmbedder interface {
	EmbedText(ctx context.Context, text string) ([]float32, error)
}

type presenceBySlug interface {
	GetBySlug(ctx context.Context, slug string) (data.Presence, error)
}

type evalPresenceKey struct{}

func presenceFromContext(ctx context.Context) (data.Presence, bool) {
	p, ok := ctx.Value(evalPresenceKey{}).(data.Presence)
	return p, ok
}

// registerEvalMCP serves a Streamable HTTP MCP endpoint for one eval trial.
// Tools read that trial's memorome only. Search is hybrid when embed is non-nil,
// otherwise BM25.
func registerEvalMCP(mux *http.ServeMux, cfg *config.Config, pages memoromeReader, presences presenceBySlug, embed textEmbedder) {
	var (
		mu      sync.Mutex
		servers = map[string]*mcp.Server{}
	)
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		p, ok := presenceFromContext(r.Context())
		if !ok {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if srv, ok := servers[p.ID]; ok {
			return srv
		}
		srv := newEvalMCPServer(pages, p, embed)
		servers[p.ID] = srv
		return srv
	}, nil)

	mux.Handle("/v1/eval/trials/{slug}/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hasValidEvalToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		slug := r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return
		}
		p, err := presences.GetBySlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return
		}
		if p.Kind != data.PresenceKindEval {
			http.Error(w, "mcp is only available for eval trials", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(r.Context(), evalPresenceKey{}, p)
		mcpHandler.ServeHTTP(w, r.WithContext(ctx))
	}))
}

func newEvalMCPServer(pages memoromeReader, presence data.Presence, embed textEmbedder) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "kodama-eval", Version: "0.1.0"}, nil)
	tools := evalMCPTools{pages: pages, presence: presence, embed: embed}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "memorome_list",
		Description: "List compiled memorome page paths under a folder. subject is donor (default) or kodama.",
	}, tools.list)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "memorome_read",
		Description: "Read one compiled memorome page by path. subject is donor (default) or kodama.",
	}, tools.read)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "memorome_search",
		Description: "Search the trial memorome. subject is donor (default) or kodama.",
	}, tools.search)
	return srv
}

type evalMCPTools struct {
	pages    memoromeReader
	presence data.Presence
	embed    textEmbedder
}

type listIn struct {
	Folder  string `json:"folder,omitempty" jsonschema:"folder prefix, for example compiled/events/"`
	Subject string `json:"subject,omitempty" jsonschema:"donor (default) or kodama"`
}

type listOut struct {
	Paths []string `json:"paths"`
}

type readIn struct {
	Path    string `json:"path" jsonschema:"memorome page path"`
	Subject string `json:"subject,omitempty" jsonschema:"donor (default) or kodama"`
}

type readOut struct {
	Path     string         `json:"path"`
	Content  string         `json:"content"`
	Metadata map[string]any `json:"metadata"`
}

type searchIn struct {
	Query   string `json:"query" jsonschema:"text to search for"`
	K       int    `json:"k,omitempty" jsonschema:"maximum hits, default 5"`
	Subject string `json:"subject,omitempty" jsonschema:"donor (default) or kodama"`
}

type searchHit struct {
	Path         string         `json:"path"`
	Excerpt      string         `json:"excerpt"`
	ExcerptStart int            `json:"excerpt_start"`
	ExcerptEnd   int            `json:"excerpt_end"`
	Score        float64        `json:"score"`
	Metadata     map[string]any `json:"metadata"`
}

type searchOut struct {
	Results []searchHit `json:"results"`
}

func (t evalMCPTools) list(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, listOut, error) {
	folder := in.Folder
	if folder == "" {
		if in.Subject == "kodama" {
			folder = data.KodamaCompiledPrefix
		} else {
			folder = data.CompiledPrefix
		}
	}
	if err := allowSubjectPath(in.Subject, folder); err != nil {
		return nil, listOut{}, err
	}
	paths, err := t.pages.List(ctx, t.presence.ID, folder)
	if err != nil {
		return nil, listOut{}, err
	}
	if in.Subject != "kodama" {
		kept := paths[:0]
		for _, p := range paths {
			if !data.IsKodamaPath(p) {
				kept = append(kept, p)
			}
		}
		paths = kept
	}
	if paths == nil {
		paths = []string{}
	}
	return nil, listOut{Paths: paths}, nil
}

func (t evalMCPTools) read(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
	path, err := data.NormalizeCompiledPath(in.Path)
	if err != nil {
		return nil, readOut{}, err
	}
	if err := allowSubjectPath(in.Subject, path); err != nil {
		return nil, readOut{}, err
	}
	page, err := t.pages.Get(ctx, t.presence.ID, path)
	if err != nil {
		return nil, readOut{}, err
	}
	meta, err := data.ParsePageMetadata(page.Metadata)
	if err != nil {
		return nil, readOut{}, err
	}
	return nil, readOut{Path: page.Path, Content: page.Content, Metadata: meta}, nil
}

func (t evalMCPTools) search(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return nil, searchOut{}, fmt.Errorf("query is required")
	}
	filter, err := subjectFilter(in.Subject)
	if err != nil {
		return nil, searchOut{}, err
	}
	k := in.K
	if k == 0 {
		k = 5
	}
	var vec []float32
	if t.embed != nil {
		v, err := t.embed.EmbedText(ctx, query)
		if err != nil {
			slog.Warn("eval mcp memorome_search: embedding failed, using BM25 only", "err", err)
		} else {
			vec = v
		}
	}
	hits, err := t.pages.Search(ctx, t.presence.ID, query, vec, "", k, filter)
	if err != nil {
		return nil, searchOut{}, err
	}
	out := searchOut{Results: make([]searchHit, 0, len(hits))}
	for _, h := range hits {
		meta, err := data.ParsePageMetadata(h.Metadata)
		if err != nil {
			return nil, searchOut{}, err
		}
		out.Results = append(out.Results, searchHit{
			Path:         h.Path,
			Excerpt:      h.Excerpt,
			ExcerptStart: h.ExcerptStart,
			ExcerptEnd:   h.ExcerptEnd,
			Score:        h.RRFScore,
			Metadata:     meta,
		})
	}
	return nil, out, nil
}

func subjectFilter(subject string) (data.PageFilter, error) {
	switch subject {
	case "", string(memorome.SubjectDonor):
		return data.DonorCompiledFilter(), nil
	case string(memorome.SubjectKodama):
		return data.KodamaCompiledFilter(), nil
	default:
		return data.PageFilter{}, fmt.Errorf("subject must be donor or kodama")
	}
}

func allowSubjectPath(subject, path string) error {
	switch subject {
	case "", string(memorome.SubjectDonor):
		if data.IsKodamaPath(path) {
			return fmt.Errorf("donor subject cannot access compiled/kodama/")
		}
		return nil
	case string(memorome.SubjectKodama):
		if !data.IsKodamaPath(path) && path != data.KodamaCompiledPrefix {
			return fmt.Errorf("kodama subject can only access compiled/kodama/")
		}
		return nil
	default:
		return fmt.Errorf("subject must be donor or kodama")
	}
}
