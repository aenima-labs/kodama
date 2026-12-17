package search

import "strings"

// Window is how many of the newest utterances form the level-0 search query.
const Window = 3

// skipPrefixes lists compiled pages recall never returns: the session brief
// already carries the synthesis pages, and the catalog and changelog are
// not memories.
var skipPrefixes = []string{"compiled/synthesis/", "compiled/index.md", "compiled/log.md"}

// SkipCount is how many prefixes Skipped can drop; a search asks for this many
// more pages so a skipped page does not shorten the list.
var SkipCount = len(skipPrefixes)

// Skipped reports whether recall never returns path (every level skips the
// same pages).
func Skipped(path string) bool { return skipped(path) }

func skipped(path string) bool {
	for _, prefix := range skipPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// Ambience is the search query for a conversation tail: its newest Window
// utterances that have text, oldest first, joined by spaces.
func Ambience(tail []Utterance) string { return AmbienceN(tail, Window) }

// AmbienceN is Ambience over the newest n utterances that have text; n below
// 1 means Window. Benchmarks vary n to measure the query window.
func AmbienceN(tail []Utterance, n int) string {
	if n < 1 {
		n = Window
	}
	kept := make([]string, 0, n)
	for i := len(tail) - 1; i >= 0 && len(kept) < n; i-- {
		if text := strings.TrimSpace(tail[i].Text); text != "" {
			kept = append(kept, text)
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, " ")
}
