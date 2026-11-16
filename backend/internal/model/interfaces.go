// Package model defines pluggable interfaces for the model layer (STT, LLM, TTS, Embedder).
// The agent harness never calls a provider SDK directly — it calls these interfaces.
package model

import "context"

// ---- Batch STT / TTS (current pipeline) -----------------------------------
//
// The current voice pipeline is turn-based (full utterance in, full audio out).
// BatchSttClient and BatchTtsClient match the local sidecar and cloud REST APIs.
// The streaming SttClient / TtsClient below are reserved for the future
// realtime pipeline (Gemini Live, Deepgram streaming, etc.).

// BatchSttClient transcribes a complete audio clip and returns the transcript.
// audio should be 16 kHz mono PCM or WAV; filename is used as the MIME hint.
type BatchSttClient interface {
	Transcribe(ctx context.Context, audio []byte, filename string) (string, error)
}

// PromptedSttClient is a BatchSttClient that also takes a prompt: text in
// the style of the transcript, used here to list the names a listener is
// likely to say, so they come back spelled right ("Aina", not "Emma").
type PromptedSttClient interface {
	TranscribeWithPrompt(ctx context.Context, audio []byte, filename, prompt string) (string, error)
}

// BatchTtsClient synthesises text into a WAV audio clip and returns the raw bytes.
type BatchTtsClient interface {
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// ---- Streaming STT ----------------------------------------------------------

// SttEvent is one event emitted by an active STT stream.
type SttEvent struct {
	Partial    string // intermediate partial transcript
	Final      string // final transcript for an utterance
	EndOfTurn  bool   // STT detected end-of-turn
	Confidence float32
}

// SttStream is an active streaming STT session.
type SttStream interface {
	PushAudio(ctx context.Context, pcm []byte) error
	Events() <-chan SttEvent
	Close() error
}

// SttClient opens a streaming STT session.
type SttClient interface {
	OpenStream(ctx context.Context) (SttStream, error)
}

// ---- LLM ------------------------------------------------------------------

// LlmEvent is one event from a streaming LLM call.
type LlmEvent struct {
	Token    string    // partial text token
	ToolCall *ToolCall // non-nil when the model emits a tool invocation
	Done     bool      // no more events
}

// ToolCall is one structured tool invocation from the LLM.
type ToolCall struct {
	ID        string
	Name      string
	InputJSON []byte
}

// ToolResult feeds a completed tool execution back to the LLM.
type ToolResult struct {
	ToolCallID string
	OutputJSON []byte
}

// Message is one chat message in the LLM context.
type Message struct {
	Role       string // "system" | "user" | "assistant" | "tool"
	Content    string
	ToolCalls  []ToolCall  // populated for role=assistant with tool calls
	ToolResult *ToolResult // populated for role=tool
}

// Tool declares a tool the LLM may call.
type Tool struct {
	Name        string
	Description string
	InputSchema []byte // JSON Schema
}

// LlmClient makes streaming chat-completions calls with tool support.
type LlmClient interface {
	Chat(ctx context.Context, messages []Message, tools []Tool) (<-chan LlmEvent, error)
}

// ---- TTS ------------------------------------------------------------------

// TtsStream is an active streaming TTS session.
type TtsStream interface {
	PushText(ctx context.Context, text string) error
	AudioChunks() <-chan []byte // raw WAV / PCM frames
	Close() error
}

// TtsClient opens a streaming TTS session.
type TtsClient interface {
	OpenStream(ctx context.Context, voiceID string) (TtsStream, error)
}

// ---- Embedder -------------------------------------------------------------

// Embedder computes dense vector embeddings.
// EmbedDocument is for text that is stored. EmbedQuery is for a search.
// Model is the id stored beside the vector so a later search can skip
// vectors from a different model.
type Embedder interface {
	EmbedDocument(ctx context.Context, text string) ([]float32, error)
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Model() string
}
