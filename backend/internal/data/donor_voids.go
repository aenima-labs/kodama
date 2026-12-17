package data

import (
	"context"
	"path"
	"strings"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

// VoidSource gives the onboarding engine the presence's donor voids from the
// memorome store.
func VoidSource(repo *MemoromePageRepo) onboarding.VoidSource { return donorVoids{repo: repo} }

type donorVoids struct{ repo *MemoromePageRepo }

// DonorVoids lists the presence's donor void pages (compiled/voids/, never
// a listener's compiled/kodama/voids/), any lifecycle, for the onboarding
// engine's voids contribution and growth nodes.
func (v donorVoids) DonorVoids(ctx context.Context, presenceID string) ([]onboarding.VoidPage, error) {
	voids, err := v.repo.Voids(ctx, presenceID, CompiledPrefix+"voids/", "")
	if err != nil {
		return nil, err
	}
	out := make([]onboarding.VoidPage, 0, len(voids))
	for _, v := range voids {
		out = append(out, onboarding.VoidPage{
			ID:        strings.TrimSuffix(path.Base(v.Path), ".md"),
			Path:      v.Path,
			Title:     v.Title,
			Origin:    v.Origin,
			Lifecycle: v.Lifecycle,
			Priority:  v.Priority,
			Covers:    v.Covers,
			Cues:      v.Cues,
		})
	}
	return out, nil
}
