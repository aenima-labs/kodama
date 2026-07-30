package harness

import (
	_ "embed"
	"strings"
)

//go:embed prompts/schema_default.md
var schemaDefaultFS string

// DefaultSchemaMD returns the default wiki SCHEMA.md content for a donor,
// with the donor's name filled in. Used (a) to scaffold a brand-new
// presence's wiki (see api.scaffoldWiki) and (b) as the wiki maintainer's
// fallback system prompt when a presence has no SCHEMA.md yet (see
// pipeline.maintainSession). See prompts/schema_default.md for the full
// convention, adapted from the Karpathy LLM-wiki pattern:
// https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f
func DefaultSchemaMD(donorName string) string {
	s := strings.TrimSpace(schemaDefaultFS)
	name := donorName
	if name == "" {
		name = "this person"
	}
	return strings.ReplaceAll(s, "{{DONOR_NAME}}", name)
}

// DefaultCurrentBriefMD returns the initial wiki/synthesis/current.md
// content for a brand-new presence with no sessions yet. The maintainer
// rewrites this page (per SCHEMA.md's convention) after the first real
// session; BuildSessionBrief falls back gracefully if it ever finds this
// placeholder unchanged.
func DefaultCurrentBriefMD(donorName, updated string) string {
	name := donorName
	if name == "" {
		name = "This person"
	}
	return "---\n" +
		"title: Current briefing\n" +
		"tags: [synthesis, brief]\n" +
		"status: verified\n" +
		"sources: []\n" +
		"refs: []\n" +
		"updated: " + updated + "\n" +
		"---\n\n" +
		"# What Kodama currently knows\n\n" +
		"No sessions yet. " + name + " has not spoken with Kodama.\n\n" +
		"## Recently covered\n\n" +
		"- Nothing yet.\n\n" +
		"## Open threads\n\n" +
		"- Nothing yet.\n"
}
