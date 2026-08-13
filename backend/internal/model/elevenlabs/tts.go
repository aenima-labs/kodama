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

// TTSClient calls the ElevenLabs text-to-speech API and returns raw MP3 bytes
// wrapped in a WAV container for compatibility with the existing audio pipeline.
//
// ElevenLabs returns audio in the format requested via the output_format query
// parameter. We request pcm_16000 (16-bit PCM at 16 kHz mono) so we can wrap
// it in a WAV header that is identical to what the local Piper sidecar emits,
// requiring no changes in the transport path.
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
	Text    string      `json:"text"`
	ModelID string      `json:"model_id"`
	VoiceSettings voiceSettings `json:"voice_settings"`
}

type voiceSettings struct {
	Stability       float64 `json:"stability"`
	SimilarityBoost float64 `json:"similarity_boost"`
}

// Synthesize sends text to ElevenLabs and returns raw WAV bytes.
// The audio is requested as 16 kHz mono PCM and wrapped in a standard WAV header.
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

	// Request pcm_16000: 16-bit signed PCM at 16 000 Hz mono.
	// This is the fastest format and matches Whisper's expected input rate.
	url := fmt.Sprintf("%s/v1/text-to-speech/%s?output_format=pcm_16000",
		c.baseURL, c.voiceID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("xi-api-key", c.apiKey)
	req.Header.Set("Accept", "audio/mpeg") // ElevenLabs ignores this when pcm is requested

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("elevenlabs tts HTTP %d: %s", resp.StatusCode, b)
	}

	pcm, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs tts: read body: %w", err)
	}

	// Wrap raw PCM in a WAV container so the rest of the pipeline treats it
	// identically to Piper output.
	return wrapPCMAsWAV(pcm, 16000, 1, 16), nil
}

// wrapPCMAsWAV wraps raw signed 16-bit PCM bytes in a WAV (RIFF) container.
func wrapPCMAsWAV(pcm []byte, sampleRate, channels, bitsPerSample int) []byte {
	dataSize := uint32(len(pcm))
	byteRate := uint32(sampleRate * channels * bitsPerSample / 8)
	blockAlign := uint16(channels * bitsPerSample / 8)

	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	put32LE(hdr[4:], 36+dataSize)
	copy(hdr[8:], "WAVE")
	copy(hdr[12:], "fmt ")
	put32LE(hdr[16:], 16)
	put16LE(hdr[20:], 1) // PCM
	put16LE(hdr[22:], uint16(channels))
	put32LE(hdr[24:], uint32(sampleRate))
	put32LE(hdr[28:], byteRate)
	put16LE(hdr[32:], blockAlign)
	put16LE(hdr[34:], uint16(bitsPerSample))
	copy(hdr[36:], "data")
	put32LE(hdr[40:], dataSize)

	return append(hdr, pcm...)
}

func put32LE(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func put16LE(b []byte, v uint16) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}
