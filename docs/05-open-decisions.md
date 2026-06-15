# Kodama &mdash; Open Decisions

> **Last updated:** 2026-04-28

Architectural decisions still open for the prototype. This list is intentionally short.

---

## OD-001 &mdash; Model selection

- **Status:** Open (experimentally driven)
- **Context:** `gemma3:4b` is the default. For non-English corpus the quality difference between `gemma3:4b` and `qwen2.5:7b` is unknown.
- **How to close:** Run `uv run inv llm.bench` and the eval harness against both models on the synthetic multilingual corpus. Pick based on TTFA, citation accuracy, and Spanish response quality.
- **Impact if delayed:** Low — config change is instant.

## OD-002 &mdash; Audio format on the Flutter Mac client

- **Status:** Open
- **Context:** LiveKit transports Opus 48 kHz stereo. The agent worker needs to decode to PCM 16 kHz mono for whisper.cpp. The Opus decode step can happen in the Go worker (using an Opus/Ogg Go library) or LiveKit can be configured to publish raw PCM tracks. The Mac microphone default is 48 kHz stereo.
- **Options:**
  1. Agent worker decodes Opus → PCM in Go (adds a dependency on `libopus` or a pure-Go decoder).
  2. Flutter publishes a custom 16 kHz mono track (requires `flutter_webrtc` audio processor config).
- **Default:** option 1 (agent-side decode) — no changes required in the Flutter app.
- **Impact if delayed:** Blocks the voice-loop-wiring step.

## OD-003 &mdash; Session history persistence

- **Status:** Open
- **Context:** The current schema stores the session transcript as a JSONB column. For the prototype a single session per donor is fine. For multi-session continuity the harness needs to load the last N session summaries into the prompt prefix.
- **Default:** Single-session working memory for the prototype; multi-session loading deferred.

## OD-004 &mdash; Embedding model for the vector index

- **Status:** Open
- **Context:** Ollama can serve embedding models (`nomic-embed-text`, `mxbai-embed-large`). The `pgvector` HNSW index dimension must match the embedding model's output dimension (768 or 1024). The DDL uses 768 as a placeholder.
- **How to close:** Pick one embedding model, pull it, confirm dimension, update DDL.
- **Default:** `nomic-embed-text` (768 dim, fast, good retrieval benchmarks).
