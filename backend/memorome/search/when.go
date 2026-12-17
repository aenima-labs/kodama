package search

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/aenimalabs/kodama/memorome/store"
)

// When is what the end of a conversation says about time.
//
// A question is about a time when its newest utterance names one: a year
// (1800 to 2099, "in 2009", "between 1986 and 1993"), a month and year
// ("March 2009"), a decade ("the 1990s", "the '90s", "the nineties"), or,
// when the donor's birth year is known, an age ("in her twenties", "when she
// was 40", "at 17", "as a child"; see namedAges). Several named times make
// one span from the first to the last. A newest utterance that only points
// back ("that year", "back then", "at the time", "then") takes the time from
// the newest earlier utterance that names one.
//
// A question is historical when it asks what used to hold ("used to", "at
// first", "no longer", "changed her mind", …). Historical questions keep
// superseded pages; a question about a time keeps the superseded pages that
// were valid then; any other question leaves superseded pages out.
type When struct {
	During     store.Period
	Historical bool
	// Because is the words that decided it, for the benchmark output.
	Because string
}

// Filter applies When to a page filter.
func (w When) Filter(f store.PageFilter) store.PageFilter {
	f.During = w.During
	switch {
	case w.Historical:
		f.Superseded = store.SupersededIncluded
	case !w.During.IsZero():
		f.Superseded = store.SupersededInPeriod
	default:
		f.Superseded = store.SupersededExcluded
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
// named them. Ages are times only when birthYear, the donor's, is not zero.
func namedTime(text string, birthYear int) (store.Period, []string) {
	var p store.Period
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
	if birthYear > 0 {
		for _, a := range namedAges(text) {
			y := YearPeriod(birthYear+a.first, birthYear+a.last+1)
			add(y.From, y.To, a.words)
		}
	}
	return p, words
}

// ageSpan is the ages, first to last, that some words of a text name.
type ageSpan struct {
	first, last int
	words       string
}

const (
	// maxAge is the oldest number read as an age.
	maxAge = 110
	// minBareAge is the youngest number "at N" reads as an age without
	// "years old": a smaller one is more often a time of day.
	minBareAge = 13
)

var (
	reAgeDecade = regexp.MustCompile(`(?i)\bin\s+(?:her|his|their)\s+(?:(?:early|mid|late)[\s-]+)?(teens|twenties|thirties|forties|fifties|sixties|seventies|eighties|nineties|[2-9]0['’]?s)\b`)
	reAgeStage  = regexp.MustCompile(`(?i)\bas\s+a\s+(?:(?:young|small|little)\s+)?(child|kid|teenager|teen)\b`)
	reAgeOf     = regexp.MustCompile(`(?i)\bat\s+(?:the\s+age\s+of|age)\s+(\d{1,3})\b`)
	reAgeWhen   = regexp.MustCompile(`(?i)\bwhen\s+(?:she|he|they)\s+(?:was|were|turned)\s+(?:(?:only|just|about|around)\s+)?(\d{1,3})\b`)
	reAgeAt     = regexp.MustCompile(`(?i)\bat\s+(\d{1,3})\b`)

	reYearsOld = regexp.MustCompile(`(?i)^[\s-]*years?[\s-]+(?:old|of\s+age)\b`)
	// reAfterAge is what may follow a number, or "as a child", for it to be
	// an age: the end, punctuation that does not carry the number on, or a
	// word that is not a unit, a time of day or the thing being counted. It
	// is a list of what is allowed, so "40 metres", "7 o'clock", "17:30"
	// and "a child psychologist" are left out without being listed.
	reAfterAge = regexp.MustCompile(`(?i)^(?:\s*$|\s*[?!;)—–]|\s*[.,:](?:\D|$)|\s+-\s|\s+(?:and|or|but|in|on|at|during|with|without|for|from|before|after|when|while|did|does|do|was|were|had|has|what|where|who|why|how|she|he|they|her|his|their|the|there|then|again|already|still|too|growing|living|working)\b)`)
	// reAfterStage also allows "of" ("as a child of the war"), which after a
	// number would count something.
	reAfterStage = regexp.MustCompile(`(?i)^\s+of\b`)
)

var ageDecades = map[string]int{
	"twenties": 20, "thirties": 30, "forties": 40, "fifties": 50,
	"sixties": 60, "seventies": 70, "eighties": 80, "nineties": 90,
}

// namedAges returns every age text names:
//
//   - "in her/his/their twenties" (also "20s", "early", "mid", "late"): the
//     whole decade of life; "in her teens" is 13 to 19.
//   - "as a child", "as a kid": 0 to 12. "as a teenager", "as a teen": 13
//     to 19.
//   - "at age N", "at the age of N", "when she/he/they was N" (or "turned
//     N"), "at N": N. "at N" needs N of 13 or more unless "years old"
//     follows.
//
// Every age is read as the donor's, whoever "she" or "he" means. Numbers
// spelled out ("at seventeen") are not read.
func namedAges(text string) []ageSpan {
	var out []ageSpan
	add := func(first, last int, loc []int) {
		out = append(out, ageSpan{first: first, last: last, words: strings.ToLower(text[loc[0]:loc[1]])})
	}
	for _, m := range reAgeDecade.FindAllStringSubmatchIndex(text, -1) {
		word := strings.ToLower(text[m[2]:m[3]])
		if word == "teens" {
			add(13, 19, m)
			continue
		}
		first, ok := ageDecades[word]
		if !ok {
			first, _ = strconv.Atoi(word[:2])
		}
		add(first, first+9, m)
	}
	for _, m := range reAgeStage.FindAllStringSubmatchIndex(text, -1) {
		rest := text[m[1]:]
		if !reAfterAge.MatchString(rest) && !reAfterStage.MatchString(rest) {
			continue
		}
		if strings.HasPrefix(strings.ToLower(text[m[2]:m[3]]), "teen") {
			add(13, 19, m)
		} else {
			add(0, 12, m)
		}
	}
	// number adds the matches of re whose number accept takes as an age.
	number := func(re *regexp.Regexp, accept func(n int, rest string) bool) {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			n, _ := strconv.Atoi(text[m[2]:m[3]])
			if n >= 1 && n <= maxAge && accept(n, text[m[1]:]) {
				add(n, n, m)
			}
		}
	}
	number(reAgeOf, func(int, string) bool { return true })
	number(reAgeWhen, func(_ int, rest string) bool {
		return reYearsOld.MatchString(rest) || reAfterAge.MatchString(rest)
	})
	number(reAgeAt, func(n int, rest string) bool {
		return reYearsOld.MatchString(rest) || n >= minBareAge && reAfterAge.MatchString(rest)
	})
	return out
}

// YearPeriod is store.YearPeriod.
func YearPeriod(first, last int) store.Period { return store.YearPeriod(first, last) }

// AboutWhen reads the time a conversation's newest utterance asks about.
// birthYear is the donor's, which turns ages into years; 0 is unknown, and
// then an age names no time.
func AboutWhen(tail []Utterance, birthYear int) When {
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
	if p, words := namedTime(newest, birthYear); !p.IsZero() {
		w.During = p
		because = append(because, words...)
	} else if m := rePointBack.FindString(newest); m != "" {
		for i := len(tail) - 2; i >= 0; i-- {
			if p, words := namedTime(tail[i].Text, birthYear); !p.IsZero() {
				w.During = p
				because = append(because, strings.ToLower(m)+" = "+strings.Join(words, ", "))
				break
			}
		}
	}
	w.Because = strings.Join(because, "; ")
	return w
}
