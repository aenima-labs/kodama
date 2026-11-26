package deeprecall

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
)

// When is what the end of a conversation says about time.
//
// A question is about a time when its newest utterance names one: a year
// (1800 to 2099, "in 2009", "between 1986 and 1993"), a month and year
// ("March 2009"), or a decade ("the 1990s", "the '90s", "the nineties").
// Several named times make one span from the first to the last. A newest
// utterance that only points back ("that year", "back then", "at the time",
// "then") takes the time from the newest earlier utterance that names one.
//
// A question is historical when it asks what used to hold ("used to", "at
// first", "no longer", "changed her mind", …). Historical questions keep
// superseded pages; a question about a time keeps the superseded pages that
// were valid then; any other question leaves superseded pages out.
type When struct {
	During     data.Period
	Historical bool
	// Because is the words that decided it, for the benchmark output.
	Because string
}

// Filter applies When to a page filter.
func (w When) Filter(f data.PageFilter) data.PageFilter {
	f.During = w.During
	switch {
	case w.Historical:
		f.Superseded = data.SupersededIncluded
	case !w.During.IsZero():
		f.Superseded = data.SupersededInPeriod
	default:
		f.Superseded = data.SupersededExcluded
	}
	return f
}

var (
	reYear      = regexp.MustCompile(`\b(1[89]\d\d|20\d\d)\b(?:'?s\b)?`)
	reMonthYear = regexp.MustCompile(`(?i)\b(january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sept|sep|oct|nov|dec)\.?\s+(?:of\s+)?(1[89]\d\d|20\d\d)\b`)
	reDecade    = regexp.MustCompile(`(?i)\b(1[89]\d|20\d)0'?s\b`)
	reShortDec  = regexp.MustCompile(`(?i)(?:\bthe\s+|')([2-9])0'?s\b`)
	reDecadeW   = regexp.MustCompile(`(?i)\b(?:the\s+)(twenties|thirties|forties|fifties|sixties|seventies|eighties|nineties)\b`)
	rePointBack = regexp.MustCompile(`(?i)\b(that year|those years|that time|at the time|back then|in those days|that decade|then)\b`)
	reHistoric  = regexp.MustCompile(`(?i)\b(used to|use to|at first|originally|no longer|not any ?more|anymore|any more|in those days|back then|at the time|changed? (?:her|his|your|their) mind|once (?:thought|believed|said)|did (?:she|he|you|they) always|before (?:she|he|you|they) changed)\b`)
)

var decadeWords = map[string]int{
	"twenties": 1920, "thirties": 1930, "forties": 1940, "fifties": 1950,
	"sixties": 1960, "seventies": 1970, "eighties": 1980, "nineties": 1990,
}

var monthNumbers = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// namedTime returns the span of every time text names, and the words that
// named them.
func namedTime(text string) (data.Period, []string) {
	var p data.Period
	var words []string
	add := func(from, to int, word string) {
		if p.From == 0 || from < p.From {
			p.From = from
		}
		if to > p.To {
			p.To = to
		}
		words = append(words, word)
	}
	covered := make([]bool, len(text))
	mark := func(loc []int) {
		for i := loc[0]; i < loc[1]; i++ {
			covered[i] = true
		}
	}
	for _, m := range reMonthYear.FindAllStringSubmatchIndex(text, -1) {
		month := monthNumbers[strings.ToLower(text[m[2]:m[2]+3])]
		year, _ := strconv.Atoi(text[m[4]:m[5]])
		add(year*10000+month*100+1, year*10000+month*100+31, text[m[0]:m[1]])
		mark(m)
	}
	for _, m := range reDecade.FindAllStringSubmatchIndex(text, -1) {
		if covered[m[0]] {
			continue
		}
		d, _ := strconv.Atoi(text[m[2]:m[3]])
		y := YearPeriod(d*10, d*10+9)
		add(y.From, y.To, text[m[0]:m[1]])
		mark(m)
	}
	for _, m := range reYear.FindAllStringSubmatchIndex(text, -1) {
		if covered[m[0]] {
			continue
		}
		y, _ := strconv.Atoi(text[m[2]:m[3]])
		yp := YearPeriod(y, y)
		add(yp.From, yp.To, text[m[0]:m[1]])
	}
	for _, m := range reShortDec.FindAllStringSubmatchIndex(text, -1) {
		d, _ := strconv.Atoi(text[m[2]:m[3]])
		y := YearPeriod(1900+d*10, 1900+d*10+9)
		add(y.From, y.To, strings.TrimSpace(text[m[0]:m[1]]))
	}
	for _, m := range reDecadeW.FindAllStringSubmatchIndex(text, -1) {
		d := decadeWords[strings.ToLower(text[m[2]:m[3]])]
		y := YearPeriod(d, d+9)
		add(y.From, y.To, text[m[0]:m[1]])
	}
	return p, words
}

// YearPeriod is data.YearPeriod.
func YearPeriod(first, last int) data.Period { return data.YearPeriod(first, last) }

// AboutWhen reads the time a conversation's newest utterance asks about.
func AboutWhen(tail []Utterance) When {
	var w When
	if len(tail) == 0 {
		return w
	}
	newest := tail[len(tail)-1].Text
	var because []string
	if m := reHistoric.FindString(newest); m != "" {
		w.Historical = true
		because = append(because, strings.ToLower(m))
	}
	if p, words := namedTime(newest); !p.IsZero() {
		w.During = p
		because = append(because, words...)
	} else if m := rePointBack.FindString(newest); m != "" {
		for i := len(tail) - 2; i >= 0; i-- {
			if p, words := namedTime(tail[i].Text); !p.IsZero() {
				w.During = p
				because = append(because, strings.ToLower(m)+" = "+strings.Join(words, ", "))
				break
			}
		}
	}
	w.Because = strings.Join(because, "; ")
	return w
}
