// Package scaffold lays down the on-disk skeleton of a brand-new presence's
// memorome. Both kodama-api (POST /v1/presences) and kodama-platform
// (operator registration) call it against the shared memorome volume.
package scaffold

import (
	"os"
	"path/filepath"
	"time"

	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// Memorome creates the directory structure and starter files for a new donor
// memorome, following the convention documented in harness.DefaultSchemaMD.
// The memorizer owns everything under compiled/ from here on; this just gives
// a presence's first session somewhere to file into. Idempotent: existing
// files are overwritten only if they are the engine-owned starters written
// here, so calling it twice for the same slug is safe before any session.
// voids are onboarding/voids.yaml's entries; TemplateVoids writes them into
// compiled/voids/ last, also into a memorome that already has content.
//
// Structure created:
//
//	{memoromeRoot}/{slug}/
//	  SCHEMA.md
//	  compiled/
//	    index.md
//	    log.md
//	    synthesis/current.md   — read by BuildSessionBrief at session start
//	    entities/ events/ themes/ voice/ synthesis/ voids/
//	    kodama/   entities/ events/ themes/ synthesis/ voids/
//	  raw/
//	    transcripts/
//	    media/             — donor uploads only
func Memorome(memoromeRoot, slug, displayName string, voids []onboarding.VoidTemplate) error {
	if err := starters(memoromeRoot, slug, displayName); err != nil {
		return err
	}
	_, err := TemplateVoids(memoromeRoot, slug, displayName, voids, time.Now())
	return err
}

func starters(memoromeRoot, slug, displayName string) error {
	slugDir := filepath.Join(memoromeRoot, slug)

	dirs := []string{
		filepath.Join(slugDir, "compiled", "entities"),
		filepath.Join(slugDir, "compiled", "events"),
		filepath.Join(slugDir, "compiled", "themes"),
		filepath.Join(slugDir, "compiled", "voice"),
		filepath.Join(slugDir, "compiled", "voids"),
		filepath.Join(slugDir, "compiled", "synthesis"),
		filepath.Join(slugDir, "compiled", "kodama", "entities"),
		filepath.Join(slugDir, "compiled", "kodama", "events"),
		filepath.Join(slugDir, "compiled", "kodama", "themes"),
		filepath.Join(slugDir, "compiled", "kodama", "voids"),
		filepath.Join(slugDir, "compiled", "kodama", "synthesis"),
		filepath.Join(slugDir, "raw", "transcripts"),
		filepath.Join(slugDir, "raw", "media"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	// Role prompts must exist even when this memorome was filled by a fixture
	// (Elias): session start reads them from disk. SCHEMA.md is left alone if
	// compiled content already exists.
	if err := prompts.EnsureRoleFiles(memoromeRoot, slug); err != nil {
		return err
	}

	// Never clobber a memorome that already has content (e.g. a bootstrapped
	// Elias fixture registered after the fact).
	if _, err := os.Stat(filepath.Join(slugDir, "compiled", "index.md")); err == nil {
		return nil
	}

	if err := prompts.Write(memoromeRoot, slug, prompts.SchemaDefault, prompts.Factory(prompts.SchemaDefault), displayName, prompts.WriteOptions{}); err != nil {
		return err
	}

	today := time.Now().Format("2006-01-02")

	index := "---\n" +
		"title: Index\n" +
		"tags: [index]\n" +
		"updated: " + today + "\n" +
		"---\n\n" +
		"# " + displayName + " — Memorome Index\n\n" +
		"*Auto-updated after each session.*\n\n" +
		"## Synthesis\n\n" +
		"[Current briefing](synthesis/current.md) - Short session-start briefing, kept current on every ingest\n\n" +
		"## Kodama compiled\n\n" +
		"Kodama's memory of listener conversations lives under [kodama/](kodama/index.md). It is a separate subject - never cite those pages as " + displayName + "'s life.\n"
	if err := os.WriteFile(filepath.Join(slugDir, "compiled", "index.md"), []byte(index), 0o644); err != nil {
		return err
	}

	log := "# " + displayName + " — Change Log\n\n" +
		"*Append-only. Format: ## [YYYY-MM-DD] op | path | summary*\n"
	if err := os.WriteFile(filepath.Join(slugDir, "compiled", "log.md"), []byte(log), 0o644); err != nil {
		return err
	}

	current := harness.DefaultCurrentBriefMD(displayName, today)
	if err := os.WriteFile(filepath.Join(slugDir, "compiled", "synthesis", "current.md"), []byte(current), 0o644); err != nil {
		return err
	}

	kodamaIndex := "---\n" +
		"title: Kodama compiled index\n" +
		"tags: [index, kodama]\n" +
		"updated: " + today + "\n" +
		"---\n\n" +
		"# Kodama — compiled memory of conversations about " + displayName + "\n\n" +
		"*One corpus for all listeners. No per-listener profile. No listener media uploads.*\n\n" +
		"## Synthesis\n\n" +
		"[Kodama conversation briefing](synthesis/current.md) - Short briefing of recent listener conversations\n\n" +
		"No other pages yet.\n"
	if err := os.WriteFile(filepath.Join(slugDir, "compiled", "kodama", "index.md"), []byte(kodamaIndex), 0o644); err != nil {
		return err
	}

	kodamaLog := "# Kodama — Change Log (listener conversations)\n\n" +
		"*Append-only. Format: ## [YYYY-MM-DD] op | path | summary*\n"
	if err := os.WriteFile(filepath.Join(slugDir, "compiled", "kodama", "log.md"), []byte(kodamaLog), 0o644); err != nil {
		return err
	}

	kodamaCurrent := harness.DefaultKodamaCurrentBriefMD(displayName, today)
	return os.WriteFile(filepath.Join(slugDir, "compiled", "kodama", "synthesis", "current.md"), []byte(kodamaCurrent), 0o644)
}
