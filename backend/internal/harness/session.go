// Package harness wires adk-go into the Kodama voice session loop.
package harness

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	adkrunner "google.golang.org/adk/v2/runner"
	adksession "google.golang.org/adk/v2/session"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

// Deps holds the external dependencies for the SessionHandler.
type Deps struct {
	Config        *config.Config
	NATS          *nats.Conn
	JS            jetstream.JetStream
	Conversations data.ConversationStore
	Sessions      data.SessionStore
	Traces        TraceStore
	MemoromePages data.MemoromePageStore
	MemoromeLog   data.MemoromeLogStore
	Presences     data.PresenceStore
	Embedder      model.Embedder
	// Onboarding is nil in deployments/tests that haven't wired the
	// donor onboarding graph — SessionHandler and VoiceSession degrade
	// gracefully (no onboarding tools, no onboarding context contribution)
	// when it is nil, matching how Embedder already degrades.
	Onboarding *onboarding.Engine
}

// classifierMaxTokens caps a gate reply. One word or "set tap" fits; a
// spoken paragraph does not.
const classifierMaxTokens = 32

// classifierLLMSettings is the realtime slot with thinking off and a tiny
// output cap. Anthropic reads thinking mode from the client, so this has to
// be its own BuildLLM instance.
func classifierLLMSettings(o provider.LLMSettings) provider.LLMSettings {
	o.MaxTokens = classifierMaxTokens
	o.ThinkingMode = ""
	o.ThinkingEffort = ""
	o.ThinkingBudget = 0
	return o
}

// runnerSet holds one built adk-go runner per Kodama role, plus the
// stateless classifier client for the same realtime model.
type runnerSet struct {
	interviewer *adkrunner.Runner // donor role: Kodama as interviewer
	friend      *adkrunner.Runner // listener role: Kodama as grounded friend
	classifier  adkmodel.LLM      // voice gates; no tools, no presence prompt
}

// SessionHandler processes incoming session-start NATS messages.
type SessionHandler struct {
	cfg *config.Config
	nc  *nats.Conn
	js  jetstream.JetStream

	// interviewerTools/friendTools are shared across every runner set — only
	// the underlying LLM differs per session settings. System instruction is
	// empty on the runner; injectSystemInstructionCallback copies the
	// presence file loaded at session start onto each request.
	interviewerTools []adktool.Tool
	friendTools      []adktool.Tool

	// runnerCache holds one runnerSet per distinct LLM selection (keyed by
	// provider.LLMSettings.Key()), built lazily on first use by a
	// session with that settings key and reused by later sessions with the
	// same key. Building a runner set is cheap (no network I/O) but keeping a
	// cache avoids doing it on every single turn.
	runnerCache sync.Map // string -> runnerSet

	// sessionSvc is shared by every runner set so a mid-session LLM hot-swap
	// (new runner, same AppName/UserID/SessionID) still finds the in-memory
	// conversation history from speak-first and prior turns. ADK looks up
	// sessions on this service, not on the runner or the LLM. Interviewer
	// and friend runners use different AppNames (kodama-donor / kodama-listener)
	// so they do not collide.
	sessionSvc adksession.Service

	conversations data.ConversationStore
	sessions      data.SessionStore
	traces        TraceStore
	memoromePages data.MemoromePageStore
	memoromeLog   data.MemoromeLogStore
	presences     data.PresenceStore
	embedder      model.Embedder
	onboarding    *onboarding.Engine
}

// NewSessionHandler builds the adk-go runners for both Kodama roles.
func NewSessionHandler(_ context.Context, deps Deps) (*SessionHandler, error) {
	cfg := deps.Config

	llm, err := provider.BuildLLM(cfg, provider.LLMSettings{})
	if err != nil {
		return nil, fmt.Errorf("session handler: build LLM: %w", err)
	}

	// --- Shared tools for the listener (friend) runner ---

	memoromeSearchTool, err := functiontool.New(
		functiontool.Config{
			Name:        "memorome_search",
			Description: "Search compiled memorome pages. Default subject is the donor's life (never compiled/kodama/). Pass subject=kodama to search Kodama's compiled memory of listener conversations. Returns path, title, excerpt, and relevance score. Always call this (donor subject) before making a factual claim about the person's life.",
		},
		tools.MemoromeSearch,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_search tool: %w", err)
	}

	memoromeReadTool, err := functiontool.New(
		functiontool.Config{
			Name:        "memorome_read",
			Description: "Read the full content of a compiled memorome page by its path.",
		},
		tools.MemoromeRead,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_read tool: %w", err)
	}

	memoromeListTool, err := functiontool.New(
		functiontool.Config{
			Name:        "memorome_list",
			Description: "List compiled memorome pages under a folder prefix, e.g. compiled/entities/. Use to browse available pages.",
		},
		tools.MemoromeList,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_list tool: %w", err)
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
			Description: "Record that you are grounding your next statement in a specific compiled memorome page. Call before speaking any factual claim about the person's life.",
		},
		func(_ adkagent.Context, args tools.CiteInput) (map[string]string, error) {
			if data.IsKodamaPath(args.Path) {
				return map[string]string{
					"status": "rejected",
					"path":   args.Path,
					"reason": "cite donor compiled pages for the person's life; compiled/kodama/ is Kodama's conversation memory, not biography",
				}, nil
			}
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
			Description: "Emit an in-character abstention when the compiled memorome has no relevant information about a claim.",
		},
		func(_ adkagent.Context, args tools.AbstractionInput) (map[string]string, error) {
			slog.Debug("abstain() called", "reason", args.Reason)
			return map[string]string{"status": "abstained", "reason": args.Reason}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("building abstain tool: %w", err)
	}

	// --- Onboarding tools (interviewer/donor role only) ---
	// See harness/tools/onboarding.go and the ONBOARDING STATE block
	// injected by context_contributions.go — the model is told which node
	// it may currently complete/skip/answer; these tools re-validate that
	// against the live frontier server-side rather than trusting the
	// prompt, so a confused or adversarial model call is rejected, not
	// silently accepted.
	onboardingRecordTool, err := functiontool.New(
		functiontool.Config{
			Name:        "onboarding_record",
			Description: "Record a fact learned from the donor during onboarding (e.g. their preferred name, or consent). Use only fact keys mentioned in the ONBOARDING STATE briefing.",
		},
		tools.OnboardingRecord,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_record tool: %w", err)
	}

	onboardingCompleteTool, err := functiontool.New(
		functiontool.Config{
			Name:        "onboarding_complete_node",
			Description: "Mark the current onboarding step complete once its goal has genuinely been covered in conversation. Only the step named in the ONBOARDING STATE briefing (or an on-request step you just answered) may be completed.",
		},
		tools.OnboardingCompleteNode,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_complete_node tool: %w", err)
	}

	onboardingSkipTool, err := functiontool.New(
		functiontool.Config{
			Name:        "onboarding_skip_node",
			Description: "Skip the current onboarding step if the donor doesn't want to engage with it. Only allowed for steps marked skippable in the ONBOARDING STATE briefing.",
		},
		tools.OnboardingSkipNode,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_skip_node tool: %w", err)
	}

	onboardingAnswerTool, err := functiontool.New(
		functiontool.Config{
			Name:        "onboarding_answer",
			Description: "Record the donor's answer to one questionnaire item or interview question during a form-type onboarding step. bank is \"instrument\" or \"module\"; ref and item_id come from the current step.",
		},
		tools.OnboardingAnswer,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_answer tool: %w", err)
	}

	// --- Interviewer role (donor) ---
	// Kodama acts as a warm interviewer collecting the donor's story.
	// Turns are automatically persisted to conversations — no write tools needed.
	// It does get read-only memorome tools so it can recall what this same person
	// shared in earlier sessions (see prompts/interviewer.md) and avoid asking
	// the same thing twice. Provenance/cite enforcement is intentionally NOT
	// applied to this role (see enforceProvenance in voice_session.go) — the
	// interviewer speaks freely; the compiled memorome here is memory aid, not a fact source
	// it must ground every claim in.
	h := &SessionHandler{
		cfg: cfg,
		nc:  deps.NATS,
		js:  deps.JS,
		interviewerTools: []adktool.Tool{
			memoromeSearchTool, memoromeReadTool, memoromeListTool,
			onboardingRecordTool, onboardingCompleteTool, onboardingSkipTool, onboardingAnswerTool,
		},
		// --- Friend role (listener) ---
		// Kodama acts as a warm friend who knew the person well.
		// Speaks ABOUT the donor in third person — never as the donor.
		friendTools: []adktool.Tool{
			memoromeSearchTool, memoromeReadTool, memoromeListTool,
			recallListenerTool, recentTurnsTool,
			citeTool, abstainTool,
		},
		conversations: deps.Conversations,
		sessions:      deps.Sessions,
		traces:        deps.Traces,
		memoromePages: deps.MemoromePages,
		memoromeLog:   deps.MemoromeLog,
		presences:     deps.Presences,
		embedder:      deps.Embedder,
		onboarding:    deps.Onboarding,
		sessionSvc:    adksession.InMemoryService(),
	}

	defaultRunners, err := h.buildRunnerSet(llm, provider.LLMSettings{})
	if err != nil {
		return nil, fmt.Errorf("building default runner set: %w", err)
	}
	classLLM, err := provider.BuildLLM(cfg, classifierLLMSettings(provider.LLMSettings{}))
	if err != nil {
		return nil, fmt.Errorf("building classifier LLM: %w", err)
	}
	defaultRunners.classifier = classLLM
	h.runnerCache.Store(provider.LLMSettings{}.Key(), defaultRunners)

	return h, nil
}

// buildRunnerSet constructs a fresh interviewer + friend adk-go agent/runner
// pair backed by the given llm. Tool sets are shared/reused across every
// runner set — only the LLM differs. Per-presence system markdown is injected
// per request, not baked into Instruction (runners are shared across slugs).
func (h *SessionHandler) buildRunnerSet(llm adkmodel.LLM, o provider.LLMSettings) (runnerSet, error) {
	llm = h.instrumentLLM(llm, o)
	interviewerAgent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-interviewer",
		Description: "Kodama donor interviewer — collects the donor's life story",
		Model:       llm,
		Instruction: "",
		Tools:       h.interviewerTools,
		BeforeModelCallbacks: []llmagent.BeforeModelCallback{
			injectSystemInstructionCallback(),
			trimHistoryBeforeModelCallback("interviewer"),
			injectWorkingMemoryCallback(),
		},
	})
	if err != nil {
		return runnerSet{}, fmt.Errorf("building interviewer agent: %w", err)
	}

	if h.sessionSvc == nil {
		h.sessionSvc = adksession.InMemoryService()
	}

	interviewerRunner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-donor",
		Agent:             interviewerAgent,
		SessionService:    h.sessionSvc,
		AutoCreateSession: true,
	})
	if err != nil {
		return runnerSet{}, fmt.Errorf("building interviewer runner: %w", err)
	}

	friendAgent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-friend",
		Description: "Kodama grounded friend — speaks about the donor in third person",
		Model:       llm,
		Instruction: "",
		Tools:       h.friendTools,
		BeforeModelCallbacks: []llmagent.BeforeModelCallback{
			injectSystemInstructionCallback(),
			trimHistoryBeforeModelCallback("friend"),
			injectWorkingMemoryCallback(),
		},
	})
	if err != nil {
		return runnerSet{}, fmt.Errorf("building friend agent: %w", err)
	}

	friendRunner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-listener",
		Agent:             friendAgent,
		SessionService:    h.sessionSvc,
		AutoCreateSession: true,
	})
	if err != nil {
		return runnerSet{}, fmt.Errorf("building friend runner: %w", err)
	}

	return runnerSet{interviewer: interviewerRunner, friend: friendRunner}, nil
}

// RunnersForSettings returns the interviewer, friend, and stateless classifier
// client for the given per-session realtime-reasoning settings, building and
// caching a new LLM/runner set the first time a given settings key is seen.
// Pass a zero LLMSettings to get the deployment-default LLM. The classifier
// uses the same provider and model with thinking off and a tiny output cap.
func (h *SessionHandler) RunnersForSettings(o provider.LLMSettings) (interviewer, friend *adkrunner.Runner, classifier adkmodel.LLM, err error) {
	key := o.Key()
	if cached, ok := h.runnerCache.Load(key); ok {
		set := cached.(runnerSet)
		return set.interviewer, set.friend, set.classifier, nil
	}

	llm, err := provider.BuildLLM(h.cfg, o)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("runners for settings: build LLM: %w", err)
	}
	set, err := h.buildRunnerSet(llm, o)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("runners for settings: build runner set: %w", err)
	}
	classLLM, err := provider.BuildLLM(h.cfg, classifierLLMSettings(o))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("runners for settings: build classifier LLM: %w", err)
	}
	set.classifier = classLLM
	h.runnerCache.Store(key, set)
	return set.interviewer, set.friend, set.classifier, nil
}

// BuildSessionContext creates a SessionContext for a given session, for injection into tool calls.
func (h *SessionHandler) BuildSessionContext(presenceID, listenerID, sessionID, role string) tools.SessionContext {
	return tools.SessionContext{
		PresenceID:    presenceID,
		ListenerID:    listenerID,
		SessionID:     sessionID,
		Role:          role,
		Embedder:      h.embedder,
		Conversations: h.conversations,
		MemoromePages: h.memoromePages,
		Onboarding:    h.onboarding,
		MemoromeRoot:  config.MemoromeRoot(),
	}
}

// PresenceDisplayName resolves the donor's display name for presenceID, used
// to address them by name in the session-start continuity brief (see
// BuildSessionBrief). Returns "" (no error) if no presence store was wired
// or the presence has no display name.
func (h *SessionHandler) PresenceDisplayName(ctx context.Context, presenceID string) (string, error) {
	if h.presences == nil {
		return "", nil
	}
	return h.presences.GetDisplayName(ctx, presenceID)
}

// Sessions returns the durable session store, or nil if none was wired.
func (h *SessionHandler) Sessions() data.SessionStore {
	return h.sessions
}

// Traces returns the turn trace store, or nil when otel.store is none.
func (h *SessionHandler) Traces() TraceStore {
	return h.traces
}

// RunnerForRole returns the appropriate default (deployment-config) adk
// runner for the given session role. "donor" → interviewer runner; anything
// else → friend runner (listener default). Prefer RunnersForSettings when a
// session may have per-session model overrides — VoiceSession resolves and
// caches those once at session start rather than calling this per turn.
func (h *SessionHandler) RunnerForRole(role string) *adkrunner.Runner {
	interviewer, friend, _, err := h.RunnersForSettings(provider.LLMSettings{})
	if err != nil {
		// The default runner set is built and cached in NewSessionHandler, so
		// this should never actually hit the build path (and thus never fail).
		slog.Error("RunnerForRole: unexpected error resolving default runners", "err", err)
		return nil
	}
	if role == "donor" {
		return interviewer
	}
	return friend
}

// RunnerForMemorizer creates a separate adk runner for the memorizer
// agent — the background ingest pass described in config/base.yaml's
// pipeline: comment. The memorizer uses a different system prompt (from
// SCHEMA.md), has write tools, and — unlike the realtime interviewer/friend
// runners — is deliberately independent of the realtime reasoning slot: it
// can afford a larger/slower model with high reasoning effort since it runs
// as a background scan rather than in a live voice turn. Pass a zero
// LLMSettings to fall back to the deployment default (cfg.Models.LLMProvider).
func RunnerForMemorizer(
	ctx context.Context,
	cfg *config.Config,
	overrides provider.LLMSettings,
	toolset []adktool.Tool,
	systemPrompt string,
) (*adkrunner.Runner, error) {
	llm, err := provider.BuildLLM(cfg, overrides)
	if err != nil {
		return nil, fmt.Errorf("building memorizer LLM: %w", err)
	}
	providerName := overrides.Provider
	if providerName == "" && cfg != nil && cfg.Models.LLMProvider != "" {
		providerName = cfg.Models.LLMProvider
	}
	if providerName == "" {
		providerName = "ollama-local"
	}
	llm = InstrumentLLM(llm, providerName, overrides.Temperature)

	agent, err := llmagent.New(llmagent.Config{
		Name:        "kodama-memorizer",
		Description: "Memorizer agent — reads sessions, updates compiled memorome pages",
		Model:       llm,
		Instruction: systemPrompt,
		Tools:       toolset,
	})
	if err != nil {
		return nil, fmt.Errorf("building memorizer agent: %w", err)
	}

	runner, err := adkrunner.New(adkrunner.Config{
		AppName:           "kodama-memorizer",
		Agent:             agent,
		SessionService:    adksession.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return nil, fmt.Errorf("building memorizer runner: %w", err)
	}
	return runner, nil
}

func (h *SessionHandler) instrumentLLM(llm adkmodel.LLM, o provider.LLMSettings) adkmodel.LLM {
	providerName := o.Provider
	if providerName == "" && h.cfg != nil && h.cfg.Models.LLMProvider != "" {
		providerName = h.cfg.Models.LLMProvider
	}
	if providerName == "" {
		providerName = "ollama-local"
	}
	return InstrumentLLM(llm, providerName, o.Temperature)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
