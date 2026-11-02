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
		ListenerID: "l1",
		MemoromePages: stubPages{pages: map[string]string{
			"compiled/synthesis/current.md": "listener current",
			memorome.KodamaCurrentFor("l1"): "kodama page",
			memorome.KodamaCurrentFor("l2"): "another listener's page",
			memorome.KodamaCurrentMD:        "shared page",
		}},
	}
	turn, err := collectTurnViews(context.Background(), sc, promptctx.Request{
		Role:      "listener",
		DonorName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	if turn.Brief.Donor || turn.Brief.DonorName != "Ada" {
		t.Fatalf("brief = %+v", turn.Brief)
	}
	if turn.Brief.Current != "listener current" {
		t.Fatalf("current = %q", turn.Brief.Current)
	}
	if turn.Brief.KodamaCurrent != "kodama page" {
		t.Fatalf("kodama current = %q", turn.Brief.KodamaCurrent)
	}
	if turn.Onboarding.HasFrontier || turn.Onboarding.NodeID != "" {
		t.Fatalf("onboarding = %+v", turn.Onboarding)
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
	if len(turn.Brief.Current) != briefPageCap {
		t.Fatalf("current length = %d, want %d", len(turn.Brief.Current), briefPageCap)
	}
	if strings.Contains(turn.Brief.Current, "b") {
		t.Fatalf("current kept text past the cap: %q", turn.Brief.Current)
	}
}
