package openai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	openaimodel "github.com/aenimalabs/kodama/internal/model/openai"
)

func TestOpenAISTT_HappyPath(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing or wrong auth header: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"text": "hello from openai"})
	}))
	defer srv.Close()

	c := openaimodel.NewSTT(srv.URL, "test-key", "whisper-1", "en")
	got, err := c.Transcribe(context.Background(), []byte("fake-wav"), "audio.wav")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got != "hello from openai" {
		t.Errorf("transcript = %q, want 'hello from openai'", got)
	}
}

func TestOpenAISTT_PromptIsSentOnlyWhenGiven(t *testing.T) {
	t.Parallel()
	var prompts []string
	var had []bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse form: %v", err)
		}
		_, ok := r.MultipartForm.Value["prompt"]
		had = append(had, ok)
		prompts = append(prompts, r.FormValue("prompt"))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"text": "Aina"})
	}))
	defer srv.Close()

	c := openaimodel.NewSTT(srv.URL, "key", "whisper-1", "en")
	if _, err := c.TranscribeWithPrompt(context.Background(), []byte("wav"), "audio.wav", "Kodama, Aina Kaarnisto, Kaisa."); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Transcribe(context.Background(), []byte("wav"), "audio.wav"); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 2 || prompts[0] != "Kodama, Aina Kaarnisto, Kaisa." || !had[0] || had[1] {
		t.Fatalf("prompts %q, present %v", prompts, had)
	}
}

func TestOpenAISTT_ServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := openaimodel.NewSTT(srv.URL, "key", "", "")
	_, err := c.Transcribe(context.Background(), []byte("fake"), "audio.wav")
	if err == nil {
		t.Fatal("expected error on 429 response")
	}
}

func TestOpenAITTS_HappyPath(t *testing.T) {
	t.Parallel()
	fakeWAV := []byte("RIFF\x00\x00\x00\x00WAVE")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tts-key" {
			t.Errorf("missing auth header")
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(fakeWAV)
	}))
	defer srv.Close()

	c := openaimodel.NewTTS(srv.URL, "tts-key", "tts-1", "onyx")
	got, err := c.Synthesize(context.Background(), "Hello world")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("expected non-empty audio")
	}
}

func TestOpenAIEmbedder_HappyPath(t *testing.T) {
	t.Parallel()
	var inputs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("path = %q, want /v1/embeddings", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer embed-key" {
			t.Errorf("missing or wrong auth header: %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Input string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		inputs = append(inputs, body.Input)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"embedding": []float32{0.1, 0.2, 0.3}, "index": 0},
			},
		})
	}))
	defer srv.Close()

	c := openaimodel.NewEmbedder(srv.URL, "embed-key", "text-embedding-3-small")
	if c.Model() != "text-embedding-3-small" {
		t.Fatalf("model = %q", c.Model())
	}
	for _, call := range []func(context.Context, string) ([]float32, error){c.EmbedDocument, c.EmbedQuery} {
		got, err := call(context.Background(), "hello")
		if err != nil {
			t.Fatalf("embed: %v", err)
		}
		if len(got) != 3 || got[0] != 0.1 {
			t.Errorf("embedding = %v, want [0.1 0.2 0.3]", got)
		}
	}
	if len(inputs) != 2 || inputs[0] != "hello" || inputs[1] != "hello" {
		t.Fatalf("inputs = %#v, want raw text with no task prefix", inputs)
	}
}

func TestOpenAIEmbedder_EmptyText(t *testing.T) {
	t.Parallel()
	c := openaimodel.NewEmbedder("http://example.invalid", "key", "")
	if _, err := c.EmbedDocument(context.Background(), ""); err == nil {
		t.Fatal("expected error on empty document text")
	}
	if _, err := c.EmbedQuery(context.Background(), ""); err == nil {
		t.Fatal("expected error on empty query text")
	}
}

func TestOpenAIEmbedder_ServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := openaimodel.NewEmbedder(srv.URL, "key", "")
	if _, err := c.EmbedDocument(context.Background(), "hello"); err == nil {
		t.Fatal("expected error on 429 response")
	}
}

func TestOpenAITTS_ServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := openaimodel.NewTTS(srv.URL, "key", "", "")
	_, err := c.Synthesize(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error on 503 response")
	}
}
