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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("path = %q, want /v1/embeddings", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer embed-key" {
			t.Errorf("missing or wrong auth header: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"embedding": []float32{0.1, 0.2, 0.3}, "index": 0},
			},
		})
	}))
	defer srv.Close()

	c := openaimodel.NewEmbedder(srv.URL, "embed-key", "text-embedding-3-small")
	got, err := c.EmbedText(context.Background(), "hello")
	if err != nil {
		t.Fatalf("EmbedText: %v", err)
	}
	if len(got) != 3 || got[0] != 0.1 {
		t.Errorf("embedding = %v, want [0.1 0.2 0.3]", got)
	}
}

func TestOpenAIEmbedder_EmptyText(t *testing.T) {
	t.Parallel()
	c := openaimodel.NewEmbedder("http://example.invalid", "key", "")
	if _, err := c.EmbedText(context.Background(), ""); err == nil {
		t.Fatal("expected error on empty text")
	}
}

func TestOpenAIEmbedder_ServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := openaimodel.NewEmbedder(srv.URL, "key", "")
	if _, err := c.EmbedText(context.Background(), "hello"); err == nil {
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
