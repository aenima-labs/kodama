package piper_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/model/piper"
)

var fakeWAV = []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x00\x00\x00\x00")

// newMockPiper starts a httptest server that validates the JSON request and
// returns fakeWAV bytes.
func newMockPiper(t *testing.T, wantVoice string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method %s", r.Method)
		}
		if r.URL.Path != "/v1/tts" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("reading body: %v", err)
		}
		var payload map[string]string
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("invalid JSON body: %v", err)
		}
		if _, ok := payload["text"]; !ok {
			t.Error("missing 'text' field in request body")
		}
		if wantVoice != "" && payload["voice"] != wantVoice {
			t.Errorf("voice = %q, want %q", payload["voice"], wantVoice)
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(fakeWAV)
	}))
}

func TestSynthesize_HappyPath(t *testing.T) {
	srv := newMockPiper(t, "en_US-lessac-medium")
	defer srv.Close()

	c := piper.New(srv.URL, "en_US-lessac-medium")
	got, err := c.Synthesize(context.Background(), "Hello world")
	if err != nil {
		t.Fatalf("Synthesize returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("expected non-empty WAV bytes")
	}
}

func TestSynthesize_DefaultVoice(t *testing.T) {
	srv := newMockPiper(t, "en_US-lessac-medium")
	defer srv.Close()

	// Empty voice should default to en_US-lessac-medium.
	c := piper.New(srv.URL, "")
	_, err := c.Synthesize(context.Background(), "test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSynthesize_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "tts engine crashed", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := piper.New(srv.URL, "en_US-lessac-medium")
	_, err := c.Synthesize(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error from server error response")
	}
}

func TestSynthesize_ContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		http.Error(w, "cancelled", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	c := piper.New(srv.URL, "en_US-lessac-medium")
	_, err := c.Synthesize(ctx, "test")
	if err == nil {
		t.Fatal("expected error when context cancelled")
	}
}
