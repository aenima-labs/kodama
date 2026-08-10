package onboarding

import (
	"strings"
	"testing"
)

// minimalValidDefinition builds the smallest Definition that passes
// Validate: one section, two nodes, one instrument and one module each
// referenced exactly once, one declared fact. Individual tests mutate a
// copy of this to introduce exactly one defect, so a failing assertion
// clearly indicts one invariant at a time.
func minimalValidDefinition() *Definition {
	inst := &Instrument{ID: "inst-a", Items: []InstrumentItem{{ID: 1, Text: "q1"}}}
	mod := &Module{ID: "mod-a", Questions: []ModuleQuestion{{ID: 1, Text: "q1"}}}
	sec := &SectionGraph{
		ID:    "sec",
		Entry: "start",
		Nodes: []Node{
			{ID: "start", Type: "say", Success: &Predicate{Fact: "greeted", Op: "is_set"},
				Next: []Edge{{To: "done"}}},
			{ID: "done", Type: "checkpoint", Success: &Predicate{Fact: "done", Op: "is_set"}},
		},
	}
	return &Definition{
		Version:     1,
		SectionIDs:  []string{"sec"},
		Sections:    map[string]*SectionGraph{"sec": sec},
		Instruments: map[string]*Instrument{"inst-a": inst},
		Modules:     map[string]*Module{"mod-a": mod},
		Facts: map[string]Fact{
			"greeted": {Key: "greeted", Type: "bool"},
			"done":    {Key: "done", Type: "bool"},
		},
	}
}

func TestValidate_MinimalDefinitionHasOnlyOrphanErrors(t *testing.T) {
	def := minimalValidDefinition()
	err := Validate(def)
	if err == nil {
		t.Fatalf("expected orphaned-instrument/module errors, got nil")
	}
	ve, ok := err.(ValidationErrors)
	if !ok {
		t.Fatalf("expected ValidationErrors, got %T", err)
	}
	for _, e := range ve {
		if !strings.Contains(e.Error(), "never referenced") {
			t.Errorf("unexpected error in base fixture: %v", e)
		}
	}
}

// withFormNode wires a "form" node referencing inst-a into the linear flow
// (start -> answer -> done) and an on_request "form" node referencing
// mod-a, so both banks are exercised — the base fixture this returns
// should pass Validate cleanly.
func withFormNode(def *Definition) *Definition {
	sec := def.Sections["sec"]
	sec.Nodes = append(sec.Nodes, Node{
		ID: "answer", Type: "form", Bank: "instrument", Ref: "inst-a",
		Success: &Predicate{Fact: "instrument.inst-a.complete", Op: "is_set"},
		Next:    []Edge{{To: "done"}},
	})
	def.Facts["instrument.inst-a.complete"] = Fact{Key: "instrument.inst-a.complete", Type: "bool"}
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "start" {
			sec.Nodes[i].Next = []Edge{{To: "answer"}}
		}
	}
	sec.Nodes = append(sec.Nodes, Node{
		ID: "digress", Type: "form", Bank: "module", Ref: "mod-a", OnRequest: true,
		Success: &Predicate{Fact: "module.mod-a.complete", Op: "is_set"},
	})
	def.Facts["module.mod-a.complete"] = Fact{Key: "module.mod-a.complete", Type: "bool"}
	return def
}

func TestValidate_WellFormedDefinitionPasses(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	if err := Validate(def); err != nil {
		t.Fatalf("expected no errors, got: %v", err)
	}
}

func TestValidate_DuplicateNodeID(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	sec.Nodes = append(sec.Nodes, Node{ID: "start", Type: "say", Next: []Edge{{To: "done"}}})
	assertHasError(t, def, "duplicate node id")
}

func TestValidate_UnknownEdgeTarget(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "answer" {
			sec.Nodes[i].Next = []Edge{{To: "nonexistent"}}
		}
	}
	assertHasError(t, def, `unknown node "nonexistent"`)
}

func TestValidate_UndeclaredFact(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "done" {
			sec.Nodes[i].Success = &Predicate{Fact: "totally.undeclared", Op: "is_set"}
		}
	}
	assertHasError(t, def, "undeclared fact")
}

func TestValidate_UnreachableNode(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	sec.Nodes = append(sec.Nodes, Node{ID: "orphan", Type: "checkpoint", Success: &Predicate{Fact: "greeted", Op: "is_set"}})
	assertHasError(t, def, `node "orphan" is unreachable`)
}

func TestValidate_UnconditionalEdgeMustBeLast(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "start" {
			sec.Nodes[i].Next = []Edge{
				{To: "done"}, // unconditional, but not last
				{When: &Predicate{Fact: "greeted", Op: "is_set"}, To: "answer"},
			}
		}
	}
	assertHasError(t, def, "unconditional edge")
}

func TestValidate_UnknownPredicateOp(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "done" {
			sec.Nodes[i].Success = &Predicate{Fact: "greeted", Op: "matches_regex"}
		}
	}
	assertHasError(t, def, "unknown predicate op")
}

func TestValidate_UnknownInstrumentRef(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	sec := def.Sections["sec"]
	for i := range sec.Nodes {
		if sec.Nodes[i].ID == "answer" {
			sec.Nodes[i].Ref = "no-such-instrument"
		}
	}
	assertHasError(t, def, "unknown instrument ref")
}

func TestValidate_OrphanedInstrumentAndModule(t *testing.T) {
	def := minimalValidDefinition() // no form node yet: inst-a/mod-a unreferenced
	assertHasError(t, def, `instrument "inst-a" is defined but never referenced`)
	assertHasError(t, def, `module "mod-a" is defined but never referenced`)
}

func TestValidate_EntryNodeMissing(t *testing.T) {
	def := withFormNode(minimalValidDefinition())
	def.Sections["sec"].Entry = "does-not-exist"
	assertHasError(t, def, "is not a node in this section")
}

func assertHasError(t *testing.T, def *Definition, substr string) {
	t.Helper()
	err := Validate(def)
	if err == nil {
		t.Fatalf("expected an error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("expected error containing %q, got: %v", substr, err)
	}
}
