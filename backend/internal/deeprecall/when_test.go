package deeprecall

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func say(texts ...string) []Utterance {
	out := make([]Utterance, len(texts))
	for i, t := range texts {
		role := RoleListener
		if i%2 == 1 {
			role = RoleAgent
		}
		out[i] = Utterance{Role: role, Text: t}
	}
	return out
}

func TestAboutWhen(t *testing.T) {
	cases := []struct {
		name       string
		tail       []Utterance
		during     data.Period
		historical bool
	}{
		{"no time", say("What was her work like?"), data.Period{}, false},
		{"a year", say("What happened in 2009?"), YearPeriod(2009, 2009), false},
		{"two years make a span", say("Between 1986 and 1993, where did she live?"), YearPeriod(1986, 1993), false},
		{"a month and year", say("What did she do in March 2009?"), data.Period{From: 20090301, To: 20090331}, false},
		{"a decade", say("Tell me about the 1990s."), YearPeriod(1990, 1999), false},
		{"a short decade", say("What was the mill like in the '80s?"), YearPeriod(1980, 1989), false},
		{"a decade word", say("And in the seventies?"), YearPeriod(1970, 1979), false},
		{"a number is not a year", say("She wove 300 metres a day."), data.Period{}, false},
		{"historical", say("What did she used to think about the offer?"), data.Period{}, true},
		{"historical and a year", say("Did she change her mind about it after 2009?"), YearPeriod(2009, 2009), true},
		{"pointing back", say("Tell me about 1972.", "She started at the mill.", "What else happened that year?"), YearPeriod(1972, 1972), false},
		{"pointing back with nothing to point at", say("What happened then?"), data.Period{}, false},
		{"only the newest names the time", say("Tell me about 1972.", "She started at the mill.", "Who was her closest friend?"), data.Period{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := AboutWhen(c.tail, 0)
			if w.During != c.during || w.Historical != c.historical {
				t.Fatalf("AboutWhen = %+v, want during %+v historical %v", w, c.during, c.historical)
			}
		})
	}
}

func TestWhenFilter(t *testing.T) {
	base := data.DonorCompiledFilter()
	if f := (When{}).Filter(base); f.Superseded != data.SupersededExcluded || !f.During.IsZero() || f.IncludePrefix != base.IncludePrefix {
		t.Fatalf("plain question: %+v", f)
	}
	if f := (When{During: YearPeriod(2009, 2009)}).Filter(base); f.Superseded != data.SupersededInPeriod {
		t.Fatalf("time question: %+v", f)
	}
	if f := (When{Historical: true}).Filter(base); f.Superseded != data.SupersededIncluded {
		t.Fatalf("historical question: %+v", f)
	}
}
