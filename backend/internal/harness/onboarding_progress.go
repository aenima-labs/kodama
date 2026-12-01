package harness

import (
	"context"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

// onboardingProgressPayload is the donor-app "onboarding.progress" body.
// When the frontier is a form, or a skippable say-intro whose next node is
// a form, ref/answered/total are set so the app can open the questionnaire
// without waiting for the frontier type itself to become "form".
func onboardingProgressPayload(ctx context.Context, eng *onboarding.Engine, presenceID string) (map[string]any, error) {
	fr, _, ok, err := eng.Frontier(ctx, presenceID)
	if err != nil {
		return nil, err
	}
	// A void entered after the journey ended keeps onboarding complete.
	if !ok || fr.JourneyComplete {
		return map[string]any{
			"type":     "onboarding.progress",
			"complete": true,
		}, nil
	}
	payload := map[string]any{
		"type":      "onboarding.progress",
		"complete":  false,
		"section":   fr.Section,
		"node_id":   fr.Top.ID,
		"node_type": fr.Top.Type,
		"goal":      fr.Top.Goal,
	}
	if form, formOK, err := eng.CurrentForm(ctx, presenceID); err == nil && formOK {
		payload["answered"] = form.Answered
		payload["total"] = form.Total
		payload["ref"] = form.Ref
	}
	return payload, nil
}

// publishOnboardingProgress tells the donor app where onboarding is, so it
// can open the questionnaire when that stage is reached. A frontier lookup
// failure is logged and swallowed: the display is informational.
func (vs *VoiceSession) publishOnboardingProgress(ctx context.Context) {
	if vs == nil || vs.role != "donor" {
		return
	}
	sc := vs.sessionContext()
	if sc.Onboarding == nil {
		return
	}
	payload, err := onboardingProgressPayload(ctx, sc.Onboarding, vs.presenceID)
	if err != nil {
		slog.Warn("onboarding progress: frontier lookup failed", "err", err)
		return
	}
	vs.publishJSON(payload)
}
