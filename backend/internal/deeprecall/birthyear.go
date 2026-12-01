package deeprecall

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

var reBirthYear = regexp.MustCompile(`^(?:1[89]\d\d|20\d\d)$`)

// BirthYearFact is the onboarding fact that holds the donor's birth year, as
// four digits ("1953"). onboarding/onboarding.yaml declares it.
const BirthYearFact = "birth_year"

// birthYearTTL is how long a presence's birth year, or its absence, is kept
// before the facts are read again, so a fact recorded or corrected while the
// worker runs is picked up.
const birthYearTTL = 5 * time.Minute

// FactStore reads a presence's onboarding facts (data.OnboardingFactRepo).
type FactStore interface {
	GetFacts(ctx context.Context, presenceID string) (onboarding.Facts, error)
}

// BirthYears reads donors' birth years from their onboarding facts and
// caches them per presence. It is safe for concurrent use.
type BirthYears struct {
	facts FactStore
	now   func() time.Time

	mu         sync.Mutex
	byPresence map[string]cachedBirthYear
}

type cachedBirthYear struct {
	year int
	read time.Time
}

// NewBirthYears returns the birth years in facts.
func NewBirthYears(facts FactStore) *BirthYears {
	return &BirthYears{facts: facts, now: time.Now, byPresence: map[string]cachedBirthYear{}}
}

// Of returns the presence's birth year, or 0 when it is unknown: b is nil,
// the presence has no birth_year fact, or the fact is not a year from 1800
// to 2099. Only a failed read of the facts is an error, and it is not
// cached.
func (b *BirthYears) Of(ctx context.Context, presenceID string) (int, error) {
	if b == nil {
		return 0, nil
	}
	b.mu.Lock()
	c, ok := b.byPresence[presenceID]
	b.mu.Unlock()
	if ok && b.now().Sub(c.read) < birthYearTTL {
		return c.year, nil
	}
	facts, err := b.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return 0, fmt.Errorf("recall: birth year: %w", err)
	}
	year := 0
	if value := strings.TrimSpace(facts[BirthYearFact]); value != "" {
		if reBirthYear.MatchString(value) {
			year, _ = strconv.Atoi(value)
		} else {
			slog.Warn("recall: the birth_year fact is not a year; ages are not read", "presence_id", presenceID)
		}
	}
	b.mu.Lock()
	b.byPresence[presenceID] = cachedBirthYear{year: year, read: b.now()}
	b.mu.Unlock()
	return year, nil
}
