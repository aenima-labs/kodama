// Package prompts is the closed set of system templates (friend, interviewer,
// schema_default, recall_reader), their factory markdown, and the on-disk files a presence
// runs. Authoring and version numbers live in the Postgres catalog; this
// package only names templates and reads/writes markdown on the memorome volume.
package prompts

import "fmt"

const (
	Friend        = "friend"
	Interviewer   = "interviewer"
	SchemaDefault = "schema_default"
	// RecallReader is the system prompt of recall level 2's reader: the
	// model call that keeps the candidate pages a reply needs
	// (internal/deeprecall, ModelReader).
	RecallReader = "recall_reader"
)

// Names is the closed set of templates the platform can version and deploy.
var Names = []string{Friend, Interviewer, SchemaDefault, RecallReader}

// CheckName rejects anything outside the closed set.
func CheckName(name string) error {
	for _, n := range Names {
		if n == name {
			return nil
		}
	}
	return fmt.Errorf("unknown prompt name %q", name)
}

// NameForRole returns the system template a session role loads from disk.
// Donor sessions run interviewer.md; every other role runs friend.md.
func NameForRole(role string) string {
	if role == "donor" {
		return Interviewer
	}
	return Friend
}
