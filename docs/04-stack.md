# Kodama — Prototype Stack

> **Last updated:** 2026-06-18

Concrete tool choices for the local prototype. Every choice is made replaceable behind an interface.

---

## Summary

| Slot | Choice | Interface |
|------|--------|-----------|
| Mobile app | Flutter (stable) + `livekit_client` + `riverpod` | — |
| Realtime transport | LiveKit OSS `livekit-server --dev` | `SttClient` / `TtsClient` seams |
| Backend language | Go 1.26 | — |
| Backend binary | Single `cmd/kodama` binary (API + agent + pipeline + discovery + embedded NATS) | — |
| Agent harness | `google/adk-go` (forked at `backend/internal/adk-upstream/`) | `runner.Runner` |
| LLM | Ollama on Mac host (`gemma3:4b` default) | `LlmClient` |
| STT | audio sidecar — `faster-whisper` (base.en) | `SttClient` |
| TTS | audio sidecar — Piper (default) or Higgs Audio v2 (`TTS_ENGINE=higgs`) | `TtsClient` |
| Embeddings | Ollama `/api/embed` (`nomic-embed-text`) | `Embedder` |
| Vector + FTS | Postgres 16 + pgvector + pg_search (ParadeDB) | `WikiPageStore` |
| Object store | Filesystem (local); GCS/S3 for cloud via `StorageConfig` | `MediaStore` |
| Job queue | NATS JetStream — embedded in `kodama` binary | `Queue` |
| Relational | Postgres 16 | `ConversationStore` etc. |
| Task runner | pyinvoke + uv | — |
| Configuration | YAML (`config/`) + Viper (Go) + OmegaConf (Python) | — |

---

## Local stack (docker-compose)

Four services (down from ten in the previous version):

| Service | Image / Build | Port | Purpose |
|---------|--------------|------|---------|
| `postgres` | `paradedb/paradedb:latest` | `5433` | Postgres 16 + pgvector + pg_search |
| `livekit` | `livekit/livekit-server:latest` | `7880` | WebRTC SFU |
| `audio` | `infra/audio/Dockerfile` | `9001` | Merged Whisper STT + Piper/Higgs TTS sidecar |
| `kodama` | `backend/Dockerfile` | `8080` | Single Go binary (all subsystems) |

**Removed containers:** `nats` (embedded in `kodama`), `minio` (no media store in prototype), `whisper` + `piper` (merged into `audio`), `api` + `agent-worker` + `pipeline-worker` (merged into `kodama`).

---

## Single Go binary (`cmd/kodama`)

The binary starts all subsystems as goroutines with shared dependencies:

```bash
# Build
cd backend && go build ./cmd/kodama

# Run on host (for dev without docker)
go run ./cmd/kodama

# Docker (compose handles this)
docker compose -f infra/docker-compose.yml up
```

### Embedded NATS JetStream

```yaml
# config/base.yaml
nats:
  url: nats://localhost:4222
  embed: true       # start in-process; set false to use an external NATS
  store_dir: ""     # empty = $TMPDIR/kodama-nats
```

---

## Audio sidecar (`infra/audio/`)

One Python FastAPI service serves both STT and TTS:

```bash
# Run locally for dev
cd infra/audio
uvicorn server:app --reload --port 9001

# Switch TTS engine to Higgs Audio v2 (after benchmarking)
TTS_ENGINE=higgs uvicorn server:app --port 9001
```

### Higgs Audio v2 TTS

[Higgs Audio v2](https://github.com/boson-ai/higgs-audio) (`bosonai/higgs-audio-v2-generation-3B-base`) is a 3.6B + 2.2B DualFFN model:
- 102 languages, 21 emotions, singing / whispering / shouting
- Beats `gpt-4o-mini-tts` on EmergentTTS-Eval emotions (75.7% win rate)
- **Not on PyPI** — install from GitHub: `git clone https://github.com/boson-ai/higgs-audio && pip install -e .`
- Run `infra/audio/benchmark_higgs.py` to verify TTFA on your hardware before enabling

---

## Local LLM (Ollama)

Ollama wraps llama.cpp + Metal on Apple Silicon and runs **on the Mac host** (not in Docker) for GPU access.

```bash
brew install ollama
ollama serve

uv run inv llm.pull --model=gemma3:4b
uv run inv llm.pull --model=nomic-embed-text
```

Config:
```yaml
ollama:
  base_url: http://localhost:11434  # on Mac host; docker containers use host.docker.internal
  model: gemma3:4b
  embed_model: nomic-embed-text
```

---

## Postgres 16 + pgvector + pg_search

Single Postgres instance (ParadeDB Docker image) ships pgvector and pg_search pre-installed.

Hybrid retrieval (wiki search):
1. **Dense (pgvector):** cosine ANN search via HNSW index.
2. **BM25 (pg_search):** keyword search on `wiki_pages.content`.
3. **Reciprocal Rank Fusion:** `1/(rank + 60)` fused score across both result lists.

---

## Configuration

Three-file YAML merge + env-var overrides.

```
config/base.yaml            # committed; safe defaults
config/local.yaml           # committed; local-dev overrides
config/ci.yaml              # committed; CI overrides
config/secrets.example.yaml # committed; placeholder keys
config/secrets.yaml         # gitignored; real values
```

Env-var override: `KODAMA__OLLAMA__MODEL=qwen2.5:7b`

---

## Evolution path (local → cloud)

| Slot | Local prototype | Cloud target | How to swap |
|------|----------------|--------------|-------------|
| LLM | Ollama gemma3:4b | Vertex AI Gemini | `LlmClient` impl swap |
| STT | audio sidecar whisper.cpp | Deepgram / Gemini Live | `SttClient` impl swap |
| TTS | audio sidecar Piper / Higgs | ElevenLabs / Higgs cloud | `TtsClient` impl swap |
| Queue | Embedded NATS JetStream | NATS on GKE | Set `nats.embed: false`, point `nats.url` |
| Vector + FTS | Local Postgres | Cloud SQL Postgres | Config URL change |
| Object store | Filesystem | GCS | `MediaStore` config (S3-compatible) |
| Deployment | docker-compose (4 services) | GKE Autopilot + Helm | Infra sprint |
