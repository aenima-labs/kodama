package harness

import (
	"context"
	"errors"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

// briefRecentK is how many recent turns are considered when building the
// "last time..." recap in a session brief.
const briefRecentK = 6

// collectBrief reads the compiled pages and recent turns for the brief slot.
// A missing page is an empty field. Any other store error is returned.
func collectBrief(ctx context.Context, sc tools.SessionContext, role, donorName string) (promptctx.BriefView, error) {
	view := promptctx.BriefView{
		Present:   true,
		Donor:     role == "donor",
		DonorName: donorName,
	}
	var err error
	if view.Donor {
		view.Identity, err = readPage(ctx, sc, "compiled/voice/identity.md")
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.Current, err = readPage(ctx, sc, "compiled/synthesis/current.md")
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.LifeOverview, err = readPage(ctx, sc, "compiled/synthesis/life-overview.md")
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.Recap, err = recentDonationRecap(ctx, sc)
		if err != nil {
			return promptctx.BriefView{}, err
		}
		return view, nil
	}
	view.Current, err = readPage(ctx, sc, "compiled/synthesis/current.md")
	if err != nil {
		return promptctx.BriefView{}, err
	}
	view.KodamaCurrent, err = readPage(ctx, sc, memorome.KodamaCurrentMD)
	if err != nil {
		return promptctx.BriefView{}, err
	}
	view.HasListener = sc.ListenerID != ""
	if view.HasListener {
		view.Recap, err = recentListenerRecap(ctx, sc)
		if err != nil {
			return promptctx.BriefView{}, err
		}
	}
	return view, nil
}

func readPage(ctx context.Context, sc tools.SessionContext, path string) (string, error) {
	if sc.MemoromePages == nil {
		return "", nil
	}
	page, err := sc.MemoromePages.Get(ctx, sc.PresenceID, path)
	if err != nil {
		if errors.Is(err, data.ErrPageNotFound) {
			return "", nil
		}
		return "", err
	}
	if page == nil {
		return "", nil
	}
	return strings.TrimSpace(page.Content), nil
}

func recentDonationRecap(ctx context.Context, sc tools.SessionContext) (string, error) {
	if sc.Conversations == nil {
		return "", nil
	}
	turns, err := sc.Conversations.RecentByPresence(ctx, sc.PresenceID, "donation", briefRecentK)
	if err != nil {
		return "", err
	}
	if len(turns) == 0 {
		return "", nil
	}
	return summarizeTurns(turns), nil
}

func recentListenerRecap(ctx context.Context, sc tools.SessionContext) (string, error) {
	if sc.Conversations == nil || sc.ListenerID == "" {
		return "", nil
	}
	turns, err := sc.Conversations.Recent(ctx, sc.ListenerID, sc.PresenceID, briefRecentK)
	if err != nil {
		return "", err
	}
	if len(turns) == 0 {
		return "", nil
	}
	return summarizeTurns(turns), nil
}

// summarizeTurns builds a short excerpt from the human side of the most
// recent turns (skipping Kodama's own replies) so the brief reflects what
// the person actually said, not what Kodama said back. turns arrive
// most-recent-first; the result is reordered chronologically for readability.
func summarizeTurns(turns []data.Turn) string {
	var parts []string
	for _, t := range turns {
		if t.Role == "agent" {
			continue
		}
		if text := strings.TrimSpace(t.ContentText); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return tools.TruncateExcerpt(strings.Join(parts, " / "), 400)
}
