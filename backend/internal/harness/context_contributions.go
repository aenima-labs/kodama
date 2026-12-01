package harness

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// onboardingContribution reads the donor graph frontier into an OnboardingView.
type onboardingContribution struct {
	sc tools.SessionContext
}

func (o onboardingContribution) collect(ctx context.Context, req promptctx.Request) (promptctx.OnboardingView, error) {
	if req.Role != "donor" || o.sc.Onboarding == nil {
		return promptctx.OnboardingView{}, nil
	}
	fr, facts, ok, err := o.sc.Onboarding.Frontier(ctx, o.sc.PresenceID)
	if err != nil {
		return promptctx.OnboardingView{}, fmt.Errorf("onboarding contribution: %w", err)
	}
	view := promptctx.OnboardingView{
		ClientFocusActive:   req.ClientFocusActive,
		ClientFocusKind:     req.ClientFocusKind,
		ClientFocusText:     strings.TrimSpace(req.ClientFocusText),
		ClientFocusAnalysis: strings.TrimSpace(req.ClientFocusAnalysis),
	}
	if !ok {
		return view, nil
	}
	view.HasFrontier = true
	view.AlreadyCovered = req.DeliveredNodeID != "" && req.DeliveredNodeID == fr.Top.ID
	view.NodeID = fr.Top.ID
	view.Type = fr.Top.Type
	view.Bank = fr.Top.Bank
	view.Ref = fr.Top.Ref
	view.Goal = strings.TrimSpace(fr.Top.Goal)
	view.Records = append([]string(nil), fr.Top.Records...)
	view.MustCover = trimStrings(fr.Top.MustCover)
	view.Skippable = fr.Top.Skippable
	if fact, ok := fr.Top.SimpleSuccessFact(); ok {
		view.SimpleSuccessFact = fact
	}
	for _, n := range fr.OnRequest {
		// Void growth nodes are listed by the voids contribution.
		if onboarding.IsVoidNode(n.ID) {
			continue
		}
		view.OnRequest = append(view.OnRequest, promptctx.OnRequestView{
			ID:   n.ID,
			Goal: strings.TrimSpace(n.Goal),
		})
	}
	view.Known = knownFactViews(o.sc.Onboarding, facts)
	if fr.Top.Type == "form" {
		item, found, err := o.sc.Onboarding.NextUnansweredItem(ctx, o.sc.PresenceID, fr.Top.Bank, fr.Top.Ref)
		if err != nil {
			return promptctx.OnboardingView{}, fmt.Errorf("onboarding contribution: %w", err)
		}
		if found {
			view.NextItem = nextItemView(item)
		}
	}
	return view, nil
}

// Render collects the frontier and renders the control slot. Tests use this
// to assert the text the model sees for one budget.
func (o onboardingContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	view, err := o.collect(ctx, req)
	if err != nil {
		return "", err
	}
	return promptctx.RenderOnboarding(view, budget)
}

func knownFactViews(eng *onboarding.Engine, facts onboarding.Facts) []promptctx.FactView {
	if eng == nil || len(facts) == 0 {
		return nil
	}
	known := eng.Definition().ProfileFacts(facts)
	if len(known) == 0 {
		return nil
	}
	keys := make([]string, 0, len(known))
	for k := range known {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]promptctx.FactView, 0, len(keys))
	for _, k := range keys {
		out = append(out, promptctx.FactView{Key: k, Value: known[k]})
	}
	return out
}

func nextItemView(item onboarding.PromptItem) *promptctx.NextItemView {
	view := &promptctx.NextItemView{
		ItemID:       item.ItemID,
		Text:         strings.TrimSpace(item.Text),
		Instruction:  strings.TrimSpace(item.Instruction),
		ResponseType: item.ResponseType,
	}
	if item.Scale != nil {
		view.HasScale = true
		view.ScaleMin = item.Scale.Min
		view.ScaleMax = item.Scale.Max
		view.ScaleLabels = append([]string(nil), item.Scale.Labels...)
	}
	return view
}

func trimStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

// collectVoids reads the voids the interviewer may elicit this turn
// (docs/14-memorome.md §5). Listener sessions get none. Neither does a turn
// in which the interviewer must stay silent: the donor is busy with an
// on-screen form or media, or the step is an L1 instrument on the form.
func collectVoids(ctx context.Context, sc tools.SessionContext, req promptctx.Request, ob promptctx.OnboardingView) (promptctx.VoidsView, error) {
	if req.Role != "donor" || sc.Onboarding == nil {
		return promptctx.VoidsView{}, nil
	}
	if req.ClientFocusActive || (ob.HasFrontier && ob.Type == "form" && ob.Bank == "instrument") {
		return promptctx.VoidsView{}, nil
	}
	offers, err := sc.Onboarding.OfferedVoids(ctx, sc.PresenceID)
	if err != nil {
		return promptctx.VoidsView{}, fmt.Errorf("voids contribution: %w", err)
	}
	var view promptctx.VoidsView
	for _, o := range offers {
		v := promptctx.VoidView{
			NodeID:      o.NodeID,
			Title:       strings.TrimSpace(o.Title),
			Priority:    priorityWord(o.Priority),
			Lifecycle:   o.Lifecycle,
			Elicitation: strings.TrimSpace(o.Elicitation),
			Cues:        trimStrings(o.Cues),
		}
		if o.Origin == memorome.OriginContradiction {
			if !contradictionLine(ctx, sc, o.Path, &v) {
				continue
			}
		}
		view.Offered = append(view.Offered, v)
	}
	return view, nil
}

// contradictionLine fills a contradiction's question and claims from its page
// (docs/14-memorome.md §5), so the interviewer can ask which is right. It
// reports false when there is nothing to ask: the page has gone or no longer
// holds two claims. A store error is logged and leaves the void out this
// turn rather than failing it.
func contradictionLine(ctx context.Context, sc tools.SessionContext, path string, v *promptctx.VoidView) bool {
	if sc.MemoromePages == nil {
		return false
	}
	c, ok, err := memorome.ReadContradiction(ctx, sc.MemoromePages, sc.PresenceID, path)
	if err != nil {
		slog.Warn("voids contribution: contradiction left out this turn", "path", path, "err", err)
		return false
	}
	if !ok {
		return false
	}
	v.Contradiction, v.Question = true, c.Question
	for _, claim := range c.Claims {
		v.Claims = append(v.Claims, claim.Said)
	}
	return true
}

// priorityWord is the importance scale's word (data.ImportanceRank).
func priorityWord(rank int) string {
	switch rank {
	case 3:
		return "high"
	case 2:
		return "medium"
	case 1:
		return "low"
	default:
		return "unset"
	}
}

// collectTurnViews reads the brief and onboarding slots. A store error fails
// the turn. A missing page is an empty field.
func collectTurnViews(ctx context.Context, sc tools.SessionContext, req promptctx.Request) (promptctx.Turn, error) {
	brief, err := collectBrief(ctx, sc, req.Role, req.DonorName, req.OpenTurnID)
	if err != nil {
		return promptctx.Turn{}, err
	}
	onboarding, err := (onboardingContribution{sc: sc}).collect(ctx, req)
	if err != nil {
		return promptctx.Turn{}, err
	}
	voids, err := collectVoids(ctx, sc, req, onboarding)
	if err != nil {
		return promptctx.Turn{}, err
	}
	return promptctx.Turn{
		Role:       req.Role,
		UserText:   req.TurnText,
		Brief:      brief,
		Onboarding: onboarding,
		Voids:      voids,
	}, nil
}

// renderWorkingMemory collects views and renders the document the model sees.
func renderWorkingMemory(ctx context.Context, sc tools.SessionContext, req promptctx.Request) (string, error) {
	turn, err := collectTurnViews(ctx, sc, req)
	if err != nil {
		return "", err
	}
	return promptctx.RenderWorkingMemory(turn)
}
