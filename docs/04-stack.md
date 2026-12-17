# Kodama — Stack

> **Last updated:** 2026-08-31

Concrete tool choices. Every choice is made replaceable behind an interface.

---

## Summary

| Slot | Choice | Interface |
|------|--------|-----------|
| Mobile apps | Flutter (stable) + `livekit_client` + `riverpod` | — |
| Realtime transport | LiveKit OSS `livekit-server --dev` (local); LiveKit Cloud (GCP) | `SttClient` / `TtsClient` seams |
| Backend language | Go 1.26.x | — |
| Backend binary | Single `cmd/kodama` binary (API + agent + pipeline + discovery + embedded NATS + SQLite) | — |
| Agent harness | `google/adk-go` v2.8.0 (`google.golang.org/adk/v2`) | `runner.Runner` |
| LLM (local) | Ollama `ollama-local` (`gemma4:e4b`) via its native `/api/chat` (`github.com/ollama/ollama/api`): `/v1` cannot set `num_ctx` per request | `provider.BuildLLM` |
| LLM (cloud) | OpenAI (`openaimodel`), Anthropic (`anthropic-sdk-go`), Gemini (`gemini`) | `provider.BuildLLM` |
| STT (local) | audio sidecar — `faster-whisper` (base.en) | `SttClient` |
| TTS (local) | audio sidecar — Piper (default) or Higgs Audio v2 (`TTS_ENGINE=higgs`) | `TtsClient` |
| Embeddings | Ollama `/api/embed` (`nomic-embed-text`) | `Embedder` |
| Vector + FTS | SQLite FTS5 + embedding BLOB, hybrid, fused by score, in `MemoromePageRepo.Search` | `MemoromePageStore` |
| Object / memorome store | Filesystem (local); GCS FUSE + Litestream (cloud) | `MediaStore` |
| Job queue | NATS JetStream — embedded in `kodama` binary | `Queue` |
| Relational | SQLite (same file as FTS/embeddings) | `ConversationStore` etc. |
| Task runner | pyinvoke + uv | — |
| Configuration | YAML (`config/`) + Viper (Go) + OmegaConf (Python) | — |
| Internal documents | YAML (compiled-page frontmatter, WM snapshots, thought records) | — |

There is no Postgres, no ParadeDB, no pgvector, no pg_search, and no MinIO in the running stack.

---

## Local stack (docker-compose)

Three services:

| Service | Image / Build | Port | Purpose |
|---------|--------------|------|---------|
| `livekit` | `livekit/livekit-server:latest` | `7880` | WebRTC SFU |
| `audio` | `infra/audio/Dockerfile` | `9001` | Merged Whisper STT + Piper/Higgs TTS sidecar |
| `kodama` | `backend/Dockerfile` | `8080` | Single Go binary (all subsystems + embedded NATS + SQLite) |

SQLite lives in the `kodama_data` volume (`/data/kodama.db`). Memorome markdown lives in the memorome volume (`/memoromes`). Ollama runs on the Mac host.

```bash
# Build
cd backend && go build ./cmd/kodama

# Run on host (for dev without docker)
go run ./cmd/kodama

# Docker (compose handles this)
uv run inv dev.up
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
cd infra/audio
uvicorn server:app --reload --port 9001

# Switch TTS engine to Higgs Audio v2 (after benchmarking)
TTS_ENGINE=higgs uvicorn server:app --port 9001
```

[Higgs Audio v2](https://github.com/boson-ai/higgs-audio) (`bosonai/higgs-audio-v2-generation-3B-base`) is a 3.6B + 2.2B DualFFN model. Enable with `TTS_ENGINE=higgs` after running `infra/audio/benchmark_higgs.py`.

---

## Local LLM (Ollama)

Ollama wraps llama.cpp + Metal on Apple Silicon and runs **on the Mac host** (not in Docker) for GPU access.

```bash
brew install ollama
ollama serve

uv run inv llm.pull --model=gemma4:e4b
uv run inv llm.pull --model=nomic-embed-text
```

```yaml
ollama:
  base_url: http://localhost:11434  # docker containers use host.docker.internal
  model: gemma4:e4b
  embed_model: nomic-embed-text
```

---

## SQLite + FTS5 + embedding BLOB

One SQLite file. Schema in `backend/internal/data/schema.sql` and, for the memorome tables, `backend/memorome/store/schema.sql`; both applied on open.

Hybrid retrieval (`memorome_search` and `recall_listener`):

1. **Dense:** cosine similarity over the `embedding BLOB` column (brute-force over the presence's pages; populated asynchronously by the embed worker).
2. **FTS5:** keyword search on page title + content (external-content virtual table).
3. **Reciprocal Rank Fusion:** `1/(rank + 60)` fused score.

Markdown remains the canonical compiled memorome; the indexer (`backend/internal/memorome/indexer.go`) keeps `memorome_pages.content` in sync via fsnotify.

---

## Serialization

Kodama-owned documents are YAML: `config/*.yaml`, compiled-page frontmatter, the working-memory snapshot injected each turn, and (once the thought blackboard exists, [kodama#201](https://github.com/aenima-labs/kodama/issues/201)) thought-record bodies. See [`docs/12-cognition.md`](12-cognition.md) §7.

JSON is reserved for foreign contracts: HTTP REST, LiveKit data-channel events, third-party model APIs, and LLM tool JSON Schema.

---

## Configuration

Three-file YAML merge + env-var overrides.

```
config/base.yaml            # committed; safe defaults
config/local.yaml           # committed; local-dev overrides
config/ci.yaml              # committed; CI overrides
config/gcp.yaml             # committed; Cloud Run overlay (KODAMA_ENV=gcp)
config/secrets.example.yaml # committed; placeholder keys
config/secrets.yaml         # gitignored; real values
```

Env-var override: `KODAMA__OLLAMA__MODEL=qwen2.5:7b` (local) or Cloud Run `KODAMA_MODELS__OPENAI_API_KEY` from Secret Manager.

---

## Evolution path (local → cloud)

| Slot | Local | Cloud (already running on GCP dev) | How |
|------|-------|-------------------------------------|-----|
| LLM | Ollama `ollama-local` gemma4:e4b | OpenAI / Anthropic / Gemini | `provider.BuildLLM` |
| STT | audio sidecar whisper | OpenAI Whisper | `SttClient` |
| TTS | audio sidecar Piper / Higgs | ElevenLabs | `TtsClient` |
| Queue | Embedded NATS JetStream | Same, in-process on Cloud Run | `nats.embed: true` |
| DB | Local SQLite volume | SQLite on Cloud Run ephemeral disk, Litestream → GCS | `config/gcp.yaml` `database.path` |
| Memorome | Docker volume `/memoromes` | GCS FUSE mount `/memoromes` | `KODAMA_MEMOROME_ROOT` |
| Deployment | docker-compose (3 services) | Cloud Run + Terraform | [`docs/10-gcp-setup.md`](10-gcp-setup.md) |
