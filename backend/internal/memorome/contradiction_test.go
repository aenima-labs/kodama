//go:build sqlite_fts5

package memorome

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

const loomClaims = `claims:
  - page: compiled/events/founding-1986.md
    said: bought two second-hand looms at an auction
    session: raw/transcripts/session-aina-l3-1.md
  - page: compiled/events/initial-loom-purchase.md
    said: she bought three
    session: raw/transcripts/session-aina-l3-6.md`

func conflictPage(fields string) string {
	return pageWith("title: Looms at the 1986 auction\norigin: contradiction\nquestion: Two looms or three?\n"+fields, "Aina has said two different things about the looms.")
}

func TestGuardChecksContradictions(t *testing.T) {
	const at = "compiled/voids/conflict-loom-count.md"
	for name, tc := range map[string]struct{ path, fields, want string }{
		"two claims":            {at, "lifecycle: open\n" + loomClaims, ""},
		"outside the voids":     {"compiled/events/conflict-loom-count.md", "lifecycle: open\n" + loomClaims, "filed only in compiled/voids/"},
		"in Kodama's memory":    {"compiled/kodama/listeners/L_1/voids/conflict.md", "lifecycle: open\n" + loomClaims, "filed only in compiled/voids/"},
		"one claim":             {at, "claims:\n  - page: compiled/events/founding-1986.md\n    said: two looms", "at least two entries"},
		"no claims":             {at, "lifecycle: open", "at least two entries"},
		"claim without page":    {at, "claims:\n  - said: two looms\n  - page: compiled/events/b.md\n    said: three looms", "claim 1 has no page"},
		"claim without words":   {at, "claims:\n  - page: compiled/events/a.md\n  - page: compiled/events/b.md\n    said: three looms", "claim 1 has no said"},
		"claim on a listener":   {at, "claims:\n  - page: compiled/kodama/listeners/L_1/x.md\n    said: two\n  - page: compiled/events/b.md\n    said: three", "not Kodama's memory"},
		"the same thing twice":  {at, "claims:\n  - page: compiled/events/a.md\n    said: Two looms.\n  - page: compiled/events/b.md\n    said: two looms", "says the same as an earlier one"},
		"filled with nothing":   {at, "lifecycle: filled\nfilled_by: []\n" + loomClaims, "needs filled_by"},
		"filled by the page":    {at, "lifecycle: filled\nfilled_by: [compiled/events/founding-1986.md]\n" + loomClaims, ""},
		"declined needs no fix": {at, "lifecycle: declined\n" + loomClaims, ""},
	} {
		t.Run(name, func(t *testing.T) { wantRefusal(t, CheckWrite(tc.path, conflictPage(tc.fields), nil), tc.want) })
	}
	// Another void origin is not held to the contradiction's fields.
	wantRefusal(t, CheckWrite(at, pageWith("title: Looms\norigin: deferral\nlifecycle: open", "She will tell this later."), nil), "")
	// Closing it may not drop the claims: they are the record.
	open := existingFrom(t, conflictPage("lifecycle: open\n"+loomClaims))
	closed := pageWith("title: Looms at the 1986 auction\norigin: contradiction\nlifecycle: declined", "Aina has said two different things about the looms.")
	wantRefusal(t, CheckWrite(at, closed, open), "claims")
}

func TestContradictionsInTheStore(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina", "aina-c")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	now := time.Now()
	store := func(path, raw string) {
		t.Helper()
		if _, _, err := StorePage(ctx, pages, presenceID, path, raw, now); err != nil {
			t.Fatal(err)
		}
	}
	store("compiled/events/founding-1986.md", pageWith("title: Founding", "In 1986 she bought two second-hand looms at an auction."))
	root := t.TempDir()

	// Claims must point at pages that exist; one the void already held may
	// have gone since.
	raw := conflictPage("lifecycle: open\npriority: medium\n" + loomClaims)
	if err := CheckLinkTargets(ctx, pages, presenceID, root, "compiled/voids/conflict-loom-count.md", raw, nil); err == nil || !strings.Contains(err.Error(), "compiled/events/initial-loom-purchase.md") {
		t.Fatalf("claim on a missing page: %v", err)
	}
	store("compiled/events/initial-loom-purchase.md", pageWith("title: Looms", "She bought three looms."))
	if err := CheckLinkTargets(ctx, pages, presenceID, root, "compiled/voids/conflict-loom-count.md", raw, nil); err != nil {
		t.Fatal(err)
	}
	store("compiled/voids/conflict-loom-count.md", raw)
	store("compiled/voids/conflict-settled.md", strings.Replace(strings.Replace(raw, "lifecycle: open", "lifecycle: filled\nfilled_by: [compiled/events/founding-1986.md]", 1), "Looms at", "Settled looms at", 1))
	store("compiled/voids/siblings.md", pageWith("title: Siblings\norigin: deferral\nlifecycle: open\npriority: high", "Later."))

	open, err := OpenContradictions(ctx, pages, presenceID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Path != "compiled/voids/conflict-loom-count.md" || open[0].Question != "Two looms or three?" || len(open[0].Claims) != 2 || open[0].Claims[1].Said != "she bought three" {
		t.Fatalf("open contradictions = %+v", open)
	}
	// Donor search never sees a contradiction as a listener's page, and the
	// void is the donor's: it is in the donor compiled filter.
	if hits, err := pages.Search(ctx, presenceID, "looms auction", nil, "", 10, data.DonorCompiledFilter()); err != nil || len(hits) == 0 {
		t.Errorf("donor search = %v, %v", hits, err)
	}
}
