package harness

import (
	"context"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
)

// FillSchemaMD substitutes {{DONOR_NAME}} in a schema_default body.
func FillSchemaMD(body, donorName string) string {
	name := donorName
	if name == "" {
		name = "this person"
	}
	return strings.ReplaceAll(strings.TrimSpace(body), "{{DONOR_NAME}}", name)
}

// DefaultSchemaMD returns factory schema_default with the donor's name filled
// in. Used when no PromptStore is available (tests, platform catalog create).
// Runtime paths with a DB call SchemaMD instead.
func DefaultSchemaMD(donorName string) string {
	return FillSchemaMD(data.FactoryPrompt(data.PromptSchemaDefault), donorName)
}

// SchemaMD loads Latest("schema_default") and fills {{DONOR_NAME}}.
// A nil store uses DefaultSchemaMD.
func SchemaMD(ctx context.Context, store data.PromptStore, donorName string) (string, error) {
	if store == nil {
		return DefaultSchemaMD(donorName), nil
	}
	p, err := store.Latest(ctx, data.PromptSchemaDefault)
	if err != nil {
		return "", err
	}
	return FillSchemaMD(p.Prompt, donorName), nil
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
