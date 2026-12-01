//go:build sqlite_fts5

package memorome

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

const revisedPage = "compiled/entities/elias-karvonen.md"

const eliasFront = "title: Elias Karvonen\nstatus: unverified\nsources: [raw/transcripts/session-1.md]"

const eliasBody = `# Elias Karvonen

Elias drove locomotives for the State Railways from 1967.
He described the fireman years as just waiting to drive.

- Born in Tampere.
`

const newRevision = "\nrevisions:\n  - date: 2026-03-15\n    session: raw/transcripts/session-31.md\n" +
	"    from: \"Described the fireman years as just waiting to drive\"\n" +
	"    to: \"Now says those years taught him everything about the job\"\n" +
	"    why: \"Talking about a grandson starting work\""

func TestGuardRefusesSilentOverwrite(t *testing.T) {
	old := existingFrom(t, pageWith(eliasFront, eliasBody))
	changed := strings.Replace(eliasBody, "He described the fireman years as just waiting to drive.",
		"He now says the fireman years taught him everything about the job.", 1)

	for name, tc := range map[string]struct{ front, body, want string }{
		"unchanged":                      {eliasFront, eliasBody, ""},
		"re-wrapped and re-formatted":    {eliasFront, "# Elias Karvonen, driver\n\n**Elias** drove locomotives\nfor the [State Railways](../entities/vr.md) from 1967. He described the fireman years as just waiting to drive.\n\n* Born in Tampere.\n", ""},
		"detail added inside a sentence": {eliasFront, strings.Replace(eliasBody, "from 1967.", "from 1967 until he retired in 2001.", 1), ""},
		"sentences added and moved":      {eliasFront, "# Elias\n\n- Born in Tampere.\n\nHe married Aino in 1972. Elias drove locomotives for the State Railways from 1967.\nHe described the fireman years as just waiting to drive.\n", ""},
		"a sentence split in two":        {eliasFront, strings.Replace(eliasBody, "the State Railways from 1967.", "the State Railways. That was from 1967.", 1), ""},
		"heading renamed":                {eliasFront, strings.Replace(eliasBody, "# Elias Karvonen", "## The driver", 1), ""},
		"claim reworded":                 {eliasFront, changed, "silent overwrite"},
		"year changed":                   {eliasFront, strings.Replace(eliasBody, "1967", "1968", 1), "Elias drove locomotives for the State Railways from 1967."},
		"negated":                        {eliasFront, strings.Replace(eliasBody, "Born in Tampere", "Not born in Tampere", 1), "Born in Tampere."},
		"negated by a contraction":       {eliasFront, strings.Replace(eliasBody, "He described", "He didn't describe", 1), "silent overwrite"},
		"sentence deleted":               {eliasFront, strings.Replace(eliasBody, "- Born in Tampere.\n", "", 1), "Born in Tampere."},
		"reworded with a revision":       {eliasFront + newRevision, changed, ""},
		"a revision without from":        {eliasFront + strings.Replace(newRevision, "    from: \"Described the fireman years as just waiting to drive\"\n", "", 1), changed, "has no from"},
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, CheckWrite(revisedPage, pageWith(tc.front, tc.body), old), tc.want)
		})
	}

	t.Run("a dropped word is a changed claim", func(t *testing.T) {
		negated := existingFrom(t, pageWith(eliasFront, "Elias was not born in Tampere."))
		wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront, "Elias was born in Tampere."), negated), "silent overwrite")
	})

	t.Run("history may not be dropped", func(t *testing.T) {
		withHistory := existingFrom(t, pageWith(eliasFront+newRevision, eliasBody))
		wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+"\nrevisions: [{date: 2026-04-01, session: s, from: a, to: b}, {date: 2026-04-02, session: s, from: c, to: d}]", eliasBody), withHistory), "")
		replaced := eliasFront + "\nrevisions:\n  - date: 2026-04-01\n    session: raw/transcripts/session-40.md\n    from: a\n    to: b"
		// Same count, but the old entry is gone and the body changed: the
		// one entry counts as new, so the write passes on the count alone.
		wantRefusal(t, CheckWrite(revisedPage, pageWith(replaced, changed), withHistory), "")
		wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+"\nrevisions: []", eliasBody), withHistory), "revisions")
	})

	t.Run("an old entry is not a new one", func(t *testing.T) {
		withHistory := existingFrom(t, pageWith(eliasFront+newRevision, eliasBody))
		wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+newRevision, changed), withHistory), "silent overwrite")
	})

	t.Run("pages that are rewritten by design", func(t *testing.T) {
		for _, path := range []string{
			"compiled/synthesis/life-overview.md",
			"compiled/voids/siblings.md",
			"compiled/implications/quiet-pride.md",
			"compiled/open-questions.md",
			"compiled/kodama/listeners/L_1/entities/eero.md",
		} {
			wantRefusal(t, CheckWrite(path, pageWith(eliasFront, changed), old), "")
		}
	})

	t.Run("appends never overwrite", func(t *testing.T) {
		wantRefusal(t, CheckAppend(revisedPage, "\nHe also kept bees.\n", old), "")
	})
}

// The page the guard compares against comes back from the store as JSON, so
// a revision's date is a string there and a time in the write's YAML.
func TestGuardRevisionsThroughTheStore(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "revisions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Elias", "elias-revisions")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	stored := pageWith(eliasFront+newRevision, eliasBody)
	if _, _, err := StorePage(ctx, pages, presenceID, revisedPage, stored, fixedTime); err != nil {
		t.Fatal(err)
	}
	existing, err := LoadExistingPage(ctx, pages, presenceID, t.TempDir(), revisedPage)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(eliasBody, "1967", "1968", 1)
	wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+newRevision, changed), existing), "silent overwrite")
	wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+newRevision, eliasBody+"\nHe kept bees.\n"), existing), "")
	twice := newRevision + "\n  - date: 2026-05-01\n    session: raw/transcripts/session-32.md\n    from: \"from 1967\"\n    to: \"from 1968\""
	wantRefusal(t, CheckWrite(revisedPage, pageWith(eliasFront+twice, changed), existing), "")
}
