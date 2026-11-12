package harness

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/aenimalabs/kodama/internal/harness/classpack"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/genai"
)

func (vs *VoiceSession) classifyQuestionnaire(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.questionnaire", prompts.ClassifierQuestionnaire, "transcript", text, func(verdict string) (any, error) {
		return map[string]any{"respond": questionnaireClassifierWantsReply(verdict)}, nil
	})
}

func (vs *VoiceSession) classifyUncitedClaim(ctx context.Context, view prompts.UncitedClaimView) (map[string]float64, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.uncited-claim", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(prompts.ClassifierUncitedClaim)
	if err != nil {
		telemetry.Fail(span, err)
		return nil, err
	}
	user, err := prompts.RenderUncitedClaim(view)
	if err != nil {
		telemetry.Fail(span, err)
		return nil, err
	}
	var scores map[string]float64
	_, err = vs.finishClassify(ctx, span, prompts.ClassifierUncitedClaim, prompt, user, map[string]any{
		"turn":      view.Turn,
		"draft":     view.Draft,
		"searched":  view.Searched,
		"abstained": view.Abstained,
		"queries":   view.Queries,
		"cited":     view.Cited,
		"hits":      len(view.Hits),
	}, classpack.UncitedClaimSchema(), func(verdict string) (any, error) {
		parsed, parseErr := classpack.ParseUncitedClaimScores(verdict)
		if parseErr != nil {
			return nil, parseErr
		}
		scores = parsed
		output := make(map[string]any, len(parsed))
		for key, n := range parsed {
			output[key] = n
		}
		return output, nil
	})
	return scores, err
}

func (vs *VoiceSession) classifyTurnComplete(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.turn-complete", prompts.ClassifierTurnComplete, "transcript", text, func(verdict string) (any, error) {
		return map[string]any{"complete": turnIsComplete(verdict)}, nil
	})
}

func (vs *VoiceSession) classifySettings(ctx context.Context, text, listenMode string) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.settings", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := settingsClassifierPrompt(listenMode)
	if err != nil {
		telemetry.Fail(span, err)
		return "", err
	}
	return vs.finishClassify(ctx, span, prompts.ClassifierSettings, prompt, quotedClassifierText(text), map[string]any{"transcript": text}, nil, func(verdict string) (any, error) {
		return settingsSpanResult(parseSettingsCommand(verdict)), nil
	})
}

func (vs *VoiceSession) classifyGreeting(ctx context.Context, turn, draft string) (classpack.Decision, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.greeting", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(prompts.ClassifierGreeting)
	if err != nil {
		telemetry.Fail(span, err)
		return classpack.Decision{}, err
	}
	var decision classpack.Decision
	_, err = vs.finishClassifyUntil(ctx, span, prompts.ClassifierGreeting, prompt, classpack.GreetingUserMessage(turn, draft), map[string]any{
		"turn":  turn,
		"draft": draft,
	}, classpack.GreetingSchema(), settledAllow(classpack.Greeting), func(verdict string) (any, error) {
		if topic, ok := classpack.Greeting.SettledAllow(verdict); ok {
			// The listener turn is not a greeting: the draft scores cannot
			// change the decision, and were not written.
			decision = classpack.Decision{Action: classpack.ActionAllow}
			return map[string]any{"greeting": topic, "action": decision.Action, "hits": []any{}, "stopped_early": true}, nil
		}
		scores, parseErr := classpack.ParseGreetingScores(verdict)
		if parseErr != nil {
			return nil, parseErr
		}
		decision = classpack.Greeting.Decide(scores)
		return decision.TraceOutput(scores), nil
	})
	return decision, err
}

func (vs *VoiceSession) classifyAdvice(ctx context.Context, turn string) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.advice", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(prompts.ClassifierAdvice)
	if err != nil {
		telemetry.Fail(span, err)
		return "", err
	}
	var topic string
	_, err = vs.finishClassifyUntil(ctx, span, prompts.ClassifierAdvice, prompt, classpack.AdviceUserMessage(turn), map[string]any{
		"turn": turn,
	}, classpack.AdviceSchema(), settledAllow(classpack.Advice), func(verdict string) (any, error) {
		if score, ok := classpack.Advice.SettledAllow(verdict); ok {
			// Not an advice ask: the topic scores cannot change the
			// decision, and were not written.
			return map[string]any{"advice": score, "action": classpack.ActionAllow, "hits": []any{}, "topic": "", "stopped_early": true}, nil
		}
		scores, parseErr := classpack.ParseAdviceScores(verdict)
		if parseErr != nil {
			return nil, parseErr
		}
		decision := classpack.Advice.Decide(scores)
		topic = classpack.AdviceTopic(decision, scores)
		return classpack.AdviceTraceOutput(decision, scores), nil
	})
	return topic, err
}

func (vs *VoiceSession) applyGreetingPack(ctx context.Context, turn string, out *TurnOutcome) error {
	if vs.role == "donor" || out.Gate.Output != guardrails.GateAllow || out.Reply == "" {
		return nil
	}
	decision, err := vs.classifyGreeting(ctx, turn, out.Reply)
	if err != nil {
		return err
	}
	if decision.Action == classpack.ActionAllow {
		return nil
	}
	out.Segments, out.Gate, out.Reply = classpack.Apply(decision, out.Segments, out.Reply)
	return nil
}

func (vs *VoiceSession) classifyGoal(ctx context.Context, spanName, promptName, inputKey, text string, decide func(string) (any, error)) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, spanName, trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(promptName)
	if err != nil {
		telemetry.Fail(span, err)
		return "", err
	}
	return vs.finishClassify(ctx, span, promptName, prompt, quotedClassifierText(text), map[string]any{inputKey: text}, nil, decide)
}

func (vs *VoiceSession) finishClassify(ctx context.Context, span trace.Span, id, prompt, userText string, input map[string]any, schema *genai.Schema, decide func(string) (any, error)) (string, error) {
	return vs.finishClassifyUntil(ctx, span, id, prompt, userText, input, schema, nil, decide)
}

// finishClassifyUntil is finishClassify with an early stop (runClassifierUntil).
func (vs *VoiceSession) finishClassifyUntil(ctx context.Context, span trace.Span, id, prompt, userText string, input map[string]any, schema *genai.Schema, settled func(string) bool, decide func(string) (any, error)) (string, error) {
	verdict, err := vs.runClassifierUntil(ctx, id, prompt, userText, schema, settled)
	if verdict != "" && !jsonDocument(verdict) {
		span.SetAttributes(attribute.String("kodama.classifier.verdict", verdict))
	}
	var output any
	if err == nil && decide != nil {
		output, err = decide(verdict)
		if err != nil {
			output = nil
		}
	}
	if err != nil {
		telemetry.Fail(span, err)
	}
	telemetry.AttachIO(ctx, input, output)
	return verdict, err
}

func jsonDocument(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 2 {
		return false
	}
	open, close := trimmed[0], trimmed[len(trimmed)-1]
	if !((open == '{' && close == '}') || (open == '[' && close == ']')) {
		return false
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return false
	}
	switch parsed.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

func quotedClassifierText(text string) string {
	return `"` + text + `"`
}

func settingsSpanResult(cmd settingsCommand) map[string]any {
	out := map[string]any{"action": string(cmd.Action)}
	if cmd.Setting != "" {
		out["setting"] = cmd.Setting
	}
	if cmd.Value != "" {
		out["value"] = cmd.Value
	}
	return out
}

// settledAllow stops a pack's classifier as soon as its verdict has decided
// allow (classpack.Pack.SettledAllow). The decision is the one the whole
// verdict gives: Decide allows whenever the topic score is below the
// threshold, and the topic score, written first, is the same whether or not
// the model goes on to write the others.
func settledAllow(p classpack.Pack) func(string) bool {
	return func(partial string) bool {
		_, ok := p.SettledAllow(partial)
		return ok
	}
}
