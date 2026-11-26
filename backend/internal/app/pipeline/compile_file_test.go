package pipeline

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseTranscriptFile_Interview(t *testing.T) {
	raw := "# Interview session 1 — the founding\n\n- **Date:** 2026-09-08\n- **Place:** Aina's kitchen\n\n---\n\n" +
		"**Interviewer:** Let's start.\n\n**Aina:** Then we start in 1972.\nIt was May.\n\n**Interviewer:** Elias.\n\n**Aina:** Elias.\n"
	header, turns := ParseTranscriptFile(raw)
	if want := "# Interview session 1 — the founding\n\n- **Date:** 2026-09-08\n- **Place:** Aina's kitchen"; header != want {
		t.Errorf("header = %q, want %q", header, want)
	}
	if len(turns) != 4 {
		t.Fatalf("turns = %d, want 4", len(turns))
	}
	if turns[0].Role != "agent" || turns[1].Role != "donor" {
		t.Errorf("roles = %s, %s; want agent, donor", turns[0].Role, turns[1].Role)
	}
	if want := "Then we start in 1972.\nIt was May."; turns[1].ContentText != want {
		t.Errorf("turn = %q, want %q", turns[1].ContentText, want)
	}
}

func TestParseTranscriptFile_PipelineForm(t *testing.T) {
	raw := "---\nsession_id: abc\nmode: donation\n---\n\n**AGENT** (10:00:00) turn_id=t1: Hello.\n\n**DONOR** (10:00:05) turn_id=t2: We married in 1975.\n\n"
	_, turns := ParseTranscriptFile(raw)
	if len(turns) != 2 || turns[0].Role != "agent" || turns[1].Role != "donor" || turns[1].ContentText != "We married in 1975." {
		t.Fatalf("turns = %+v", turns)
	}
}

func TestParseTranscriptFile_LetterIsOneDonorTurn(t *testing.T) {
	raw := "# Annual letter — January 1993\n\n- **Kind:** L2 artefact\n\n---\n\nDear all,\n\nWe owe nothing to anyone.\n\nAina\n"
	header, turns := ParseTranscriptFile(raw)
	if header != "# Annual letter — January 1993\n\n- **Kind:** L2 artefact" {
		t.Errorf("header = %q", header)
	}
	if len(turns) != 1 || turns[0].Role != "donor" || turns[0].ContentText != "Dear all,\n\nWe owe nothing to anyone.\n\nAina" {
		t.Fatalf("turns = %+v", turns)
	}
}

func TestKeepRawCopy(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "raw", "media", "letter.md")
	if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := keepRawCopy(root, inside, "letter", []byte("x"))
	if err != nil || got != "raw/media/letter.md" {
		t.Fatalf("file already under raw/: got %q, %v", got, err)
	}

	outside := filepath.Join(t.TempDir(), "sitting-06.md")
	got, err = keepRawCopy(root, outside, "sitting-06", []byte("first"))
	if err != nil || got != "raw/transcripts/session-sitting-06.md" {
		t.Fatalf("file from elsewhere: got %q, %v", got, err)
	}
	// raw/ is immutable: a second call with other content keeps the first copy.
	if _, err := keepRawCopy(root, outside, "sitting-06", []byte("second")); err != nil {
		t.Fatal(err)
	}
	kept, _ := os.ReadFile(filepath.Join(root, got))
	if string(kept) != "first" {
		t.Errorf("raw copy = %q, want it left as first written", kept)
	}
}
