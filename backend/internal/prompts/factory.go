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
	out, err := fillDonor(body, donorName)
	if err != nil {
		return "", fmt.Errorf("schema template: %w", err)
	}
	return out, nil
}

// FillRole executes a role-file template. An empty donor name becomes "this person".
// Template comments are stripped. A body with no actions is returned unchanged, aside from trimming.
func FillRole(body, donorName string) (string, error) {
	out, err := fillDonor(body, donorName)
	if err != nil {
		return "", fmt.Errorf("role template: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// legacyDonorName is the placeholder prompt versions used before they became
// Go templates. Stored versions still carry it, so it is read as {{.DonorName}}.
const legacyDonorName = "{{DONOR_NAME}}"

func fillDonor(body, donorName string) (string, error) {
	name := donorName
	if name == "" {
		name = "this person"
	}
	body = strings.ReplaceAll(body, legacyDonorName, "{{.DonorName}}")
	tmpl, err := template.New("donor").Parse(strings.TrimSpace(body))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, struct{ DonorName string }{DonorName: name}); err != nil {
		return "", err
	}
	return b.String(), nil
}
