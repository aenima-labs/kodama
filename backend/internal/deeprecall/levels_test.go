//go:build sqlite_fts5

package deeprecall

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestLevelZeroIsTodaysSearch(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	r := &Recaller{Store: repo, Embedder: bagEmbedder{}}
	tail := say("Tell me about the mill.", "It has been in the family a long time.", "Why did she not sell it?")
	got, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelFused})
	if err != nil {
		t.Fatal(err)
	}
	text := QueryText(tail)
	hits, err := repo.Search(ctx, presenceID, text, bag(text), "bag-of-words", DefaultK, data.PageFilter{Superseded: data.SupersededIncluded})
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, h := range hits {
		want = append(want, h.Path)
	}
	if !reflect.DeepEqual(paths(got), want) {
		t.Fatalf("level 0 = %v, search = %v", paths(got), want)
	}
	if !has(got, "compiled/themes/mill-old-view.md") {
		t.Fatalf("level 0 should keep superseded pages, as search did: %v", paths(got))
	}
}

func TestLevelOne(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	r := &Recaller{Store: repo, Embedder: bagEmbedder{}}
	recall := func(level int, texts ...string) []Page {
		t.Helper()
		got, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: say(texts...), Level: level, K: 6})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// A cue reaches a page no search leg can: the radio shares no word
	// with the first meeting.
	q := []string{"Was there music at home?", "Some.", "There was always the kitchen radio on."}
	if has(recall(LevelFused, q...), "compiled/events/first-meeting.md") {
		t.Fatal("the fixture is wrong: search alone finds the first meeting")
	}
	got := recall(LevelExpanded, q...)
	if !has(got, "compiled/events/first-meeting.md") {
		t.Fatalf("level 1 missed the cued page: %v", paths(got))
	}

	// A link reaches a page about the offer that does not say "offer"; the
	// high-importance link ranks above the low one.
	got = recall(LevelExpanded, "Why did she turn down the offer to buy the mill?")
	ki, wi := -1, -1
	for i, p := range got {
		switch p.Path {
		case "compiled/entities/kaisa.md":
			ki = i
		case "compiled/themes/weather.md":
			wi = i
		}
	}
	if ki < 0 || wi < 0 || ki > wi {
		t.Fatalf("expansion order: %v", paths(got))
	}
	for _, p := range got {
		if p.Path == "compiled/entities/kaisa.md" && !contains(p.Found, "link mentions from compiled/events/offer-2009.md") {
			t.Fatalf("found = %v", p.Found)
		}
		if strings.HasPrefix(p.Path, "compiled/kodama/") {
			t.Fatalf("a listener page in donor recall: %v", paths(got))
		}
	}

	// Superseded pages: out by default, in for a historical question, and
	// in for a time they held.
	if has(recall(LevelExpanded, "What does she think about the mill?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("level 1 kept a superseded page")
	}
	if !has(recall(LevelExpanded, "What did she used to think about the mill?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("a historical question lost the superseded page")
	}
	if !has(recall(LevelExpanded, "What did she think of the mill in 1985?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("a question about 1985 lost the page that held then")
	}
	// A page valid at another time is left out.
	if has(recall(LevelExpanded, "What happened at the mill in 1985?"), "compiled/events/offer-2009.md") {
		t.Fatal("a question about 1985 kept a page valid in 2009")
	}
}

func TestLevelTwo(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	tail := say("Why did she turn down the offer to buy the mill?")
	var seen ReadRequest
	r := &Recaller{Store: repo, Embedder: bagEmbedder{}, Reader: ReaderFunc(func(_ context.Context, req ReadRequest) ([]int, error) {
		seen = req
		// Keep only the daughter's page.
		for i, c := range req.Candidates {
			if c.Path == "compiled/entities/kaisa.md" {
				return []int{i}, nil
			}
		}
		return nil, nil
	})}
	got, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelRead})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(paths(got), []string{"compiled/entities/kaisa.md"}) {
		t.Fatalf("level 2 = %v", paths(got))
	}
	one, _ := (&Recaller{Store: repo, Embedder: bagEmbedder{}}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelExpanded, K: ReadPool})
	if seen.K != DefaultK || len(seen.Candidates) != len(one) || seen.Candidates[0].Path != one[0].Path {
		t.Fatalf("the reader read %d candidates (K %d), level 1 has %d", len(seen.Candidates), seen.K, len(one))
	}

	// The stub keeps level 1's first K.
	stub := &Recaller{Store: repo, Embedder: bagEmbedder{}, Reader: StubReader{}}
	got, _ = stub.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelRead})
	if !reflect.DeepEqual(paths(got), paths(one[:DefaultK])) {
		t.Fatalf("stub level 2 = %v, level 1 = %v", paths(got), paths(one[:DefaultK]))
	}

	bad := &Recaller{Store: repo, Reader: ReaderFunc(func(context.Context, ReadRequest) ([]int, error) { return []int{99}, nil })}
	if _, err := bad.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelRead}); err == nil {
		t.Fatal("accepted an index that is not a candidate")
	}
	if _, err := (&Recaller{Store: repo}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelRead}); !errors.Is(err, ErrLevelUnavailable) {
		t.Fatalf("level 2 without a reader: %v", err)
	}
	if _, err := (&Recaller{Store: repo}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: 7}); !errors.Is(err, ErrLevelUnavailable) {
		t.Fatalf("level 7: %v", err)
	}
	boom := errors.New("embedder is away")
	if _, err := (&Recaller{Store: repo, Embedder: bagEmbedder{fail: boom}}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelFused}); !errors.Is(err, boom) {
		t.Fatalf("an embedding error must fail the call: %v", err)
	}
}
