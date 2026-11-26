package harness

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	adkrunner "google.golang.org/adk/v2/runner"

	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/telemetry"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// A speculation is a listener reply started before the turn is dispatched.
//
// processTurn starts one as soon as a speech chunk is transcribed, with the
// text the turn would carry if it were dispatched now (pending + chunk). It
// runs while the addressing and end-of-turn gates decide, and, when the
// speaker paused mid-thought, while Kodama waits for the rest. respondToTurn
// adopts it when the dispatched text is exactly the speculated text; any
// other outcome (more speech, not addressed, failure) drops it. With batch
// STT that comparison is exact: a later chunk changes the text, so the
// speculation restarts with the new candidate. A streaming STT would feed
// partials through the same call.
//
// It runs on a fork of the live ADK session (adk_fork.go), so history only
// changes on adoption. Tool callbacks are held and replayed on adoption, so
// a dropped reply publishes nothing. The listener's tools only read
// (memorome, recall, cite, abstain); donor sessions never speculate because
// the onboarding tools write state.
type speculation struct {
	text    string
	forkKey string
	cancel  context.CancelFunc
	started time.Time
	done    chan struct{}

	// Written by run before done closes.
	out      TurnOutcome
	err      error
	baseLen  int
	finished time.Time
	// recall is the recall record of the speculative reply, and collectMs
	// the time its working memory took to assemble, waiting recall included.
	recall    *RecallTrace
	collectMs int64

	mu     sync.Mutex
	tools  []heldTool
	onLive func(name string)
}

// heldTool is one tool callback the speculative run made.
type heldTool struct {
	name   string
	args   map[string]any
	reveal bool
}

func (s *speculation) holdTool(name string, args map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = append(s.tools, heldTool{name: name, args: args})
	if s.onLive != nil {
		s.onLive(name)
	}
}

func (s *speculation) holdReveal(args map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = append(s.tools, heldTool{name: "show_on_screen", args: args, reveal: true})
}

// watch calls live for every tool the run has called and will call, so a
// filler plan hears about a lookup that started before dispatch.
func (s *speculation) watch(live func(name string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLive = live
	for _, t := range s.tools {
		if !t.reveal {
			live(t.name)
		}
	}
}

// replay delivers the held callbacks, in order, once the reply is adopted.
func (s *speculation) replay(onTool func(string, map[string]any), onReveal func(map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLive = nil
	for _, t := range s.tools {
		switch {
		case t.reveal && onReveal != nil:
			onReveal(t.args)
		case !t.reveal && onTool != nil:
			onTool(t.name, t.args)
		}
	}
}

func (s *speculation) isDone() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (vs *VoiceSession) speculationEnabled() bool {
	return vs.deps.Voice.Speculate && !vs.textMode && vs.role != "donor" &&
		vs.deps.Handler != nil && vs.deps.Handler.sessionSvc != nil
}

// speculate makes sure a reply for text is being prepared, replacing one for
// different text. Called on the Run goroutine.
func (vs *VoiceSession) speculate(ctx context.Context, text string) {
	if text == "" || !vs.speculationEnabled() {
		return
	}
	vs.specMu.Lock()
	defer vs.specMu.Unlock()
	if vs.spec != nil && vs.spec.text == text {
		return
	}
	vs.dropSpeculationLocked("superseded by a new candidate")

	// Snapshot everything owned by the Run goroutine before going async.
	req := vs.turnRequest(text)
	sc := vs.sessionContext()
	runner := vs.runnerForRole(vs.role)
	ref := vs.promptRef()
	parent := ctx
	if vs.turnCtx != nil {
		parent = vs.turnCtx
	}

	specCtx, cancel := context.WithTimeout(ctx, llmRunTimeout(false))
	_, span := telemetry.Tracer().Start(parent, "kodama.speculation", trace.WithAttributes(
		attribute.String("kodama.operation", "speculation"),
		attribute.Int("user_chars", len(text)),
	))
	specCtx = trace.ContextWithSpan(specCtx, span)

	s := &speculation{
		text:    text,
		forkKey: fmt.Sprintf("%s~spec-%d", vs.sessionID, time.Now().UnixNano()),
		cancel:  cancel,
		started: time.Now(),
		done:    make(chan struct{}),
	}
	vs.spec = s
	slog.Info("speculation started", "session", vs.sessionID, "chars", len(text))
	go vs.runSpeculation(specCtx, s, span, req, sc, runner, ref)
}

func (vs *VoiceSession) runSpeculation(ctx context.Context, s *speculation, span trace.Span,
	req promptctx.Request, sc tools.SessionContext, runner *adkrunner.Runner, ref PromptRef) {
	defer close(s.done)
	defer span.End()
	defer func() {
		s.finished = time.Now()
		if s.err != nil && !errors.Is(s.err, context.Canceled) {
			telemetry.Fail(span, s.err)
		}
	}()

	collectStart := time.Now()
	mat, recallTrace, err := collectTurnFrom(ctx, sc, req, promptctx.KindLive, vs.systemSource, vs.recall)
	if err != nil {
		s.err = err
		return
	}
	s.recall = recallTrace
	s.collectMs = time.Since(collectStart).Milliseconds()
	base, err := forkADKSession(ctx, vs.deps.Handler.sessionSvc, adkAppForRole(vs.role), vs.sessionID, s.forkKey)
	if err != nil {
		s.err = err
		return
	}
	s.baseLen = base
	s.out, s.err = RunTextTurn(ctx, TextTurnParams{
		Runner:            runner,
		SessionContext:    sc,
		UserText:          s.text,
		ADKUserKey:        "recipient",
		ADKSessionKey:     s.forkKey,
		EnforceProvenance: vs.role != "donor",
		OnReveal:          s.holdReveal,
		OnTool:            s.holdTool,
		Mat:               mat,
		PromptRef:         ref,
		TextCitePages:     recallTrace.loaded(),
	})
	span.SetAttributes(attribute.Int64("kodama.speculation.ms", time.Since(s.started).Milliseconds()))
}

// dropSpeculation cancels and forgets the current speculation, if any.
func (vs *VoiceSession) dropSpeculation(reason string) {
	vs.specMu.Lock()
	defer vs.specMu.Unlock()
	vs.dropSpeculationLocked(reason)
}

func (vs *VoiceSession) dropSpeculationLocked(reason string) {
	s := vs.spec
	if s == nil {
		return
	}
	vs.spec = nil
	vs.discardSpeculation(s, reason)
}

// discardSpeculation cancels s and deletes its fork once the run returns.
func (vs *VoiceSession) discardSpeculation(s *speculation, reason string) {
	s.cancel()
	slog.Info("speculation dropped", "session", vs.sessionID, "reason", reason,
		"age_ms", time.Since(s.started).Milliseconds())
	svc := vs.deps.Handler.sessionSvc
	app := adkAppForRole(vs.role)
	go func() {
		<-s.done
		if err := dropADKFork(context.Background(), svc, app, s.forkKey); err != nil {
			slog.Warn("drop speculation fork", "session", vs.sessionID, "err", err)
		}
	}()
}

// speculationFor returns the speculation running for exactly text, or nil.
// It stays the session's: takeSpeculation still hands it over.
func (vs *VoiceSession) speculationFor(text string) *speculation {
	vs.specMu.Lock()
	defer vs.specMu.Unlock()
	if vs.spec != nil && vs.spec.text == text {
		return vs.spec
	}
	return nil
}

// takeSpeculation hands over the speculation prepared for exactly text, or
// returns nil and drops whatever was prepared for other text.
func (vs *VoiceSession) takeSpeculation(text string) *speculation {
	vs.specMu.Lock()
	defer vs.specMu.Unlock()
	s := vs.spec
	if s == nil {
		return nil
	}
	vs.spec = nil
	if s.text != text {
		vs.discardSpeculation(s, "dispatched text differs")
		return nil
	}
	return s
}

// adoptSpeculation waits for s and makes its reply this turn's. adopted is
// false when the speculation failed or its fork went stale: the caller then
// runs the reply normally. err is set only when ctx ended first (speech
// started again, or the turn timed out).
func (vs *VoiceSession) adoptSpeculation(ctx context.Context, s *speculation, fillers *fillerPlan,
	onTool func(string, map[string]any), onReveal func(map[string]any)) (out TurnOutcome, adopted bool, err error) {
	headStart := time.Since(s.started)
	readyAtDispatch := s.isDone()
	if !readyAtDispatch {
		s.watch(fillers.onTool)
		select {
		case <-s.done:
		case <-ctx.Done():
			vs.discardSpeculation(s, "turn cancelled while waiting")
			return TurnOutcome{}, false, ctx.Err()
		}
	}
	if s.err != nil {
		vs.discardSpeculation(s, "speculative run failed: "+s.err.Error())
		return TurnOutcome{}, false, nil
	}
	if err := adoptADKFork(ctx, vs.deps.Handler.sessionSvc, adkAppForRole(vs.role), vs.sessionID, s.forkKey, s.baseLen); err != nil {
		vs.discardSpeculation(s, "adopt failed: "+err.Error())
		return TurnOutcome{}, false, nil
	}
	s.replay(onTool, onReveal)
	slog.Info("speculation adopted", "session", vs.sessionID,
		"head_start_ms", headStart.Milliseconds(),
		"llm_total_ms", s.out.LLMTotalMs, "ready_at_dispatch", readyAtDispatch)
	return s.out, true, nil
}
