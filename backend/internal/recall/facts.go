package recall

import (
	"context"

	"github.com/aenimalabs/kodama/internal/onboarding"
	"github.com/aenimalabs/kodama/memorome/search"
)

// OnboardingFactStore reads a presence's onboarding facts
// (data.OnboardingFactRepo).
type OnboardingFactStore interface {
	GetFacts(ctx context.Context, presenceID string) (onboarding.Facts, error)
}

// OnboardingFacts gives memorome search the presence's onboarding facts,
// where it reads the donor's birth year.
func OnboardingFacts(s OnboardingFactStore) search.FactStore { return onboardingFacts{s} }

type onboardingFacts struct{ s OnboardingFactStore }

func (f onboardingFacts) GetFacts(ctx context.Context, presenceID string) (map[string]string, error) {
	if f.s == nil {
		return nil, nil
	}
	return f.s.GetFacts(ctx, presenceID)
}
