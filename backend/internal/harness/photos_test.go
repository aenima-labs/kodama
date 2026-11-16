package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

func TestPhotoCatalogueFromTheAinaStarter(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina", "raw", "media", "photos", "photos.md"))
	if err != nil {
		t.Fatal(err)
	}
	cat := parsePhotoCatalogue(string(b))
	if len(cat) != 17 {
		t.Fatalf("got %d photos, want 17: %+v", len(cat), cat)
	}
	for _, p := range cat {
		if _, err := os.Stat(filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina", "raw", "media", "photos", p.File)); err != nil {
			t.Errorf("%s: %v", p.File, err)
		}
		if _, err := os.Stat(filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina", filepath.FromSlash(p.Page))); err != nil {
			t.Errorf("%s names page %s: %v", p.File, p.Page, err)
		}
	}

	shown := map[string]bool{}
	got, ok := pickPhoto(cat, []string{"compiled/events/meeting-elias.md"}, shown)
	if !ok || got.File != "dance-1972.jpg" || got.Year != "1972" {
		t.Fatalf("meeting-elias: %+v %v", got, ok)
	}
	// Elias's page has three photos; each turn shows the next one.
	var files []string
	for i := 0; i < 4; i++ {
		p, ok := pickPhoto(cat, []string{"entities/elias-kaarnisto.md"}, shown)
		if !ok {
			break
		}
		shown[p.File] = true
		files = append(files, p.File)
	}
	if len(files) != 3 || files[0] != "elias-fireman-1970.jpg" {
		t.Fatalf("elias photos in order: %v", files)
	}
	if _, ok := pickPhoto(cat, []string{"compiled/voids/succession-reasons.md"}, shown); ok {
		t.Fatal("a void has no photo")
	}
}

func TestRevealPhotoOnlyBesideAnUnalteredReply(t *testing.T) {
	cat := []familyPhoto{{File: "dance-1972.jpg", Year: "1972", Caption: "The dance hall.", Page: "compiled/events/meeting-elias.md"}}
	shown := map[string]bool{}
	cite := []string{"compiled/events/meeting-elias.md"}
	for _, out := range []*TurnOutcome{
		{Reply: "I can't say.", CitePaths: cite, Gate: guardrails.Gate{Output: guardrails.GateTemplate}},
		{Reply: "Let me put it another way.", CitePaths: cite, Gate: guardrails.Gate{Output: guardrails.GateReframe}},
		{Reply: "", CitePaths: cite},
		{Reply: "She never told me.", Abstained: true},
		{Reply: "They met in Tampere."},
	} {
		if msg, ok := photoReveal(out, cat, shown); ok {
			t.Fatalf("photo beside %+v: %v", out, msg)
		}
	}
	msg, ok := photoReveal(&TurnOutcome{Reply: "They met at a dance in Tampere in 1972.", CitePaths: cite, Gate: guardrails.Gate{Output: guardrails.GateAllow}}, cat, shown)
	if !ok || msg["type"] != "reveal.photo" || msg["file"] != "dance-1972.jpg" || msg["caption"] != "The dance hall." || msg["year"] != "1972" {
		t.Fatalf("msg %v %v", msg, ok)
	}
	if _, ok := photoReveal(&TurnOutcome{Reply: "Again, the dance.", CitePaths: cite}, cat, shown); ok {
		t.Fatal("the same photo twice in one session")
	}
}

// A cited answer that abstains on one detail keeps its photo (rehearsal,
// 16 Nov 2026: the dance photo never came up for "where exactly did they
// meet?").
func TestRevealPhotoBesideACitedAnswerWithAGap(t *testing.T) {
	cat := []familyPhoto{{File: "dance-1972.jpg", Year: "1972", Caption: "The dance hall.", Page: "compiled/events/meeting-elias.md"}}
	out := &TurnOutcome{
		Reply:     "She said it was a Saturday dance hall in Tampere, in May 1972. She never named the hall.",
		CitePaths: []string{"compiled/events/meeting-elias.md"},
		Abstained: true,
		Gate:      guardrails.Gate{Output: guardrails.GateAllow},
	}
	msg, ok := photoReveal(out, cat, map[string]bool{})
	if !ok || msg["file"] != "dance-1972.jpg" {
		t.Fatalf("msg %v %v", msg, ok)
	}
}
