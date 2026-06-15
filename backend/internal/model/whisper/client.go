// Package whisper implements SttClient using the whisper.cpp FastAPI sidecar.
// The sidecar exposes the OpenAI /v1/audio/transcriptions endpoint.
package whisper

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

// Client calls the whisper.cpp sidecar.
type Client struct {
	baseURL    string
	model      string
	language   string
	httpClient *http.Client
}

// New creates a whisper Client.
// baseURL is the sidecar root (e.g. "http://localhost:9001").
func New(baseURL, model, language string) *Client {
	if model == "" {
		model = "base.en"
	}
	if language == "" {
		language = "en"
	}
	return &Client{
		baseURL:  baseURL,
		model:    model,
		language: language,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// TranscribeResponse is the JSON response from the whisper sidecar.
type TranscribeResponse struct {
	Text string `json:"text"`
}

// Transcribe sends raw audio (WAV/PCM) to the sidecar and returns the transcript.
// audio should be 16 kHz mono PCM or WAV; whisper handles both.
func (c *Client) Transcribe(ctx context.Context, audio []byte, filename string) (string, error) {
	if filename == "" {
		filename = "audio.wav"
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", fmt.Errorf("creating form file: %w", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(audio)); err != nil {
		return "", fmt.Errorf("writing audio data: %w", err)
	}
	writer.WriteField("model", c.model)
	writer.WriteField("language", c.language)
	writer.WriteField("response_format", "json")
	writer.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/audio/transcriptions", &body)
	if err != nil {
		return "", fmt.Errorf("building whisper request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("whisper request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("whisper HTTP %d: %s", resp.StatusCode, b)
	}

	var result TranscribeResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decoding whisper response: %w", err)
	}
	return result.Text, nil
}
