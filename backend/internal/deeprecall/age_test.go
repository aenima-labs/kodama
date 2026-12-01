package deeprecall

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

func TestAboutWhenAges(t *testing.T) {
	const born = 1953
	ages := func(first, last int) data.Period { return YearPeriod(born+first, born+last+1) }
	cases := []struct {
		text   string
		during data.Period
	}{
		{"What was she doing in her twenties?", ages(20, 29)},
		{"Where did he live in his thirties?", ages(30, 39)},
		{"What changed for them in their forties?", ages(40, 49)},
		{"And in her early twenties?", ages(20, 29)},
		{"In her mid-fifties, who ran the mill?", ages(50, 59)},
		{"What did she weave in her late 60s?", ages(60, 69)},
		{"Was he happy in his 30's?", ages(30, 39)},
		{"Who did she know in her teens?", ages(13, 19)},
		{"What happened when she was 40?", ages(40, 40)},
		{"When he was 9, where was home?", ages(9, 9)},
		{"What did they do when they turned 65", ages(65, 65)},
		{"When she was only 17 years old, did she weave?", ages(17, 17)},
		{"When she was 40 what did she decide?", ages(40, 40)},
		{"What was she doing at 17?", ages(17, 17)},
		{"At 33, did she found the mill?", ages(33, 33)},
		{"At 17 did she leave school?", ages(17, 17)},
		{"What could she do at 7 years old?", ages(7, 7)},
		{"Could she weave at age 7?", ages(7, 7)},
		{"At the age of 12 Aina did what?", ages(12, 12)},
		{"What was she like as a teenager?", ages(13, 19)},
		{"As a teen, what did she read?", ages(13, 19)},
		{"What did she love as a child?", ages(0, 12)},
		{"As a young child in Tampere, who looked after her?", ages(0, 12)},
		{"Did she sew as a kid or later?", ages(0, 12)},
		{"What does she remember as a child of that winter?", ages(0, 12)},
		{"Between 17 and then, as a teenager and in her thirties?", ages(13, 39)},
		{"When she was 40, in 1990, what happened?", YearPeriod(1990, born+41)},

		{"She walked 40 metres to the river.", data.Period{}},
		{"The shed stood at 40 metres.", data.Period{}},
		{"When she was 40 metres away, what did she see?", data.Period{}},
		{"Did the shift start at 7 o'clock?", data.Period{}},
		{"Did the shift start at 7?", data.Period{}},
		{"Did she call at 17 o'clock?", data.Period{}},
		{"The train left at 17:30.", data.Period{}},
		{"The train left at 17.30.", data.Period{}},
		{"They met at 20 past five.", data.Period{}},
		{"They met at 8 pm.", data.Period{}},
		{"Did the order stand at 40 percent?", data.Period{}},
		{"Did the order stand at 40%?", data.Period{}},
		{"Was she at 17 Station Road?", data.Period{}},
		{"Did she buy yarn at 20 marks a kilo?", data.Period{}},
		{"She was there at 1,000 events.", data.Period{}},
		{"What did she do at the mill?", data.Period{}},
		{"She had 40 looms when she was there.", data.Period{}},
		{"When she was 7 months pregnant, did she work?", data.Period{}},
		{"Did she work as a child psychologist?", data.Period{}},
		{"Did she make a toy as a child's present?", data.Period{}},
		{"Did she dress as a teenage girl would?", data.Period{}},
		{"What was it like when she was 400?", data.Period{}},
		{"What were the prices in the twenties?", YearPeriod(1920, 1929)},
	}
	for _, c := range cases {
		if w := AboutWhen(say(c.text), born); w.During != c.during {
			t.Errorf("%q: during %+v (because %q), want %+v", c.text, w.During, w.Because, c.during)
		}
	}
}

func TestAboutWhenAgesWithoutBirthYear(t *testing.T) {
	for _, text := range []string{
		"What was she doing in her twenties?",
		"Where did he live in his 30s?",
		"What happened when she was 40?",
		"What was she doing at 17?",
		"What was she like as a teenager?",
		"What did she love as a child?",
	} {
		if w := AboutWhen(say(text), 0); !w.During.IsZero() {
			t.Errorf("%q: during %+v without a birth year", text, w.During)
		}
	}
	if w := AboutWhen(say("In her twenties, say around 1975?"), 0); w.During != YearPeriod(1975, 1975) {
		t.Errorf("the year beside an unread age: %+v", w)
	}
}

func TestAboutWhenPointsBackAtAnAge(t *testing.T) {
	tail := say("What was she doing at 17?", "She was sewing.", "Who did she know back then?")
	if w := AboutWhen(tail, 1953); w.During != YearPeriod(1970, 1971) || w.Because != "back then; back then = at 17" {
		t.Fatalf("AboutWhen = %+v", w)
	}
}

// factsStub is a FactStore that counts its reads.
type factsStub struct {
	facts map[string]onboarding.Facts
	err   error
	reads int
}

func (f *factsStub) GetFacts(_ context.Context, presenceID string) (onboarding.Facts, error) {
	f.reads++
	return f.facts[presenceID], f.err
}

func TestBirthYears(t *testing.T) {
	ctx := context.Background()
	stub := &factsStub{facts: map[string]onboarding.Facts{
		"aina":   {BirthYearFact: " 1953 "},
		"silent": {"preferred_name": "Elias"},
		"vague":  {BirthYearFact: "the fifties"},
		"date":   {BirthYearFact: "1953-04-12"},
		"short":  {BirthYearFact: "53"},
	}}
	years := NewBirthYears(stub)
	now := time.Unix(0, 0)
	years.now = func() time.Time { return now }
	for presence, want := range map[string]int{"aina": 1953, "silent": 0, "vague": 0, "date": 0, "short": 0, "unknown": 0} {
		for range 2 {
			if got, err := years.Of(ctx, presence); err != nil || got != want {
				t.Errorf("Of(%s) = %d, %v, want %d", presence, got, err, want)
			}
		}
	}
	if stub.reads != 6 {
		t.Errorf("reads = %d, want one per presence, found or not", stub.reads)
	}

	stub.facts["silent"] = onboarding.Facts{BirthYearFact: "1948"}
	now = now.Add(birthYearTTL)
	if got, err := years.Of(ctx, "silent"); err != nil || got != 1948 {
		t.Errorf("after the cache expires: %d, %v", got, err)
	}

	boom := errors.New("store is down")
	stub.err = boom
	if _, err := years.Of(ctx, "new"); !errors.Is(err, boom) {
		t.Errorf("failed read: err = %v", err)
	}
	stub.err = nil
	stub.facts["new"] = onboarding.Facts{BirthYearFact: "1960"}
	if got, err := years.Of(ctx, "new"); err != nil || got != 1960 {
		t.Errorf("a failed read was cached: %d, %v", got, err)
	}

	var none *BirthYears
	if got, err := none.Of(ctx, "aina"); err != nil || got != 0 {
		t.Errorf("nil BirthYears: %d, %v", got, err)
	}
}

// Level 1 keeps only the pages valid in the years an age names, once the
// presence has a birth_year fact; without one the age filters nothing.
func TestRecallReadsAges(t *testing.T) {
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina Kaarnisto", "aina-full")
	if err != nil {
		t.Fatal(err)
	}
	repo := data.NewMemoromePageRepo(db)
	for path, meta := range map[string]string{
		"compiled/events/sewing-1970.md": `{"title":"Sewing","valid_from":"1970","valid_to":"1972"}`,
		"compiled/events/mill-1995.md":   `{"title":"The mill","valid_from":"1995","valid_to":"1996"}`,
	} {
		if _, err := repo.Upsert(ctx, presenceID, path, "She worked with cloth.", meta, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	facts := data.NewOnboardingFactRepo(db)
	loaded := func() map[string]bool {
		t.Helper()
		r := &Recaller{Store: repo, BirthYears: NewBirthYears(facts)}
		pages, err := r.Recall(ctx, Query{PresenceID: presenceID, Tail: say("How did she work with cloth at 17?"), Level: LevelExpanded})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, p := range pages {
			out[p.Path] = true
		}
		return out
	}
	if got := loaded(); len(got) != 2 {
		t.Fatalf("without a birth year: %v, want both pages", got)
	}
	if err := facts.RecordFact(ctx, presenceID, "", BirthYearFact, "1953", "test"); err != nil {
		t.Fatal(err)
	}
	if got := loaded(); len(got) != 1 || !got["compiled/events/sewing-1970.md"] {
		t.Fatalf("with a birth year: %v, want only the page valid in 1970-1971", got)
	}
}
