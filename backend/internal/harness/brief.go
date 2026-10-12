package harness

import (
	"context"
	"errors"
	"fmt"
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
// A missing page is an empty field and a source row. Any other store error is returned.
func collectBrief(ctx context.Context, sc tools.SessionContext, role, donorName string) (promptctx.BriefView, []promptctx.SourceRow, error) {
	donor := role == "donor"
	branch := "listener"
	if donor {
		branch = "donor"
	}
	rows := []promptctx.SourceRow{
		{Slot: "brief", Field: "branch", Source: branch},
		{Slot: "brief", Field: "donor_name", Source: "presence display name", Note: donorName},
	}
	view := promptctx.BriefView{
		Present:   true,
		Donor:     donor,
		DonorName: donorName,
	}
	if donor {
		var err error
		view.Identity, rows, err = appendPage(ctx, sc, rows, "identity", "compiled/voice/identity.md", briefIdentityCap)
		if err != nil {
			return promptctx.BriefView{}, nil, err
		}
		view.Current, rows, err = appendPage(ctx, sc, rows, "current", "compiled/synthesis/current.md", briefPageCap)
		if err != nil {
			return promptctx.BriefView{}, nil, err
		}
		view.LifeOverview, rows, err = appendPage(ctx, sc, rows, "life_overview", "compiled/synthesis/life-overview.md", briefPageCap)
		if err != nil {
			return promptctx.BriefView{}, nil, err
		}
		recap, before, err := recentDonationRecap(ctx, sc)
		if err != nil {
			return promptctx.BriefView{}, nil, err
		}
		view.Recap = recap
		rows = append(rows, recapRow(recapSource("donation"), before, recap))
		return view, rows, nil
	}
	var err error
	view.Current, rows, err = appendPage(ctx, sc, rows, "current", "compiled/synthesis/current.md", briefPageCap)
	if err != nil {
		return promptctx.BriefView{}, nil, err
	}
	view.KodamaCurrent, rows, err = appendPage(ctx, sc, rows, "kodama_current", memorome.KodamaCurrentMD, briefPageCap)
	if err != nil {
		return promptctx.BriefView{}, nil, err
	}
	view.HasListener = sc.ListenerID != ""
	if !view.HasListener {
		rows = append(rows, promptctx.SourceRow{
			Slot:   "brief",
			Field:  "recap",
			Source: recapSource("listener"),
			Note:   "no listener",
		})
		return view, rows, nil
	}
	recap, before, err := recentListenerRecap(ctx, sc)
	if err != nil {
		return promptctx.BriefView{}, nil, err
	}
	view.Recap = recap
	rows = append(rows, recapRow(recapSource("listener"), before, recap))
	return view, rows, nil
}

func appendPage(ctx context.Context, sc tools.SessionContext, rows []promptctx.SourceRow, field, path string, cap int) (string, []promptctx.SourceRow, error) {
	text, row, err := cappedPage(ctx, sc, field, path, cap)
	if err != nil {
		return "", nil, err
	}
	return text, append(rows, row), nil
}

func cappedPage(ctx context.Context, sc tools.SessionContext, field, path string, cap int) (string, promptctx.SourceRow, error) {
	raw, missing, err := readPage(ctx, sc, path)
	if err != nil {
		return "", promptctx.SourceRow{}, err
	}
	row := promptctx.SourceRow{Slot: "brief", Field: field, Source: path, Cap: cap}
	if missing {
		row.Note = "page missing"
		return "", row, nil
	}
	kept := tools.TruncateExcerpt(raw, cap)
	row.Chars = len(raw)
	row.Kept = len(kept)
	row.Text = kept
	return kept, row, nil
}

func recapSource(kind string) string {
	return fmt.Sprintf("%s turns k=%d, agent turns dropped", kind, briefRecentK)
}

func recapRow(source string, before int, kept string) promptctx.SourceRow {
	return promptctx.SourceRow{
		Slot:   "brief",
		Field:  "recap",
		Source: source,
		Chars:  before,
		Kept:   len(kept),
		Cap:    briefRecapCap,
		Text:   kept,
	}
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

func recentDonationRecap(ctx context.Context, sc tools.SessionContext) (string, int, error) {
	if sc.Conversations == nil {
		return "", 0, nil
	}
	turns, err := sc.Conversations.RecentByPresence(ctx, sc.PresenceID, "donation", briefRecentK)
	if err != nil {
		return "", 0, err
	}
	if len(turns) == 0 {
		return "", 0, nil
	}
	text, before := cutRecap(turns)
	return text, before, nil
}

func recentListenerRecap(ctx context.Context, sc tools.SessionContext) (string, int, error) {
	if sc.Conversations == nil || sc.ListenerID == "" {
		return "", 0, nil
	}
	turns, err := sc.Conversations.Recent(ctx, sc.ListenerID, sc.PresenceID, briefRecentK)
	if err != nil {
		return "", 0, err
	}
	if len(turns) == 0 {
		return "", 0, nil
	}
	text, before := cutRecap(turns)
	return text, before, nil
}

// summarizeTurns builds a short excerpt from the human side of the most
// recent turns (skipping Kodama's own replies) so the brief reflects what
// the person actually said, not what Kodama said back. turns arrive
// most-recent-first; the result is reordered chronologically for readability.
func summarizeTurns(turns []data.Turn) string {
	text, _ := cutRecap(turns)
	return text
}

// cutRecap joins the human turns and applies the recap cap. The int is the
// joined length before that cap.
func cutRecap(turns []data.Turn) (string, int) {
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
		return "", 0
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	joined := strings.Join(parts, " / ")
	return tools.TruncateExcerpt(joined, briefRecapCap), len(joined)
}
