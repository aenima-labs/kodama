// Package harness wires adk-go into the Kodama voice session loop.
package harness

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	ollamamodel "github.com/aenimalabs/kodama/internal/model/ollama"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"google.golang.org/adk/agent/llmagent"
	adkrunner "google.golang.org/adk/runner"
	adksession "google.golang.org/adk/session"
	adktool "google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"
)

//go:embed prompts/interviewer.md
var interviewerPromptFS string

//go:embed prompts/friend.md
var friendPromptFS string

// Deps holds the external dependencies for the SessionHandler.
type Deps struct {
	Config        *config.Config
	NATS          *nats.Conn
	JS            jetstream.JetStream
	Conversations data.ConversationStore
	WikiPages     data.WikiPageStore
	WikiLog       data.WikiLogStore
	Embedder      *ollamamodel.Embedder
}

// SessionHandler processes incoming session-start NATS messages.
type SessionHandler struct {
	cfg               *config.Config
	nc                *nats.Conn
	js                jetstream.JetStream
	interviewerRunner *adkrunner.Runner // donor role: Kodama as interviewer
	friendRunner      *adkrunner.Runner // listener role: Kodama as grounded friend
	conversations     data.ConversationStore
	wikiPages         data.WikiPageStore
	wikiLog           data.WikiLogStore
	embedder          *ollamamodel.Embedder
}

// sessionStartMsg is the NATS payload for a sessions.start message.
type sessionStartMsg struct {
	SessionID   string `json:"session_id"`
	Room        string `json:"room"`
	PresenceID  string `json:"presence_id"`
	PresenceSlug string `json:"presence_slug"`
	ListenerID  string `json:"listener_id"`
}

// NewSessionHandler builds the adk-go runners for both Kodama roles.
func NewSessionHandler(_ context.Context, deps Deps) (*SessionHandler, error) {
	cfg := deps.Config

	llm, err := provider.BuildLLM(cfg)
	if err != nil {
		return nil, fmt.Errorf("session handler: build LLM: %w", err)
	}

	// --- Shared tools for the listener (friend) runner ---

	wikiSearchTool, err := functiontool.New(
		functiontool.Config{
			Name:        "wiki_search",
			Description: "Search the wiki for pages relevant to a query. Returns path, title, excerpt, and relevance score. Always call this before making a factual claim about the person's life.",
		},
		tools.WikiSearch,
	)
	if err != nil {
		return nil, fmt.Errorf("building wiki_search tool: %w", err)
	}

	wikiReadTool, err := functiontool.New(
		functiontool.Config{
			Name:        "wiki_read",
			Description: "Read the full content of a wiki page by its path.",
		},
		tools.WikiRead,
	)
	if err != nil {
		return nil, fmt.Errorf("building wiki_read tool: %w", err)
	}

	wikiListTool, err := functiontool.New(
		functiontool.Config{
			Name:        "wiki_list",
			Description: "List wiki pages under a folder prefix, e.g. wiki/entities/. Use to browse available pages.",
		},
		tools.WikiList,
	)
	if err != nil {
		return nil, fmt.Errorf("building wiki_list tool: %w", err)
	}

	recallListenerTool, err := functiontool.New(
		functiontool.Config{
			Name:        "recall_listener",
			Description: "Search past conversation turns for things the listener has shared. Use to recall the listener's name, location, or other facts they mentioned.",
		},
		tools.RecallListener,
	)
	if err != nil {
		return nil, fmt.Errorf("building recall_listener tool: %w", err)
	}

	recentTurnsTool, err := functiontool.New(
		functiontool.Config{
			Name:        "recent_turns",
			Description: "Return the most recent k conversation turns with this listener.",
		},
		tools.RecentTurns,
	)
	if err != nil {
		return nil, fmt.Errorf("building recent_turns tool: %w", err)
	}

	citeTool, err := functiontool.New(
		functiontool.Config{
			Name:        "cite",
			Description: "Record that you are grounding your next statement in a specific wiki page. Call before speaking any factual claim about the person's life.",
		},
		func(_ adktool.Context, args tools.CiteInput) (map[string]string, error) {
			slog.Debug("cite() called", "path", args.Path)
			return map[string]string{"status": "cited", "path": args.Path}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("building cite tool: %w", err)
	}

	abstainTool, err := functiontool.New(
		functiontool.Config{
			Name:        "abstain",
			Description: "Emit an in-character abstention when the wiki has no relevant information about a claim.",
		},
		func(_ adktool.Context, args tools.AbstractionInput) (map[string]string, error) {
			slog.Debug("abstain() called", "reason", args.Reason)
			return map[string]string{"status": "abstained", "reason": args.Reason}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("building abstain tool: %w", err)
	}

	// --- Interviewer runner (donor role) ---
	// Kodama acts as a warm interviewer collecting the donor's story.
	// The only goal right now is to capture two facts: name and location.
	// All turns are automatically persisted to conversations — no special tools needed.
	interviewerPrompt := strings.TrimSpace(interviewerPromptFS)

	interviewerAgent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-interviewer",
		Description: "Kodama donor interviewer — collects name and location",
		Model:       llm,
		Instruction: interviewerPrompt,
		Tools:       []adktool.Tool{}, // No tools needed; turns auto-persist
	})
	if err != nil {
		return nil, fmt.Errorf("building interviewer agent: %w", err)
	}

	interviewerRunner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-donor",
		Agent:             interviewerAgent,
		SessionService:    adksession.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return nil, fmt.Errorf("building interviewer runner: %w", err)
	}

	// --- Friend runner (listener role) ---
	// Kodama acts as a warm friend who knew the person well.
	// Speaks ABOUT the donor in third person — never as the donor.
	friendPrompt := strings.TrimSpace(friendPromptFS)

	friendAgent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-friend",
		Description: "Kodama grounded friend — speaks about the donor in third person",
		Model:       llm,
		Instruction: friendPrompt,
		Tools: []adktool.Tool{
			wikiSearchTool, wikiReadTool, wikiListTool,
			recallListenerTool, recentTurnsTool,
			citeTool, abstainTool,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("building friend agent: %w", err)
	}

	friendRunner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-listener",
		Agent:             friendAgent,
		SessionService:    adksession.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return nil, fmt.Errorf("building friend runner: %w", err)
	}

	return &SessionHandler{
		cfg:               cfg,
		nc:                deps.NATS,
		js:                deps.JS,
		interviewerRunner: interviewerRunner,
		friendRunner:      friendRunner,
		conversations:     deps.Conversations,
		wikiPages:         deps.WikiPages,
		wikiLog:           deps.WikiLog,
		embedder:          deps.Embedder,
	}, nil
}

// BuildSessionContext creates a SessionContext for a given session, for injection into tool calls.
func (h *SessionHandler) BuildSessionContext(presenceID, listenerID string) tools.SessionContext {
	return tools.SessionContext{
		PresenceID:    presenceID,
		ListenerID:    listenerID,
		Embedder:      h.embedder,
		Conversations: h.conversations,
		WikiPages:     h.wikiPages,
	}
}

// RunnerForRole returns the appropriate adk runner based on the session role.
// "donor" → interviewer runner; anything else → friend runner (listener default).
func (h *SessionHandler) RunnerForRole(role string) *adkrunner.Runner {
	if role == "donor" {
		return h.interviewerRunner
	}
	return h.friendRunner
}

// RunnerForMaintainer creates a separate adk runner for the wiki maintainer agent.
// The maintainer uses a different system prompt (from SCHEMA.md) and has write tools.
func RunnerForMaintainer(
	ctx context.Context,
	cfg *config.Config,
	toolset []adktool.Tool,
	systemPrompt string,
) (*adkrunner.Runner, error) {
	llm := ollamamodel.New(cfg.Ollama.BaseURL, cfg.Ollama.Model, cfg.Ollama.TimeoutMS)

	agent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-maintainer",
		Description: "Wiki maintainer agent — reads sessions, updates wiki pages",
		Model:       llm,
		Instruction: systemPrompt,
		Tools:       toolset,
	})
	if err != nil {
		return nil, fmt.Errorf("building maintainer agent: %w", err)
	}

	runner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-maintain",
		Agent:             agent,
		SessionService:    adksession.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return nil, fmt.Errorf("building maintainer runner: %w", err)
	}
	return runner, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
