# Kodama &mdash; Prototype Stack

> **Last updated:** 2026-04-28

Concrete tool choices for the local prototype. Every choice is made replaceable behind an interface.

---

## Summary

| Slot | Choice | Interface |
|------|--------|-----------|
| Mobile app | Flutter (stable) + `livekit_client` + `riverpod` | — |
| Realtime transport | LiveKit OSS `livekit-server --dev` | `SttClient` / `TtsClient` seams |
| Backend language | Go 1.22 | — |
| Agent harness | `google/adk-go` (forked at `backend/internal/adk/`) | `runner.Runner` |
| LLM | Ollama on Mac host (gemma3:4b default) | `LlmClient` |
| STT | whisper.cpp FastAPI sidecar (base.en) | `SttClient` |
| TTS | Piper HTTP sidecar (en_US-lessac-medium) | `TtsClient` |
| Embeddings | Ollama `/api/embed` (nomic-embed-text or mxbai-embed-large) | `Embedder` |
| Vector + FTS | Postgres 16 + pgvector + pg_search (ParadeDB) | `VectorIndex` + `EvidenceStore` |
| Graph (PKG) | Postgres recursive CTEs (tables exist; extractor deferred) | `Graph` |
| Object store | MinIO (S3-compatible) | `MediaStore` |
| Job queue | NATS JetStream | `Queue` |
| Relational | Postgres 16 | `Relational` |
| Task runner | pyinvoke + uv | — |
| Configuration | YAML (`config/`) + Viper (Go) + OmegaConf (Python) | — |

---

## Local LLM (Ollama)

Ollama wraps llama.cpp + Metal on Apple Silicon, exposes an OpenAI-compatible API, and manages model weights. It runs **on the Mac host** (not in docker) for GPU access.

```bash
# Install
brew install ollama

# Start the server
ollama serve   # or: open the Ollama.app

# Pull a model
uv run inv llm.pull --model=gemma3:4b
uv run inv llm.pull --model=qwen2.5:7b

# Switch active model (takes effect on next agent restart)
KODAMA__OLLAMA__MODEL=qwen2.5:7b uv run inv dev.up
```

Backend service config:
```yaml
# config/base.yaml
ollama:
  base_url: http://host.docker.internal:11434   # docker containers
  model: gemma3:4b
```

For services running on the Mac host (e.g. `go run ./cmd/api`), use `http://localhost:11434`.

---

## STT (whisper.cpp)

A tiny FastAPI service (`infra/whisper/`) wraps the whisper.cpp Python bindings and exposes the OpenAI `/v1/audio/transcriptions` API shape. Runs in docker (arm64 CPU build; Metal not available inside a container).

Config:
```yaml
whisper:
  base_url: http://localhost:9001   # Mac host
  model: base.en
  language: en
```

The `SttClient` Go implementation streams PCM 16 kHz from LiveKit, sends to this endpoint, and parses the transcript response.

---

## TTS (Piper)

Piper runs in docker and exposes a simple HTTP API. `en_US-lessac-medium` offers acceptable prosody and sub-200 ms TTFA on M-series for short sentences.

Config:
```yaml
piper:
  base_url: http://localhost:9002
  voice: en_US-lessac-medium
```

---

## Postgres 16 + pgvector + pg_search

Single Postgres instance (ParadeDB Docker image) ships pgvector and pg_search (Apache-2.0 BM25 via ParadeDB) pre-installed.

Tri-path retrieval:
1. **Dense (pgvector):** cosine ANN search via HNSW index.
2. **BM25 (pg_search):** keyword search on `evidence_chunks.content_text`.
3. **Reciprocal Rank Fusion:** `1/(rank + 60)` fused score across both result lists.

Cross-modal (image) embeddings are stored in the same `embeddings` table with `modality='image'`; not yet populated in the prototype.

---

## NATS JetStream

Single binary (~128 MB). Used for:
- `pipeline.ingest` subject: jobs from corpus seed / future uploads to the pipeline worker.
- Session state key-value: active session registry (which room, which worker).
- Ephemeral messaging between API and agent workers.

---

## Configuration

Three-file YAML merge + env-var overrides. See [`.cursor/rules/config-yaml.mdc`](../.cursor/rules/config-yaml.mdc) for the full convention.

```
config/base.yaml            # committed; safe defaults
config/local.yaml           # committed; local-dev overrides
config/ci.yaml              # committed; CI overrides
config/secrets.example.yaml # committed; placeholder keys
config/secrets.yaml         # gitignored; real values
```

Env-var override: `KODAMA__OLLAMA__MODEL=qwen2.5:7b`.

---

## Evolution path (local → cloud)

| Slot | Local prototype | Cloud target | How to swap |
|------|----------------|--------------|-------------|
| LLM | Ollama gemma3:4b | Vertex AI Gemini | `LlmClient` impl swap |
| STT | whisper.cpp sidecar | Deepgram / Gemini Live | `SttClient` impl swap |
| TTS | Piper HTTP | ElevenLabs | `TtsClient` impl swap |
| Vector + FTS | Local Postgres | Cloud SQL Postgres | Config URL change |
| Object store | MinIO | GCS | `MediaStore` config (same S3 API) |
| Queue | NATS on host | NATS on GKE | Config URL change |
| Deployment | docker-compose | GKE Autopilot + Helm | Infra sprint |
