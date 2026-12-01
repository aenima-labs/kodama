package promptctx

import (
	"fmt"
	"strings"
	"testing"
)

func voidsFixture(n int) VoidsView {
	var v VoidsView
	for i := 0; i < n; i++ {
		v.Offered = append(v.Offered, VoidView{
			NodeID:      fmt.Sprintf("void.v%d", i),
			Title:       fmt.Sprintf("Void number %d", i),
			Priority:    "high",
			Lifecycle:   "open",
			Elicitation: "Tell me about it.",
		})
	}
	return v
}

func TestRenderVoids_KeepsOrderAndWholeLines(t *testing.T) {
	view := voidsFixture(3)
	view.Offered[0].Lifecycle = "scheduled"
	view.Offered[0].Cues = []string{"after the harvest"}
	text, err := RenderVoids(view, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "VOIDS (") || !strings.Contains(text, "onboarding_enter_node") {
		t.Fatalf("missing guidance:\n%s", text)
	}
	i0, i1, i2 := strings.Index(text, "void.v0"), strings.Index(text, "void.v1"), strings.Index(text, "void.v2")
	if i0 < 0 || !(i0 < i1 && i1 < i2) {
		t.Fatalf("order lost:\n%s", text)
	}
	if !strings.Contains(text, "- void.v0 (high, scheduled; they said to come back to it when: after the harvest): Void number 0. A way in: \"Tell me about it.\"") {
		t.Fatalf("line format:\n%s", text)
	}
}

func TestRenderVoids_Budget(t *testing.T) {
	full, err := RenderVoids(voidsFixture(3), 5000)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(full, "\n")
	headLen := len(strings.Join(lines[:len(lines)-3], "\n"))
	// Room for the guidance and one void line, not two.
	budget := headLen + 1 + len(lines[len(lines)-3]) + 10
	got, err := RenderVoids(voidsFixture(3), budget)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > budget || !strings.Contains(got, "void.v0") || strings.Contains(got, "void.v1") {
		t.Fatalf("budget %d gave %d chars:\n%s", budget, len(got), got)
	}
	// No room for one void: nothing, not a bare header.
	if got, _ := RenderVoids(voidsFixture(3), headLen+5); got != "" {
		t.Fatalf("expected empty, got:\n%s", got)
	}
	// Never more than VoidsMaxItems, never more than VoidsBudget.
	got, _ = RenderVoids(voidsFixture(VoidsMaxItems+3), 100000)
	if n := strings.Count(got, "\n- void."); n > VoidsMaxItems || len(got) > VoidsBudget {
		t.Fatalf("%d voids, %d chars", n, len(got))
	}
	if got, _ := RenderVoids(VoidsView{}, 5000); got != "" {
		t.Fatalf("no voids rendered %q", got)
	}
}

func TestRenderWorkingMemory_VoidsInControlSlot(t *testing.T) {
	text, err := RenderWorkingMemory(Turn{Role: "donor", Voids: voidsFixture(2)})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := strings.Index(text, "control:")
	if ctrl < 0 || !strings.Contains(text[ctrl:], "void.v1") {
		t.Fatalf("voids not in control slot:\n%s", text)
	}
}
