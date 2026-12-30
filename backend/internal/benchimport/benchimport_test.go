package benchimport

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/memorome/store"
)

const locomoFixture = `[{"sample_id":"conv-1","conversation":{
 "speaker_a":"Ann","speaker_b":"Bo",
 "session_1_date_time":"1:56 pm on 8 May, 2023",
 "session_1":[{"speaker":"Ann","dia_id":"D1:1","text":"I went to the pottery class."},{"speaker":"Bo","dia_id":"D1:2","text":"Nice!"}],
 "session_2_date_time":"10:00 am on 20 June, 2023",
 "session_2":[{"speaker":"Bo","dia_id":"D2:1","text":"My dog is called Rex."}],
 "session_3":[]},
 "qa":[
  {"question":"What class did Ann take?","answer":"pottery","evidence":["D1:1"],"category":1},
  {"question":"Pets and classes?","answer":2023,"evidence":["D1:1; D2:1","D2:1"],"category":3},
  {"question":"What did Bo eat?","adversarial_answer":"pasta","evidence":[],"category":5}]}]`

const lmeFixture = `[{"question_id":"q1","question_type":"single-session-user","question":"Where did I park?","answer":"Level 3",
 "question_date":"2023/06/01 (Thu) 10:00","haystack_dates":["2023/05/20 (Sat) 02:21","2023/05/21 (Sun) 09:00"],
 "haystack_session_ids":["s_a","s_b"],
 "haystack_sessions":[[{"role":"user","content":"I parked on level 3."},{"role":"assistant","content":"Noted."}],[{"role":"user","content":"Weather?"}]],
 "answer_session_ids":["s_a"]},
 {"question_id":"q2_abs","question_type":"single-session-user","question":"What is my cat's name?","answer":"unknown",
 "haystack_dates":["2023/05/20 (Sat) 02:21"],"haystack_session_ids":["s_a"],
 "haystack_sessions":[[{"role":"user","content":"I parked on level 3."},{"role":"assistant","content":"Noted."}]],"answer_session_ids":["s_a"]}]`

func TestReadLoCoMo(t *testing.T) {
	ps, err := ReadLoCoMo(strings.NewReader(locomoFixture))
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	if p.Slug != "locomo-conv-1" || p.Split != Dev || len(p.Sessions) != 2 {
		t.Fatalf("presence = %+v", p)
	}
	s := p.Sessions[0]
	if s.Path() != "compiled/sessions/session-01.md" || s.Date != "2023-05-08" || !strings.Contains(s.Body, "Ann: I went to the pottery class.") {
		t.Fatalf("session = %+v", s)
	}
	if got := p.Questions[1]; got.Answer != "2023" || len(got.Needed) != 2 {
		t.Fatalf("multi-evidence question = %+v", got)
	}
	if got := p.Questions[2]; got.Answer != "pasta" || len(got.Needed) != 0 {
		t.Fatalf("adversarial question = %+v", got)
	}
}

func TestReadLongMemEval(t *testing.T) {
	ps, err := ReadLongMemEval(strings.NewReader(lmeFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Slug != "lme-q1" || ps[0].Split != Dev {
		t.Fatalf("presences = %+v", ps)
	}
	q := ps[0].Questions[0]
	if len(q.Needed) != 1 || q.Needed[0] != "compiled/sessions/s-a.md" || ps[0].Sessions[0].Date != "2023-05-20" {
		t.Fatalf("question = %+v, sessions = %+v", q, ps[0].Sessions)
	}
	if len(ps[1].Questions[0].Needed) != 0 {
		t.Fatal("an abstention question has a needed page")
	}
}

type fakeEmbedder struct{ calls int }

func (f *fakeEmbedder) EmbedDocument(_ context.Context, text string) ([]float32, error) {
	f.calls++
	v := make([]float32, 8)
	for i, r := range text {
		v[i%8] += float32(r % 7)
	}
	return v, nil
}
func (f *fakeEmbedder) Model() string { return "fake" }

type testRepos struct {
	*store.MemoromePageRepo
	presences *data.PresenceRepo
}

func (r testRepos) CreatePresence(ctx context.Context, name, slug string) (string, error) {
	return r.presences.CreateEval(ctx, name, slug)
}

func TestImport(t *testing.T) {
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ps, err := ReadLongMemEval(strings.NewReader(lmeFixture))
	if err != nil {
		t.Fatal(err)
	}
	inner := &fakeEmbedder{}
	emb := &CachedEmbedder{Inner: inner}
	st := testRepos{data.NewMemoromePageRepo(db), data.NewPresenceRepo(db)}
	out := filepath.Join(dir, "q")
	man, err := Import(context.Background(), st, LongMemEval, "fixture", ps, Options{OutDir: out, Embedder: emb})
	if err != nil {
		t.Fatal(err)
	}
	if len(man.Presences) != 2 || man.Presences[0].Questions != 1 || man.Presences[1].Abstain != 1 {
		t.Fatalf("manifest = %+v", man)
	}
	// The second haystack repeats the first's session text: embedded once.
	if emb.Hits == 0 {
		t.Fatalf("no chunk reused (%d calls)", inner.calls)
	}
	ctx := context.Background()
	id, err := data.NewPresenceRepo(db).ResolveSlug(ctx, "lme-q1")
	if err != nil {
		t.Fatal(err)
	}
	stats, err := st.EmbeddingStats(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Pages != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	f, err := os.Open(filepath.Join(out, "lme-q1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Scan()
	var line queryLine
	if err := json.Unmarshal(sc.Bytes(), &line); err != nil || line.Needed[0] != "compiled/sessions/s-a.md" || line.Tail[0].Text != "Where did I park?" {
		t.Fatalf("query line = %+v, %v", line, err)
	}
	if _, err := Import(ctx, st, LongMemEval, "fixture", ps[:1], Options{OutDir: out}); err == nil {
		t.Fatal("a second import of the same presence was accepted")
	}
}

func TestSessionMetadataDatesOnlyTheEnd(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal([]byte(Session{ID: "session-01", Title: "Session 1", Date: "2023-04-18"}.Metadata()), &m); err != nil {
		t.Fatal(err)
	}
	if m["valid_to"] != "2023-04-18" || m["valid_from"] != nil {
		t.Fatalf("metadata = %v; want valid_to only, so earlier periods still reach the session", m)
	}
}
