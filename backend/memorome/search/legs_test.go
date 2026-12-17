//go:build sqlite_fts5

package search

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// foundBy reports whether any page was found by a source starting with prefix.
func foundBy(pages []Page, prefix string) bool {
	for _, p := range pages {
		for _, f := range p.Found {
			if strings.HasPrefix(f, prefix) {
				return true
			}
		}
	}
	return false
}

// Each leg switched off removes only its own contribution.
func TestLegsSwitchOff(t *testing.T) {
	repo, presenceID := ainaStore(t)
	ctx := context.Background()
	tail := say("Did she ever think about selling the mill after the offer?", "What about the kitchen radio?")
	run := func(off Legs, embedder QueryEmbedder) []Page {
		t.Helper()
		r := &Recaller{Store: repo, Embedder: embedder, StrictEmbedding: true, Off: off}
		pages, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: tail, Level: LevelExpanded, K: 20})
		if err != nil {
			t.Fatal(err)
		}
		return pages
	}

	all := run(Legs{}, bagEmbedder{})
	if !foundBy(all, "search") || !foundBy(all, "cue: ") || !foundBy(all, "link ") {
		t.Fatalf("every leg on: %+v, want pages found by search, a cue and a link", all)
	}
	if got := run(Legs{Cues: true}, bagEmbedder{}); foundBy(got, "cue: ") {
		t.Fatalf("cues off still found by a cue: %+v", got)
	}
	if got := run(Legs{Links: true}, bagEmbedder{}); foundBy(got, "link ") {
		t.Fatalf("links off still found by a link: %+v", got)
	}
	// With the vector leg off the query is never embedded: a failing
	// embedder under StrictEmbedding would fail the call.
	if got := run(Legs{Vector: true}, bagEmbedder{fail: errors.New("no embedding")}); !foundBy(got, "search") {
		t.Fatalf("vector off: %+v, want the keyword leg's pages", got)
	}
	if got := run(Legs{Keyword: true, Vector: true, Cues: true, Links: true}, bagEmbedder{}); len(got) != 0 {
		t.Fatalf("every leg off: %+v, want nothing", got)
	}
}
