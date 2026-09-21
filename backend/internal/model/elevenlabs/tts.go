// Package elevenlabs provides a TTS client for the ElevenLabs voice synthesis API.
//
// ElevenLabs documentation: https://elevenlabs.io/docs/api-reference/text-to-speech
package elevenlabs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const defaultBaseURL = "https://api.elevenlabs.io"

// TTSClient calls the ElevenLabs text-to-speech API and returns MP3 bytes.
//
// eleven_turbo_v2_5 synthesises at 44.1 kHz. Asking for pcm_16000 downsamples
// that and aliases; asking for raw PCM at 44.1 kHz is about 88 kB/s with no
// gain over a 128 kbit/s MP3 of the same audio (~16 kB/s). The data channel
// already carries opaque bytes, and the donor player accepts both this MP3
// and the WAV that Piper and OpenAI still return.
type TTSClient struct {
	baseURL    string
	apiKey     string
	voiceID    string
	modelID    string
	httpClient *http.Client
}

// New creates an ElevenLabs TTS client.
// voiceID defaults to "cgSgspJ2msm6clMCkdW9" (Jessica).
// modelID defaults to "eleven_turbo_v2_5".
func New(apiKey, voiceID, modelID string) *TTSClient {
	if voiceID == "" {
		voiceID = "cgSgspJ2msm6clMCkdW9"
	}
	if modelID == "" {
		modelID = "eleven_turbo_v2_5"
	}
	return &TTSClient{
		baseURL: defaultBaseURL,
		apiKey:  apiKey,
		voiceID: voiceID,
		modelID: modelID,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

type ttsRequest struct {
	Text          string        `json:"text"`
	ModelID       string        `json:"model_id"`
	VoiceSettings voiceSettings `json:"voice_settings"`
}

type voiceSettings struct {
	Stability       float64 `json:"stability"`
	SimilarityBoost float64 `json:"similarity_boost"`
}

// Synthesize sends text to ElevenLabs and returns 44.1 kHz MP3 at 128 kbit/s.
func (c *TTSClient) Synthesize(ctx context.Context, text string) ([]byte, error) {
	payload := ttsRequest{
		Text:    text,
		ModelID: c.modelID,
		VoiceSettings: voiceSettings{
			Stability:       0.5,
			SimilarityBoost: 0.75,
		},
	}
	body, _ := json.Marshal(payload)

	// mp3_44100_128 matches the model's native rate. 128 kbit/s is about
	// half the size of the old 16 kHz PCM and keeps the high frequencies
	// the downsample was throwing away.
	url := fmt.Sprintf("%s/v1/text-to-speech/%s?output_format=mp3_44100_128",
		c.baseURL, c.voiceID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("xi-api-key", c.apiKey)
	req.Header.Set("Accept", "audio/mpeg")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("elevenlabs tts HTTP %d: %s", resp.StatusCode, b)
	}

	mp3, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: read body: %w", err)
	}
	return mp3, nil
}
