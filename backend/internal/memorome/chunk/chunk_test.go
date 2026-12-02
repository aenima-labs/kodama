// cspell:disable -- Finnish, CJK and hostile test text.

package chunk

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundsLeaveRoom(t *testing.T) {
	if Max+MaxContext+specialTokens > MaxTokens {
		t.Fatalf("a full chunk's token bound %d exceeds %d", Max+MaxContext+specialTokens, MaxTokens)
	}
	if MaxBodyBytes+MaxContextBytes > MaxBytes {
		t.Fatalf("a full chunk's bytes %d exceed %d", MaxBodyBytes+MaxContextBytes, MaxBytes)
	}
	if Target >= Max {
		t.Fatalf("Target %d must be below Max %d", Target, Max)
	}
}

func TestUnits(t *testing.T) {
	for _, c := range []struct {
		s    string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"ä", 2},     // a + combining diaeresis
		{"ﷺ", 18},    // one Arabic ligature, eighteen code points
		{"½", 3},     // 1 ⁄ 2
		{"한", 3},     // three jamo
		{"日本", 2},    // no decomposition
		{"👨‍👩‍👧", 5}, // three people, two zero-width joiners
		{"\xff", 1},  // invalid byte, sent as U+FFFD
	} {
		if got := Units(c.s); got != c.want {
			t.Errorf("Units(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestFitTailAndHead(t *testing.T) {
	long := strings.Repeat("ﷺ", 500) + "the newest words"
	tail := FitTail(long)
	if !strings.HasSuffix(tail, "the newest words") || !Fits(tail) || !utf8.ValidString(tail) {
		t.Fatalf("FitTail kept %d bytes, fits %v", len(tail), Fits(tail))
	}
	head := FitHead("first words " + strings.Repeat("日本語", 3000))
	if !strings.HasPrefix(head, "first words") || !Fits(head) || !utf8.ValidString(head) {
		t.Fatalf("FitHead kept %d bytes, fits %v", len(head), Fits(head))
	}
	if s := "short"; FitTail(s) != s || FitHead(s) != s {
		t.Fatal("a short text must be kept whole")
	}
}

// worstCases are texts that tokenise badly or have no natural boundary.
func worstCases() map[string]string {
	rng := rand.New(rand.NewSource(7))
	randomRunes := func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			r := rune(rng.Intn(0x2FFFF))
			if utf8.ValidRune(r) {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	randomBytes := func(n int) string {
		b := make([]byte, n)
		rng.Read(b)
		return string(b)
	}
	fi := "Äiti kutoi pellavaliinoja Pyhäjärven rannalla vuonna 1953, ja isä työskenteli rautatiellä. "
	return map[string]string{
		"empty":                "",
		"blank":                " \n\n\t\n  ",
		"one word":             "Hei",
		"finnish":              strings.Repeat(fi, 300),
		"finnish compounds":    strings.Repeat("Pyhäjärvenrantakutomoliiketoimintasuunnitelmaneuvottelukokous ", 400),
		"cjk no spaces":        strings.Repeat("我们的祖母在湖边织布，她说诚实是最好的生意原则。日本語のテキストも含まれています", 400),
		"hangul":               strings.Repeat("한국어 문장도 있습니다. ", 800),
		"emoji":                strings.Repeat("😀🎉👨‍👩‍👧‍👦🏳️‍🌈🇫🇮🧶🧵", 600),
		"long url":             "https://example.com/" + strings.Repeat("a/very/long/path?with=query&token=ABCDEF0123456789", 500),
		"code fence":           "```go\n" + strings.Repeat("func main() { for i := 0; i < 10; i++ { fmt.Println(i*i) } }\n", 300) + "```\n",
		"unclosed fence":       "intro\n\n~~~\n" + strings.Repeat("x := y\n", 2000),
		"table":                "| a | b | c |\n|---|---|---|\n" + strings.Repeat("| 1 | 2 | 3 |\n", 2000),
		"single 20k line":      strings.Repeat("x", 20000),
		"single 20k ligatures": strings.Repeat("ﷺ", 20000),
		"nfkc expanders":       strings.Repeat("ﷺ ﷻ ㍿ ㎏ ﬃ ½ ⑳ ﹏ ℡ ㈱ ", 2000),
		"zalgo":                strings.Repeat("Z̷̢̛̤͈̺a̸̧̛͚l̵̨̛g̶̢̛ỏ̴̧", 2000),
		"punctuation":          strings.Repeat("!?.,;:()[]{}<>@#$%^&*~`'\"/\\|-_=+", 1000),
		"white space runs":     "a" + strings.Repeat(" ", 30000) + "b" + strings.Repeat("\t\n \n", 5000) + "c",
		"crlf":                 strings.Repeat("Line one.\r\nLine two.\r\n\r\n", 2000),
		"random runes":         randomRunes(40000),
		"random bytes":         randomBytes(40000),
		"many headings":        strings.Repeat("## h\n", 5000),
		"deep headings":        strings.Repeat("# A\n## B\n### C\n#### D\n##### E\n###### F\ntext\n\n", 500),
		"huge heading":         "## " + strings.Repeat("otsikko ", 3000) + "\n\nbody",
		"sentences":            strings.Repeat("Short one. Another one! A third? ", 2000),
	}
}

// check asserts every property a chunking must have.
func check(t *testing.T, name, title, body string) []Chunk {
	t.Helper()
	chunks, cut := page(title, body, Options{})
	if cut != 0 {
		t.Fatalf("%s: the last-resort cut shortened %d chunks", name, cut)
	}
	if strings.TrimSpace(body) == "" {
		if oneLine(title) == "" && len(chunks) != 0 {
			t.Fatalf("%s: an empty page gave %d chunks", name, len(chunks))
		}
		if oneLine(title) != "" && (len(chunks) != 1 || chunks[0].Text == "") {
			t.Fatalf("%s: a page with only a title gave %v", name, chunks)
		}
	}
	boundary := map[int]bool{len(body): true}
	for i := 0; i < len(body); {
		boundary[i] = true
		_, size := utf8.DecodeRuneInString(body[i:])
		i += size
	}
	pos := 0
	for i, c := range chunks {
		if c.Ord != i {
			t.Fatalf("%s: chunk %d has ord %d", name, i, c.Ord)
		}
		if c.Start != pos || c.End < c.Start || c.End > len(body) {
			t.Fatalf("%s: chunk %d spans %d..%d after %d", name, i, c.Start, c.End, pos)
		}
		if !boundary[c.Start] || !boundary[c.End] {
			t.Fatalf("%s: chunk %d starts inside a rune", name, i)
		}
		if !Fits(c.Text) {
			t.Fatalf("%s: chunk %d does not fit: %d units, %d bytes", name, i, Units(c.Text), len(c.Text))
		}
		if Units(c.Text) > Max+MaxContext || len(c.Text) > MaxBodyBytes+MaxContextBytes {
			t.Fatalf("%s: chunk %d is %d units, %d bytes", name, i, Units(c.Text), len(c.Text))
		}
		if Units(c.Context) > MaxContext || len(c.Context) > MaxContextBytes {
			t.Fatalf("%s: chunk %d context is %d units", name, i, Units(c.Context))
		}
		if strings.TrimSpace(body) != "" {
			if c.Text != Embedded(c.Context, body, c.Start, c.End) {
				t.Fatalf("%s: chunk %d text is not its context and span", name, i)
			}
			if strings.TrimSpace(body[c.Start:c.End]) == "" {
				t.Fatalf("%s: chunk %d is white space only", name, i)
			}
		}
		if i < len(chunks)-1 && endsInHeading(body, c.Start, c.End) {
			t.Fatalf("%s: chunk %d ends in a heading: %q", name, i, tail(body[c.Start:c.End]))
		}
		pos = c.End
	}
	if len(chunks) > 0 && pos != len(body) {
		t.Fatalf("%s: chunks end at %d of %d", name, pos, len(body))
	}
	again, _ := page(title, strings.Clone(body), Options{})
	if !reflect.DeepEqual(chunks, again) {
		t.Fatalf("%s: the same page gave different chunks", name)
	}
	return chunks
}

func TestWorstCasesFit(t *testing.T) {
	for name, body := range worstCases() {
		for _, title := range []string{"", "Aina Kaarnisto", strings.Repeat("Pitkä otsikko ", 200)} {
			chunks := check(t, name, title, body)
			if testing.Verbose() {
				t.Logf("%-22s title %3d: %d bytes -> %d chunks", name, len(title), len(body), len(chunks))
			}
		}
	}
}

// genPage builds a random markdown page from realistic and hostile parts.
func genPage(rng *rand.Rand) string {
	parts := []func() string{
		func() string {
			return strings.Repeat("#", 1+rng.Intn(7)) + " Otsikko " + fmt.Sprint(rng.Intn(100)) + "\n"
		},
		func() string {
			return strings.Repeat("She wove linen by the lake. ", 1+rng.Intn(80)) + "\n\n"
		},
		func() string {
			return strings.Repeat("Hän kutoi pellavaa järven rannalla. ", 1+rng.Intn(80)) + "\n\n"
		},
		func() string { return strings.Repeat("她在湖边织布。", 1+rng.Intn(400)) + "\n\n" },
		func() string { return strings.Repeat("- item ä\n", 1+rng.Intn(300)) + "\n" },
		func() string { return "```\n" + strings.Repeat("code();\n", rng.Intn(600)) + "```\n" },
		func() string { return strings.Repeat("ﷺ", rng.Intn(3000)) },
		func() string { return strings.Repeat(" ", rng.Intn(5000)) + "\n" },
		func() string { return strings.Repeat("\n", rng.Intn(5)) },
		func() string {
			b := make([]byte, rng.Intn(400))
			rng.Read(b)
			return string(b)
		},
		func() string { return strings.Repeat("🧶", rng.Intn(2000)) },
		func() string { return strings.Repeat("y", rng.Intn(9000)) },
		func() string { return "| a | b |\n|---|---|\n" + strings.Repeat("| ä | 日 |\n", rng.Intn(400)) },
	}
	var b strings.Builder
	for n := rng.Intn(25); n >= 0; n-- {
		b.WriteString(parts[rng.Intn(len(parts))]())
	}
	return b.String()
}

func TestRandomPagesHoldEveryProperty(t *testing.T) {
	runs := 400
	if testing.Short() {
		runs = 50
	}
	for seed := 0; seed < runs; seed++ {
		rng := rand.New(rand.NewSource(int64(seed)))
		body := genPage(rng)
		title := []string{"", "Aina", "Lake Pyhäjärvi", "ﷺ title"}[seed%4]
		check(t, fmt.Sprintf("seed %d", seed), title, body)
	}
}

// Appending a section leaves every chunk before the old last block as it
// was, so editing the end of a long page re-embeds only its end.
func TestAppendKeepsEarlierChunks(t *testing.T) {
	for seed := 0; seed < 200; seed++ {
		rng := rand.New(rand.NewSource(int64(1000 + seed)))
		body := genPage(rng)
		blocks := readBlocks(body)
		if len(blocks) == 0 {
			continue
		}
		lastStart := blocks[len(blocks)-1].start
		before := Page("Title", body)
		after := Page("Title", body+"\n\n## New section\n\nA new memory. Uusi muisto.\n")
		for i, c := range before {
			if c.End > lastStart {
				break
			}
			if i >= len(after) || !reflect.DeepEqual(c, after[i]) {
				t.Fatalf("seed %d: chunk %d changed after an append", seed, i)
			}
		}
	}
}

func TestStructure(t *testing.T) {
	section := strings.Repeat("Aina wove linen at the mill by the lake for forty years. ", 12)
	body := "Opening paragraph about Aina.\n\n" +
		"## Childhood\n\n" + section + "\n\n" +
		"### The lake\n\n" + section + "\n\n" +
		"## Work\n\n" + section + "\n"
	chunks := check(t, "structure", "Aina Kaarnisto", body)
	for _, c := range chunks {
		t.Logf("%d %q", c.Ord, c.Text[:min(80, len(c.Text))])
	}
	// Each section is over the target, so each is a chunk, and the short
	// opening is one too: a heading goes with its section, not with the
	// text before it.
	if len(chunks) != 4 {
		t.Fatalf("got %d chunks, want 4", len(chunks))
	}
	chunks = chunks[1:]
	for i, c := range chunks {
		if !strings.HasPrefix(c.Text, "Aina Kaarnisto\n") {
			t.Fatalf("chunk %d does not carry the title: %q", i, c.Text[:40])
		}
	}
	if chunks[1].Context != "Aina Kaarnisto\nChildhood\n\n" || !strings.Contains(chunks[1].Text, "### The lake") {
		t.Fatalf("a sub-section keeps its parent heading in the context: %q", chunks[1].Context)
	}
	if chunks[2].Context != "Aina Kaarnisto\n\n" || !strings.HasPrefix(strings.TrimPrefix(chunks[2].Text, chunks[2].Context), "## Work") {
		t.Fatalf("a chunk that opens with its heading does not repeat it: %q", chunks[2].Text[:40])
	}
}

func TestShortPageIsOneChunk(t *testing.T) {
	body := "# Eero\n\nAina's grandson studies forestry in Joensuu.\n"
	chunks := check(t, "short", "Eero", body)
	if len(chunks) != 1 {
		t.Fatalf("got %d chunks", len(chunks))
	}
	if chunks[0].Context != "" || chunks[0].Text != strings.TrimSpace(body) {
		t.Fatalf("a page whose h1 is its title needs no prefix: %q", chunks[0].Text)
	}
}

func TestTinySectionsMerge(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "## Fact %d\n\nOne short line.\n\n", i)
	}
	chunks := check(t, "tiny", "Facts", b.String())
	// A section joins the chunk before it until that holds a quarter of the
	// target, so 40 sections of about 30 units make about ten chunks.
	if len(chunks) > 12 {
		t.Fatalf("40 one-line sections gave %d chunks; small sections should merge", len(chunks))
	}
}

func TestTextHash(t *testing.T) {
	c := Page("T", "body")[0]
	if c.Hash() != TextHash("T\n\nbody") || len(c.Hash()) != 64 {
		t.Fatalf("hash %q", c.Hash())
	}
}

func BenchmarkPage(b *testing.B) {
	body := strings.Repeat("## Section\n\n"+strings.Repeat("Hän kutoi pellavaa järven rannalla. ", 40)+"\n\n", 20)
	b.SetBytes(int64(len(body)))
	for i := 0; i < b.N; i++ {
		Page("Aina", body)
	}
}

// endsInHeading reports whether the chunk [start, end) of body holds some
// text that is not a heading and ends in a heading block, by the chunker's
// own reading of the body (so a heading-like line in code is not one).
func endsInHeading(body string, start, end int) bool {
	span := strings.TrimRight(body[start:end], " \t\r\n")
	if span == "" {
		return false
	}
	last := start + len(span) - 1
	text, endsHeading := false, false
	for _, b := range readBlocks(body) {
		if b.end <= start || b.start >= end {
			continue
		}
		if b.kind != kindHeading {
			text = true
		}
		if b.start <= last && last < b.end {
			endsHeading = b.kind == kindHeading
		}
	}
	return text && endsHeading
}

func tail(s string) string {
	if len(s) > 80 {
		return s[len(s)-80:]
	}
	return s
}
