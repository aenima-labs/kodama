package onboarding

import "testing"

func testGraphDef() *Definition {
	sec := &SectionGraph{
		ID:    "sec",
		Entry: "a",
		Nodes: []Node{
			{ID: "a", Type: "say", Next: []Edge{
				{When: &Predicate{Fact: "route", Op: "eq", Value: "b"}, To: "b"},
				{To: "c"}, // unconditional fallback
			}},
			{ID: "b", Type: "say", Next: []Edge{{To: "c"}}},
			{ID: "c", Type: "checkpoint"},                // terminal leaf
			{ID: "helper", Type: "say", OnRequest: true}, // on_request call/return leaf
		},
	}
	return &Definition{SectionIDs: []string{"sec"}, Sections: map[string]*SectionGraph{"sec": sec}}
}

func TestResolveNext_UnconditionalFallback(t *testing.T) {
	def := testGraphDef()
	a, _ := def.Sections["sec"].NodeByID("a")
	target, terminal, err := resolveNext(a, Facts{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if terminal {
		t.Fatalf("expected non-terminal")
	}
	if target != "c" {
		t.Fatalf("expected fallback to c, got %q", target)
	}
}

func TestResolveNext_ConditionalEdgeWins(t *testing.T) {
	def := testGraphDef()
	a, _ := def.Sections["sec"].NodeByID("a")
	target, _, err := resolveNext(a, Facts{"route": "b"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target != "b" {
		t.Fatalf("expected conditional edge to b, got %q", target)
	}
}

func TestResolveNext_TerminalNode(t *testing.T) {
	def := testGraphDef()
	c, _ := def.Sections["sec"].NodeByID("c")
	_, terminal, err := resolveNext(c, Facts{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !terminal {
		t.Fatalf("expected terminal for a node with no edges")
	}
}

func TestComputeFrontier_TopAndOnRequest(t *testing.T) {
	def := testGraphDef()
	fr, err := computeFrontier(def, "sec", []string{"a"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fr.Top.ID != "a" {
		t.Fatalf("expected top=a, got %s", fr.Top.ID)
	}
	if len(fr.OnRequest) != 1 || fr.OnRequest[0].ID != "helper" {
		t.Fatalf("expected on_request=[helper], got %+v", fr.OnRequest)
	}
	if !fr.inFrontier("a") || !fr.inFrontier("helper") {
		t.Fatalf("expected both a and helper to be in frontier")
	}
	if fr.inFrontier("b") || fr.inFrontier("c") {
		t.Fatalf("expected b and c to NOT be in frontier while top is a")
	}
}

func TestComputeFrontier_OnRequestAlreadyOnStackIsExcluded(t *testing.T) {
	def := testGraphDef()
	// Simulate mid-digression: "helper" is already on the stack (it's the
	// top), so it should not also appear in OnRequest (you can't digress
	// into the node you're already digressing into).
	fr, err := computeFrontier(def, "sec", []string{"a", "helper"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fr.Top.ID != "helper" {
		t.Fatalf("expected top=helper, got %s", fr.Top.ID)
	}
	if len(fr.OnRequest) != 0 {
		t.Fatalf("expected no on_request nodes while already digressing into the only one, got %+v", fr.OnRequest)
	}
}

func TestComputeFrontier_EmptyStackErrors(t *testing.T) {
	def := testGraphDef()
	if _, err := computeFrontier(def, "sec", nil); err == nil {
		t.Fatalf("expected an error for an empty stack")
	}
}

func TestComputeFrontier_UnknownSectionErrors(t *testing.T) {
	def := testGraphDef()
	if _, err := computeFrontier(def, "nope", []string{"a"}); err == nil {
		t.Fatalf("expected an error for an unknown section")
	}
}

func TestStackHelpers_PushPopReplace(t *testing.T) {
	stack := []string{"a"}

	stack = pushFrame(stack, "helper")
	if len(stack) != 2 || stack[1] != "helper" {
		t.Fatalf("pushFrame: unexpected stack %v", stack)
	}

	rest, popped := popFrame(stack)
	if popped != "helper" || len(rest) != 1 || rest[0] != "a" {
		t.Fatalf("popFrame: unexpected rest=%v popped=%q", rest, popped)
	}

	stack = replaceTop(rest, "b")
	if len(stack) != 1 || stack[0] != "b" {
		t.Fatalf("replaceTop: unexpected stack %v", stack)
	}
}

func TestPopFrame_PanicsOnEmptyStack(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected popFrame to panic on an empty stack")
		}
	}()
	popFrame(nil)
}
