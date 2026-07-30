# Kodama &mdash; Open Decisions

> **Last updated:** 2026-07-24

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

## OD-005 &mdash; Guardrail monitor severity-decay policy

- **Status:** Open
- **Context:** The planned L0 guardrail monitor (see `03-architecture.md` §9 and the Kodama Product Roadmap v1.2, §2) tracks a per-conversation severity state that must decay for S1/S2 context-warning weight to shrink back down and for the S0 sync safety hook to disarm. Whether this should be a continuous half-life decay or a hard reset after a fixed quiet period — and whether the policy differs per KDL/severity — is undecided.
- **How to close:** Decide during guardrail-monitor v1 design (roadmap Phase 4); needs Ethics Council input since it affects how long a flagged conversation stays under an elevated response.
- **Impact if delayed:** Blocks guardrail-monitor implementation.

## OD-006 &mdash; Guardrail monitor cadence and model choice

- **Status:** Open
- **Context:** The monitor evaluates turn events off the hot path, but "off the hot path" still needs a concrete batching/evaluation cadence and a model capable of running the check (possibly fully offline on a local backend, tying into whether S0 crisis classification must also run offline).
- **How to close:** Prototype against realistic conversation volume and measure monitor lag (event-to-flag latency); decide the model per the same bench approach as OD-001.
- **Impact if delayed:** Blocks guardrail-monitor implementation; affects how large the async-detection risk window (see `08-risks.md`) actually is in practice.

## OD-007 &mdash; Sync safety hook and 24-hour override scope

- **Status:** Open
- **Context:** The hybrid synchronous safety hook (armed once a conversation's severity crosses a threshold) needs concrete arm/disarm thresholds, and the S0 24-hour answer override needs a defined scope — the specific donor–listener pairing only, or the donor's whole profile.
- **How to close:** Decide during guardrail-monitor v1 design; likely configurable per severity/KDL rather than a single global value.
- **Impact if delayed:** Blocks guardrail-monitor implementation.
