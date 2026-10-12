package harness

import (
	"context"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

type stubPages struct {
	fakeMemoromePages
	pages map[string]string
}

func (s stubPages) Get(_ context.Context, _, path string) (*data.MemoromePage, error) {
	body, ok := s.pages[path]
	if !ok {
		return nil, data.ErrPageNotFound
	}
	return &data.MemoromePage{Content: body}, nil
}

func TestWorkingMemorySources_ListenerBranch(t *testing.T) {
	sc := tools.SessionContext{
		PresenceID: "p1",
		MemoromePages: stubPages{pages: map[string]string{
			"compiled/synthesis/current.md": "listener current",
			memorome.KodamaCurrentMD:        "kodama page",
		}},
	}
	turn, err := collectTurnViews(context.Background(), sc, promptctx.Request{
		Role:      "listener",
		DonorName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	sources := composedSources(t, turn)
	if !sourceMatches(sources, "brief", "branch", "listener") {
		t.Fatalf("branch = %+v", sources)
	}
	if !sourceMatches(sources, "brief", "current", "compiled/synthesis/current.md") {
		t.Fatalf("current = %+v", sources)
	}
	if !sourceText(sources, "brief", "current", "listener current") {
		t.Fatalf("current text = %+v", sources)
	}
	if !sourceMatches(sources, "brief", "kodama_current", memorome.KodamaCurrentMD) {
		t.Fatalf("kodama current = %+v", sources)
	}
	if !sourceMatches(sources, "control", "skipped", "role is listener") {
		t.Fatalf("control = %+v", sources)
	}
}

func TestWorkingMemorySources_DonorCurrentCap(t *testing.T) {
	page := strings.Repeat("a", briefPageCap-3) + " " + strings.Repeat("b", 80)
	sc := tools.SessionContext{
		PresenceID: "p1",
		MemoromePages: stubPages{pages: map[string]string{
			"compiled/synthesis/current.md": page,
		}},
	}
	turn, err := collectTurnViews(context.Background(), sc, promptctx.Request{
		Role:      "donor",
		DonorName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	sources := composedSources(t, turn)
	for _, row := range sources {
		if row.Slot == "brief" && row.Field == "current" {
			if row.Cap != 900 || row.Kept != 900 || len(row.Text) != 900 {
				t.Fatalf("current = %+v", row)
			}
			if row.Chars <= 900 {
				t.Fatalf("chars = %d, want longer than the cap", row.Chars)
			}
			return
		}
	}
	t.Fatalf("sources = %+v", sources)
}

func composedSources(t *testing.T, turn promptctx.Turn) []promptctx.SourceRow {
	t.Helper()
	_, cuts, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		t.Fatal(err)
	}
	doc := composeDoc(context.Background(), nil, turn, "", cuts, 0)
	for _, line := range doc.Lines {
		if line.Badge == "working memory" {
			return line.Sources
		}
	}
	t.Fatal("no working memory line")
	return nil
}

func sourceText(rows []promptctx.SourceRow, slot, field, text string) bool {
	for _, row := range rows {
		if row.Slot == slot && row.Field == field && row.Text == text {
			return true
		}
	}
	return false
}
