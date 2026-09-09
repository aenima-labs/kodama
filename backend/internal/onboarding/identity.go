package onboarding

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// IdentityHooks are the same-turn consumers of profile:true facts. The
// engine is the source of truth (onboarding_facts); these hooks render
// that store into the presence row and a mechanical compiled page so the
// next voice turn and memorome_search see the name without waiting for the
// memorizer. All fields are optional — tests leave this zero.
type IdentityHooks struct {
	MemoromeRoot          string
	ResolveSlug       func(ctx context.Context, presenceID string) (string, error)
	UpdateDisplayName func(ctx context.Context, presenceID, name string) error
}

// refreshIdentity pushes profile facts to display_name and
// compiled/voice/identity.md. Failures are logged, never returned — the fact
// row itself is the source of truth and must not roll back because a
// compiled page write failed (matching RefreshPersonaSpec's warn-and-continue).
func (e *Engine) refreshIdentity(ctx context.Context, presenceID, changedKey string) {
	fact, ok := e.def.Facts[changedKey]
	if !ok || !fact.Profile {
		return
	}
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		slog.Warn("identity refresh: get facts", "presence_id", presenceID, "err", err)
		return
	}
	if name := strings.TrimSpace(facts["preferred_name"]); name != "" && e.identity.UpdateDisplayName != nil {
		if err := e.identity.UpdateDisplayName(ctx, presenceID, name); err != nil {
			slog.Warn("identity refresh: display name", "presence_id", presenceID, "err", err)
		}
	}
	if e.identity.MemoromeRoot == "" || e.identity.ResolveSlug == nil {
		return
	}
	slug, err := e.identity.ResolveSlug(ctx, presenceID)
	if err != nil || slug == "" {
		if err != nil {
			slog.Warn("identity refresh: resolve slug", "presence_id", presenceID, "err", err)
		}
		return
	}
	if err := WriteIdentityFile(e.identity.MemoromeRoot, slug, e.def.ProfileFacts(facts)); err != nil {
		slog.Warn("identity refresh: write identity.md", "presence_id", presenceID, "err", err)
	}
}

// WriteIdentityFile writes compiled/voice/identity.md under the presence memorome
// root. The fsnotify indexer picks up the new/changed file. Empty profile
// maps are a no-op (nothing to persist yet).
func WriteIdentityFile(memoromeRoot, slug string, profile Facts) error {
	if memoromeRoot == "" || slug == "" || len(profile) == 0 {
		return nil
	}
	dir := filepath.Join(memoromeRoot, slug, "compiled", "voice")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("onboarding: mkdir identity: %w", err)
	}
	path := filepath.Join(dir, "identity.md")
	body := RenderIdentityMD(profile)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return fmt.Errorf("onboarding: write identity: %w", err)
	}
	return nil
}

// RenderIdentityMD renders the typed identity list as compiled/voice/identity.md.
// The memorizer must not overwrite the typed fields (see SCHEMA.md).
func RenderIdentityMD(profile Facts) string {
	today := time.Now().Format("2006-01-02")
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: Identity\n")
	b.WriteString("tags: [identity, onboarding]\n")
	b.WriteString("status: verified\n")
	b.WriteString("sources: [onboarding_facts]\n")
	b.WriteString("updated: " + today + "\n")
	b.WriteString("---\n\n")
	b.WriteString("# Identity\n\n")
	b.WriteString("Crisp facts recorded during onboarding. Engine-owned — do not overwrite this typed list; narrative about the person goes in `entities/` and `synthesis/`.\n\n")
	keys := make([]string, 0, len(profile))
	for k := range profile {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "- %s: %s\n", k, profile[k])
	}
	b.WriteByte('\n')
	return b.String()
}
