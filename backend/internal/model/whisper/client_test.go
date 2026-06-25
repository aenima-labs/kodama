package whisper_test

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/model/whisper"
)

// newMockWhisper starts an httptest server that validates the multipart
// request format and returns the given transcript.
func newMockWhisper(t *testing.T, wantTranscript string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method %s", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/v1/audio/transcriptions") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}

		ct, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || !strings.HasPrefix(ct, "multipart/") {
			t.Errorf("expected multipart content-type, got %q", r.Header.Get("Content-Type"))
			http.Error(w, "bad content-type", http.StatusBadRequest)
			return
		}

		mr := multipart.NewReader(r.Body, params["boundary"])
		fields := map[string]string{}
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			fields[p.FormName()] = string(b)
		}

		if _, ok := fields["file"]; !ok {
			t.Error("missing 'file' form field")
		}
		if fields["response_format"] != "json" {
			t.Errorf("expected response_format=json, got %q", fields["response_format"])
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"text": wantTranscript})
	}))
}

func TestTranscribe_HappyPath(t *testing.T) {
	srv := newMockWhisper(t, "Hello world")
	defer srv.Close()

	c := whisper.New(srv.URL, "base.en", "en")
	got, err := c.Transcribe(context.Background(), []byte("RIFF....fake-wav"), "audio.wav")
	if err != nil {
		t.Fatalf("Transcribe returned error: %v", err)
	}
	if got != "Hello world" {
		t.Errorf("transcript = %q, want %q", got, "Hello world")
	}
}

func TestTranscribe_EmptyAudio(t *testing.T) {
	srv := newMockWhisper(t, "")
	defer srv.Close()

	c := whisper.New(srv.URL, "base.en", "en")
	got, err := c.Transcribe(context.Background(), []byte{}, "audio.wav")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty transcript, got %q", got)
	}
}

func TestTranscribe_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := whisper.New(srv.URL, "base.en", "en")
	_, err := c.Transcribe(context.Background(), []byte("fake-wav"), "audio.wav")
	if err == nil {
		t.Fatal("expected error from server error response")
	}
}

func TestTranscribe_ContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Block until the client cancels.
		<-r.Context().Done()
		http.Error(w, "cancelled", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	c := whisper.New(srv.URL, "base.en", "en")
	_, err := c.Transcribe(ctx, []byte("fake-wav"), "audio.wav")
	if err == nil {
		t.Fatal("expected error when context cancelled")
	}
}

func TestNew_DefaultsApplied(t *testing.T) {
	wantTranscript := "defaults"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Parse the multipart body to verify model and language fields.
		ct, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		_ = ct
		mr := multipart.NewReader(r.Body, params["boundary"])
		fields := map[string]string{}
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			fields[p.FormName()] = string(b)
		}
		if fields["model"] != "base.en" {
			t.Errorf("model = %q, want base.en", fields["model"])
		}
		if fields["language"] != "en" {
			t.Errorf("language = %q, want en", fields["language"])
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"text": wantTranscript})
	}))
	defer srv.Close()

	// Pass empty model/language to trigger defaults.
	c := whisper.New(srv.URL, "", "")
	got, err := c.Transcribe(context.Background(), []byte("fake"), "audio.wav")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != wantTranscript {
		t.Errorf("got %q, want %q", got, wantTranscript)
	}
}
