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

// Caps applied to brief fields before the template runs. The template prints
// the already capped strings.
const (
	briefIdentityCap = 400
	briefPageCap     = 900
	briefRecapCap    = 400
)

// collectBrief reads the compiled pages and recent turns for the brief slot.
// A missing page is an empty field. Any other store error is returned.
func collectBrief(ctx context.Context, sc tools.SessionContext, role, donorName, openTurnID string) (promptctx.BriefView, error) {
	donor := role == "donor"
	view := promptctx.BriefView{
		Present:   true,
		Donor:     donor,
		DonorName: donorName,
	}
	if donor {
		var err error
		view.Identity, err = cappedPage(ctx, sc, "compiled/voice/identity.md", briefIdentityCap)
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.Current, err = cappedPage(ctx, sc, "compiled/synthesis/current.md", briefPageCap)
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.LifeOverview, err = cappedPage(ctx, sc, "compiled/synthesis/life-overview.md", briefPageCap)
		if err != nil {
			return promptctx.BriefView{}, err
		}
		recap, err := recentDonationRecap(ctx, sc, openTurnID)
		if err != nil {
			return promptctx.BriefView{}, err
		}
		view.Recap = recap
		return view, nil
	}
	var err error
	view.Current, err = cappedPage(ctx, sc, "compiled/synthesis/current.md", briefPageCap)
	if err != nil {
		return promptctx.BriefView{}, err
	}
	if !sc.SessionOnlyMemory {
		view.KodamaCurrent, err = cappedPage(ctx, sc, memorome.KodamaCurrentFor(sc.ListenerID), briefPageCap)
		if err != nil {
			return promptctx.BriefView{}, err
		}
	}
	view.HasListener = sc.ListenerID != ""
	view.ListenerName = sc.ListenerName
	view.ListenerRelationship = sc.ListenerRelationship
	if !view.HasListener {
		return view, nil
	}
	recap, err := recentListenerRecap(ctx, sc, openTurnID)
	if err != nil {
		return promptctx.BriefView{}, err
	}
	view.Recap = recap
	return view, nil
}

func cappedPage(ctx context.Context, sc tools.SessionContext, path string, cap int) (string, error) {
	raw, missing, err := readPage(ctx, sc, path)
	if err != nil {
		return "", err
	}
	if missing {
		return "", nil
	}
	return tools.TruncateExcerpt(raw, cap), nil
}

func readPage(ctx context.Context, sc tools.SessionContext, path string) (string, bool, error) {
	if sc.MemoromePages == nil {
		return "", true, nil
	}
	page, err := sc.MemoromePages.Get(ctx, sc.PresenceID, path)
	if err != nil {
		if errors.Is(err, data.ErrPageNotFound) {
			return "", true, nil
		}
		return "", false, err
	}
	if page == nil {
		return "", true, nil
	}
	return strings.TrimSpace(page.Content), false, nil
}

func recentDonationRecap(ctx context.Context, sc tools.SessionContext, openTurnID string) (string, error) {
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
	return cutRecap(turns, openTurnID), nil
}

func recentListenerRecap(ctx context.Context, sc tools.SessionContext, openTurnID string) (string, error) {
	if sc.Conversations == nil || sc.ListenerID == "" {
		return "", nil
	}
	if sc.SessionOnlyMemory {
		// Only this session's earlier turns (a reconnect mid-session), never
		// another session's. A new session has none: a first meeting.
		turns, err := sc.Conversations.BySession(ctx, sc.SessionID)
		if err != nil {
			return "", err
		}
		turns = tools.LastTurns(turns, briefRecentK)
		// cutRecap expects most recent first.
		for i, j := 0, len(turns)-1; i < j; i, j = i+1, j-1 {
			turns[i], turns[j] = turns[j], turns[i]
		}
		if len(turns) == 0 {
			return "", nil
		}
		return cutRecap(turns, openTurnID), nil
	}
	turns, err := sc.Conversations.Recent(ctx, sc.ListenerID, sc.PresenceID, briefRecentK)
	if err != nil {
		return "", err
	}
	if len(turns) == 0 {
		return "", nil
	}
	return cutRecap(turns, openTurnID), nil
}

// summarizeTurns builds a short excerpt from the human side of the most
// recent turns (skipping Kodama's own replies) so the brief reflects what
// the person actually said, not what Kodama said back. turns arrive
// most-recent-first; the result is reordered chronologically for readability.
func summarizeTurns(turns []data.Turn) string {
	return cutRecap(turns, "")
}

// cutRecap joins the human turns and applies the recap cap. openTurnID, when
// set, is the utterance just saved for this call and is left out of the recap.
func cutRecap(turns []data.Turn, openTurnID string) string {
	var parts []string
	for _, t := range turns {
		if openTurnID != "" && t.TurnID == openTurnID {
			continue
		}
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
	joined := strings.Join(parts, " / ")
	return tools.TruncateExcerpt(joined, briefRecapCap)
}
