package memorome

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/aenimalabs/kodama/memorome/store"
)

// No silent overwrite (docs/14-memorome.md §4). A memorome_write that rewrites
// a donor page so that something it said is gone must record the change in
// revisions:, or it is refused.
//
// What counts as a changed claim is decided on words, with no model call. Both
// bodies are cut into sentences (at . ! ? and at blank lines, headings and list
// items) and reduced to words: lower case, letters and digits only, markdown
// marks and link targets dropped. A sentence of the old body survives when its
// words appear in the same order in one sentence of the new body, or across
// two neighbouring ones; other words may come between them. So re-wrapping,
// re-formatting, moving paragraphs, adding sentences and adding words inside
// a sentence are free. Deleting a sentence, or changing or dropping any of its
// words (a year, a name, a "not"), is a changed claim, and so is adding a
// negation ("not", "never", "n't") to it. Headings are titles,
// not claims, and are not checked.
//
// A changed claim needs a revisions: entry that the page did not have, with a
// date, a session, the old claim (from) and the new one (to). Entries already
// on the page are history and may not be dropped.

// revisionFields are the fields a new revisions: entry must fill.
var revisionFields = []string{"date", "session", "from", "to"}

var (
	sentenceEnd  = regexp.MustCompile(`[.!?]+["'”’)\]]*(\s+|$)`)
	listItemLine = regexp.MustCompile(`^([-*+]|\d+[.)])\s+`)
	mdLink       = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
)

// revisionsGuarded reports whether rewrites of relPath must record changed
// claims. Synthesis pages are rewritten each pass by design, voids and
// implications are not stated beliefs, open-questions.md is a work list, and
// Kodama's own memory of listeners is not the donor's word.
func revisionsGuarded(relPath string) bool {
	if SubjectOf(relPath) != SubjectDonor {
		return false
	}
	rest := strings.TrimPrefix(relPath, store.CompiledPrefix)
	for _, free := range []string{"synthesis/", "voids/", "implications/", "listeners/"} {
		if strings.HasPrefix(rest, free) {
			return false
		}
	}
	return path.Base(relPath) != "open-questions.md"
}

// checkRevisions refuses a rewrite that drops revisions: entries, or changes
// a claim of the page without a new entry.
func checkRevisions(relPath string, meta map[string]any, body string, existing *ExistingPage) error {
	if !revisionsGuarded(relPath) {
		return nil
	}
	old, _ := existing.Metadata["revisions"].([]any)
	now, isList := meta["revisions"].([]any)
	if !isList && !emptyValue(meta["revisions"]) {
		return fmt.Errorf("unparseable frontmatter: revisions must be a list, each entry with %s and why", strings.Join(revisionFields, ", "))
	}
	if len(now) < len(old) {
		return fmt.Errorf("this rewrite would drop entries from the revisions: of %s (it has %d, the rewrite %d). Revisions are the page's history: keep every entry and add new ones after them", relPath, len(old), len(now))
	}
	lost := lostSentences(existing.Body, body)
	if len(lost) == 0 {
		return nil
	}
	added, incomplete := newRevisions(old, now)
	if added > 0 && incomplete == "" {
		return nil
	}
	shown := lost
	if len(shown) > 3 {
		shown = shown[:3]
	}
	quoted := make([]string, len(shown))
	for i, s := range shown {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	more := ""
	if len(lost) > len(shown) {
		more = fmt.Sprintf(" and %d more", len(lost)-len(shown))
	}
	if incomplete != "" {
		return fmt.Errorf("this rewrite changes what %s says (%s%s are gone or reworded) and its new revisions: entry has no %s. Each new entry needs date, session (raw/transcripts/session-<id>.md), from (the old claim, one line), to (the new claim, one line), and why when they said it", relPath, strings.Join(quoted, "; "), more, incomplete)
	}
	return fmt.Errorf("silent overwrite: this rewrite changes what %s says without a revisions: entry. Gone or reworded: %s%s. If the person changed or corrected what they said, keep the new claim in the body and add a revisions: entry with date, session (raw/transcripts/session-<id>.md), from (the old claim, one line), to (the new claim, one line) and why. If they said something different without saying they were correcting it, leave this page as it is and file the clash as a contradiction void, compiled/voids/conflict-<topic>.md with origin: contradiction, so the donor is asked. If nothing they said changed, keep those sentences word for word and put the new detail around them, or add it with memorome_append", relPath, strings.Join(quoted, "; "), more)
}

// newRevisions counts the entries of now that old does not have. incomplete
// names the first required field a new entry leaves empty.
func newRevisions(old, now []any) (added int, incomplete string) {
	seen := map[string]int{}
	for _, e := range old {
		seen[revisionKey(e)]++
	}
	for _, e := range now {
		k := revisionKey(e)
		if seen[k] > 0 {
			seen[k]--
			continue
		}
		entry, _ := e.(map[string]any)
		for _, f := range revisionFields {
			if emptyValue(entry[f]) {
				if incomplete == "" {
					incomplete = f
				}
			}
		}
		added++
	}
	return added, incomplete
}

func revisionKey(e any) string {
	entry, ok := e.(map[string]any)
	if !ok {
		return fmt.Sprint(e)
	}
	return dayOf(entry["date"]) + "\x00" + fmt.Sprint(entry["from"]) + "\x00" + fmt.Sprint(entry["to"])
}

// dayOf gives a date the same spelling whether it was parsed from the YAML of a
// write (a time.Time) or read back from the stored JSON (an RFC 3339 string).
func dayOf(v any) string {
	switch t := v.(type) {
	case time.Time:
		return t.UTC().Format(time.DateOnly)
	case string:
		if len(t) >= 10 {
			if _, err := time.Parse(time.DateOnly, t[:10]); err == nil {
				return t[:10]
			}
		}
		return t
	}
	return fmt.Sprint(v)
}

// lostSentences returns the sentences of oldBody that do not survive in
// newBody, in the old body's words.
func lostSentences(oldBody, newBody string) []string {
	var next [][]string
	for _, s := range sentences(newBody) {
		next = append(next, claimWords(s))
	}
	var lost []string
	for _, s := range sentences(oldBody) {
		words := claimWords(s)
		if len(words) == 0 || survives(words, next) {
			continue
		}
		lost = append(lost, strings.Join(strings.Fields(s), " "))
	}
	return lost
}

// survives reports whether words occur in order inside one sentence of next,
// or inside two neighbouring ones, with no negation the old sentence lacks.
func survives(words []string, next [][]string) bool {
	for i := range next {
		spans := [][]string{next[i]}
		if i+1 < len(next) {
			spans = append(spans, append(append([]string(nil), next[i]...), next[i+1]...))
		}
		for _, span := range spans {
			if inOrder(words, span) && negations(span) <= negations(words) {
				return true
			}
		}
	}
	return false
}

// negators turn a claim around when they are added to it. "t" is what is left
// of "n't" once words are cut at the apostrophe (the "t" of "isn't").
var negators = map[string]bool{
	"not": true, "no": true, "never": true, "t": true, "cannot": true, "nobody": true,
	"nothing": true, "none": true, "neither": true, "nor": true, "without": true,
}

func negations(words []string) int {
	n := 0
	for _, w := range words {
		if negators[w] {
			n++
		}
	}
	return n
}

func inOrder(words, in []string) bool {
	j := 0
	for _, w := range in {
		if j < len(words) && w == words[j] {
			j++
		}
	}
	return j == len(words)
}

// sentences cuts a markdown body into the sentences its claims are made of.
// Headings, rules and comments are left out.
func sentences(body string) []string {
	var out, para []string
	flush := func() {
		text := strings.Join(para, " ")
		para = para[:0]
		for _, s := range splitSentences(text) {
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
	}
	for _, line := range strings.Split(htmlComment.ReplaceAllString(body, ""), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "", headingLine.MatchString(line), ruleLine.MatchString(line):
			flush()
		case listItemLine.MatchString(line) || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "|"):
			flush()
			para = append(para, line)
		default:
			para = append(para, line)
		}
	}
	flush()
	return out
}

func splitSentences(text string) []string {
	var out []string
	for {
		loc := sentenceEnd.FindStringIndex(text)
		if loc == nil {
			return append(out, text)
		}
		out = append(out, text[:loc[1]])
		text = text[loc[1]:]
		if text == "" {
			return out
		}
	}
}

// claimWords reduces a sentence to its words: link text without the target,
// lower case, letters and digits only.
func claimWords(s string) []string {
	s = mdLink.ReplaceAllString(s, "$1")
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}
