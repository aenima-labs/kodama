package deeprecall

import (
	"context"
	"errors"
	"iter"
	"reflect"
	"strings"
	"testing"
	"time"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// fakeLLM answers with text, or fails with err, or, when block is set,
// waits for the call's context to end.
type fakeLLM struct {
	text  string
	err   error
	block bool
	got   *adkmodel.LLMRequest
}

func (f *fakeLLM) Name() string { return "fake-reader" }

func (f *fakeLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	f.got = req
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		if f.block {
			<-ctx.Done()
			yield(nil, ctx.Err())
			return
		}
		if f.err != nil {
			yield(nil, f.err)
			return
		}
		content := &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{Text: `{"keep": [9]}`, Thought: true},
			{Text: f.text},
		}}
		yield(&adkmodel.LLMResponse{Content: content}, nil)
	}
}

func readRequest() ReadRequest {
	return ReadRequest{
		Tail: []Utterance{
			{Role: RoleListener, Text: "Tell me about the mill."},
			{Role: RoleAgent, Text: "It was her father's."},
			{Role: RoleListener, Text: "Why did she   not sell it?"},
		},
		Candidates: []Candidate{
			{Path: "compiled/places/mill.md", Title: "The mill", Excerpt: "The mill on the river."},
			{Path: "compiled/events/offer.md", Title: "The offer", Excerpt: "In 1988 a buyer offered."},
			{Path: "compiled/people/father.md", Title: "Father", Excerpt: "He built the mill."},
		},
		K: 2,
	}
}

func TestModelReaderKeepsTheModelsChoiceInItsOrder(t *testing.T) {
	t.Parallel()
	llm := &fakeLLM{text: " {\"keep\": [1, 0]}\n"}
	got, err := ModelReader{LLM: llm, Prompt: "  choose pages  ", MaxTokens: 64}.Keep(context.Background(), readRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []int{1, 0}) {
		t.Fatalf("keep = %v, want [1 0] (thought parts are not the answer)", got)
	}
	cfg := llm.got.Config
	if sys := cfg.SystemInstruction.Parts[0].Text; sys != "choose pages" {
		t.Fatalf("system = %q", sys)
	}
	if cfg.ResponseMIMEType != "application/json" || cfg.ResponseSchema == nil || cfg.MaxOutputTokens != 64 {
		t.Fatalf("config = %+v", cfg)
	}
	msg := llm.got.Contents[0].Parts[0].Text
	for _, want := range []string{
		"Listener: Tell me about the mill.",
		"Kodama: It was her father's.",
		"Listener: Why did she not sell it?",
		"[0] compiled/places/mill.md — The mill",
		"[2] compiled/people/father.md — Father",
		"In 1988 a buyer offered.",
		"K = 2.",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message lacks %q:\n%s", want, msg)
		}
	}
}

func TestModelReaderKeepsNoneWhenNoneIsNeeded(t *testing.T) {
	t.Parallel()
	got, err := ModelReader{LLM: &fakeLLM{text: `{"keep": []}`}, Prompt: "p"}.Keep(context.Background(), readRequest())
	if err != nil || len(got) != 0 {
		t.Fatalf("keep = %v, %v", got, err)
	}
}

func TestModelReaderRejectsABadAnswer(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]string{
		"prose":           "I would keep the mill page.",
		"code fence":      "```json\n{\"keep\": [0]}\n```",
		"truncated":       `{"keep": [0,`,
		"no keep":         `{"pages": [0]}`,
		"extra key":       `{"keep": [0], "why": "mill"}`,
		"null keep":       `{"keep": null}`,
		"bare list":       `[0, 1]`,
		"strings":         `{"keep": ["0"]}`,
		"fractions":       `{"keep": [0.5]}`,
		"two objects":     `{"keep": [0]} {"keep": [1]}`,
		"index too high":  `{"keep": [3]}`,
		"negative index":  `{"keep": [-1]}`,
		"repeated index":  `{"keep": [1, 1]}`,
		"more than K":     `{"keep": [0, 1, 2]}`,
		"empty":           ``,
		"text after JSON": `{"keep": [0]} done`,
	} {
		_, err := ModelReader{LLM: &fakeLLM{text: answer}, Prompt: "p"}.Keep(context.Background(), readRequest())
		if !errors.Is(err, ErrReaderAnswer) {
			t.Errorf("%s: err = %v, want ErrReaderAnswer", name, err)
		}
	}
}

func TestModelReaderHonoursTheDeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ModelReader{LLM: &fakeLLM{block: true}, Prompt: "p"}.Keep(ctx, readRequest())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("the reader outlived its deadline")
	}
}

func TestModelReaderModelError(t *testing.T) {
	t.Parallel()
	boom := errors.New("model unavailable")
	_, err := ModelReader{LLM: &fakeLLM{err: boom}, Prompt: "p"}.Keep(context.Background(), readRequest())
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestModelReaderNeedsAModelAndAPrompt(t *testing.T) {
	t.Parallel()
	if _, err := (ModelReader{Prompt: "p"}).Keep(context.Background(), readRequest()); err == nil {
		t.Fatal("no model accepted")
	}
	if _, err := (ModelReader{LLM: &fakeLLM{text: `{"keep":[0]}`}, Prompt: " "}).Keep(context.Background(), readRequest()); err == nil {
		t.Fatal("empty prompt accepted")
	}
	llm := &fakeLLM{text: "unused"}
	got, err := ModelReader{LLM: llm, Prompt: "p"}.Keep(context.Background(), ReadRequest{K: 4})
	if err != nil || got != nil || llm.got != nil {
		t.Fatalf("no candidates: keep = %v, err = %v, called = %v", got, err, llm.got != nil)
	}
}

func TestReadMessageKeepsTheNewestTail(t *testing.T) {
	t.Parallel()
	var tail []Utterance
	for i := 0; i < ReadTail+3; i++ {
		tail = append(tail, Utterance{Role: RoleListener, Text: "line " + string(rune('a'+i))})
	}
	msg := ReadMessage(tail, []Candidate{{Path: "compiled/a.md", Excerpt: strings.Repeat("x", ReadExcerptRunes+50)}}, 4)
	if strings.Contains(msg, "line a\n") || !strings.Contains(msg, "line "+string(rune('a'+ReadTail+2))) {
		t.Fatalf("tail not cut to the newest %d:\n%s", ReadTail, msg)
	}
	if strings.Contains(msg, strings.Repeat("x", ReadExcerptRunes+1)) {
		t.Fatal("excerpt not bounded")
	}
}

func (*fakeLLM) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
