package prompts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/memorome"
)

// The link kinds the factory schema prompt teaches are the ones the
// memorome write guard accepts.
func TestSchemaLinkKindsMatchTheGuard(t *testing.T) {
	schema := prompts.Factory(prompts.SchemaDefault)
	_, list, ok := strings.Cut(schema, "Kinds (use these; do not invent near-synonyms):")
	if !ok {
		t.Fatal("schema_default.md no longer introduces the link kinds as this test expects")
	}
	list, _, _ = strings.Cut(strings.TrimSpace(list), "\n\n")
	var kinds []string
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(list, -1) {
		kinds = append(kinds, m[1])
	}
	if !slices.Equal(kinds, memorome.LinkKinds) {
		t.Errorf("schema kinds = %v\nLinkKinds    = %v", kinds, memorome.LinkKinds)
	}
}
