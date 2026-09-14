package harness

import (
	_ "embed"
	"strings"
)

//go:embed prompts/schema_default.md
var schemaDefaultFS string

// DefaultSchemaMD returns the default SCHEMA.md content for a donor,
// with the donor's name filled in. Used (a) to scaffold a brand-new
// presence's memorome (see api.scaffoldMemorome) and (b) as the memorizer's
// fallback system prompt when a presence has no SCHEMA.md yet (see
// pipeline.memorizerIngest). See prompts/schema_default.md for the full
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

// DefaultCurrentBriefMD returns the initial compiled/synthesis/current.md
// content for a brand-new presence with no sessions yet. The memorizer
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
		"links: []\n" +
		"updated: " + updated + "\n" +
		"---\n\n" +
		"# What Kodama currently knows\n\n" +
		"No sessions yet. " + name + " has not spoken with Kodama.\n\n" +
		"## Recently covered\n\n" +
		"- Nothing yet.\n\n" +
		"## Open threads\n\n" +
		"- Nothing yet.\n"
}

// DefaultKodamaCurrentBriefMD is the initial compiled/kodama/synthesis/current.md
// for a new presence. The memorizer rewrites it after listener (interaction)
// sessions; listener session briefs read it as Kodama's conversation memory,
// separate from the donor biography brief.
func DefaultKodamaCurrentBriefMD(donorName, updated string) string {
	name := donorName
	if name == "" {
		name = "this person"
	}
	return "---\n" +
		"title: Kodama conversation briefing\n" +
		"tags: [synthesis, brief, kodama]\n" +
		"status: verified\n" +
		"sources: []\n" +
		"links: []\n" +
		"updated: " + updated + "\n" +
		"---\n\n" +
		"# What Kodama remembers of conversations\n\n" +
		"No listener sessions compiled yet. This is Kodama's memory of talking with people about " + name + ", not " + name + "'s own life.\n\n" +
		"## Recently covered\n\n" +
		"- Nothing yet.\n\n" +
		"## Open threads\n\n" +
		"- Nothing yet.\n"
}
