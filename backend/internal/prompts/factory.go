package prompts

import (
	_ "embed"
	"strings"
)

//go:embed friend.md
var factoryFriend string

//go:embed interviewer.md
var factoryInterviewer string

//go:embed schema_default.md
var factorySchemaDefault string

// Factory returns the trimmed factory markdown for a known name, or "".
func Factory(name string) string {
	switch name {
	case Friend:
		return strings.TrimSpace(factoryFriend)
	case Interviewer:
		return strings.TrimSpace(factoryInterviewer)
	case SchemaDefault:
		return strings.TrimSpace(factorySchemaDefault)
	default:
		return ""
	}
}

// FillSchemaMD substitutes {{DONOR_NAME}} in a schema_default body.
func FillSchemaMD(body, donorName string) string {
	name := donorName
	if name == "" {
		name = "this person"
	}
	return strings.ReplaceAll(strings.TrimSpace(body), "{{DONOR_NAME}}", name)
}
