// Package benchimport loads public conversational-memory benchmarks into a
// Kodama database, so recall-bench can measure the memorome search on data
// other memory systems report on (aenima-labs/hq#59, the search ablation in
// aenima-labs/science experiments/search-ablation).
//
// Each conversation (LoCoMo) or each question's haystack (LongMemEval) is
// one eval presence; each session is one compiled page,
// compiled/sessions/<id>.md, whose valid_to is the session's date: a session
// can tell of anything up to the day it took place, so a question about
// March still reaches a session held in April. A question's
// needed pages are the sessions that hold its evidence, the benchmarks' own
// session-level labels. Questions with no evidence (LongMemEval's abstention
// questions) go to a separate file, since recall-bench needs a needed page.
//
// The data is not redistributed: LoCoMo is CC BY-NC 4.0, and both are read
// from files the caller downloaded.
package benchimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Dataset names a benchmark.
type Dataset string

// The benchmarks this package reads.
const (
	LoCoMo      Dataset = "locomo"
	LongMemEval Dataset = "longmemeval"
)

// Split is dev (rules are chosen on it) or test (results are reported on it).
type Split string

// Splits.
const (
	Dev  Split = "dev"
	Test Split = "test"
)

// LoCoMoDevConversations is how many conversations, in file order, form the
// LoCoMo dev split (the design: conversations 1 to 3).
const LoCoMoDevConversations = 3

// LongMemEvalDevQuestions is how many questions form the LongMemEval dev
// split: the first by the SHA-256 of their question_id, so the split does
// not depend on file order.
const LongMemEvalDevQuestions = 100

// Session is one page to store.
type Session struct {
	ID    string // stable within its presence; the page is compiled/sessions/<ID>.md
	Title string
	Date  string // YYYY-MM-DD, empty when the benchmark gives none
	Body  string
}

// Path is the session's page path.
func (s Session) Path() string { return "compiled/sessions/" + s.ID + ".md" }

// Question is one labelled query.
type Question struct {
	ID       string   `json:"id"`
	Text     string   `json:"question"`
	Answer   string   `json:"answer"`
	Category string   `json:"category"`
	Needed   []string `json:"needed"` // page paths
}

// Presence is one conversation or haystack with its questions.
type Presence struct {
	Slug      string
	Name      string
	Split     Split
	Sessions  []Session
	Questions []Question
}

// --- LoCoMo ---

type locomoSample struct {
	SampleID     string                     `json:"sample_id"`
	Conversation map[string]json.RawMessage `json:"conversation"`
	QA           []struct {
		Question          string          `json:"question"`
		Answer            json.RawMessage `json:"answer"`
		AdversarialAnswer json.RawMessage `json:"adversarial_answer"`
		Evidence          []string        `json:"evidence"`
		Category          int             `json:"category"`
	} `json:"qa"`
}

type locomoTurn struct {
	Speaker string `json:"speaker"`
	DiaID   string `json:"dia_id"`
	Text    string `json:"text"`
}

var (
	sessionKey = regexp.MustCompile(`^session_(\d+)$`)
	diaID      = regexp.MustCompile(`^D(\d+):\d+$`)
)

// ReadLoCoMo reads locomo10.json. Conversations keep file order; the first
// LoCoMoDevConversations are the dev split.
func ReadLoCoMo(r io.Reader) ([]Presence, error) {
	var samples []locomoSample
	if err := json.NewDecoder(r).Decode(&samples); err != nil {
		return nil, fmt.Errorf("locomo: %w", err)
	}
	out := make([]Presence, 0, len(samples))
	for i, s := range samples {
		p := Presence{Slug: "locomo-" + slugPart(s.SampleID), Name: "LoCoMo " + s.SampleID, Split: Test}
		if i < LoCoMoDevConversations {
			p.Split = Dev
		}
		var numbers []int
		for k := range s.Conversation {
			if m := sessionKey.FindStringSubmatch(k); m != nil {
				n, _ := strconv.Atoi(m[1])
				numbers = append(numbers, n)
			}
		}
		sort.Ints(numbers)
		have := map[int]bool{}
		for _, n := range numbers {
			var turns []locomoTurn
			if err := json.Unmarshal(s.Conversation[fmt.Sprintf("session_%d", n)], &turns); err != nil {
				return nil, fmt.Errorf("locomo %s session %d: %w", s.SampleID, n, err)
			}
			if len(turns) == 0 {
				continue
			}
			var when string
			_ = json.Unmarshal(s.Conversation[fmt.Sprintf("session_%d_date_time", n)], &when)
			var b strings.Builder
			for _, t := range turns {
				fmt.Fprintf(&b, "%s: %s\n", t.Speaker, strings.TrimSpace(t.Text))
			}
			title := fmt.Sprintf("Session %d", n)
			if when != "" {
				title += ", " + when
			}
			p.Sessions = append(p.Sessions, Session{
				ID: fmt.Sprintf("session-%02d", n), Title: title, Date: locomoDate(when), Body: b.String(),
			})
			have[n] = true
		}
		for j, qa := range s.QA {
			q := Question{
				ID:       fmt.Sprintf("%s-q%04d", p.Slug, j+1),
				Text:     strings.TrimSpace(qa.Question),
				Answer:   rawText(qa.Answer, qa.AdversarialAnswer),
				Category: strconv.Itoa(qa.Category),
			}
			seen := map[string]bool{}
			for _, ev := range qa.Evidence {
				// Some evidence entries list several ids ("D8:6; D9:17").
				for _, id := range strings.FieldsFunc(ev, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
					m := diaID.FindStringSubmatch(id)
					if m == nil {
						continue
					}
					n, _ := strconv.Atoi(m[1])
					path := Session{ID: fmt.Sprintf("session-%02d", n)}.Path()
					if have[n] && !seen[path] {
						seen[path] = true
						q.Needed = append(q.Needed, path)
					}
				}
			}
			p.Questions = append(p.Questions, q)
		}
		out = append(out, p)
	}
	return out, nil
}

// locomoDate reads "1:56 pm on 8 May, 2023" as 2023-05-08.
func locomoDate(s string) string {
	if i := strings.Index(s, " on "); i >= 0 {
		s = s[i+4:]
	}
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2 January, 2006", "2 January 2006", "January 2, 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// --- LongMemEval ---

type lmeInstance struct {
	QuestionID       string          `json:"question_id"`
	QuestionType     string          `json:"question_type"`
	Question         string          `json:"question"`
	Answer           json.RawMessage `json:"answer"`
	QuestionDate     string          `json:"question_date"`
	HaystackDates    []string        `json:"haystack_dates"`
	HaystackSessions [][]struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"haystack_sessions"`
	HaystackSessionIDs []string `json:"haystack_session_ids"`
	AnswerSessionIDs   []string `json:"answer_session_ids"`
}

// ReadLongMemEval reads longmemeval_s.json (or _m): one presence per
// question. The LongMemEvalDevQuestions questions whose id hashes lowest are
// the dev split.
func ReadLongMemEval(r io.Reader) ([]Presence, error) {
	var items []lmeInstance
	if err := json.NewDecoder(r).Decode(&items); err != nil {
		return nil, fmt.Errorf("longmemeval: %w", err)
	}
	order := make([]string, len(items))
	for i, it := range items {
		order[i] = idHash(it.QuestionID)
	}
	sorted := append([]string(nil), order...)
	sort.Strings(sorted)
	devCut := ""
	if len(sorted) > 0 {
		devCut = sorted[min(LongMemEvalDevQuestions, len(sorted))-1]
	}
	out := make([]Presence, 0, len(items))
	for i, it := range items {
		if len(it.HaystackSessionIDs) != len(it.HaystackSessions) {
			return nil, fmt.Errorf("longmemeval %s: %d session ids for %d sessions", it.QuestionID, len(it.HaystackSessionIDs), len(it.HaystackSessions))
		}
		p := Presence{Slug: "lme-" + slugPart(it.QuestionID), Name: "LongMemEval " + it.QuestionID, Split: Test}
		if order[i] <= devCut {
			p.Split = Dev
		}
		ids := map[string]string{} // session id -> page path
		for j, turns := range it.HaystackSessions {
			sid := it.HaystackSessionIDs[j]
			var date string
			if j < len(it.HaystackDates) {
				date = it.HaystackDates[j]
			}
			var b strings.Builder
			for _, t := range turns {
				role := "User"
				if t.Role == "assistant" {
					role = "Assistant"
				}
				fmt.Fprintf(&b, "%s: %s\n", role, strings.TrimSpace(t.Content))
			}
			s := Session{ID: slugPart(sid), Title: "Session " + date, Date: lmeDate(date), Body: b.String()}
			if _, dup := ids[sid]; dup {
				continue
			}
			ids[sid] = s.Path()
			p.Sessions = append(p.Sessions, s)
		}
		q := Question{ID: p.Slug, Text: strings.TrimSpace(it.Question), Answer: rawText(it.Answer, nil), Category: it.QuestionType}
		if !strings.HasSuffix(it.QuestionID, "_abs") {
			for _, sid := range it.AnswerSessionIDs {
				if path, ok := ids[sid]; ok {
					q.Needed = append(q.Needed, path)
				}
			}
		}
		p.Questions = []Question{q}
		out = append(out, p)
	}
	return out, nil
}

// lmeDate reads "2023/05/20 (Sat) 02:21" as 2023-05-20.
func lmeDate(s string) string {
	if len(s) >= 10 {
		if t, err := time.Parse("2006/01/02", s[:10]); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// --- helpers ---

func idHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

var unsafeSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugPart makes an id safe for a slug or a file name.
func slugPart(s string) string {
	return strings.Trim(unsafeSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// rawText reads an answer that may be a string or a number.
func rawText(raws ...json.RawMessage) string {
	for _, raw := range raws {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		return strings.TrimSpace(string(raw))
	}
	return ""
}

// Metadata is the page's front matter as stored.
func (s Session) Metadata() string {
	m := map[string]any{"title": s.Title, "tags": []string{"session"}}
	if s.Date != "" {
		// valid_to only: what is told can have happened any time before.
		m["valid_to"] = s.Date
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

// Store is where Import writes.
type Store interface {
	CreatePresence(ctx context.Context, name, slug string) (string, error)
	Upsert(ctx context.Context, presenceID, path, content, metadata string, mtime time.Time) (string, error)
}
