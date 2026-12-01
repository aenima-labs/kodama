package harness

import (
	"context"
	"fmt"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

// contradictionContribution puts the donor's top open contradiction in the
// control slot (docs/14-memorome.md §5), so the interviewer can ask which of
// two things they said is right. Donor sessions only: a contradiction is the
// donor's to settle, and no listener sees it. The interviewer only asks; the
// memorizer settles the void when it compiles the answer.
type contradictionContribution struct {
	sc tools.SessionContext
}

// voidStore is the part of the page repo that lists voids.
type voidStore interface {
	Voids(ctx context.Context, presenceID, prefix, lifecycle string) ([]data.Void, error)
	Get(ctx context.Context, presenceID, path string) (*data.MemoromePage, error)
}

// collect returns the top open contradiction, or an empty view: in a session
// that is not the donor's, while a form or the donor's own material is on
// screen (the interviewer is to stay quiet then), or when there is none.
func (c contradictionContribution) collect(ctx context.Context, req promptctx.Request, onboarding promptctx.OnboardingView) (promptctx.ContradictionView, error) {
	if req.Role != "donor" || c.sc.PresenceID == "" || onboarding.ClientFocusActive || onboarding.Type == "form" {
		return promptctx.ContradictionView{}, nil
	}
	pages, ok := c.sc.MemoromePages.(voidStore)
	if !ok {
		return promptctx.ContradictionView{}, nil
	}
	open, err := memorome.OpenContradictions(ctx, pages, c.sc.PresenceID, 1)
	if err != nil {
		return promptctx.ContradictionView{}, fmt.Errorf("contradiction contribution: %w", err)
	}
	if len(open) == 0 {
		return promptctx.ContradictionView{}, nil
	}
	top := open[0]
	view := promptctx.ContradictionView{Present: true, Path: top.Path, Title: top.Title, Question: top.Question}
	for _, claim := range top.Claims {
		view.Claims = append(view.Claims, promptctx.ClaimView{Said: claim.Said})
	}
	return view, nil
}
