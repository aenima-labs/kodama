package prompts

import (
	"strings"
	"testing"
)

func TestFriendTemplateStripsKDL(t *testing.T) {
	t.Parallel()
	raw := Factory(Friend)
	if !strings.Contains(raw, "{{/* KDL-03 */}}") {
		t.Fatal("source is missing the KDL-03 comment")
	}
	if strings.Contains(raw, "how a machine works") {
		t.Fatal("general-knowledge permission still in the source")
	}
	got, err := FillRole(raw, "Elias")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "KDL-") || strings.Contains(got, "{{") {
		t.Fatalf("rendered prompt leaked template text: %s", got)
	}
	if !strings.Contains(got, "Elias") {
		t.Fatal("donor name not filled")
	}
	for _, section := range []string{
		"# Role & Objective",
		"# Personality & Tone",
		"# Context",
		"# Tools",
		"# Instructions / Rules",
		"# Conversation Flow",
		"# Safety & Escalation",
	} {
		if !strings.Contains(got, section) {
			t.Fatalf("missing %s", section)
		}
	}
	for _, tool := range []string{
		"memorome_search",
		"memorome_read",
		"memorome_list",
		"recall_listener",
		"recent_turns",
		"cite",
		"abstain",
	} {
		if !strings.Contains(got, tool) {
			t.Fatalf("missing tool %s", tool)
		}
	}
}

func TestFillRoleEmptyNameAndPlainBody(t *testing.T) {
	t.Parallel()
	got, err := FillRole("Hello {{.DonorName}}.", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Hello this person." {
		t.Fatalf("got %q", got)
	}
	plain := Factory(Interviewer)
	filled, err := FillRole(plain, "Elias")
	if err != nil {
		t.Fatal(err)
	}
	if filled != strings.TrimSpace(plain) {
		t.Fatal("interviewer body changed")
	}
}

func TestFillSchemaAcceptsLegacyPlaceholder(t *testing.T) {
	t.Parallel()
	got, err := FillSchemaMD("# {{DONOR_NAME}} — Memorome Schema, {{.DonorName}}'s pages", "Elias")
	if err != nil {
		t.Fatal(err)
	}
	if got != "# Elias — Memorome Schema, Elias's pages" {
		t.Fatalf("got %q", got)
	}
}

// TestFriendRoleFollowsRecallSwitches: the factory friend file is one
// template for every recall mode. With the memorome lookup tools withheld
// it must not tell the model to call them.
func TestFriendRoleFollowsRecallSwitches(t *testing.T) {
	body := Factory(Friend)
	if !KnowsRecall(body) {
		t.Fatal("the factory friend file must follow the recall switches")
	}

	shipped, err := FillRole(body, "Tessaly")
	if err != nil {
		t.Fatalf("FillRole: %v", err)
	}
	for _, want := range []string{"## memorome_search(query, subject)", "needs memorome_search, then memorome_read, then cite"} {
		if !strings.Contains(shipped, want) {
			t.Fatalf("shipped role lost %q", want)
		}
	}
	if strings.Contains(shipped, "RECALLED MEMORIES") {
		t.Fatal("shipped role mentions the recall section although the mode is tool")
	}

	noTools, err := FillRoleFor(body, RoleData{DonorName: "Tessaly", Recall: true, NoMemoromeTools: true})
	if err != nil {
		t.Fatalf("FillRoleFor: %v", err)
	}
	for _, gone := range []string{"memorome_search", "memorome_read", "memorome_list", "subject=kodama", "Search first", "search first"} {
		if strings.Contains(noTools, gone) {
			t.Fatalf("role without lookup tools still says %q", gone)
		}
	}
	for _, want := range []string{"You have no search tool", "RECALLED MEMORIES", "## cite(path)", "## abstain(reason)", "## recall_listener(query)", "bring that memory up without being asked"} {
		if !strings.Contains(noTools, want) {
			t.Fatalf("role without lookup tools lost %q", want)
		}
	}

	both, err := FillRoleFor(body, RoleData{DonorName: "Tessaly", Recall: true})
	if err != nil {
		t.Fatalf("FillRoleFor: %v", err)
	}
	for _, want := range []string{"RECALLED MEMORIES", "## memorome_search(query, subject)", "you do not need to search or read it again", "bring that memory up without being asked"} {
		if !strings.Contains(both, want) {
			t.Fatalf("role with recall and tools lost %q", want)
		}
	}
	for _, text := range []string{shipped, noTools, both} {
		if strings.Contains(text, "{{") || strings.Contains(text, "KDL-") {
			t.Fatal("template action or comment left in a rendered role")
		}
		if strings.Contains(text, "\n\n\n") {
			t.Fatal("a switch left a run of blank lines in a rendered role")
		}
	}
}

// The factory friend file names memorome_neighbors only when it is offered,
// and is otherwise the same text.
func TestFriendRoleNamesNeighborsOnlyWhenOffered(t *testing.T) {
	t.Parallel()
	body := Factory(Friend)
	render := func(data RoleData) string {
		t.Helper()
		out, err := FillRoleFor(body, data)
		if err != nil {
			t.Fatalf("FillRoleFor: %v", err)
		}
		return out
	}
	off := render(RoleData{DonorName: "Tessaly"})
	if strings.Contains(off, "memorome_neighbors") {
		t.Fatal("the role names memorome_neighbors although it is not offered")
	}
	on := render(RoleData{DonorName: "Tessaly", Neighbors: true})
	start := strings.Index(on, "## memorome_neighbors(path, kind)")
	end := strings.Index(on, "## cite(path)")
	if start < 0 || end < start {
		t.Fatalf("memorome_neighbors is not listed among the tools before cite:\n%s", on)
	}
	if on[:start]+on[end:] != off {
		t.Fatal("offering memorome_neighbors changed more than its own section")
	}
	if strings.Contains(on, "\n\n\n") {
		t.Fatal("the switch left a run of blank lines")
	}
	noTools := render(RoleData{DonorName: "Tessaly", Recall: true, NoMemoromeTools: true, Neighbors: true})
	if strings.Contains(noTools, "memorome_neighbors") {
		t.Fatal("the role names memorome_neighbors with the lookup tools withheld")
	}
}

// A stored prompt version written before the recall fields existed renders
// the same whatever the switches say, and is recognised as such.
func TestFillRoleFor_OldBodyIgnoresRecallSwitches(t *testing.T) {
	old := "You knew {{.DonorName}}. Call memorome_search first."
	plain, err := FillRole(old, "Elias")
	if err != nil {
		t.Fatal(err)
	}
	switched, err := FillRoleFor(old, RoleData{DonorName: "Elias", Recall: true, NoMemoromeTools: true})
	if err != nil {
		t.Fatal(err)
	}
	if plain != switched || plain != "You knew Elias. Call memorome_search first." {
		t.Fatalf("plain=%q switched=%q", plain, switched)
	}
	if KnowsRecall(old) {
		t.Fatal("an old body must not pass for one that follows the recall switches")
	}
}

func TestRecallReaderIsAVersionedTemplate(t *testing.T) {
	t.Parallel()
	if err := CheckName(RecallReader); err != nil {
		t.Fatal(err)
	}
	body := Factory(RecallReader)
	for _, want := range []string{`{"keep": [`, "most needed first", "at most K"} {
		if !strings.Contains(body, want) {
			t.Fatalf("factory recall_reader lacks %q", want)
		}
	}
	rel, err := RelPath(RecallReader)
	if err != nil || rel != "prompts/recall_reader.md" {
		t.Fatalf("RelPath = %q, %v", rel, err)
	}
	root := t.TempDir()
	if err := WriteFactory(root, "donor-aina", "Aina", WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(root, "donor-aina", RecallReader)
	if err != nil || got != body {
		t.Fatalf("deployed recall_reader = %q, %v", got, err)
	}
	if live, err := ReadLive(root, "donor-aina"); err != nil || live[RecallReader] != body {
		t.Fatalf("ReadLive lacks recall_reader: %v", err)
	}
}
