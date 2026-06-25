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
