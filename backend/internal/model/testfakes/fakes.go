// Package testfakes provides in-process fake implementations of the model
// interfaces for use in unit and integration tests.
//
// All fakes are deterministic, require no external services, and implement
// the full model.SttClient / model.LlmClient / model.TtsClient /
// model.Embedder interfaces defined in internal/model/interfaces.go.
package testfakes

import (
	"context"
	"math/rand"
	"strings"

	model "github.com/aenimalabs/kodama/internal/model"
)

// --- SttClient fake --------------------------------------------------------

// FakeSTT returns a fixed transcript on every transcription call.
type FakeSTT struct {
	// Transcript is returned by every OpenStream call's Events channel.
	Transcript string
	// Err, if non-nil, is returned when OpenStream is called.
	Err error
}

func (f *FakeSTT) OpenStream(_ context.Context) (model.SttStream, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	return &fakeSttStream{transcript: f.Transcript}, nil
}

type fakeSttStream struct {
	transcript string
	ch         chan model.SttEvent
	done       bool
}

func (s *fakeSttStream) PushAudio(_ context.Context, _ []byte) error {
	if s.ch == nil {
		s.ch = make(chan model.SttEvent, 1)
		s.ch <- model.SttEvent{Final: s.transcript, EndOfTurn: true}
	}
	return nil
}

func (s *fakeSttStream) Events() <-chan model.SttEvent {
	if s.ch == nil {
		s.ch = make(chan model.SttEvent, 1)
		s.ch <- model.SttEvent{Final: s.transcript, EndOfTurn: true}
	}
	return s.ch
}

func (s *fakeSttStream) Close() error {
	if !s.done {
		s.done = true
		if s.ch != nil {
			close(s.ch)
		}
	}
	return nil
}

// --- LlmClient fake --------------------------------------------------------

// FakeLLM returns a fixed text reply on every Chat call.
type FakeLLM struct {
	// Reply is the text the fake LLM emits as a stream of single-token events.
	Reply string
	// ToolCalls is emitted before the text reply (may be empty).
	ToolCalls []model.ToolCall
	// Err, if non-nil, is returned by Chat.
	Err error
}

func (f *FakeLLM) Chat(_ context.Context, _ []model.Message, _ []model.Tool) (<-chan model.LlmEvent, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	ch := make(chan model.LlmEvent, len(f.ToolCalls)+len(f.Reply)+1)
	for _, tc := range f.ToolCalls {
		tc2 := tc
		ch <- model.LlmEvent{ToolCall: &tc2}
	}
	// Stream the reply one word at a time.
	for i, word := range strings.Fields(f.Reply) {
		sep := ""
		if i > 0 {
			sep = " "
		}
		ch <- model.LlmEvent{Token: sep + word}
	}
	ch <- model.LlmEvent{Done: true}
	close(ch)
	return ch, nil
}

// --- TtsClient fake --------------------------------------------------------

// FakeTTS returns a minimal valid 16-bit PCM WAV for any synthesis request.
type FakeTTS struct {
	// WavBytes, if non-nil, is returned instead of the generated stub.
	WavBytes []byte
	// Err, if non-nil, is returned by OpenStream.
	Err error
}

func (f *FakeTTS) OpenStream(_ context.Context, _ string) (model.TtsStream, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	wav := f.WavBytes
	if wav == nil {
		wav = minimalWAV(100)
	}
	ch := make(chan []byte, 1)
	ch <- wav
	close(ch)
	return &fakeTtsStream{ch: ch}, nil
}

type fakeTtsStream struct {
	ch chan []byte
}

func (s *fakeTtsStream) PushText(_ context.Context, _ string) error { return nil }
func (s *fakeTtsStream) AudioChunks() <-chan []byte                 { return s.ch }
func (s *fakeTtsStream) Close() error                               { return nil }

// --- Embedder fake ---------------------------------------------------------

// FakeEmbedder returns random unit-length 768-dim vectors.
type FakeEmbedder struct {
	// Dim is the embedding dimension (default 768).
	Dim int
}

// Model is a fixed id so tests can tell this embedder from a real one.
func (f *FakeEmbedder) Model() string { return "fake" }

// EmbedDocument returns a vector for stored text.
func (f *FakeEmbedder) EmbedDocument(ctx context.Context, text string) ([]float32, error) {
	return f.embed(ctx, text)
}

// EmbedQuery returns a vector for a search.
func (f *FakeEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return f.embed(ctx, text)
}

func (f *FakeEmbedder) embed(_ context.Context, _ string) ([]float32, error) {
	dim := f.Dim
	if dim == 0 {
		dim = 768
	}
	v := make([]float32, dim)
	var sum float64
	for i := range v {
		v[i] = rand.Float32()*2 - 1
		sum += float64(v[i]) * float64(v[i])
	}
	// Normalise to unit length.
	if sum > 0 {
		scale := float32(1.0 / sum)
		for i := range v {
			v[i] *= scale
		}
	}
	return v, nil
}

// --- helpers ---------------------------------------------------------------

// minimalWAV returns a minimal valid 16-bit mono PCM WAV file with n zero samples.
func minimalWAV(n int) []byte {
	const (
		sampleRate    = 16000
		bitsPerSample = 16
		channels      = 1
	)
	dataSize := uint32(n * channels * bitsPerSample / 8)
	hdr := make([]byte, 44)
	// RIFF
	copy(hdr[0:], "RIFF")
	put32LE(hdr[4:], 36+dataSize)
	copy(hdr[8:], "WAVE")
	// fmt chunk
	copy(hdr[12:], "fmt ")
	put32LE(hdr[16:], 16)
	put16LE(hdr[20:], 1) // PCM
	put16LE(hdr[22:], channels)
	put32LE(hdr[24:], sampleRate)
	put32LE(hdr[28:], sampleRate*channels*bitsPerSample/8)
	put16LE(hdr[32:], channels*bitsPerSample/8)
	put16LE(hdr[34:], bitsPerSample)
	// data chunk
	copy(hdr[36:], "data")
	put32LE(hdr[40:], dataSize)
	return append(hdr, make([]byte, dataSize)...)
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
