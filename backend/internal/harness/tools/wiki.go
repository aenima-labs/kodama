// Package tools implements the agent tool handlers for the Kodama voice agent.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
	adkagent "google.golang.org/adk/v2/agent"
)

// Ensure context package is used (needed for WithSessionContext/FromContext)
var _ = context.Background

// ---- Session context key for injecting per-session state into tools --------

type sessionContextKey struct{}

// SessionContext carries the per-session identity fields that tools need.
type SessionContext struct {
	PresenceID string
	ListenerID string
	// SessionID identifies the current voice session — needed by the
	// onboarding tools (see onboarding.go) to attribute recorded facts and
	// responses to the session that produced them.
	SessionID string
	// PresenceSlug is the donor profile slug (wiki folder name). Empty in
	// tests that don't wire a real wiki.
	PresenceSlug string
	// WikiRoot is the wiki volume root used to persist persona-spec.md.
	WikiRoot string
	Embedder  interface {
		EmbedText(ctx context.Context, text string) ([]float32, error)
	}
	Conversations data.ConversationStore
	WikiPages     data.WikiPageStore

	// Onboarding is nil for sessions/roles that don't drive the onboarding
	// graph (only the donor/interviewer role does today). Tool handlers and
	// context contributions must check for nil before use.
	Onboarding *onboarding.Engine
}

// WithSessionContext attaches a SessionContext to a context.
func WithSessionContext(ctx context.Context, sc SessionContext) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, sc)
}

// FromContext extracts the SessionContext from a context.
func FromContext(ctx context.Context) (SessionContext, bool) {
	sc, ok := ctx.Value(sessionContextKey{}).(SessionContext)
	return sc, ok
}

// ---- wiki_search ------------------------------------------------------------

type WikiSearchInput struct {
	Query string `json:"query"`
	K     int    `json:"k,omitempty"`
}

type WikiSearchOutput struct {
	Results []WikiSearchResult `json:"results"`
}

type WikiSearchResult struct {
	Path    string  `json:"path"`
	Title   string  `json:"title"`
	Excerpt string  `json:"excerpt"`
	Score   float64 `json:"score"`
}

func WikiSearch(ctx adkagent.Context, input WikiSearchInput) (WikiSearchOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return WikiSearchOutput{}, fmt.Errorf("wiki_search: no session context")
	}
	if input.K == 0 {
		input.K = 5
	}

	var queryVec []float32
	if sc.Embedder != nil {
		v, err := sc.Embedder.EmbedText(ctx, input.Query)
		if err != nil {
			slog.Warn("wiki_search: embedding failed, using BM25 only", "err", err)
		} else {
			queryVec = v
		}
	}

	hits, err := sc.WikiPages.Search(ctx, sc.PresenceID, input.Query, queryVec, input.K)
	if err != nil {
		return WikiSearchOutput{}, fmt.Errorf("wiki_search: %w", err)
	}

	out := WikiSearchOutput{Results: make([]WikiSearchResult, 0, len(hits))}
	for _, h := range hits {
		out.Results = append(out.Results, WikiSearchResult{
			Path:    h.Path,
			Title:   h.Title,
			Excerpt: h.Excerpt,
			Score:   h.RRFScore,
		})
	}
	slog.Debug("wiki_search", "query", input.Query, "results", len(out.Results))
	return out, nil
}

// ---- wiki_read -------------------------------------------------------------

type WikiReadInput struct {
	Path string `json:"path"`
}

type WikiReadOutput struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

func WikiRead(ctx adkagent.Context, input WikiReadInput) (WikiReadOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return WikiReadOutput{}, fmt.Errorf("wiki_read: no session context")
	}
	page, err := sc.WikiPages.Get(ctx, sc.PresenceID, input.Path)
	if err != nil {
		return WikiReadOutput{}, fmt.Errorf("wiki_read: %w", err)
	}
	return WikiReadOutput{
		Path:    page.Path,
		Title:   page.Title,
		Content: page.Content,
	}, nil
}

// ---- wiki_list -------------------------------------------------------------

type WikiListInput struct {
	Folder string `json:"folder"`
}

type WikiListOutput struct {
	Paths []string `json:"paths"`
}

func WikiList(ctx adkagent.Context, input WikiListInput) (WikiListOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return WikiListOutput{}, fmt.Errorf("wiki_list: no session context")
	}
	paths, err := sc.WikiPages.List(ctx, sc.PresenceID, input.Folder)
	if err != nil {
		return WikiListOutput{}, fmt.Errorf("wiki_list: %w", err)
	}
	return WikiListOutput{Paths: paths}, nil
}

// ---- recall_listener -------------------------------------------------------

type RecallListenerInput struct {
	Query string `json:"query"`
	K     int    `json:"k,omitempty"`
}

type RecallListenerOutput struct {
	Turns []RecalledTurn `json:"turns"`
}

type RecalledTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	When    string `json:"when"`
}

func RecallListener(ctx adkagent.Context, input RecallListenerInput) (RecallListenerOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return RecallListenerOutput{}, fmt.Errorf("recall_listener: no session context")
	}
	if sc.ListenerID == "" {
		return RecallListenerOutput{Turns: nil}, nil
	}
	if input.K == 0 {
		input.K = 5
	}

	var queryVec []float32
	if sc.Embedder != nil && input.Query != "" {
		v, err := sc.Embedder.EmbedText(ctx, input.Query)
		if err != nil {
			slog.Warn("recall_listener: embedding failed, using FTS", "err", err)
		} else {
			queryVec = v
		}
	}

	var (
		turns []data.Turn
		err   error
	)
	if len(queryVec) > 0 {
		turns, err = sc.Conversations.RecallByListener(ctx, sc.ListenerID, sc.PresenceID, queryVec, input.K)
	} else {
		turns, err = sc.Conversations.RecallByListenerFTS(ctx, sc.ListenerID, sc.PresenceID, input.Query, input.K)
	}
	if err != nil {
		return RecallListenerOutput{}, fmt.Errorf("recall_listener: %w", err)
	}

	out := RecallListenerOutput{Turns: make([]RecalledTurn, 0, len(turns))}
	for _, t := range turns {
		out.Turns = append(out.Turns, RecalledTurn{
			Role:    t.Role,
			Content: t.ContentText,
			When:    t.CreatedAt.Format("2006-01-02"),
		})
	}
	slog.Debug("recall_listener", "query", input.Query, "results", len(out.Turns))
	return out, nil
}

// ---- recent_turns ----------------------------------------------------------

type RecentTurnsInput struct {
	K int `json:"k,omitempty"`
}

type RecentTurnsOutput struct {
	Turns []RecalledTurn `json:"turns"`
}

func RecentTurns(ctx adkagent.Context, input RecentTurnsInput) (RecentTurnsOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return RecentTurnsOutput{}, fmt.Errorf("recent_turns: no session context")
	}
	if input.K == 0 {
		input.K = 5
	}
	if sc.ListenerID == "" {
		return RecentTurnsOutput{Turns: nil}, nil
	}

	turns, err := sc.Conversations.Recent(ctx, sc.ListenerID, sc.PresenceID, input.K)
	if err != nil {
		return RecentTurnsOutput{}, fmt.Errorf("recent_turns: %w", err)
	}

	out := RecentTurnsOutput{Turns: make([]RecalledTurn, 0, len(turns))}
	for _, t := range turns {
		out.Turns = append(out.Turns, RecalledTurn{
			Role:    t.Role,
			Content: t.ContentText,
			When:    t.CreatedAt.Format("2006-01-02 15:04"),
		})
	}
	return out, nil
}

// ---- cite / abstain --------------------------------------------------------

type CiteInput struct {
	Path string `json:"path"`
}

type AbstractionInput struct {
	Reason string `json:"reason"`
}

// ---- JSON schema helpers ---------------------------------------------------

func WikiSearchSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"query"},
		"properties": map[string]any{
			"query": map[string]any{"type": "string"},
			"k":     map[string]any{"type": "integer", "default": 5, "minimum": 1, "maximum": 10},
		},
	})
}

func WikiReadSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path"},
		"properties": map[string]any{
			"path": map[string]any{"type": "string", "description": "Relative wiki path, e.g. wiki/entities/aino-karvonen.md"},
		},
	})
}

func WikiListSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"folder"},
		"properties": map[string]any{
			"folder": map[string]any{"type": "string", "description": "Folder prefix, e.g. wiki/entities/"},
		},
	})
}

func RecallListenerSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"query"},
		"properties": map[string]any{
			"query": map[string]any{"type": "string"},
			"k":     map[string]any{"type": "integer", "default": 5, "minimum": 1, "maximum": 10},
		},
	})
}

func RecentTurnsSchema() []byte {
	return mustJSON(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"k": map[string]any{"type": "integer", "default": 5, "minimum": 1, "maximum": 20},
		},
	})
}

func CiteSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path"},
		"properties": map[string]any{
			"path": map[string]any{"type": "string", "description": "Wiki page path cited as evidence"},
		},
	})
}

func AbstainSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"reason"},
		"properties": map[string]any{
			"reason": map[string]any{"type": "string"},
		},
	})
}

// ---- Maintainer write tools schemas ----------------------------------------

func WikiWriteSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path", "content"},
		"properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "Relative wiki path to create or overwrite"},
			"content": map[string]any{"type": "string"},
		},
	})
}

func WikiAppendSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path", "content"},
		"properties": map[string]any{
			"path":    map[string]any{"type": "string"},
			"content": map[string]any{"type": "string", "description": "Markdown text to append"},
		},
	})
}

func LogAppendSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"op", "path", "summary"},
		"properties": map[string]any{
			"op":      map[string]any{"type": "string", "enum": []string{"create", "update", "append", "delete"}},
			"path":    map[string]any{"type": "string"},
			"summary": map[string]any{"type": "string"},
		},
	})
}

// ---- Internal helpers ------------------------------------------------------

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// TruncateExcerpt returns the first n bytes of a string.
func TruncateExcerpt(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// try to cut at a word boundary
	cut := strings.LastIndex(s[:n], " ")
	if cut < n/2 {
		cut = n
	}
	return s[:cut] + "..."
}

// ExtractTitle returns the first H1 heading from markdown content, or the filename stem.
func ExtractTitle(content, fallbackPath string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	base := fallbackPath
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	if ext := strings.LastIndex(base, "."); ext >= 0 {
		base = base[:ext]
	}
	return base
}
