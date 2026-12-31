// Package tools implements the agent tool handlers for the Kodama voice agent.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"unicode"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/memorome/chunk"
	memorometools "github.com/aenimalabs/kodama/memorome/tools"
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
	// ListenerName and ListenerRelationship describe a named listener (a
	// passkey sign-in). Empty for anonymous, eval and donor sessions.
	ListenerName         string
	ListenerRelationship string
	// SessionOnlyMemory limits what a listener session remembers of its
	// listener to this session's own turns: no recap from earlier sessions,
	// no recall across sessions, no compiled/kodama/ pages. Set from the
	// presence setting listener_memory=session (a shared demo sign-in).
	SessionOnlyMemory bool
	// SessionID identifies the current voice session — needed by the
	// onboarding tools (see onboarding.go) to attribute recorded facts and
	// responses to the session that produced them.
	SessionID string
	// PresenceSlug is the donor profile slug (memorome folder name). Empty in
	// tests that don't wire a real memorome.
	PresenceSlug string
	// MemoromeRoot is the memorome volume root used to persist persona-spec.md.
	MemoromeRoot string
	Embedder     interface {
		EmbedQuery(ctx context.Context, text string) ([]float32, error)
		Model() string
	}
	Conversations data.ConversationStore
	MemoromePages data.MemoromePageStore

	// Onboarding is nil for sessions/roles that don't drive the onboarding
	// graph (only the donor/interviewer role does today). Tool handlers and
	// context contributions must check for nil before use.
	Onboarding *onboarding.Engine

	// Role is "donor" or "listener" for a live voice session. Donor search
	// and read never see compiled/kodama/ (KDL-08). Empty for tests.
	Role string
	// SearchSubject is the default memorome_search subject when the tool
	// call omits subject. Interaction-mode ingest sets "kodama"; live
	// listener sessions leave it empty so default search is donor biography.
	SearchSubject string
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

// ---- memorome_search, memorome_read, memorome_list ----------------------------
//
// The page tools are memorome/tools; these wrappers read the session's
// scope from ctx.

type (
	MemoromeSearchInput  = memorometools.SearchInput
	MemoromeSearchOutput = memorometools.SearchOutput
	MemoromeSearchResult = memorometools.SearchResult
	MemoromeReadInput    = memorometools.ReadInput
	MemoromeReadOutput   = memorometools.ReadOutput
	MemoromeListInput    = memorometools.ListInput
	MemoromeListOutput   = memorometools.ListOutput
)

// Scope is what the session's tools may see of the memorome.
func (sc SessionContext) Scope() memorometools.Scope {
	s := memorometools.Scope{
		PresenceID:        sc.PresenceID,
		ListenerID:        sc.ListenerID,
		Role:              sc.Role,
		SearchSubject:     sc.SearchSubject,
		SessionOnlyMemory: sc.SessionOnlyMemory,
		Pages:             sc.MemoromePages,
	}
	if sc.Embedder != nil {
		s.Embedder = sc.Embedder
	}
	return s
}

func MemoromeSearch(ctx adkagent.Context, input MemoromeSearchInput) (MemoromeSearchOutput, error) {
	return SearchPages(ctx, input)
}

// SearchPages is memorome_search for a caller outside an ADK runner, such as
// the Gemini Live engine. ctx must carry a SessionContext.
func SearchPages(ctx context.Context, input MemoromeSearchInput) (MemoromeSearchOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return MemoromeSearchOutput{}, fmt.Errorf("memorome_search: no session context")
	}
	return memorometools.Search(ctx, sc.Scope(), input)
}

func MemoromeRead(ctx adkagent.Context, input MemoromeReadInput) (MemoromeReadOutput, error) {
	return ReadPage(ctx, input)
}

// ReadPage is memorome_read for a caller outside an ADK runner, such as the
// Gemini Live engine. ctx must carry a SessionContext.
func ReadPage(ctx context.Context, input MemoromeReadInput) (MemoromeReadOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return MemoromeReadOutput{}, fmt.Errorf("memorome_read: no session context")
	}
	return memorometools.Read(ctx, sc.Scope(), input)
}

func MemoromeList(ctx adkagent.Context, input MemoromeListInput) (MemoromeListOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return MemoromeListOutput{}, fmt.Errorf("memorome_list: no session context")
	}
	return memorometools.List(ctx, sc.Scope(), input)
}

// denyKodamaAccess is memorometools.CheckRead for the session.
func denyKodamaAccess(sc SessionContext, path string) error {
	return memorometools.CheckRead(sc.Scope(), path)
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
	if sc.SessionOnlyMemory {
		turns, err := sessionTurns(ctx, sc)
		if err != nil {
			return RecallListenerOutput{}, fmt.Errorf("recall_listener: %w", err)
		}
		return RecallListenerOutput{Turns: recalled(matchTurns(turns, input.Query, input.K), "2006-01-02")}, nil
	}

	var queryVec []float32
	var embedModel string
	if sc.Embedder != nil && input.Query != "" {
		v, err := sc.Embedder.EmbedQuery(ctx, chunk.FitTail(input.Query))
		if err != nil {
			slog.Warn("recall_listener: embedding failed, using FTS", "err", err)
		} else {
			queryVec = v
			embedModel = sc.Embedder.Model()
		}
	}

	var (
		turns []data.Turn
		err   error
	)
	if len(queryVec) > 0 {
		turns, err = sc.Conversations.RecallByListener(ctx, sc.ListenerID, sc.PresenceID, queryVec, embedModel, input.K)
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
	slog.Debug("recall_listener", "query_chars", len(input.Query), "results", len(out.Turns))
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
	if sc.SessionOnlyMemory {
		turns, err := sessionTurns(ctx, sc)
		if err != nil {
			return RecentTurnsOutput{}, fmt.Errorf("recent_turns: %w", err)
		}
		return RecentTurnsOutput{Turns: recalled(LastTurns(turns, input.K), "2006-01-02 15:04")}, nil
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

func MemoromeSearchSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"query"},
		"properties": map[string]any{
			"query":          map[string]any{"type": "string"},
			"k":              map[string]any{"type": "integer", "default": 5, "minimum": 1, "maximum": 10},
			"subject":        map[string]any{"type": "string", "enum": []string{"donor", "kodama"}, "description": "donor (default): the person's compiled life. kodama: Kodama's compiled memory of listener conversations."},
			"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only pages that carry every one of these tags in their metadata."},
			"folder":         map[string]any{"type": "string", "description": "Only pages under this compiled folder of the subject searched, e.g. compiled/events/."},
			"min_importance": map[string]any{"type": "integer", "minimum": 1, "maximum": 3, "description": "Only pages of at least this importance: 1 low, 2 medium, 3 high. Pages that state none are left out."},
		},
	})
}

func MemoromeReadSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path"},
		"properties": map[string]any{
			"path": map[string]any{"type": "string", "description": "Relative compiled-memorome path, e.g. compiled/entities/aino-karvonen.md"},
		},
	})
}

func MemoromeListSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"folder"},
		"properties": map[string]any{
			"folder": map[string]any{"type": "string", "description": "Folder prefix, e.g. compiled/entities/"},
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
			"path": map[string]any{"type": "string", "description": "Compiled memorome page path cited as evidence"},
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

func MemoromeWriteSchema() []byte {
	return mustJSON(map[string]any{
		"type":     "object",
		"required": []string{"path", "content"},
		"properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "Relative compiled-memorome path to create or overwrite"},
			"content": map[string]any{"type": "string"},
		},
	})
}

func MemoromeAppendSchema() []byte {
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

// ---- session-only listener memory ------------------------------------------

// sessionTurns returns this session's turns with text, oldest first.
func sessionTurns(ctx context.Context, sc SessionContext) ([]data.Turn, error) {
	if sc.Conversations == nil || sc.SessionID == "" {
		return nil, nil
	}
	turns, err := sc.Conversations.BySession(ctx, sc.SessionID)
	if err != nil {
		return nil, err
	}
	out := turns[:0:0]
	for _, t := range turns {
		if strings.TrimSpace(t.ContentText) != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// LastTurns returns the last k of turns (oldest first), or all of them.
func LastTurns(turns []data.Turn, k int) []data.Turn {
	if k <= 0 || len(turns) <= k {
		return turns
	}
	return turns[len(turns)-k:]
}

// matchTurns ranks turns by how many query words they contain and returns
// the best k in session order. With no query or no match it returns the
// last k: a session is short, so its tail is a fair recall.
func matchTurns(turns []data.Turn, query string, k int) []data.Turn {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(w)) >= 3 {
			words = append(words, w)
		}
	}
	type scored struct {
		i, score int
	}
	var hits []scored
	for i, t := range turns {
		text := strings.ToLower(t.ContentText)
		n := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, scored{i, n})
		}
	}
	if len(hits) == 0 {
		return LastTurns(turns, k)
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	if k > 0 && len(hits) > k {
		hits = hits[:k]
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].i < hits[b].i })
	out := make([]data.Turn, 0, len(hits))
	for _, h := range hits {
		out = append(out, turns[h.i])
	}
	return out
}

func recalled(turns []data.Turn, layout string) []RecalledTurn {
	out := make([]RecalledTurn, 0, len(turns))
	for _, t := range turns {
		out = append(out, RecalledTurn{Role: t.Role, Content: t.ContentText, When: t.CreatedAt.Format(layout)})
	}
	return out
}
