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

//go:embed recall_reader.md
var factoryRecallReader string

// Factory returns the trimmed factory markdown for a known name, or "".
func Factory(name string) string {
	switch name {
	case Friend:
		return strings.TrimSpace(factoryFriend)
	case Interviewer:
		return strings.TrimSpace(factoryInterviewer)
	case SchemaDefault:
		return strings.TrimSpace(factorySchemaDefault)
	case RecallReader:
		return strings.TrimSpace(factoryRecallReader)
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
	return FillRoleFor(body, RoleData{DonorName: donorName})
}

// RoleData is what a role-file template can read. The zero value of every
// field but DonorName is the shipped behaviour, and a stored prompt version
// written before a field existed renders as it always did.
type RoleData struct {
	DonorName string
	// Recall is true when recall fills the RECALLED MEMORIES section of
	// working memory this session (presence setting recall=wait,
	// background or both).
	Recall bool
	// NoMemoromeTools is true when memorome_search, memorome_read and
	// memorome_list are withheld from the model (recall.tool=off, the
	// default of those modes). The role file must then not tell the model
	// to call them.
	NoMemoromeTools bool
	// Neighbors is true when memorome_neighbors is offered to the model
	// (presence setting recall.neighbors=on).
	Neighbors bool
}

// KnowsRecall reports whether a role-file body follows the recall switches.
// A stored prompt version from before them tells the model to search even
// when the search tools are withheld.
func KnowsRecall(body string) bool {
	return strings.Contains(body, ".NoMemoromeTools")
}

// FillRoleFor executes a role-file template with the session's recall
// switches. An empty donor name becomes "this person".
func FillRoleFor(body string, data RoleData) (string, error) {
	out, err := fillRole(body, data)
	if err != nil {
		return "", fmt.Errorf("role template: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// legacyDonorName is the placeholder prompt versions used before they became
// Go templates. Stored versions still carry it, so it is read as {{.DonorName}}.
const legacyDonorName = "{{DONOR_NAME}}"

func fillDonor(body, donorName string) (string, error) {
	return fillRole(body, RoleData{DonorName: donorName})
}

func fillRole(body string, data RoleData) (string, error) {
	if data.DonorName == "" {
		data.DonorName = "this person"
	}
	body = strings.ReplaceAll(body, legacyDonorName, "{{.DonorName}}")
	tmpl, err := template.New("donor").Parse(strings.TrimSpace(body))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}
