package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSTTVocabularyFromTheAinaStarter(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "data", "memorome-starter", "donor-aina", "compiled", "entities")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if title := frontmatterTitle(string(b)); title != "" {
			titles = append(titles, title)
		}
	}
	if len(titles) != len(entries) {
		t.Fatalf("titles %v from %d pages", titles, len(entries))
	}

	got := sttVocabulary("Aina Kaarnisto", "Kaisa", titles)
	for _, want := range []string{"Kodama", "Aina Kaarnisto", "Kaisa", "Elias Kaarnisto", "Martta", "Eero", "Pyhäjärvi"} {
		if !strings.Contains(got, want) {
			t.Errorf("vocabulary %q lacks %q", got, want)
		}
	}
	if !strings.HasPrefix(got, "Talking with Kodama about Aina Kaarnisto, Kaisa") || !strings.HasSuffix(got, ".") {
		t.Errorf("vocabulary %q", got)
	}
	if strings.Count(got, "Kaisa Kaarnisto") != 1 {
		t.Errorf("each name once: %q", got)
	}
	if len(got) > sttVocabularyLimit {
		t.Errorf("vocabulary is %d chars, limit %d", len(got), sttVocabularyLimit)
	}
}

func TestSTTVocabularyNeedsANameBesidesKodama(t *testing.T) {
	if got := sttVocabulary("", "", nil); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := sttVocabulary(" ", "kodama", nil); got != "" {
		t.Fatalf("got %q", got)
	}
	long := make([]string, 200)
	for i := range long {
		long[i] = strings.Repeat("x", 5) + string(rune('a'+i%26)) + strings.Repeat("y", i%7)
	}
	if got := sttVocabulary("Aina", "", long); len(got) > sttVocabularyLimit || !strings.HasSuffix(got, ".") {
		t.Fatalf("long list: %d chars %q", len(got), got[len(got)-20:])
	}
}

func TestFrontmatterTitle(t *testing.T) {
	for page, want := range map[string]string{
		"---\ntitle: Martta\nstatus: x\n---\n# Martta": "Martta",
		"---\ntitle: \"Lake Pyhäjärvi\"\n---\n":        "Lake Pyhäjärvi",
		"# No front matter\ntitle: nope":               "",
		"---\ntags: [a]\n---\n":                        "",
	} {
		if got := frontmatterTitle(page); got != want {
			t.Errorf("%q: got %q want %q", page, got, want)
		}
	}
}
