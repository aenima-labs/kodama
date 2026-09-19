package data

import (
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed prompts/friend.md
var factoryFriend string

//go:embed prompts/interviewer.md
var factoryInterviewer string

//go:embed prompts/schema_default.md
var factorySchemaDefault string

func factoryBodies() map[string]string {
	return map[string]string{
		PromptFriend:        strings.TrimSpace(factoryFriend),
		PromptInterviewer:   strings.TrimSpace(factoryInterviewer),
		PromptSchemaDefault: strings.TrimSpace(factorySchemaDefault),
	}
}

var factoryNames = []string{PromptFriend, PromptInterviewer, PromptSchemaDefault}

// FactoryPrompt returns the trimmed factory markdown for a seeded name.
func FactoryPrompt(name string) string {
	return factoryBodies()[name]
}

func seedDefaultPrompts(db *sql.DB) error {
	bodies := factoryBodies()
	for _, name := range factoryNames {
		_, err := db.Exec(
			`INSERT OR IGNORE INTO prompts (name, version, prompt) VALUES (?, 1, ?)`,
			name, bodies[name],
		)
		if err != nil {
			return fmt.Errorf("seed %s v1: %w", name, err)
		}
	}
	return nil
}
