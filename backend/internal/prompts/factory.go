package prompts

import (
	_ "embed"
	"fmt"
	"strings"
	"text/template"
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

// FillSchemaMD substitutes {{.DonorName}} in a schema_default body.
// An empty name becomes "this person".
func FillSchemaMD(body, donorName string) (string, error) {
	name := donorName
	if name == "" {
		name = "this person"
	}
	tmpl, err := template.New("schema").Parse(strings.TrimSpace(body))
	if err != nil {
		return "", fmt.Errorf("schema template: %w", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, struct{ DonorName string }{DonorName: name}); err != nil {
		return "", fmt.Errorf("schema template: %w", err)
	}
	return b.String(), nil
}
