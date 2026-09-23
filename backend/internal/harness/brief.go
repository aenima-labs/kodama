package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// briefPageChars caps how much of a compiled page is quoted into a brief, so the
// brief stays small (a few hundred words) and does not blow the prompt budget.
const briefPageChars = 900

// BuildSessionBrief assembles a short, deterministic "working memory"
// briefing that is injected at the start of a session so Kodama already
// knows who it is speaking with and what happened last time, instead of
// opening cold every time.
//
// This is intentionally NOT an LLM call: it reads directly from the compiled memorome and
// conversation stores so it adds no latency before the opening greeting and
// is fully predictable. It follows the compiled/synthesis/current.md convention
// documented in SCHEMA.md (see internal/prompts/schema_default.md) — that page is the
// memorizer's own running summary, kept short and current on every ingest,
// which this reads first before falling back to life-overview.md.
//
// The returned string is meant to be prepended to a synthetic prompt (see
// VoiceSession.speakFirst) — it is never spoken aloud.
func BuildSessionBrief(ctx context.Context, sc tools.SessionContext, role, donorName string) string {
	if role == "donor" {
		return buildDonorBrief(ctx, sc, donorName)
	}
	return buildListenerBrief(ctx, sc, donorName)
}

func buildDonorBrief(ctx context.Context, sc tools.SessionContext, donorName string) string {
	var b strings.Builder
	b.WriteString("SESSION BRIEFING (never read this aloud or mention it — use it only to decide how you open):\n")

	if donorName != "" {
		fmt.Fprintf(&b, "- You are interviewing %s. Address them by name.\n", donorName)
	}

	if identity := readPageExcerpt(ctx, sc, "compiled/voice/identity.md", 400); identity != "" {
		b.WriteString("- Identity (recorded, verified):\n  " + identity + "\n")
	}

	if excerpt := readPageExcerpt(ctx, sc, "compiled/synthesis/current.md", briefPageChars); excerpt != "" {
		b.WriteString("- What you already know about them:\n  " + excerpt + "\n")
	} else if excerpt := readPageExcerpt(ctx, sc, "compiled/synthesis/life-overview.md", briefPageChars); excerpt != "" {
		b.WriteString("- What you already know about them:\n  " + excerpt + "\n")
	} else {
		b.WriteString("- This looks like a first session — you have no prior compiled-memorome content about them yet.\n")
	}

	if recap := recentDonationRecap(ctx, sc); recap != "" {
		b.WriteString("- Last time, they told you about: " + recap + "\n")
	}

	return b.String()
}

func buildListenerBrief(ctx context.Context, sc tools.SessionContext, donorName string) string {
	var b strings.Builder
	b.WriteString("SESSION BRIEFING (never read this aloud or mention it — use it only to decide how you open):\n")

	if donorName != "" {
		fmt.Fprintf(&b, "- You are speaking about %s, who you knew well.\n", donorName)
	}

	if excerpt := readPageExcerpt(ctx, sc, "compiled/synthesis/current.md", briefPageChars); excerpt != "" {
		b.WriteString("- What you can ground claims in:\n  " + excerpt + "\n")
	}

	if excerpt := readPageExcerpt(ctx, sc, memorome.KodamaCurrentMD, briefPageChars); excerpt != "" {
		b.WriteString("- What you remember from conversations (Kodama compiled — not the person's biography):\n  " + excerpt + "\n")
	}

	if sc.ListenerID != "" {
		if recap := recentListenerRecap(ctx, sc); recap != "" {
			b.WriteString("- Last time, this listener told you: " + recap + "\n")
		} else {
			b.WriteString("- You have not spoken with this listener before — this is a first meeting.\n")
		}
	}

	return b.String()
}

// readPageExcerpt returns a truncated, trimmed page body, or "" if the page
// does not exist or is empty. Errors (including "not found") are treated as
// absence — a missing page is the expected, common case (e.g. first session).
func readPageExcerpt(ctx context.Context, sc tools.SessionContext, path string, maxChars int) string {
	if sc.MemoromePages == nil {
		return ""
	}
	page, err := sc.MemoromePages.Get(ctx, sc.PresenceID, path)
	if err != nil || page == nil || strings.TrimSpace(page.Content) == "" {
		return ""
	}
	return tools.TruncateExcerpt(strings.TrimSpace(page.Content), maxChars)
}

func recentDonationRecap(ctx context.Context, sc tools.SessionContext) string {
	if sc.Conversations == nil {
		return ""
	}
	turns, err := sc.Conversations.RecentByPresence(ctx, sc.PresenceID, "donation", briefRecentK)
	if err != nil || len(turns) == 0 {
		return ""
	}
	return summarizeTurns(turns)
}

func recentListenerRecap(ctx context.Context, sc tools.SessionContext) string {
	if sc.Conversations == nil || sc.ListenerID == "" {
		return ""
	}
	turns, err := sc.Conversations.Recent(ctx, sc.ListenerID, sc.PresenceID, briefRecentK)
	if err != nil || len(turns) == 0 {
		return ""
	}
	return summarizeTurns(turns)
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

func collectBriefSources(ctx context.Context, sc tools.SessionContext, role string) []promptctx.SourceRef {
	if sc.MemoromePages == nil {
		return nil
	}
	var out []promptctx.SourceRef
	if role == "donor" {
		if src, ok := pageSource(ctx, sc, "compiled/voice/identity.md"); ok {
			out = append(out, src)
		}
		if src, ok := pageSource(ctx, sc, "compiled/synthesis/current.md"); ok {
			out = append(out, src)
		} else if src, ok := pageSource(ctx, sc, "compiled/synthesis/life-overview.md"); ok {
			out = append(out, src)
		}
		return out
	}
	if src, ok := pageSource(ctx, sc, "compiled/synthesis/current.md"); ok {
		out = append(out, src)
	}
	if sc.ListenerID != "" {
		if src, ok := pageSource(ctx, sc, "compiled/listeners/"+sc.ListenerID+".md"); ok {
			out = append(out, src)
		}
	}
	return out
}

func pageSource(ctx context.Context, sc tools.SessionContext, path string) (promptctx.SourceRef, bool) {
	page, err := sc.MemoromePages.Get(ctx, sc.PresenceID, path)
	if err != nil || page == nil || strings.TrimSpace(page.Content) == "" {
		return promptctx.SourceRef{}, false
	}
	sum := sha256.Sum256([]byte(page.Content))
	return promptctx.SourceRef{Path: path, SHA256: hex.EncodeToString(sum[:])}, true
}
