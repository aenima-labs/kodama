package onboarding

import "fmt"

// Frontier is the set of nodes eligible for completion/skip right now, for
// one presence's current section. Top is the linear position (the node the
// donor journey is actually working through); OnRequest is every node in
// the section marked on_request that isn't already mid-digression (i.e. not
// already somewhere on the call stack) — those are always additionally
// reachable, which is precisely the graph-over-linear-state-machine
// advantage: "wait, how does this work?" doesn't need to be anticipated by
// an edge from wherever the donor happens to be.
type Frontier struct {
	Section   string
	Stack     []string // bottom-to-top; Stack[len(Stack)-1] == Top.ID
	Top       Node
	OnRequest []Node
	// JourneyComplete is true when the linear journey has ended and only
	// void growth frames the donor entered afterwards are on the stack.
	// Callers that report "onboarding complete" check it alongside ok.
	JourneyComplete bool
}

// growthNodes are nodes that are not in any section graph: one per void
// page (docs/14-memorome.md §5). byID resolves a growth frame on the stack;
// offered are reachable as on_request digressions right now.
type growthNodes struct {
	byID    map[string]Node
	offered []Node
}

// computeFrontier resolves the Frontier for the given section and call
// stack. stack must be non-empty (a section always has at least its entry
// node on the stack) and every id in it must resolve within the section —
// callers get that invariant from Engine.ensureInitialized plus the fact
// that every stack mutation in this package goes through pushFrame/
// popFrame/replaceTop below, all of which operate on already-resolved node
// ids.
func computeFrontier(def *Definition, sectionID string, stack []string) (Frontier, error) {
	return computeFrontierWith(def, sectionID, stack, growthNodes{})
}

// computeFrontierWith is computeFrontier with void growth nodes: a growth
// frame on the stack resolves through growth.byID (a frame whose void is
// gone resolves to missingVoidNode), and growth.offered joins the section's
// on_request nodes.
func computeFrontierWith(def *Definition, sectionID string, stack []string, growth growthNodes) (Frontier, error) {
	g, ok := def.Sections[sectionID]
	if !ok {
		return Frontier{}, fmt.Errorf("onboarding: unknown section %q", sectionID)
	}
	if len(stack) == 0 {
		return Frontier{}, fmt.Errorf("onboarding: empty call stack for section %q", sectionID)
	}
	topID := stack[len(stack)-1]
	top, ok := g.NodeByID(topID)
	if !ok && IsVoidNode(topID) {
		top, ok = growth.byID[topID]
		if !ok {
			top, ok = missingVoidNode(topID), true
		}
	}
	if !ok {
		return Frontier{}, fmt.Errorf("onboarding: section %q: stack top %q is not a node in this section", sectionID, topID)
	}

	onStack := make(map[string]bool, len(stack))
	for _, id := range stack {
		onStack[id] = true
	}
	var onRequest []Node
	for _, n := range g.OnRequestNodes() {
		if !onStack[n.ID] {
			onRequest = append(onRequest, n)
		}
	}
	for _, n := range growth.offered {
		if !onStack[n.ID] {
			onRequest = append(onRequest, n)
		}
	}

	return Frontier{Section: sectionID, Stack: stack, Top: top, OnRequest: onRequest, JourneyComplete: journeyComplete(stack)}, nil
}

// node returns the frontier node with id nodeID: the top or an on_request
// digression.
func (f Frontier) node(nodeID string) (Node, bool) {
	if f.Top.ID == nodeID {
		return f.Top, true
	}
	for _, n := range f.OnRequest {
		if n.ID == nodeID {
			return n, true
		}
	}
	return Node{}, false
}

// inFrontier reports whether nodeID is legally completable/skippable right
// now: either it is the current Top, or it is one of the reachable
// on_request digressions.
func (f Frontier) inFrontier(nodeID string) bool {
	if f.Top.ID == nodeID {
		return true
	}
	for _, n := range f.OnRequest {
		if n.ID == nodeID {
			return true
		}
	}
	return false
}

// resolveNext evaluates a node's outgoing edges in order against facts and
// returns the first matching target. An edge with a nil When is the
// unconditional fallback and always matches — Validate guarantees it, if
// present, is the last edge. terminal is true when the node has no
// outgoing edges at all (a call/return leaf, or a section-terminal
// checkpoint/end node when the node is at stack depth 1).
func resolveNext(n Node, facts Facts) (target string, terminal bool, err error) {
	if len(n.Next) == 0 {
		return "", true, nil
	}
	for _, e := range n.Next {
		if e.When.Eval(facts) {
			return e.To, false, nil
		}
	}
	return "", false, fmt.Errorf("onboarding: node %q: no edge matched (missing unconditional fallback?)", n.ID)
}

// pushFrame returns a new stack with nodeID pushed on top — used both for
// ordinary linear advancement (tail-replace, see replaceTop) and for
// on_request call digressions, where the previous top is deliberately left
// in place beneath the new frame so completing the digression can return to
// it.
func pushFrame(stack []string, nodeID string) []string {
	out := make([]string, len(stack)+1)
	copy(out, stack)
	out[len(stack)] = nodeID
	return out
}

// popFrame returns the stack with its top frame removed, and the id that
// was popped. Popping an empty stack is a programmer error in this package
// (every caller checks length first) and panics rather than silently
// returning a zero value, since a silent wrong answer here would corrupt
// donor state.
func popFrame(stack []string) (rest []string, popped string) {
	if len(stack) == 0 {
		panic("onboarding: popFrame called on empty stack")
	}
	last := len(stack) - 1
	return stack[:last], stack[last]
}

// replaceTop returns the stack with its top frame replaced by nodeID — used
// for ordinary (non-digression) advancement along an edge, where the call
// depth does not change.
func replaceTop(stack []string, nodeID string) []string {
	rest, _ := popFrame(stack)
	return pushFrame(rest, nodeID)
}
