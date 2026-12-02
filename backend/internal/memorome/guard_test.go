//go:build sqlite_fts5

package memorome

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/prompts"
)

const goodPage = `---
title: Eero
tags: [person]
status: unverified
sources: [raw/transcripts/session-9.md]
links:
  - to: compiled/entities/kaisa-kaarnisto.md
    kind: about
revisions: []
---

# Eero

Kaisa's son, born in Tampere in March 2006.
`

var fixedTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// words returns a body of n words.
func words(n int) string { return strings.TrimSpace(strings.Repeat("thread ", n)) }

func pageWith(front, body string) string { return "---\n" + front + "\n---\n\n" + body + "\n" }

// existingFrom reads a page as a stored one.
func existingFrom(t *testing.T, raw string) *ExistingPage {
	t.Helper()
	meta, body, err := ImportPage(raw)
	if err != nil {
		t.Fatalf("ImportPage: %v", err)
	}
	return &ExistingPage{Metadata: meta, Body: body}
}

// wantRefusal checks that err refuses with a message holding want; an empty
// want means the payload must be accepted.
func wantRefusal(t *testing.T, err error, want string) {
	t.Helper()
	switch {
	case want == "" && err != nil:
		t.Errorf("refused: %v", err)
	case want != "" && err == nil:
		t.Errorf("accepted, want a refusal holding %q", want)
	case want != "" && !strings.Contains(err.Error(), want):
		t.Errorf("error = %q, want it to hold %q", err, want)
	}
}

func TestGuardRefusesEngineOwnedPages(t *testing.T) {
	for path, want := range map[string]string{
		"compiled/index.md":                      "rebuilds the index",
		"compiled/log.md":                        "append-only",
		"compiled/Log.md":                        "append-only",
		"compiled/kodama/index.md":               "rebuilds the index",
		"compiled/kodama/listeners/L_1/log.md":   "call log_append",
		"compiled/kodama/listeners/L_1/index.md": "rebuilds the index",
		"compiled/events/index.md":               "rebuilds the index",
		"compiled/voice/identity.md":             "the engine renders it",
		"compiled/voice/persona-spec.md":         "the engine renders it",
		"compiled/voice/Identity.md":             "the engine renders it",
	} {
		t.Run(path, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, goodPage, nil), want)
			wantRefusal(t, CheckAppend(path, "More text.", nil), want)
			wantRefusal(t, CheckAppend(path, "More text.", existingFrom(t, goodPage)), want)
		})
	}
}

func TestGuardRefusesPathsThatAreNotPlain(t *testing.T) {
	for _, path := range []string{
		"/compiled/entities/eero.md",
		"compiled//entities/eero.md",
		"compiled/./entities/eero.md",
		`compiled\entities\eero.md`,
		" compiled/entities/eero.md",
		"compiled/entities/../log.md",
		"compiled/entities/eero.md/",
		"raw/transcripts/session-9.md",
		"compiled",
	} {
		t.Run(path, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, goodPage, nil), "invalid path")
			wantRefusal(t, CheckAppend(path, "More text.", existingFrom(t, goodPage)), "invalid path")
		})
	}
}

func TestGuardRefusesNamesThatAreNotSlugs(t *testing.T) {
	for path, suggestion := range map[string]string{
		"compiled/themes/The Weight of Silence and Sound.md": "compiled/themes/the-weight-of-silence-and-sound.md",
		"compiled/themes/domestic_performance.md":            "compiled/themes/domestic-performance.md",
		"compiled/entities/Eero.md":                          "compiled/entities/eero.md",
		"compiled/entities/pyhäjärvi.md":                     "compiled/entities/pyhajarvi.md",
		"compiled/entities/eero":                             "compiled/entities/eero.md",
		"compiled/entities/eero.txt":                         "compiled/entities/eero-txt.md",
		"compiled/My Themes/craft.md":                        "compiled/my-themes/craft.md",
		"compiled/entities/-eero.md":                         "compiled/entities/eero.md",
		"compiled/kodama/listeners/L_1/themes/A b.md":        "compiled/kodama/listeners/L_1/themes/a-b.md",
	} {
		t.Run(path, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, goodPage, nil), `Use "`+suggestion+`"`)
			// An append to a missing page creates it, so the same rule holds.
			wantRefusal(t, CheckAppend(path, goodPage, nil), "is not a slug")
			// A page that already has such a name can still be updated.
			wantRefusal(t, CheckWrite(path, goodPage, existingFrom(t, goodPage)), "")
			wantRefusal(t, CheckAppend(path, "More text.", existingFrom(t, goodPage)), "")
		})
	}
	for _, path := range []string{
		"compiled/open-questions.md",
		"compiled/synthesis/current.md",
		"compiled/events/1992-last-repayment.md",
		// A listener id is not a slug, and its folder is named after it.
		"compiled/kodama/listeners/Ab_12/themes/craft.md",
	} {
		wantRefusal(t, CheckWrite(path, goodPage, nil), "")
	}
}

func TestGuardRefusesEmptyBodies(t *testing.T) {
	const path = "compiled/entities/sewing-room.md"
	front := "---\ntitle: Sewing room\nlinks: []\n---\n"
	for name, content := range map[string]string{
		"nothing":           "",
		"white space":       " \n\t\n",
		"frontmatter only":  front,
		"headings only":     front + "\n# Sewing room\n\n## Later\n",
		"rule and comment":  front + "\n***\n<!-- to be\nfilled -->\n",
		"heading, no block": "# Sewing room\n",
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, content, nil), "empty body")
			wantRefusal(t, CheckWrite(path, content, existingFrom(t, goodPage)), "empty body")
			wantRefusal(t, CheckAppend(path, content, nil), "empty body")
		})
	}
	for _, addition := range []string{"", "  \n"} {
		wantRefusal(t, CheckAppend(path, addition, existingFrom(t, goodPage)), "empty body")
	}
}

func TestGuardRefusesUnparseableFrontmatter(t *testing.T) {
	const path = "compiled/entities/blue-paper.md"
	for name, content := range map[string]string{
		"duplicate key":     pageWith("title: Blue paper\nlinks: []\nlinks: []", "Text."),
		"bad YAML":          pageWith("title: Blue: paper: [", "Text."),
		"not closed":        "---\ntitle: Blue paper\n\nText.\n",
		"a list":            pageWith("- title\n- tags", "Text."),
		"no fields":         "---\n\n---\nText.\n",
		"blank line first":  "\n" + goodPage,
		"space after rule":  "--- \ntitle: Blue paper\n---\nText.\n",
		"title is a list":   pageWith("title: [a, b]", "Text."),
		"links not a list":  pageWith("title: Blue paper\nlinks: compiled/entities/eero.md", "Text."),
		"links not objects": pageWith("title: Blue paper\nlinks: [compiled/entities/eero.md]", "Text."),
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, content, nil), "unparseable frontmatter")
			wantRefusal(t, CheckAppend(path, content, nil), "unparseable frontmatter")
		})
	}
}

func TestGuardRefusesDoubledFrontmatter(t *testing.T) {
	const path = "compiled/entities/blue-paper.md"
	block := "---\ntitle: Blue paper\nstatus: unverified\n---\n"
	for name, tc := range map[string]struct{ content, want string }{
		"two blocks":          {block + block + "Text.\n", "doubled frontmatter"},
		"second after text":   {block + "\nText.\n\n" + block, "doubled frontmatter"},
		"block in a fence":    {"```yaml\n" + block + "```\nText.\n", "doubled frontmatter"},
		"block after heading": {"# Blue paper\n\n" + block + "Text.\n", "doubled frontmatter"},
		"fields in the body":  {block + "\nsources: [raw/transcripts/session-1.md]\nText.\n", "outside the --- lines"},
		"no opening rule":     {"title: Blue paper\nstatus: unverified\n---\nText.\n", "outside the --- lines"},
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, CheckWrite(path, tc.content, nil), tc.want)
		})
	}
	for name, addition := range map[string]string{
		"a whole page":  goodPage,
		"after text":    "\nMore text.\n\n" + block,
		"bare fields":   "\nstatus: verified\n",
		"unknown field": "---\nmood: calm\n---\nText.\n",
	} {
		t.Run("append "+name, func(t *testing.T) {
			wantRefusal(t, CheckAppend(path, addition, existingFrom(t, goodPage)), "doubled frontmatter")
		})
	}
	// Horizontal rules and prose with colons are ordinary text.
	text := "\n---\n\nShe said one thing: keep the status of the loom in your head.\n\n---\n"
	wantRefusal(t, CheckWrite(path, block+text, nil), "")
	wantRefusal(t, CheckAppend(path, text, existingFrom(t, goodPage)), "")
}

func TestGuardRefusesUnknownLinkKinds(t *testing.T) {
	const path = "compiled/themes/craft.md"
	page := func(link string) string {
		return pageWith("title: Craft\nlinks:\n  - to: compiled/entities/eero.md\n    "+link, "Text.")
	}
	for link, want := range map[string]string{
		"kind: central_figure":  `"central_figure" is not a link kind`,
		"kind: recalls_with":    `"recalls_with" is not a link kind`,
		"kind: About":           `"About" is not a link kind`,
		"kind: involves":        `"involves" is now "mentions"`,
		"kind: chapter_of":      `"chapter_of" is now "part_of"`,
		"type: about":           "link 1 has no kind",
		"kind: [about, before]": "link 1 has no kind",
	} {
		t.Run(link, func(t *testing.T) {
			err := CheckWrite(path, page(link), nil)
			wantRefusal(t, err, want)
			wantRefusal(t, err, "recalled_with, reminds_of") // the list to choose from
			wantRefusal(t, CheckAppend(path, page(link), nil), want)
		})
	}
	for _, kind := range LinkKinds {
		wantRefusal(t, CheckWrite(path, page("kind: "+kind), nil), "")
	}
}

func TestGuardLinkKindsMatchSchema(t *testing.T) {
	schema := prompts.Factory(prompts.SchemaDefault)
	_, list, ok := strings.Cut(schema, "Kinds (use these; do not invent near-synonyms):")
	if !ok {
		t.Fatal("schema_default.md no longer introduces the link kinds as this test expects")
	}
	list, _, _ = strings.Cut(strings.TrimSpace(list), "\n\n")
	var kinds []string
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(list, -1) {
		kinds = append(kinds, m[1])
	}
	if !slices.Equal(kinds, LinkKinds) {
		t.Errorf("schema kinds = %v\nLinkKinds    = %v", kinds, LinkKinds)
	}
}

func TestGuardRefusesDestructiveRewrites(t *testing.T) {
	const path = "compiled/events/founding.md"
	front := "title: Founding\nstatus: unverified\nsources: [raw/transcripts/session-1.md]\n" +
		"links:\n  - to: compiled/entities/eero.md\n    kind: about\nrevisions:\n  - date: 2026-01-01"
	old := existingFrom(t, pageWith(front, words(100)))
	// A shorter body drops words of the old one, so it is also a changed
	// claim: those rewrites record it, and the shrink rule is what is tested.
	revised := front + "\n  - date: 2026-02-01\n    session: raw/transcripts/session-2.md\n    from: a\n    to: b"

	for name, tc := range map[string]struct{ content, want string }{
		"no frontmatter":        {words(120), "drop the frontmatter"},
		"escaped JSON":          {`\n# Eero\n\n` + words(300) + `","metadata":{"status":"unverified"}`, "drop the frontmatter"},
		"only a title left":     {pageWith("title: founding", words(100)), "status, sources, links, revisions"},
		"links emptied":         {pageWith(strings.Replace(front, "links:\n  - to: compiled/entities/eero.md\n    kind: about", "links: []", 1), words(100)), "page.md has: links"},
		"shrunk below half":     {pageWith(revised, words(49)), "to 49 words and lose what it says. Keep what the page already holds, in at least 50 words"},
		"replaced by a stub":    {pageWith(front, "See the other page."), "shrink"},
		"half kept":             {pageWith(revised, words(50)), ""},
		"grown":                 {pageWith(front, words(200)), ""},
		"unchanged":             {pageWith(front, words(100)), ""},
		"marked superseded":     {pageWith(strings.Replace(front, "unverified", "superseded", 1), words(100)), ""},
		"sources replaced":      {pageWith(strings.Replace(front, "session-1", "session-2", 1), words(100)), ""},
		"frontmatter reordered": {pageWith("revisions: [x]\nlinks: []\nlinks_note: y", words(100)), "status, sources, links"},
	} {
		t.Run(name, func(t *testing.T) {
			want := strings.Replace(tc.want, "page.md", path, 1)
			wantRefusal(t, CheckWrite(path, tc.content, old), want)
		})
	}

	t.Run("a short page is rewritten freely", func(t *testing.T) {
		stub := existingFrom(t, pageWith("title: Founding", words(shrinkGuardWords-1)))
		wantRefusal(t, CheckWrite(path, pageWith("revisions:\n  - date: 2026-02-01\n    session: raw/transcripts/session-2.md\n    from: a\n    to: b", "One line now."), stub), "")
	})
	t.Run("frontmatter without history fields", func(t *testing.T) {
		tagged := existingFrom(t, pageWith("title: Founding\ntags: [event]", words(10)))
		wantRefusal(t, CheckWrite(path, words(10), tagged), "drop the frontmatter")
	})
	t.Run("empty fields may go", func(t *testing.T) {
		bare := existingFrom(t, pageWith("title: Founding\nstatus: unverified\nlinks: []\nrevisions: []", words(10)))
		wantRefusal(t, CheckWrite(path, pageWith("title: Founding\nstatus: unverified", words(10)), bare), "")
	})
}

func TestGuardRewritesTheCurrentBrief(t *testing.T) {
	front := "title: Current briefing\nstatus: verified\nsources: [raw/transcripts/session-1.md]\n" +
		"links:\n  - to: compiled/synthesis/life-overview.md\n    kind: about"
	// The template SCHEMA.md gives for the brief.
	template := "title: Current briefing\nstatus: verified\nsources: []\nlinks: []\nrevisions: []"
	for _, path := range []string{DonorCurrentMD, "compiled/kodama/listeners/L_1/synthesis/current.md"} {
		t.Run(path, func(t *testing.T) {
			usual := existingFrom(t, pageWith(front, words(187)))
			wantRefusal(t, CheckWrite(path, pageWith(template, words(128)), usual), "")
			wantRefusal(t, CheckWrite(path, pageWith(template, words(90)), usual), "at least 94 words")
			wantRefusal(t, CheckWrite(path, pageWith("title: Current briefing", words(187)), usual), "has: status")
			wantRefusal(t, CheckWrite(path, words(187), usual), "drop the frontmatter")
			// An overgrown brief can be brought back to length.
			long := existingFrom(t, pageWith(front, words(900)))
			wantRefusal(t, CheckWrite(path, pageWith(template, words(300)), long), "")
			wantRefusal(t, CheckWrite(path, pageWith(template, words(150)), long), "at least 200 words")
		})
	}
	// Other pages get no such allowance.
	long := existingFrom(t, pageWith(front, words(900)))
	wantRefusal(t, CheckWrite("compiled/synthesis/life-overview.md", pageWith(front, words(300)), long), "shrink")
}

// Every page of the shipped starters, written by a better memorizer than the
// guard is meant for, passes it both as a new page and as its own rewrite.
func TestGuardAcceptsStarterPages(t *testing.T) {
	root := filepath.Join("..", "..", "..", "data", "memorome-starter")
	files, err := filepath.Glob(filepath.Join(root, "*", "compiled", "*", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	nested, err := filepath.Glob(filepath.Join(root, "*", "compiled", "kodama", "*", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range append(files, nested...) {
		if base := filepath.Base(file); base == "index.md" || base == "log.md" {
			continue
		}
		_, rel, _ := strings.Cut(filepath.ToSlash(file), "/compiled/")
		path := "compiled/" + rel
		if slices.Contains(enginePages, path) {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckWrite(path, string(raw), nil); err != nil {
			t.Errorf("%s as a new page: %v", file, err)
		}
		if err := CheckWrite(path, string(raw), existingFrom(t, string(raw))); err != nil {
			t.Errorf("%s as a rewrite: %v", file, err)
		}
		donorRoot, _, _ := strings.Cut(file, string(filepath.Separator)+"compiled"+string(filepath.Separator))
		if err := CheckLinkTargets(context.Background(), noPages{}, "p", donorRoot, path, string(raw), nil); err != nil {
			t.Errorf("%s links: %v", file, err)
		}
		checked++
	}
	if checked < 20 {
		t.Fatalf("checked %d starter pages, expected the shipped ones", checked)
	}
}

func TestLoadExistingPage(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "guard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina", "aina-guard")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	root := t.TempDir()

	got, err := LoadExistingPage(ctx, pages, presenceID, root, "compiled/entities/nobody.md")
	if err != nil || got != nil {
		t.Fatalf("missing page = %+v, %v; want nil, nil", got, err)
	}

	// A file the indexer has not swept is a page too.
	const path = "compiled/entities/eero.md"
	abs := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(goodPage), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = LoadExistingPage(ctx, pages, presenceID, root, path)
	if err != nil || got == nil || !strings.Contains(got.Body, "born in Tampere") || got.Metadata["status"] != "unverified" {
		t.Fatalf("file only = %+v, %v", got, err)
	}
	// So an append extends it instead of starting the page afresh.
	_, exported, err := AppendPage(ctx, pages, presenceID, path, "\nMore.\n", fixedTime)
	if err != nil || !strings.Contains(exported, "born in Tampere") {
		t.Fatalf("append after load = %q, %v", exported, err)
	}

	// A row that still holds its frontmatter in the content is split.
	const old = "compiled/entities/old.md"
	if _, err := pages.Upsert(ctx, presenceID, old, goodPage, "", fixedTime); err != nil {
		t.Fatal(err)
	}
	got, err = LoadExistingPage(ctx, pages, presenceID, root, old)
	if err != nil || got == nil || got.Metadata["status"] != "unverified" || strings.HasPrefix(got.Body, "---") {
		t.Fatalf("unsplit row = %+v, %v", got, err)
	}

	// A file that cannot be read as a page is left alone.
	const broken = "compiled/entities/broken.md"
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(broken)), []byte("---\na: [\n---\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadExistingPage(ctx, pages, presenceID, root, broken); err == nil {
		t.Fatal("a broken file was treated as absent")
	}

	// The path is checked before anything is read.
	if _, err = LoadExistingPage(ctx, pages, presenceID, root, "compiled/../../secret.md"); err == nil {
		t.Fatal("a path outside compiled/ was read")
	}
}
