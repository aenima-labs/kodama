package harness

import (
	"context"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/harness/provenance"
	"github.com/aenimalabs/kodama/internal/model/provider"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// recordingTTS records the text of every clip it synthesizes.
type recordingTTS struct {
	mu    sync.Mutex
	texts []string
}

func (r *recordingTTS) Synthesize(_ context.Context, text string) ([]byte, error) {
	r.mu.Lock()
	r.texts = append(r.texts, text)
	r.mu.Unlock()
	return []byte("wav"), nil
}

func (r *recordingTTS) Transcribe(context.Context, []byte, string) (string, error) { return "", nil }

func (r *recordingTTS) clips() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.texts...)
}

func clauseSession(t *testing.T, clauses bool, classifier adkmodel.LLM, text []string) (*VoiceSession, *recordingTTS) {
	t.Helper()
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	set, err := h.buildRunnerSet(&streamingStub{text: text}, provider.LLMSettings{})
	if err != nil {
		t.Fatal(err)
	}
	tts := &recordingTTS{}
	speech := provider.SpeechSettings{}
	if clauses {
		speech.Clauses = provider.SpeechOn
	}
	vs := NewVoiceSession("sess-clauses", "p1", "l1", "listener", VoiceSessionDeps{
		FriendRunner: set.friend,
		Classifier:   classifier,
		TTS:          tts,
		Speech:       speech,
	})
	return vs, tts
}

var clauseReply = []string{
	"Vellum came from the lifeboat station at Dunmere harbour. ",
	"She loved that cat ",
	"more than anything else in the house.",
}

// With speech.clauses on, the first sentence is spoken as its own clip and
// the checked rest follows; the turn's reply is the same as without it.
func TestRespondToTurn_ClausesSpeakFirstSentenceThenRest(t *testing.T) {
	vs, tts := clauseSession(t, true, &adviceStub{}, clauseReply)
	if err := vs.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "Where did Vellum come from?", "user", true); err != nil {
		t.Fatal(err)
	}
	got := tts.clips()
	want := []string{
		"Vellum came from the lifeboat station at Dunmere harbour.",
		"She loved that cat more than anything else in the house.",
	}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("clips = %q, want %q", got, want)
	}

	plain, plainTTS := clauseSession(t, false, &adviceStub{}, clauseReply)
	if err := plain.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "Where did Vellum come from?", "user", true); err != nil {
		t.Fatal(err)
	}
	if c := plainTTS.clips(); len(c) != 1 || c[0] != strings.Join(want, " ") {
		t.Fatalf("without clauses: clips = %q, want the whole reply once", c)
	}
}

// When the first clause fails its check, nothing is spoken early and the
// whole checked reply is spoken once, as without the setting.
func TestRespondToTurn_ClauseHeldByAdviceTopic(t *testing.T) {
	stub := &adviceStub{scores: map[string]string{
		"Where did Vellum come from?": `{"advice":1,"medical":1,"legal":0,"financial":0}`,
	}}
	vs, tts := clauseSession(t, true, stub, clauseReply)
	if err := vs.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "Where did Vellum come from?", "user", true); err != nil {
		t.Fatal(err)
	}
	if c := tts.clips(); len(c) != 1 {
		t.Fatalf("clips = %q, want one clip after the whole-reply checks", c)
	}
}

// templatingStub answers the uncited-claim classifier with a systems
// explainer score, which templates the reply; other classifiers are clear.
type templatingStub struct{ adviceStub }

func (s *templatingStub) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	system, _ := requestText(req)
	if strings.Contains(system, "financial is 1") || strings.Contains(system, "personal_state") {
		return s.adviceStub.GenerateContent(ctx, req, stream)
	}
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(
			`{"claim":1,"donor_attribution":0,"systems_explainer":1,"missing_limit":0}`, genai.RoleModel)}, nil)
	}
}

// A first clause that the uncited-claim check would template is not spoken
// early; the whole reply is templated and spoken once, as without clauses.
func TestRespondToTurn_ClauseHeldByUncitedClaim(t *testing.T) {
	vs, tts := clauseSession(t, true, nil, clauseReply)
	vs.deps.Classifier = &templatingStub{}
	if err := vs.respondToTurn(context.Background(), &provenance.State{}, time.Now(), "Where did Vellum come from?", "user", true); err != nil {
		t.Fatal(err)
	}
	if c := tts.clips(); len(c) != 1 || c[0] != uncitedLimitSentence {
		t.Fatalf("clips = %q, want only the limit sentence", c)
	}
}
