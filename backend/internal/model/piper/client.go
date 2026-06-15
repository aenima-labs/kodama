// Package piper implements TtsClient using the Piper HTTP sidecar.
package piper

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client calls the Piper HTTP sidecar.
type Client struct {
	baseURL    string
	voice      string
	httpClient *http.Client
}

// New creates a Piper Client.
// baseURL is the sidecar root (e.g. "http://localhost:9002").
func New(baseURL, voice string) *Client {
	if voice == "" {
		voice = "en_US-lessac-medium"
	}
	return &Client{
		baseURL: baseURL,
		voice:   voice,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

// Synthesize converts text to WAV audio and returns the raw bytes.
func (c *Client) Synthesize(ctx context.Context, text string) ([]byte, error) {
	payload := map[string]string{
		"text":  text,
		"voice": c.voice,
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/tts", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building piper request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("piper request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("piper HTTP %d: %s", resp.StatusCode, b)
	}

	return io.ReadAll(resp.Body)
}
