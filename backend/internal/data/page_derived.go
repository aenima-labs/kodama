package data

import "context"

// writeDerivedTables rebuilds the derived tables of one page from its
// metadata. The tables come with W-009 (links, cues, revisions, voids).
func writeDerivedTables(_ context.Context, _ execer, _, _, _ string, _ map[string]any) error {
	return nil
}
