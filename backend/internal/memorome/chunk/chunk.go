package chunk

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chunk is one embedded piece of a page body.
type Chunk struct {
	// Ord numbers the chunks of a page from 0, in body order.
	Ord int
	// Start and End are the chunk's byte span in the body. The spans of a
	// page's chunks follow each other and cover the whole body.
	Start, End int
	// Context is the prefix embedded before the span: the page title and
	// the heading path, ending in a blank line, or empty.
	Context string
	// Text is what is embedded: Context and the span without its leading
	// and trailing white space.
	Text string
}

// Hash identifies a chunk's embedded text, so a stored vector is reused
// only for exactly the text it was made from.
func (c Chunk) Hash() string { return TextHash(c.Text) }

// TextHash is the hex SHA-256 of an embedded text.
func TextHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Embedded rebuilds the embedded text of a stored chunk from its context
// and the page body.
func Embedded(context, body string, start, end int) string {
	return context + strings.TrimSpace(body[start:end])
}

// Text cuts a text with no title, such as a conversation turn.
func Text(body string) []Chunk { return Page("", body) }

// Page cuts a page body into chunks. It depends on nothing but its
// arguments and Version: the same page gives the same chunks on every
// runtime, which is what lets a memorome move between them with its
// vectors.
//
// The body is read as markdown blocks (headings, fenced code, runs of
// non-blank lines). A heading starts a new chunk unless the chunk so far is
// small; blocks are packed up to Target units; a block over Max is split at
// sentence ends, then line ends, then white space, then code points. A body
// with no text gives one chunk holding the title, or none without a title.
func Page(title, body string) []Chunk {
	chunks, _ := page(title, body, Options{})
	return chunks
}

// Options changes the chunking for measurement. Stored vectors always come
// from Page, whose rules are Version; another option set is another
// chunking.
type Options struct {
	// Target replaces Target when it is between 1 and Max.
	Target int
	// NoContext leaves the title and heading path out of the embedded text.
	NoContext bool
}

func (o Options) target() int {
	if o.Target > 0 && o.Target <= Max {
		return o.Target
	}
	return Target
}

// PageWith is Page with options, for measuring the choices Version makes.
func PageWith(title, body string, o Options) []Chunk {
	chunks, _ := page(title, body, o)
	return chunks
}

// page is Page, also counting the chunks the last-resort cut had to shorten.
// The packing rules keep every chunk within the bounds, so the count is
// always 0; the tests assert it, and the cut only keeps a bug in those rules
// from becoming a failed embedding.
func page(title, body string, o Options) ([]Chunk, int) {
	title = oneLine(title)
	blocks := readBlocks(body)
	if len(blocks) == 0 {
		if title == "" {
			return nil, 0
		}
		text := headWithin(title, Max+MaxContext, MaxBodyBytes+MaxContextBytes)
		return []Chunk{{Ord: 0, Start: 0, End: len(body), Text: text}}, 0
	}
	var pieces []piece
	for _, b := range blocks {
		pieces = append(pieces, b.pieces(body, o.target())...)
	}
	chunks := pack(title, body, pieces, o)
	cut := 0
	for i := range chunks {
		if !Fits(chunks[i].Text) {
			chunks[i].Text = FitHead(chunks[i].Text)
			cut++
		}
	}
	return chunks, cut
}

// ---- blocks ----------------------------------------------------------------

type blockKind int

const (
	kindText blockKind = iota
	kindHeading
	kindFence
)

type block struct {
	kind       blockKind
	start, end int      // bytes; end is the start of the next block
	path       []string // heading path at this block, a heading's own text last
	lines      bool     // split at line ends before sentence ends
}

type line struct {
	start, end int // end includes the newline
	text       string
}

func splitLines(body string) []line {
	var out []line
	for start := 0; start < len(body); {
		end := strings.IndexByte(body[start:], '\n')
		if end < 0 {
			end = len(body)
		} else {
			end += start + 1
		}
		out = append(out, line{start: start, end: end, text: strings.TrimRight(body[start:end], "\r\n")})
		start = end
	}
	return out
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

// heading returns the level and text of an ATX heading line.
func heading(s string) (int, string, bool) {
	t := strings.TrimLeft(s, " ")
	if len(s)-len(t) > 3 {
		return 0, "", false
	}
	level := 0
	for level < len(t) && t[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return 0, "", false
	}
	rest := t[level:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	rest = strings.TrimSpace(rest)
	// A closing run of #s, separated by a space, is not part of the text.
	if trimmed := strings.TrimRight(rest, "#"); trimmed != rest && (trimmed == "" || strings.HasSuffix(trimmed, " ")) {
		rest = strings.TrimSpace(trimmed)
	}
	return level, oneLine(rest), true
}

// fence returns the fence character and length of a code fence line.
func fence(s string) (byte, int, bool) {
	t := strings.TrimLeft(s, " ")
	if len(s)-len(t) > 3 || len(t) < 3 || (t[0] != '`' && t[0] != '~') {
		return 0, 0, false
	}
	n := 0
	for n < len(t) && t[n] == t[0] {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return t[0], n, true
}

func isListOrTableLine(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	switch t[0] {
	case '|', '-', '*', '+', '>':
		return true
	}
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	return i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')')
}

// readBlocks finds the blocks of a body. Each block runs to the start of the
// next, so blank lines belong to the block before them, and the first block
// starts at 0: the blocks cover the body.
func readBlocks(body string) []block {
	var out []block
	var path []string
	var levels []int
	lines := splitLines(body)
	for i := 0; i < len(lines); {
		l := lines[i]
		if isBlank(l.text) {
			i++
			continue
		}
		if level, text, ok := heading(l.text); ok {
			for len(levels) > 0 && levels[len(levels)-1] >= level {
				levels, path = levels[:len(levels)-1], path[:len(path)-1]
			}
			levels, path = append(levels, level), append(path, text)
			out = append(out, block{kind: kindHeading, start: l.start, path: clone(path)})
			i++
			continue
		}
		if ch, n, ok := fence(l.text); ok {
			j := i + 1
			for j < len(lines) {
				c, m, ok := fence(lines[j].text)
				j++
				if ok && c == ch && m >= n && isBlank(strings.TrimLeft(strings.TrimSpace(lines[j-1].text), string(c))) {
					break
				}
			}
			out = append(out, block{kind: kindFence, start: l.start, path: clone(path), lines: true})
			i = j
			continue
		}
		j, listLines, count := i, 0, 0
		for j < len(lines) && !isBlank(lines[j].text) {
			if j > i {
				if _, _, ok := heading(lines[j].text); ok {
					break
				}
				if _, _, ok := fence(lines[j].text); ok {
					break
				}
			}
			if isListOrTableLine(lines[j].text) {
				listLines++
			}
			count++
			j++
		}
		out = append(out, block{kind: kindText, start: l.start, path: clone(path), lines: count > 1 && listLines*2 >= count})
		i = j
	}
	if len(out) == 0 {
		return nil
	}
	out[0].start = 0
	for k := range out {
		if k+1 < len(out) {
			out[k].end = out[k+1].start
		} else {
			out[k].end = len(body)
		}
	}
	return out
}

func clone(s []string) []string { return append([]string(nil), s...) }

// ---- pieces ----------------------------------------------------------------

// piece is a span no larger than Max units and MaxBodyBytes bytes, the
// smallest thing the packer moves.
type piece struct {
	start, end  int
	units       int
	path        []string
	heading     bool // the piece starts with its section's heading
	fromHeading bool // the piece is part of a heading line
}

func (b block) pieces(body string, target int) []piece {
	var spans [][2]int
	splitSpan(body, b.start, b.end, b.levels(), target, &spans)
	out := make([]piece, len(spans))
	for i, s := range spans {
		out[i] = piece{start: s[0], end: s[1], units: Units(body[s[0]:s[1]]), path: b.path,
			heading: b.kind == kindHeading && i == 0, fromHeading: b.kind == kindHeading}
	}
	return out
}

type splitLevel int

const (
	bySentence splitLevel = iota
	byLine
	bySpace
	byRune
)

func (b block) levels() []splitLevel {
	if b.lines {
		return []splitLevel{byLine, bySentence, bySpace, byRune}
	}
	return []splitLevel{bySentence, byLine, bySpace, byRune}
}

func fitsPiece(s string) bool { return len(s) <= MaxBodyBytes && Units(s) <= Max }

// splitSpan appends spans covering body[start:end], each within the piece
// bounds, cutting at the first level that applies and going finer only for
// a part still too large.
func splitSpan(body string, start, end int, levels []splitLevel, target int, out *[][2]int) {
	if fitsPiece(body[start:end]) {
		*out = append(*out, [2]int{start, end})
		return
	}
	if len(levels) == 0 || levels[0] == byRune {
		splitRunes(body, start, end, out)
		return
	}
	cuts := cutPoints(body, start, end, levels[0])
	if len(cuts) == 0 {
		splitSpan(body, start, end, levels[1:], target, out)
		return
	}
	// Pack the parts between cuts up to Target, so an oversized paragraph
	// becomes chunks of the usual size; a part still too large goes finer.
	from, prev := start, start
	for _, b := range append(cuts, end) {
		if prev > from && !fitsTarget(body[from:b], target) {
			splitSpan(body, from, prev, levels[1:], target, out)
			from = prev
		}
		prev = b
	}
	splitSpan(body, from, end, levels[1:], target, out)
}

func fitsTarget(s string, target int) bool { return len(s) <= MaxBodyBytes && Units(s) <= target }

// cutPoints returns the offsets inside (start, end) where level allows a cut.
// A cut falls after the white space that ends a sentence, line or word, so
// it is always on a rune boundary.
func cutPoints(body string, start, end int, level splitLevel) []int {
	var cuts []int
	s := body[start:end]
	switch level {
	case byLine:
		for i := 0; i < len(s); i++ {
			if s[i] == '\n' && i+1 < len(s) {
				cuts = append(cuts, start+i+1)
			}
		}
	case bySentence:
		for i := 0; i < len(s); {
			r, size := utf8.DecodeRuneInString(s[i:])
			next := i + size
			switch {
			case r == '。' || r == '！' || r == '？':
				if next < len(s) {
					cuts = append(cuts, start+next)
				}
			case r == '.' || r == '!' || r == '?' || r == '…':
				j := next
				for j < len(s) {
					w, nextSize := utf8.DecodeRuneInString(s[j:])
					if !unicode.IsSpace(w) {
						break
					}
					j += nextSize
				}
				if j > next && j < len(s) {
					cuts = append(cuts, start+j)
				}
			}
			i = next
		}
	case bySpace:
		for i := 0; i < len(s); {
			r, size := utf8.DecodeRuneInString(s[i:])
			i += size
			if unicode.IsSpace(r) && i < len(s) {
				w, _ := utf8.DecodeRuneInString(s[i:])
				if !unicode.IsSpace(w) {
					cuts = append(cuts, start+i)
				}
			}
		}
	}
	return cuts
}

// splitRunes cuts body[start:end] into the longest runs of whole runes
// within the piece bounds.
func splitRunes(body string, start, end int, out *[][2]int) {
	from, units := start, 0
	for i := start; i < end; {
		_, size := utf8.DecodeRuneInString(body[i:end])
		u := RuneUnits(runeAt(body, i, end))
		if i > from && (units+u > Max || i+size-from > MaxBodyBytes) {
			*out = append(*out, [2]int{from, i})
			from, units = i, 0
		}
		units += u
		i += size
	}
	if from < end {
		*out = append(*out, [2]int{from, end})
	}
}

func runeAt(s string, i, end int) rune {
	r, _ := utf8.DecodeRuneInString(s[i:end])
	return r
}

// ---- packing ---------------------------------------------------------------

// pack fills chunks with pieces in order. A piece of white space only joins
// the chunk before it whatever its size: the chunk then closes, so the white
// space ends it and is trimmed from what is embedded. A chunk is never only
// white space. A section's heading is never left at the end of a chunk or
// alone in one: when the chunk closes, its trailing headings move on to the
// next chunk with the text they head, as long as together they are within
// Max.
func pack(title, body string, pieces []piece, o Options) []Chunk {
	target := o.target()
	var out []Chunk
	var cur []piece
	units, bytes, hasText := 0, 0, false
	add := func(p piece) {
		cur = append(cur, p)
		units += p.units
		bytes += p.end - p.start
		hasText = hasText || !isBlank(body[p.start:p.end])
	}
	flush := func() {
		out = append(out, makeChunk(len(out), title, body, cur, o.NoContext))
		cur, units, bytes, hasText = nil, 0, 0, false
	}
	fits := func(p piece) bool { return units+p.units <= Max && bytes+p.end-p.start <= MaxBodyBytes }
	for _, p := range pieces {
		size := p.end - p.start
		blank := isBlank(body[p.start:p.end])
		closeNow := hasText && !blank &&
			((p.heading && units >= target/4) || units+p.units > target || bytes+size > MaxBodyBytes)
		if closeNow {
			k := trailingHeadings(body, cur)
			switch {
			case k == 0 && fits(p):
				// Only headings so far: they stay with their first text.
				closeNow = false
			case k > 0 && k < len(cur):
				carry := append([]piece(nil), cur[k:]...)
				cur = cur[:k]
				flush()
				for _, c := range carry {
					add(c)
				}
				if !fits(p) {
					flush()
				}
				closeNow = false
			}
		}
		if closeNow {
			flush()
		}
		add(p)
	}
	if len(cur) > 0 {
		if hasText || len(out) == 0 {
			flush()
		} else {
			// Trailing white space joins the last chunk.
			out[len(out)-1].End = cur[len(cur)-1].end
		}
	}
	return out
}

// trailingHeadings returns the index in cur where its trailing run of
// heading pieces (with any white space between and after them) starts, or
// len(cur) when cur does not end in a heading.
func trailingHeadings(body string, cur []piece) int {
	k := len(cur)
	for i := len(cur) - 1; i >= 0; i-- {
		switch {
		case cur[i].fromHeading:
			k = i
		case isBlank(body[cur[i].start:cur[i].end]):
		default:
			return k
		}
	}
	return k
}

func makeChunk(ord int, title, body string, ps []piece, noContext bool) Chunk {
	start, end := ps[0].start, ps[len(ps)-1].end
	text := strings.TrimSpace(body[start:end])
	path := ps[0].path
	// A chunk that opens with its section's heading does not repeat it.
	if ps[0].heading && len(path) > 0 {
		path = path[:len(path)-1]
	}
	// Nor does it repeat the title as the top heading.
	if len(path) > 0 && strings.EqualFold(path[0], title) {
		path = path[1:]
	}
	t := title
	if ps[0].heading && len(ps[0].path) == 1 && strings.EqualFold(ps[0].path[0], title) {
		t = ""
	}
	c := Chunk{Ord: ord, Start: start, End: end}
	if !noContext {
		c.Context = context(t, path)
	}
	c.Text = c.Context + text
	return c
}

// context is the title and heading path, each on a line, then a blank line,
// cut to MaxContext units and MaxContextBytes bytes.
func context(title string, path []string) string {
	var lines []string
	if title != "" {
		lines = append(lines, title)
	}
	if len(path) > 0 {
		lines = append(lines, strings.Join(path, " > "))
	}
	if len(lines) == 0 {
		return ""
	}
	return headWithin(strings.Join(lines, "\n"), MaxContext-2, MaxContextBytes-2) + "\n\n"
}

// oneLine folds runs of white space, newlines included, to one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
