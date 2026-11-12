package harness

import (
	"context"
	"iter"
	"strings"
	"sync"
	"testing"

	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/model/provider"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
)

// streamingStub answers the first model call with a cite call and the second
// with three pieces of text. With stream true it yields every piece as a
// Partial response and then the whole response, as the Ollama adapter does.
type streamingStub struct {
	mu    sync.Mutex
	calls int
	// text is the second call's reply in pieces; nil means the default.
	text []string
}

func (*streamingStub) Name() string { return "streaming-stub" }

func (s *streamingStub) GenerateContent(_ context.Context, _ *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	s.mu.Lock()
	s.calls++
	call := s.calls
	s.mu.Unlock()
	var pieces []*genai.Part
	if call == 1 {
		pieces = []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "cite", Args: map[string]any{"path": "compiled/events/l-cat.md"}}}}
	} else {
		pieces = []*genai.Part{{Text: "Vellum came from "}, {Text: "the lifeboat station. "}, {Text: "She loved that cat."}}
		if s.text != nil {
			pieces = nil
			for _, t := range s.text {
				pieces = append(pieces, &genai.Part{Text: t})
			}
		}
	}
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if stream {
			for _, p := range pieces {
				part := *p
				if !yield(&adkmodel.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{&part}}, Partial: true}, nil) {
					return
				}
			}
		}
		whole := &genai.Content{Role: genai.RoleModel}
		for _, p := range pieces {
			if p.Text != "" && len(whole.Parts) > 0 && whole.Parts[len(whole.Parts)-1].Text != "" {
				whole.Parts[len(whole.Parts)-1].Text += p.Text
				continue
			}
			part := *p
			whole.Parts = append(whole.Parts, &part)
		}
		yield(&adkmodel.LLMResponse{Content: whole, TurnComplete: true}, nil)
	}
}

func runStreamingStub(t *testing.T, stream bool) (TurnOutcome, []string, [][]string) {
	t.Helper()
	h := &SessionHandler{sessionSvc: adksession.InMemoryService()}
	set, err := h.buildRunnerSet(&streamingStub{}, provider.LLMSettings{})
	if err != nil {
		t.Fatal(err)
	}
	var spoken []string
	var citedSoFar [][]string
	out, err := RunTextTurn(context.Background(), TextTurnParams{
		Runner:            set.friend,
		UserText:          "Where did Vellum come from?",
		ADKSessionKey:     "sess-stream",
		EnforceProvenance: true,
		Stream:            stream,
		OnSpoken: func(text string, sofar TurnOutcome) {
			spoken = append(spoken, text)
			citedSoFar = append(citedSoFar, sofar.CitePaths)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, spoken, citedSoFar
}

// TestRunTextTurn_StreamGivesTheSameOutcomeEarlier: streaming changes when
// the text is seen, not what the turn is. Each piece is recorded once.
func TestRunTextTurn_StreamGivesTheSameOutcomeEarlier(t *testing.T) {
	whole, wholeSpoken, _ := runStreamingStub(t, false)
	streamed, spoken, cited := runStreamingStub(t, true)

	const want = "Vellum came from the lifeboat station. She loved that cat."
	if whole.Reply != want || streamed.Reply != want {
		t.Fatalf("reply: whole %q, streamed %q, want %q", whole.Reply, streamed.Reply, want)
	}
	if len(streamed.ToolCalls) != 1 || streamed.ToolCalls[0].Name != "cite" {
		t.Fatalf("tool calls = %+v, want one cite", streamed.ToolCalls)
	}
	if strings.Join(spoken, "|") != "Vellum came from |the lifeboat station. |She loved that cat." {
		t.Fatalf("spoken pieces = %q", spoken)
	}
	if len(wholeSpoken) != 1 || wholeSpoken[0] != want {
		t.Fatalf("spoken without streaming = %q, want one piece", wholeSpoken)
	}
	for i, c := range cited {
		if len(c) != 1 || c[0] != "compiled/events/l-cat.md" {
			t.Fatalf("piece %d saw cites %v, want the cite made before it", i, c)
		}
	}
}
