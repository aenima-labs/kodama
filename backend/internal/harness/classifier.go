package harness

import (
	"context"

	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func (vs *VoiceSession) classifyQuestionnaire(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.questionnaire", prompts.ClassifierQuestionnaire, "transcript", text, func(verdict string) any {
		return map[string]any{"respond": questionnaireClassifierWantsReply(verdict)}
	})
}

func (vs *VoiceSession) classifyUncitedClaim(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.uncited-claim", prompts.ClassifierUncitedClaim, "reply", text, func(verdict string) any {
		return map[string]any{"clear": uncitedReplyIsClear(verdict)}
	})
}

func (vs *VoiceSession) classifyAddressing(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.addressing", prompts.ClassifierAddressing, "transcript", text, func(verdict string) any {
		return map[string]any{"respond": addressingWantsReply(verdict)}
	})
}

func (vs *VoiceSession) classifyTurnComplete(ctx context.Context, text string) (string, error) {
	return vs.classifyGoal(ctx, "kodama.classifier.turn-complete", prompts.ClassifierTurnComplete, "transcript", text, func(verdict string) any {
		return map[string]any{"complete": turnIsComplete(verdict)}
	})
}

func (vs *VoiceSession) classifySettings(ctx context.Context, text, listenMode string) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.settings", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := settingsClassifierPrompt(listenMode)
	if err != nil {
		return "", err
	}
	return vs.finishClassify(ctx, span, prompt, "transcript", text, func(verdict string) any {
		return settingsSpanResult(parseSettingsCommand(verdict))
	})
}

func (vs *VoiceSession) classifyGoal(ctx context.Context, spanName, promptName, inputKey, text string, decide func(string) any) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, spanName, trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(promptName)
	if err != nil {
		return "", err
	}
	return vs.finishClassify(ctx, span, prompt, inputKey, text, decide)
}

func (vs *VoiceSession) finishClassify(ctx context.Context, span trace.Span, prompt, inputKey, text string, decide func(string) any) (string, error) {
	verdict, err := vs.runClassifier(ctx, prompt, text)
	if verdict != "" {
		span.SetAttributes(attribute.String("kodama.classifier.verdict", verdict))
	}
	var output any
	if err == nil {
		output = decide(verdict)
	}
	telemetry.AttachIO(ctx, map[string]any{inputKey: text}, output)
	return verdict, err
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
