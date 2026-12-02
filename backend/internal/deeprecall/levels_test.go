//go:build sqlite_fts5

package deeprecall

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/recall"
)

func TestLevelZeroIsTheReplyPathsLevelZero(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	// The session brief carries synthesis pages; no level returns them.
	id, err := repo.Upsert(ctx, presenceID, "compiled/synthesis/life-overview.md", "The mill, the family, the offer.", `{"title":"Overview"}`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateEmbedding(ctx, id, "bag-of-words", bag("The mill, the family, the offer.")); err != nil {
		t.Fatal(err)
	}
	r := &Recaller{Store: repo, Embedder: bagEmbedder{}}
	tail := say("Tell me about the mill.", "It has been in the family a long time.", "Why did she not sell it?")
	got, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelFused})
	if err != nil {
		t.Fatal(err)
	}
	conv := make([]recall.Utterance, len(tail))
	for i, u := range tail {
		conv[i] = recall.Utterance{Role: u.Role, Text: u.Text}
	}
	want, err := recall.Fused{Pages: repo, Embedder: bagEmbedder{}}.Recall(ctx, recall.Query{PresenceID: presenceID, Tail: conv, K: DefaultK})
	if err != nil {
		t.Fatal(err)
	}
	var wantPaths []string
	for _, p := range want {
		wantPaths = append(wantPaths, p.Path)
	}
	if !reflect.DeepEqual(paths(got), wantPaths) || len(got) != DefaultK {
		t.Fatalf("level 0 = %v, the reply path's level 0 = %v", paths(got), wantPaths)
	}
	for _, level := range []int{LevelFused, LevelExpanded} {
		pages, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: level, K: 20})
		if err != nil {
			t.Fatal(err)
		}
		if has(pages, "compiled/synthesis/life-overview.md") {
			t.Fatalf("level %d returned a synthesis page", level)
		}
		if has(pages, "compiled/themes/mill-old-view.md") {
			t.Fatalf("level %d returned a superseded page for a plain question", level)
		}
	}
}

func TestLevelOne(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	r := &Recaller{Store: repo, Embedder: bagEmbedder{}}
	recallK := func(level, k int, texts ...string) []Page {
		t.Helper()
		got, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: say(texts...), Level: level, K: k})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	recall := func(level int, texts ...string) []Page { return recallK(level, 6, texts...) }

	// A cue reaches a page no search leg can: the radio shares no word
	// with the first meeting.
	q := []string{"Was there music at home?", "Some.", "There was always the kitchen radio on."}
	if has(recallK(LevelFused, DefaultK, q...), "compiled/events/first-meeting.md") {
		t.Fatal("the fixture is wrong: search alone finds the first meeting")
	}
	got := recallK(LevelExpanded, DefaultK, q...)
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
	// in for a time they held. These read every page the filter lets
	// through: they test the filter, not the order the bag-of-words vectors
	// give.
	every := func(texts ...string) []Page { return recallK(LevelExpanded, 20, texts...) }
	if has(every("What does she think about the mill?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("level 1 kept a superseded page")
	}
	if !has(every("What did she used to think about the mill?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("a historical question lost the superseded page")
	}
	if !has(every("What did she think of the mill in 1985?"), "compiled/themes/mill-old-view.md") {
		t.Fatal("a question about 1985 lost the page that held then")
	}
	// A page valid at another time is left out.
	if has(every("What happened at the mill in 1985?"), "compiled/events/offer-2009.md") {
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
	for _, level := range []int{LevelFused, LevelExpanded} {
		strict := &Recaller{Store: repo, Embedder: bagEmbedder{fail: boom}, StrictEmbedding: true}
		if _, err := strict.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: level}); !errors.Is(err, boom) {
			t.Fatalf("level %d, strict: an embedding error must fail the call: %v", level, err)
		}
		// On the reply path it falls back to keywords, as level 0 does.
		got, err := (&Recaller{Store: repo, Embedder: bagEmbedder{fail: boom}}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: level})
		if err != nil || !has(got, "compiled/events/offer-2009.md") {
			t.Fatalf("level %d, fallback: %v, %v", level, paths(got), err)
		}
	}
}

func TestLevelTwoWithTheModelReader(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	tail := say("Why did she turn down the offer to buy the mill?")
	one, err := (&Recaller{Store: repo, Embedder: bagEmbedder{}}).Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelExpanded, K: ReadPool})
	if err != nil || len(one) < 3 {
		t.Fatalf("level 1 = %v, %v", paths(one), err)
	}
	read := func(answer string) ([]Page, error) {
		r := &Recaller{Store: repo, Embedder: bagEmbedder{}, Reader: ModelReader{LLM: &fakeLLM{text: answer}, Prompt: "keep what the reply needs"}}
		return r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelRead})
	}
	got, err := read(`{"keep": [2, 0]}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{one[2].Path, one[0].Path}; !reflect.DeepEqual(paths(got), want) {
		t.Fatalf("level 2 = %v, want the reader's order %v", paths(got), want)
	}
	// A bad answer fails the level; it does not return level 1's pages.
	for _, answer := range []string{"the mill page", `{"keep": [99]}`} {
		if got, err := read(answer); !errors.Is(err, ErrReaderAnswer) || got != nil {
			t.Fatalf("answer %q: pages %v, err %v", answer, paths(got), err)
		}
	}
}
