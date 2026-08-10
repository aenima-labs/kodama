package harness

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
)

// turnAssemblerBudget is the total character budget for everything injected
// at session start (session brief + onboarding state) — kept small so the
// synthetic speak-first prompt stays well inside the model's effective
// context regardless of provider.
const turnAssemblerBudget = 1400

// perTurnOnboardingBudget is the character budget for the onboarding-state
// block re-injected on every donor turn (see respondToTurn) — deliberately
// smaller than the session-start budget since this cost is paid every turn,
// not once.
const perTurnOnboardingBudget = 500

// briefContribution wraps the existing, unmodified BuildSessionBrief (see
// brief.go) as a promptctx.Contribution — the migration this package's
// worklog entry describes is behavioural, not a rewrite: BuildSessionBrief
// and brief_test.go are untouched, this is purely an adapter.
type briefContribution struct {
	sc        tools.SessionContext
	role      string
	donorName string
}

func (b briefContribution) Name() string     { return "session_brief" }
func (b briefContribution) Priority() int    { return 100 }
func (b briefContribution) Render(ctx context.Context, budget int) (string, error) {
	text := BuildSessionBrief(ctx, b.sc, b.role, b.donorName)
	return tools.TruncateExcerpt(text, budget), nil
}

// onboardingContribution renders the donor onboarding graph's current
// frontier as a compact, non-LLM block — the second contribution alongside
// the session brief, and the one that changes mid-session (see
// perTurnOnboardingBudget's use in respondToTurn). Only meaningful for the
// donor/interviewer role; sc.Onboarding is nil for listener sessions and
// Render degrades to "" rather than erroring.
type onboardingContribution struct {
	sc tools.SessionContext
}

func (o onboardingContribution) Name() string  { return "onboarding_state" }
func (o onboardingContribution) Priority() int { return 90 }

func (o onboardingContribution) Render(ctx context.Context, budget int) (string, error) {
	if o.sc.Onboarding == nil {
		return "", nil
	}
	fr, _, ok, err := o.sc.Onboarding.Frontier(ctx, o.sc.PresenceID)
	if err != nil {
		return "", fmt.Errorf("onboarding contribution: %w", err)
	}
	if !ok {
		// Onboarding has run to completion for this presence — nothing to
		// inject; the interviewer prompt's ordinary open-ended behaviour
		// takes over entirely.
		return "", nil
	}

	var b strings.Builder
	b.WriteString("ONBOARDING STATE (never read this aloud, never say \"onboarding\" or \"section\" out loud — use this only to decide what to bring up next):\n")
	fmt.Fprintf(&b, "- Current step goal: %s\n", strings.TrimSpace(fr.Top.Goal))
	if len(fr.Top.MustCover) > 0 {
		fmt.Fprintf(&b, "  Should naturally touch on: %s\n", strings.Join(fr.Top.MustCover, "; "))
	}
	if fr.Top.Skippable {
		b.WriteString("  This step may be skipped if the donor isn't interested.\n")
	}
	if len(fr.OnRequest) > 0 {
		var names []string
		for _, n := range fr.OnRequest {
			names = append(names, strings.TrimSpace(n.Goal))
		}
		fmt.Fprintf(&b, "- If the donor asks about it, you may also: %s\n", strings.Join(names, "; "))
	}
	b.WriteString("- When the step's goal has genuinely been covered, call onboarding_complete_node. If the donor wants to skip a skippable step, call onboarding_skip_node. Never call either for a step that isn't the one described above.\n")

	return tools.TruncateExcerpt(b.String(), budget), nil
}

// buildSessionStartContext assembles the session-start brief (used by
// speakFirst) from the session brief and, for the donor role, the
// onboarding contribution — the two contributions the context assembler
// currently has. Behaviour for the listener role is identical to the old
// direct BuildSessionBrief call, since sc.Onboarding is nil there and
// onboardingContribution.Render degrades to "".
func buildSessionStartContext(ctx context.Context, sc tools.SessionContext, role, donorName string) string {
	asm := promptctx.Assembler{Budget: turnAssemblerBudget}
	text, errs := asm.Assemble(ctx, briefContribution{sc: sc, role: role, donorName: donorName}, onboardingContribution{sc: sc})
	logContributionErrors(errs)
	return text
}

// buildTurnOnboardingContext assembles just the onboarding contribution,
// for re-injection on every donor turn in respondToTurn (the brief itself
// is not re-sent per turn — it already persists in the adk session's
// history from speakFirst, see voice_session.go's comment on vs.brief).
func buildTurnOnboardingContext(ctx context.Context, sc tools.SessionContext) string {
	asm := promptctx.Assembler{Budget: perTurnOnboardingBudget}
	text, errs := asm.Assemble(ctx, onboardingContribution{sc: sc})
	logContributionErrors(errs)
	return text
}

func logContributionErrors(errs []error) {
	for _, err := range errs {
		if err != nil {
			slog.Warn("context contribution failed", "err", err)
		}
	}
}
