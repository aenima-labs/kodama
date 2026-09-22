package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// TTSClient calls the OpenAI text-to-speech endpoint and returns raw MP3 bytes.
// OpenAI TTS returns mp3 by default. MP3 is what we ask for: a WAV of a
// multi-sentence reply is large enough that synthesis regularly blew the
// voice-session deadline. The donor player accepts both.
type TTSClient struct {
	baseURL    string
	apiKey     string
	model      string
	voice      string
	httpClient *http.Client
}

// NewTTS creates an OpenAI TTS client.
// model defaults to "tts-1"; voice defaults to "onyx".
func NewTTS(baseURL, apiKey, model, voice string) *TTSClient {
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	if model == "" {
		model = "tts-1"
	}
	if voice == "" {
		voice = "onyx"
	}
	return &TTSClient{
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		voice:   voice,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// Synthesize converts text to audio via OpenAI TTS and returns MP3 bytes.
func (c *TTSClient) Synthesize(ctx context.Context, text string) ([]byte, error) {
	payload := map[string]string{
		"model":           c.model,
		"input":           text,
		"voice":           c.voice,
		"response_format": "mp3",
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("openai tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openai tts: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("openai tts HTTP %d: %s", resp.StatusCode, b)
	}

	return io.ReadAll(resp.Body)
}
