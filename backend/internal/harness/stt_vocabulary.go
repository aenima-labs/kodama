// cspell:words Ayna Eina

package harness

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
)

// sttVocabularyLimit keeps the speech-to-text prompt short. Whisper reads at
// most the last 224 tokens of it, and a long list of names makes it more
// likely to echo the prompt on a near-silent clip.
const sttVocabularyLimit = 400

// sttVocabulary is the speech-to-text prompt for a session: the names a
// listener is likely to say, so they come back spelled right. On 15–16 Nov
// 2026 whisper-1 heard "Aina" as Emma, Ana, Amer, Amor, Ayna and Eina, and
// "Kaisa" as Kaiser; the guide then said "I'm Kodama, not Emma" aloud.
//
// The names are Kodama, the presence, the listener, and the title of every
// compiled/entities page in the presence's memorome (people, the mill, the
// lake). Empty when there is nothing to list.
func sttVocabulary(donorName, listenerName string, entityTitles []string) string {
	seen := map[string]bool{}
	var names []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			return
		}
		seen[key] = true
		names = append(names, name)
	}
	add(kodamaName)
	add(donorName)
	add(listenerName)
	for _, t := range entityTitles {
		add(t)
	}
	if len(names) <= 1 {
		return ""
	}
	// A transcript-like sentence works better as a Whisper prompt than a bare
	// list, and keeps the punctuation it should copy.
	out := "Talking with " + names[0] + " about " + names[1]
	for _, n := range names[2:] {
		next := out + ", " + n
		if len(next)+1 > sttVocabularyLimit {
			break
		}
		out = next
	}
	return out + "."
}

// memoromeEntityTitles reads the title: line of every page under
// compiled/entities/ in the presence's memorome, sorted by file name. A
// memorome without that folder has none.
func memoromeEntityTitles(slug string) []string {
	if slug == "" {
		return nil
	}
	dir := filepath.Join(config.MemoromeRoot(), slug, "compiled", "entities")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var titles []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if t := frontmatterTitle(string(b)); t != "" {
			titles = append(titles, t)
		}
	}
	return titles
}

// frontmatterTitle is the title: value of a page's YAML front matter.
func frontmatterTitle(page string) string {
	if !strings.HasPrefix(page, "---") {
		return ""
	}
	rest := page[3:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		if v, ok := strings.CutPrefix(line, "title:"); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}
