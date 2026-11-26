package harness

import (
	"regexp"
	"strings"
)

// A local model sometimes writes the citation instead of calling the tool:
// a line "cite(compiled/events/x.md)" or "cite: compiled/events/x.md" before
// the claim. Provenance only accepts a tool call, so the claim behind such a
// line was stripped and the gate spoke its limit sentence, or, when the
// classifier released the draft, the line itself was spoken.
//
// The recorder treats such a line as a cite call when its page is one the
// model was shown this turn: a page recall put in working memory, or one it
// read with memorome_read. A line naming any other page binds nothing, so
// the claim after it stays uncited and the gate treats it as before. Either
// way the line is never spoken.
var textCiteLine = regexp.MustCompile(`(?i)^[ \t]*cite[ \t]*(?:\([ \t]*["'` + "`" + `]?([^"'` + "`" + `()\s]+)["'` + "`" + `]?[ \t]*\)|:[ \t]*["'` + "`" + `]?([^"'` + "`" + `\s]+)["'` + "`" + `]?)`)

// parseTextCite returns the cited path and the rest of the line when line
// starts with a written citation.
func parseTextCite(line string) (path, rest string, ok bool) {
	m := textCiteLine.FindStringSubmatchIndex(line)
	if m == nil {
		return "", "", false
	}
	switch {
	case m[2] >= 0:
		path = line[m[2]:m[3]]
	case m[4] >= 0:
		path = line[m[4]:m[5]]
	}
	return path, line[m[1]:], path != ""
}

// mayBeTextCite reports whether a partial line could still turn into a
// written citation, so the recorder holds it back until the line is whole.
func mayBeTextCite(partial string) bool {
	s := strings.ToLower(strings.TrimLeft(partial, " \t"))
	if len(s) < len("cite") {
		return strings.HasPrefix("cite", s)
	}
	return strings.HasPrefix(s, "cite")
}

// stripTextCites removes written citations from text that is about to be
// spoken without passing through the recorder (a released draft).
func stripTextCites(text string) string {
	lines := strings.SplitAfter(text, "\n")
	var b strings.Builder
	for _, line := range lines {
		if _, rest, ok := parseTextCite(line); ok {
			if strings.TrimSpace(rest) == "" {
				continue
			}
			line = strings.TrimLeft(rest, " \t")
		}
		b.WriteString(line)
	}
	return b.String()
}
