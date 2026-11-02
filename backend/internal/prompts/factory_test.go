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
