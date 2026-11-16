// Package openai provides model clients for OpenAI and OpenAI-compatible APIs.
package openai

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

// STTClient calls the OpenAI Whisper-compatible transcription endpoint.
// It implements model.BatchSttClient and is wire-compatible with the local
// whisper sidecar (same multipart/form-data shape and JSON response).
type STTClient struct {
	baseURL    string
	apiKey     string
	model      string
	language   string
	httpClient *http.Client
}

// NewSTT creates an OpenAI STT client.
// baseURL defaults to https://api.openai.com when empty.
// model defaults to "whisper-1" when empty.
func NewSTT(baseURL, apiKey, model, language string) *STTClient {
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	if model == "" {
		model = "whisper-1"
	}
	if language == "" {
		language = "en"
	}
	return &STTClient{
		baseURL:  baseURL,
		apiKey:   apiKey,
		model:    model,
		language: language,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

type transcribeResponse struct {
	Text string `json:"text"`
}

// Transcribe sends audio to the OpenAI /v1/audio/transcriptions endpoint.
func (c *STTClient) Transcribe(ctx context.Context, audio []byte, filename string) (string, error) {
	return c.TranscribeWithPrompt(ctx, audio, filename, "")
}

// TranscribeWithPrompt is Transcribe with the endpoint's optional prompt,
// which biases the spelling of the names it lists. An empty prompt is not
// sent.
func (c *STTClient) TranscribeWithPrompt(ctx context.Context, audio []byte, filename, prompt string) (string, error) {
	if filename == "" {
		filename = "audio.wav"
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)

	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return "", fmt.Errorf("openai stt: create form file: %w", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(audio)); err != nil {
		return "", fmt.Errorf("openai stt: write audio: %w", err)
	}
	w.WriteField("model", c.model)
	if c.language != "" {
		w.WriteField("language", c.language)
	}
	if prompt != "" {
		w.WriteField("prompt", prompt)
	}
	w.WriteField("response_format", "json")
	w.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/audio/transcriptions", &body)
	if err != nil {
		return "", fmt.Errorf("openai stt: build request: %w", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("openai stt: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("openai stt HTTP %d: %s", resp.StatusCode, b)
	}

	var result transcribeResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("openai stt: decode response: %w", err)
	}
	return result.Text, nil
}
