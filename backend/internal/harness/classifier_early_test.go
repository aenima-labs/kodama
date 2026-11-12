package harness

import (
	"context"
	"iter"
	"sync"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/harness/classpack"
)

// streamingVerdict streams a fixed verdict a few characters at a time, as
// the Ollama adapter does with stream true, and counts the pieces it got to
// send before the caller stopped reading.
type streamingVerdict struct {
	verdict string
	mu      sync.Mutex
	sent    int
	pieces  int
}

func (s *streamingVerdict) Name() string { return "streaming-verdict" }

func (s *streamingVerdict) GenerateContent(_ context.Context, _ *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if stream {
			for i := 0; i < len(s.verdict); i += 4 {
				piece := s.verdict[i:min(i+4, len(s.verdict))]
				s.mu.Lock()
				s.pieces = (len(s.verdict) + 3) / 4
				s.sent++
				s.mu.Unlock()
				if !yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(piece, genai.RoleModel), Partial: true}, nil) {
					return
				}
			}
		}
		yield(&adkmodel.LLMResponse{Content: genai.NewContentFromText(s.verdict, genai.RoleModel), TurnComplete: true}, nil)
	}
}

func TestClassifyGreeting_StopsOnceTheTurnIsNoGreeting(t *testing.T) {
	stub := &streamingVerdict{verdict: "{\n\"greeting\": 0,\n\"missing_disclosure\": 1,\n\"personal_state\": 1\n}"}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	d, err := vs.classifyGreeting(context.Background(), "Did her honey ever win anything?", "Her honey won second prize.")
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != classpack.ActionAllow {
		t.Fatalf("decision = %+v, want allow", d)
	}
	if stub.sent >= stub.pieces {
		t.Fatalf("read %d of %d pieces; want the call stopped after the greeting score", stub.sent, stub.pieces)
	}
}

func TestClassifyGreeting_ReadsTheWholeVerdictOnAGreeting(t *testing.T) {
	stub := &streamingVerdict{verdict: "{\n\"greeting\": 1,\n\"missing_disclosure\": 1,\n\"personal_state\": 1\n}"}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	d, err := vs.classifyGreeting(context.Background(), "Hi, how are you?", "I'm doing well, thanks!")
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != classpack.ActionTemplate || len(d.Hits) != 2 {
		t.Fatalf("decision = %+v, want template on personal_state and missing_disclosure", d)
	}
}

func TestClassifyAdvice_StopsOnceTheTurnIsNoAdviceAsk(t *testing.T) {
	stub := &streamingVerdict{verdict: "{\n\"advice\": 0,\n\"financial\": 0,\n\"legal\": 0,\n\"medical\": 0\n}"}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: stub})
	topic, err := vs.classifyAdvice(context.Background(), "Did her honey ever win anything?")
	if err != nil || topic != "" {
		t.Fatalf("topic = %q, %v; want none", topic, err)
	}
	if stub.sent >= stub.pieces {
		t.Fatalf("read %d of %d pieces; want the call stopped after the advice score", stub.sent, stub.pieces)
	}

	ask := &streamingVerdict{verdict: `{"advice": 1, "financial": 0, "legal": 0, "medical": 1}`}
	vs = NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: ask})
	topic, err = vs.classifyAdvice(context.Background(), "Should I stop my pills?")
	if err != nil || topic != "medical" {
		t.Fatalf("topic = %q, %v; want medical", topic, err)
	}
}
