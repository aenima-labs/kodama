package chunk

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// TestBoundAgainstServer checks the token bound with the real tokenizer:
// every chunk of every worst case is tokenised by a running bge-m3 llama.cpp
// server and must be within Units + 3 tokens and within MaxTokens. It runs
// only when KODAMA_TOKENIZE_URL names the server, e.g.
//
//	docker compose up -d embedder
//	KODAMA_TOKENIZE_URL=http://localhost:8081 go test ./internal/memorome/chunk -run Server -v
func TestBoundAgainstServer(t *testing.T) {
	base := os.Getenv("KODAMA_TOKENIZE_URL")
	if base == "" {
		t.Skip("KODAMA_TOKENIZE_URL is not set")
	}
	tokens := func(text string) int {
		body, _ := json.Marshal(map[string]any{"content": text, "add_special": true})
		resp, err := http.Post(base+"/tokenize", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Tokens []int `json:"tokens"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return len(out.Tokens)
	}
	worst, checked := 0.0, 0
	for name, body := range worstCases() {
		for _, c := range Page("Aina Kaarnisto", body) {
			n := tokens(c.Text)
			bound := Units(c.Text) + specialTokens
			if n > bound || n > MaxTokens {
				t.Errorf("%s chunk %d: %d tokens, bound %d, limit %d", name, c.Ord, n, bound, MaxTokens)
			}
			if r := float64(n) / float64(bound); r > worst {
				worst = r
			}
			checked++
		}
	}
	t.Logf("%d chunks; worst tokens / bound = %.3f", checked, worst)
}
