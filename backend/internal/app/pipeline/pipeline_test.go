package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// TestWriteTranscript_DonorSessionWritesRawTranscript verifies that a donor
// (interview) session's turns are written to the immutable raw transcript
// file, with the donor's role/mode preserved — this is the fix for donor
// conversations never appearing under raw/transcripts/ in the presence memorome
// (previously only listener sessions triggered a maintain job at all).
func TestWriteTranscript_DonorSessionWritesRawTranscript(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "raw", "transcripts", "session-abc123.md")

	turns := []data.Turn{
		{
			SessionID:   "abc123",
			Role:        "donor",
			Mode:        "donation",
			TurnID:      "abc123-1",
			ContentText: "My name is Elias and I grew up in Porto.",
			CreatedAt:   time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		},
		{
			SessionID:   "abc123",
			Role:        "agent",
			Mode:        "donation",
			TurnID:      "abc123-1",
			ContentText: "That's wonderful — tell me more about Porto.",
			CreatedAt:   time.Date(2026, 1, 1, 10, 0, 5, 0, time.UTC),
		},
	}

	if err := writeTranscript(path, "abc123", turns); err != nil {
		t.Fatalf("writeTranscript() error = %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected transcript file to exist: %v", err)
	}
	content := string(got)

	if !strings.Contains(content, "session_id: abc123") {
		t.Errorf("transcript missing session_id frontmatter, got:\n%s", content)
	}
	if !strings.Contains(content, "mode: donation") {
		t.Errorf("transcript should record mode=donation for a donor session, got:\n%s", content)
	}
	if !strings.Contains(content, "**DONOR**") {
		t.Errorf("transcript missing DONOR turn, got:\n%s", content)
	}
	if !strings.Contains(content, "turn_id=abc123-1") {
		t.Errorf("transcript missing turn_id, got:\n%s", content)
	}
	if !strings.Contains(content, "My name is Elias") {
		t.Errorf("transcript missing donor turn content, got:\n%s", content)
	}
	if !strings.Contains(content, "**AGENT**") {
		t.Errorf("transcript missing AGENT turn, got:\n%s", content)
	}
}

// TestWriteTranscript_Immutable verifies that an existing transcript file is
// never overwritten (the "immutable" contract documented in SCHEMA.md).
func TestWriteTranscript_Immutable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "session-xyz.md")

	original := []data.Turn{{SessionID: "xyz", Role: "donor", Mode: "donation", ContentText: "first"}}
	if err := writeTranscript(path, "xyz", original); err != nil {
		t.Fatalf("initial writeTranscript() error = %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read initial transcript: %v", err)
	}

	// Attempt to overwrite with different content — should be a silent no-op.
	changed := []data.Turn{{SessionID: "xyz", Role: "donor", Mode: "donation", ContentText: "SHOULD NOT APPEAR"}}
	if err := writeTranscript(path, "xyz", changed); err != nil {
		t.Fatalf("second writeTranscript() error = %v", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read transcript after second write: %v", err)
	}
	if string(before) != string(after) {
		t.Errorf("expected transcript to remain unchanged (immutable), before=%q after=%q", before, after)
	}
	if strings.Contains(string(after), "SHOULD NOT APPEAR") {
		t.Errorf("transcript was overwritten despite immutability contract")
	}
}
