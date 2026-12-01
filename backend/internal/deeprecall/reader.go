package deeprecall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// ReadTail is how many of the newest utterances the model reader sees.
const ReadTail = 8

// ReadExcerptRunes bounds each candidate's excerpt in the reader's message.
const ReadExcerptRunes = 600

// ErrReaderAnswer is a reader answer that is not a valid selection: not
// strict JSON, an index that is not a candidate, a repeated index, or more
// than K. Level 2 then fails; it never falls back to level 1's order.
var ErrReaderAnswer = errors.New("recall reader answer")

// ModelReader is level 2's reader as one model call. It sends the tail of
// the conversation and the numbered candidates, and the model answers
// {"keep": [i, ...]}: the candidates the reply needs, most needed first, at
// most K. The call honours ctx, so a waiting recall is bounded by the
// reply's deadline. It records nothing itself: tracing and usage are the
// LLM's (the reply path wraps it with harness.InstrumentSideLLM).
type ModelReader struct {
	LLM adkmodel.LLM
	// Prompt is the system prompt: the presence's deployed recall_reader
	// (internal/prompts).
	Prompt string
	// MaxTokens bounds the answer. Zero leaves the provider's default.
	MaxTokens int
}

// keepSchema is the answer's shape, sent as the response schema so the
// providers that support one constrain the answer to it.
var keepSchema = &genai.Schema{
	Type: genai.TypeObject,
	Properties: map[string]*genai.Schema{
		"keep": {Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeInteger}},
	},
	Required: []string{"keep"},
}

// Keep implements Reader.
func (m ModelReader) Keep(ctx context.Context, req ReadRequest) ([]int, error) {
	if m.LLM == nil {
		return nil, errors.New("recall reader: no model")
	}
	prompt := strings.TrimSpace(m.Prompt)
	if prompt == "" {
		return nil, errors.New("recall reader: empty prompt")
	}
	if len(req.Candidates) == 0 {
		return nil, nil
	}
	k := req.K
	if k <= 0 {
		k = DefaultK
	}
	cfg := &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(prompt, genai.RoleUser),
		ResponseMIMEType:  "application/json",
		ResponseSchema:    keepSchema,
	}
	if m.MaxTokens > 0 {
		cfg.MaxOutputTokens = int32(m.MaxTokens)
	}
	llmReq := &adkmodel.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText(ReadMessage(req.Tail, req.Candidates, k), genai.RoleUser)},
		Config:   cfg,
	}
	var answer strings.Builder
	for resp, err := range m.LLM.GenerateContent(ctx, llmReq, false) {
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			return nil, fmt.Errorf("recall reader: %w", err)
		}
		if resp == nil || resp.Content == nil {
			continue
		}
		for _, part := range resp.Content.Parts {
			if part != nil && !part.Thought {
				answer.WriteString(part.Text)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ParseKeep(answer.String(), len(req.Candidates), k)
}

// ReadMessage is the reader's user message: the newest ReadTail
// utterances, the numbered candidates and K.
func ReadMessage(tail []Utterance, candidates []Candidate, k int) string {
	if len(tail) > ReadTail {
		tail = tail[len(tail)-ReadTail:]
	}
	var b strings.Builder
	b.WriteString("Conversation, oldest first:\n")
	for _, u := range tail {
		text := strings.TrimSpace(u.Text)
		if text == "" {
			continue
		}
		who := "Listener"
		if u.Role == RoleAgent {
			who = "Kodama"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, oneLine(text))
	}
	b.WriteString("\nCandidates:\n")
	for i, c := range candidates {
		fmt.Fprintf(&b, "[%d] %s", i, c.Path)
		if title := strings.TrimSpace(c.Title); title != "" {
			fmt.Fprintf(&b, " — %s", oneLine(title))
		}
		b.WriteString("\n")
		if ex := strings.TrimSpace(c.Excerpt); ex != "" {
			fmt.Fprintf(&b, "    %s\n", oneLine(truncateRunes(ex, ReadExcerptRunes)))
		}
	}
	fmt.Fprintf(&b, "\nK = %d. Answer with {\"keep\": [...]}: at most %d candidate numbers from 0 to %d, most needed first.\n",
		k, k, len(candidates)-1)
	return b.String()
}

// ParseKeep reads a reader answer: exactly one JSON object whose only key
// is "keep", a list of distinct candidate indexes below n, at most k of
// them. Anything else is an ErrReaderAnswer.
func ParseKeep(answer string, n, k int) ([]int, error) {
	raw := strings.TrimSpace(answer)
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	var parsed struct {
		Keep *[]int `json:"keep"`
	}
	if err := dec.Decode(&parsed); err != nil {
		return nil, fmt.Errorf("%w: not the JSON object asked for: %v (%q)", ErrReaderAnswer, err, clip(raw))
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: text after the JSON object (%q)", ErrReaderAnswer, clip(raw))
	}
	if parsed.Keep == nil {
		return nil, fmt.Errorf("%w: no \"keep\" list (%q)", ErrReaderAnswer, clip(raw))
	}
	keep := *parsed.Keep
	if len(keep) > k {
		return nil, fmt.Errorf("%w: %d pages kept, at most %d asked for", ErrReaderAnswer, len(keep), k)
	}
	seen := make(map[int]bool, len(keep))
	for _, i := range keep {
		if i < 0 || i >= n {
			return nil, fmt.Errorf("%w: index %d is not a candidate (0 to %d)", ErrReaderAnswer, i, n-1)
		}
		if seen[i] {
			return nil, fmt.Errorf("%w: index %d kept twice", ErrReaderAnswer, i)
		}
		seen[i] = true
	}
	return keep, nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func clip(s string) string { return truncateRunes(s, 200) }
