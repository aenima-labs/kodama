// Package harness wires adk-go into the Kodama voice session loop.
package harness

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/model"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/recall"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/google/uuid"
	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	adkrunner "google.golang.org/adk/v2/runner"
	adksession "google.golang.org/adk/v2/session"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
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
	// RecallLevels are recall implementations beyond level 0, by level
	// (internal/recall). Level 0, the fused search, is always wired from
	// MemoromePages and Embedder. A presence that asks for a level missing
	// here gets no pages and an error on its turn record.
	RecallLevels map[int]recall.Recaller
}

// runnerSet holds one built adk-go runner per Kodama role.
type runnerSet struct {
	interviewer *adkrunner.Runner // donor role: Kodama as interviewer
	friend      *adkrunner.Runner // listener role: Kodama as grounded friend
}

// SessionHandler processes incoming session-start NATS messages.
type SessionHandler struct {
	cfg *config.Config
	nc  *nats.Conn
	js  jetstream.JetStream

	// interviewerTools/friendTools are shared across every runner set — only
	// the underlying LLM differs per session settings. System instruction is
	// empty on the runner. materializeBeforeModel writes the presence file
	// and the briefing onto every model call.
	interviewerTools []adktool.Tool
	friendTools      []adktool.Tool

	// runnerCache holds one runnerSet per distinct LLM selection (keyed by
	// provider.LLMSettings.Key()), built lazily on first use by a
	// session with that settings key and reused by later sessions with the
	// same key. Building a runner set is cheap (no network I/O) but keeping a
	// cache avoids doing it on every single turn.
	runnerCache sync.Map // string -> runnerSet

	// classifierCache holds one stateless gate client per classifier settings
	// key. The presence realtime slot is not a key.
	classifierCache sync.Map // string -> adkmodel.LLM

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

	// recaller is memorome recall by level, shared by every session's
	// waiting recall and background jobs (recall_placement.go).
	recaller *recall.Levels
}

// NewSessionHandler builds the adk-go runners for both Kodama roles.
func NewSessionHandler(_ context.Context, deps Deps) (*SessionHandler, error) {
	cfg := deps.Config
	if err := cfg.Models.ValidateClassifiers(); err != nil {
		return nil, fmt.Errorf("session handler: %w", err)
	}

	llm, err := provider.BuildLLM(cfg, provider.LLMSettings{})
	if err != nil {
		return nil, fmt.Errorf("session handler: build LLM: %w", err)
	}

	// --- Shared tools for the listener (friend) runner ---

	memoromeSearchTool, err := tools.New(
		tools.Config{
			Name:        "memorome_search",
			Description: "Search compiled memorome pages. Default subject is the donor's life (never compiled/kodama/). Pass subject=kodama to search Kodama's compiled memory of listener conversations. Optional filters narrow the search, so leave them out unless the question calls for one: tags (a page must carry all of them), folder (such as compiled/events/) and min_importance (1 low, 2 medium, 3 high). Returns path, metadata, a matched excerpt with byte offsets into the page body, and a relevance score. Always call this (donor subject) before making a factual claim about the person's life.",
		},
		tools.MemoromeSearch,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_search tool: %w", err)
	}

	memoromeReadTool, err := tools.New(
		tools.Config{
			Name:        "memorome_read",
			Description: "Read a compiled memorome page by its path. Returns the body and the page metadata. The body does not include front matter.",
		},
		tools.MemoromeRead,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_read tool: %w", err)
	}

	memoromeListTool, err := tools.New(
		tools.Config{
			Name:        "memorome_list",
			Description: "List compiled memorome pages under a folder prefix, e.g. compiled/entities/. Use to browse available pages.",
		},
		tools.MemoromeList,
	)
	if err != nil {
		return nil, fmt.Errorf("building memorome_list tool: %w", err)
	}

	memoromeNeighborsAdkTool, err := tools.New(
		tools.Config{
			Name:        memoromeNeighborsTool,
			Description: tools.MemoromeNeighborsDescription,
		},
		tools.MemoromeNeighbors,
	)
	if err != nil {
		return nil, fmt.Errorf("building %s tool: %w", memoromeNeighborsTool, err)
	}

	recallListenerTool, err := tools.New(
		tools.Config{
			Name:        "recall_listener",
			Description: "Search past conversation turns for things the listener has shared. Use to recall the listener's name, location, or other facts they mentioned.",
		},
		tools.RecallListener,
	)
	if err != nil {
		return nil, fmt.Errorf("building recall_listener tool: %w", err)
	}

	recentTurnsTool, err := tools.New(
		tools.Config{
			Name:        "recent_turns",
			Description: "Return the most recent k conversation turns with this listener.",
		},
		tools.RecentTurns,
	)
	if err != nil {
		return nil, fmt.Errorf("building recent_turns tool: %w", err)
	}

	citeTool, err := tools.New(
		tools.Config{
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

	abstainTool, err := tools.New(
		tools.Config{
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
	onboardingRecordTool, err := tools.New(
		tools.Config{
			Name:        "onboarding_record",
			Description: "Record a fact learned from the donor during onboarding (e.g. their preferred name, or consent). Use only fact keys mentioned in the ONBOARDING STATE briefing.",
		},
		tools.OnboardingRecord,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_record tool: %w", err)
	}

	onboardingCompleteTool, err := tools.New(
		tools.Config{
			Name:        "onboarding_complete_node",
			Description: "Mark the current onboarding step complete once its goal has genuinely been covered in conversation. Only the step named in the ONBOARDING STATE briefing (or an on-request step you just answered) may be completed.",
		},
		tools.OnboardingCompleteNode,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_complete_node tool: %w", err)
	}

	onboardingEnterTool, err := tools.New(
		tools.Config{
			Name:        "onboarding_enter_node",
			Description: "Start an on-request step the donor asked for, such as a part of their life listed in the VOIDS briefing (node_id \"void.<id>\"). It becomes the current step until onboarding_complete_node or onboarding_skip_node closes it.",
		},
		tools.OnboardingEnterNode,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_enter_node tool: %w", err)
	}

	onboardingSkipTool, err := tools.New(
		tools.Config{
			Name:        "onboarding_skip_node",
			Description: "Skip the current onboarding step if the donor doesn't want to engage with it. Only allowed for steps marked skippable in the ONBOARDING STATE briefing.",
		},
		tools.OnboardingSkipNode,
	)
	if err != nil {
		return nil, fmt.Errorf("building onboarding_skip_node tool: %w", err)
	}

	onboardingAnswerTool, err := tools.New(
		tools.Config{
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
			onboardingRecordTool, onboardingEnterTool, onboardingCompleteTool, onboardingSkipTool, onboardingAnswerTool,
		},
		// --- Friend role (listener) ---
		// Kodama acts as a warm friend who knew the person well.
		// Speaks ABOUT the donor in third person — never as the donor.
		// memorome_neighbors reaches a request only when the presence turns
		// it on (withholdOptInTools). The interviewer does not get it.
		friendTools: []adktool.Tool{
			memoromeSearchTool, memoromeReadTool, memoromeListTool, memoromeNeighborsAdkTool,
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
	fused := recall.Fused{Pages: deps.MemoromePages}
	if deps.Embedder != nil {
		fused.Embedder = deps.Embedder
	}
	h.recaller = recall.NewLevels(fused)
	for level, r := range deps.RecallLevels {
		h.recaller.Register(level, r)
	}
	slog.Info("recall levels", "available", h.recaller.Available())

	defaultRunners, err := h.buildRunnerSet(llm, provider.LLMSettings{})
	if err != nil {
		return nil, fmt.Errorf("building default runner set: %w", err)
	}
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
			// Before the history trim, which counts what this leaves.
			heardRepliesBeforeModel(),
			materializeBeforeModel("interviewer"),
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
			// Before the history trim, which counts what this leaves.
			heardRepliesBeforeModel(),
			materializeBeforeModel("friend"),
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

// RunnersForSettings returns the interviewer and friend runners for the given
// per-session realtime-reasoning settings, building and caching a new
// LLM/runner set the first time a given settings key is seen. Pass a zero
// LLMSettings to get the deployment-default LLM. Classifier clients are not
// part of this set; see ClassifierClient.
func (h *SessionHandler) RunnersForSettings(o provider.LLMSettings) (interviewer, friend *adkrunner.Runner, err error) {
	key := o.Key()
	if cached, ok := h.runnerCache.Load(key); ok {
		set := cached.(runnerSet)
		return set.interviewer, set.friend, nil
	}

	llm, err := provider.BuildLLM(h.cfg, o)
	if err != nil {
		return nil, nil, fmt.Errorf("runners for settings: build LLM: %w", err)
	}
	set, err := h.buildRunnerSet(llm, o)
	if err != nil {
		return nil, nil, fmt.Errorf("runners for settings: build runner set: %w", err)
	}
	h.runnerCache.Store(key, set)
	return set.interviewer, set.friend, nil
}

// ClassifierClient returns the stateless model for one classifier id.
// Settings come from models.classifiers, not from the presence realtime slot.
func (h *SessionHandler) ClassifierClient(id string) (adkmodel.LLM, provider.LLMSettings, error) {
	settings, err := h.classifierSettings(id)
	if err != nil {
		return nil, provider.LLMSettings{}, err
	}
	if cached, ok := h.classifierCache.Load(settings.Key()); ok {
		return cached.(adkmodel.LLM), settings, nil
	}
	// A gate is tuned for its own model, so it does not fall back to the
	// deployment's llm_fallback_provider.
	cfg := *h.cfg
	cfg.Models.LLMFallbackProvider = ""
	llm, err := provider.BuildLLM(&cfg, settings)
	if err != nil {
		return nil, settings, fmt.Errorf("classifier %s: %w", id, err)
	}
	actual, _ := h.classifierCache.LoadOrStore(settings.Key(), llm)
	return actual.(adkmodel.LLM), settings, nil
}

func (h *SessionHandler) classifierSettings(id string) (provider.LLMSettings, error) {
	if h.cfg == nil {
		return provider.LLMSettings{}, fmt.Errorf("classifier %s: config is missing", id)
	}
	block, err := h.cfg.Models.Classifier(id)
	if err != nil {
		return provider.LLMSettings{}, err
	}
	retries := block.RetryLimit()
	return provider.LLMSettings{
		Provider:       block.Provider,
		Model:          block.Model,
		Temperature:    block.Temperature,
		MaxTokens:      block.MaxTokens,
		TopP:           block.TopP,
		ThinkingMode:   block.ThinkingMode,
		ThinkingEffort: block.ThinkingEffort,
		ThinkingBudget: block.ThinkingBudget,
		MaxRetries:     &retries,
	}, nil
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

// PresenceDisplayName resolves the name to address the donor by in the
// session-start continuity brief (see BuildSessionBrief): the name they
// gave onboarding (preferred_name) when there is one, else the presence's
// display name. Returns "" (no error) if neither is known.
func (h *SessionHandler) PresenceDisplayName(ctx context.Context, presenceID string) (string, error) {
	if h.onboarding != nil {
		facts, err := h.onboarding.Facts(ctx, presenceID)
		if err != nil {
			return "", err
		}
		if name := strings.TrimSpace(facts["preferred_name"]); name != "" {
			return name, nil
		}
	}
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

// StoreGuardedReply replaces the last model text in the ADK session with the
// reply that passed the output gate. The next turn's history is that reply.
func (h *SessionHandler) StoreGuardedReply(ctx context.Context, role, sessionID, reply string) error {
	if h == nil || h.sessionSvc == nil || sessionID == "" {
		return nil
	}
	app := "kodama-listener"
	if role == "donor" {
		app = "kodama-donor"
	}
	resp, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{
		AppName:   app,
		UserID:    "recipient",
		SessionID: sessionID,
	})
	if err != nil {
		return fmt.Errorf("guarded reply: %w", err)
	}
	if resp == nil || resp.Session == nil || resp.Session.Events() == nil {
		return fmt.Errorf("guarded reply: session %s has no events", sessionID)
	}
	events := resp.Session.Events()
	for i := events.Len() - 1; i >= 0; i-- {
		ev := events.At(i)
		if ev == nil || ev.Content == nil {
			continue
		}
		if ev.Content.Role != genai.RoleModel && ev.Content.Role != "model" {
			continue
		}
		if !contentHasText(ev.Content) {
			continue
		}
		ev.Content.Parts = replaceModelText(ev.Content.Parts, reply)
		return nil
	}
	return nil
}

// AppendScriptedExchange appends a human utterance and a reply to the
// model's conversation history for a session, creating the history when
// the session has had no turn yet. Later turns see the pair as an ordinary
// earlier exchange.
func (h *SessionHandler) AppendScriptedExchange(ctx context.Context, role, sessionID, user, reply string) error {
	if h == nil || h.sessionSvc == nil || sessionID == "" {
		return nil
	}
	app, author := "kodama-listener", "kodama-friend"
	if role == "donor" {
		app, author = "kodama-donor", "kodama-interviewer"
	}
	var sess adksession.Session
	got, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: app, UserID: "recipient", SessionID: sessionID})
	switch {
	case err == nil:
		sess = got.Session
	case errors.Is(err, adksession.ErrNotFound):
		created, cerr := h.sessionSvc.Create(ctx, &adksession.CreateRequest{AppName: app, UserID: "recipient", SessionID: sessionID})
		if cerr != nil {
			return fmt.Errorf("scripted exchange: %w", cerr)
		}
		sess = created.Session
	default:
		return fmt.Errorf("scripted exchange: %w", err)
	}
	invocation := "scripted-" + uuid.NewString()
	for _, part := range []struct{ author, role, text string }{
		{"user", genai.RoleUser, user},
		{author, genai.RoleModel, reply},
	} {
		ev := adksession.NewEvent(ctx, invocation)
		ev.Author = part.author
		ev.Content = genai.NewContentFromText(part.text, genai.Role(part.role))
		if err := h.sessionSvc.AppendEvent(ctx, sess, ev); err != nil {
			return fmt.Errorf("scripted exchange: %w", err)
		}
	}
	return nil
}

func contentHasText(c *genai.Content) bool {
	for _, p := range c.Parts {
		if p != nil && p.Text != "" && p.FunctionCall == nil && p.FunctionResponse == nil {
			return true
		}
	}
	return false
}

func replaceModelText(parts []*genai.Part, reply string) []*genai.Part {
	out := make([]*genai.Part, 0, len(parts))
	replaced := false
	for _, p := range parts {
		if p == nil {
			continue
		}
		if p.Text != "" && p.FunctionCall == nil && p.FunctionResponse == nil {
			if replaced {
				continue
			}
			replaced = true
			if reply == "" {
				continue
			}
			p.Text = reply
			out = append(out, p)
			continue
		}
		out = append(out, p)
	}
	return out
}

// RunnerForRole returns the appropriate default (deployment-config) adk
// runner for the given session role. "donor" → interviewer runner; anything
// else → friend runner (listener default). Prefer RunnersForSettings when a
// session may have per-session model overrides — VoiceSession resolves and
// caches those once at session start rather than calling this per turn.
func (h *SessionHandler) RunnerForRole(role string) *adkrunner.Runner {
	interviewer, friend, err := h.RunnersForSettings(provider.LLMSettings{})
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
