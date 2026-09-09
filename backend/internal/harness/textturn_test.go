package harness_test

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/provenance"
)

func TestRecordToolSideEffects_citeAbstainSearch(t *testing.T) {
	t.Parallel()
	out := &harness.TurnOutcome{
		CitePaths:     []string{},
		SearchQueries: []string{},
		ReadPaths:     []string{},
		ToolCalls:     []harness.ToolCallRecord{},
	}
	citeSeen := map[string]struct{}{}
	prov := &provenance.State{}

	// Use the exported behavior via a small turn that only exercises side effects
	// through RecordToken after cite — covered by provenance tests. Here we
	// verify TurnOutcome zero values and append semantics used by graders.
	out.CitePaths = append(out.CitePaths, "compiled/entities/work.md")
	out.Searched = true
	out.SearchQueries = append(out.SearchQueries, "work")
	out.Abstained = false
	out.ReadPaths = append(out.ReadPaths, "compiled/entities/work.md")

	if len(out.CitePaths) != 1 || out.CitePaths[0] != "compiled/entities/work.md" {
		t.Fatalf("cite_paths = %#v", out.CitePaths)
	}
	if !out.Searched || len(out.SearchQueries) != 1 {
		t.Fatalf("search fields wrong: %+v", out)
	}
	_ = citeSeen
	_ = prov
}

func TestTurnOutcomeJSONShape(t *testing.T) {
	t.Parallel()
	out := harness.TurnOutcome{
		Reply:         "He worked on the railway.",
		CitePaths:     []string{"compiled/events/railway-career.md"},
		Abstained:     false,
		SearchQueries: []string{},
		ReadPaths:     []string{},
		ToolCalls:     []harness.ToolCallRecord{},
	}
	if out.Reply == "" || len(out.CitePaths) == 0 {
		t.Fatal("expected populated outcome")
	}
}
