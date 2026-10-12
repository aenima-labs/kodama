package harness

import (
	"context"
	"fmt"
	"sort"
	"strings"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// onboardingContribution reads the donor graph frontier into an OnboardingView.
type onboardingContribution struct {
	sc tools.SessionContext
}

func (o onboardingContribution) collect(ctx context.Context, req promptctx.Request) (promptctx.OnboardingView, []promptctx.SourceRow, error) {
	if req.Role != "donor" {
		return promptctx.OnboardingView{}, []promptctx.SourceRow{{
			Slot: "control", Field: "skipped", Source: "role is " + req.Role,
		}}, nil
	}
	if o.sc.Onboarding == nil {
		return promptctx.OnboardingView{}, []promptctx.SourceRow{{
			Slot: "control", Field: "skipped", Source: "onboarding engine is nil",
		}}, nil
	}
	fr, facts, ok, err := o.sc.Onboarding.Frontier(ctx, o.sc.PresenceID)
	if err != nil {
		return promptctx.OnboardingView{}, nil, fmt.Errorf("onboarding contribution: %w", err)
	}
	view := promptctx.OnboardingView{
		ClientFocusActive:   req.ClientFocusActive,
		ClientFocusKind:     req.ClientFocusKind,
		ClientFocusText:     strings.TrimSpace(req.ClientFocusText),
		ClientFocusAnalysis: strings.TrimSpace(req.ClientFocusAnalysis),
	}
	if !ok {
		return view, []promptctx.SourceRow{{
			Slot: "control", Field: "skipped", Source: "no frontier",
		}}, nil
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
		view.OnRequest = append(view.OnRequest, promptctx.OnRequestView{
			ID:   n.ID,
			Goal: strings.TrimSpace(n.Goal),
		})
	}
	view.Known = knownFactViews(o.sc.Onboarding, facts)
	rows := []promptctx.SourceRow{
		{Slot: "control", Field: "node", Source: fr.Top.ID},
		{Slot: "control", Field: "type", Source: fr.Top.Type},
	}
	if fr.Top.Type == "form" {
		item, found, err := o.sc.Onboarding.NextUnansweredItem(ctx, o.sc.PresenceID, fr.Top.Bank, fr.Top.Ref)
		if err != nil {
			return promptctx.OnboardingView{}, nil, fmt.Errorf("onboarding contribution: %w", err)
		}
		if found {
			view.NextItem = nextItemView(item)
			rows = append(rows, promptctx.SourceRow{
				Slot: "control", Field: "form_item", Source: item.ItemID, Note: "read",
			})
		} else {
			rows = append(rows, promptctx.SourceRow{
				Slot: "control", Field: "form_item", Note: "not read",
			})
		}
	} else {
		rows = append(rows, promptctx.SourceRow{
			Slot: "control", Field: "form_item", Note: "not read",
		})
	}
	return view, rows, nil
}

// Render collects the frontier and renders the control slot. Tests use this
// to assert the text the model sees for one budget.
func (o onboardingContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	view, _, err := o.collect(ctx, req)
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

// collectTurnViews reads the brief and onboarding slots. A store error fails
// the turn. A missing page is an empty field and a source row.
func collectTurnViews(ctx context.Context, sc tools.SessionContext, req promptctx.Request) (promptctx.Turn, error) {
	brief, briefRows, err := collectBrief(ctx, sc, req.Role, req.DonorName)
	if err != nil {
		return promptctx.Turn{}, err
	}
	onboarding, controlRows, err := (onboardingContribution{sc: sc}).collect(ctx, req)
	if err != nil {
		return promptctx.Turn{}, err
	}
	return promptctx.Turn{
		Role:       req.Role,
		UserText:   req.TurnText,
		Brief:      brief,
		Onboarding: onboarding,
		Sources:    append(briefRows, controlRows...),
	}, nil
}

// renderWorkingMemory collects views and renders the document the model sees.
func renderWorkingMemory(ctx context.Context, sc tools.SessionContext, req promptctx.Request) (string, error) {
	turn, err := collectTurnViews(ctx, sc, req)
	if err != nil {
		return "", err
	}
	text, _, err := promptctx.RenderWorkingMemory(turn)
	return text, err
}
