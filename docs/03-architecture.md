# Kodama — Local Prototype Architecture

> **Last updated:** 2026-06-18

---

## Layer map

```mermaid
flowchart TB
    subgraph apps [Flutter apps]
        VoiceUI[Mic button + reveal surface]
        LKClient[LiveKit client-sdk-flutter]
    end
    subgraph bin [Single Go binary: kodama]
        API[api goroutine\nREST + session token]
        AW[agent-worker goroutine\nadk-go + harness]
        PW[pipeline-worker goroutine\nembedding + wiki maintenance]
        DISC[discovery goroutine\nmDNS beacon]
        NATS_EMB[embedded NATS JetStream\nfile store in /tmp/kodama-nats]
    end
    subgraph audio [Python audio sidecar]
        STT[POST /v1/audio/transcriptions\nfaster-whisper STT]
        TTS[POST /v1/tts\nPiper TTS or Higgs Audio v2]
    end
    subgraph infra [External services]
        LKServer[LiveKit SFU]
        PG[Postgres 16\npgvector + pg_search]
    end
    OLL[Ollama on Mac host\ngemma3:4b + nomic-embed-text]

    VoiceUI --> LKClient
    LKClient <--> LKServer
    VoiceUI --> API
    LKServer <--> AW
    API --> PG
    API --> NATS_EMB
    AW --> audio
    AW --> OLL
    AW --> PG
    AW --> NATS_EMB
    PW --> OLL
    PW --> PG
    NATS_EMB --> PW
```

---

## 1. Mobile app (Flutter)

- **Two apps** for the prototype: `apps/donor/` (story donation) and `apps/listener/` (companion conversation).
- **LiveKit** carries audio both ways and a data channel for control messages (reveal events, VAD hints).
- **Config generated** at build time by `uv run inv donor.config-gen` / `listener.config-gen`.
- Donor app discovers the backend via **Bonjour/mDNS** (`_kodama._tcp`) when running on a physical device. The mDNS beacon runs inside the `kodama` binary — no separate process needed.

## 2. Realtime transport (LiveKit)

- `livekit-server --dev` in Docker. Fixed API key `devkey` / secret from `config/secrets.yaml`.
- The agent worker joins the session room as a backend participant via `server-sdk-go`.
- Audio transport: WebRTC / Opus 48 kHz. The agent worker decodes Opus to PCM before passing to the audio sidecar.

## 3. Single Go binary (`kodama`)

All four previous binaries (`cmd/api`, `cmd/agent-worker`, `cmd/pipeline-worker`, `cmd/discoveryd`) now live as goroutines in `cmd/kodama`, sharing one config load, one Postgres pool, one NATS connection, and one slog logger.

### API goroutine (`internal/app/api`)

- Minimal REST server.
- `POST /v1/sessions` → creates a session row, issues a LiveKit join token for the caller.
- `GET /health`, `GET /ready` (not `/healthz`/`/readyz` — those paths are
  reserved and intercepted by Cloud Run's Google Front End).

### Agent-worker goroutine (`internal/app/agent`)

- Subscribes to LiveKit rooms via NATS `sessions.start` events.
- Per-session goroutine runs the adk-go runner with the harness layers.
- Hot path per turn: audio decode → audio sidecar STT → Fast Talker (pgvector cache) → adk runner → Ollama LLM → audio sidecar TTS → audio to LiveKit.

### Pipeline-worker goroutine (`internal/app/pipeline`)

- Pulls from NATS JetStream consumers for embeddings (conversations + wiki pages) and wiki maintenance.
- Maintainer: post-session LLM agent that reads the transcript and updates the markdown wiki.

### Discovery goroutine (`internal/app/discovery`)

- Registers `_kodama._tcp.local.` via `grandcat/zeroconf`.
- Runs in-process — no separate `discoveryd` binary or Docker container.

### Embedded NATS JetStream

- `nats-server/v2` embedded via Go library (`server.NewServer`) when `nats.embed: true` (default).
- JetStream file store at `$TMPDIR/kodama-nats` (or `nats.store_dir` in config).
- External NATS can still be used by setting `nats.embed: false` and pointing `nats.url` at it.

## 4. Audio sidecar (Python, `infra/audio/`)

One FastAPI service replaces the former `whisper` and `piper` containers.

| Route | Purpose |
|-------|---------|
| `POST /v1/audio/transcriptions` | STT — `faster-whisper` (`base.en`, CPU int8). OpenAI-compatible shape. |
| `POST /v1/tts` | TTS — Piper (default) or Higgs Audio v2 (set `TTS_ENGINE=higgs`). Returns WAV. |
| `GET /health` | Health check for the Docker healthcheck. |

**Higgs Audio v2** (`bosonai/higgs-audio-v2-generation-3B-base`): a 3.6B + 2.2B DualFFN model with 102 languages, 21 emotions, singing/whispering/shouting. Enable with `TTS_ENGINE=higgs` after running `infra/audio/benchmark_higgs.py` to verify sub-second TTFA on your hardware.

## 5. Model layer

All model access goes through narrow Go interfaces in `backend/internal/model/`:

| Interface | Prototype impl | Future swap |
|-----------|---------------|-------------|
| `SttClient` | audio sidecar `/v1/audio/transcriptions` | Deepgram / Gemini Live |
| `LlmClient` | Ollama `http://localhost:11434/v1` (OpenAI-compat) | Vertex AI Gemini |
| `TtsClient` | audio sidecar `/v1/tts` | ElevenLabs / Higgs (already available) |
| `Embedder` | Ollama `/api/embed` | Vertex AI Embeddings |

## 6. Data layer

All data access goes through narrow Go interfaces in `backend/internal/data/`:

| Interface | Prototype impl | Notes |
|-----------|---------------|-------|
| `ConversationStore` | Postgres + pg_search (BM25) | Same schema cloud & local |
| `WikiPageStore` | Postgres + pgvector HNSW | Same schema cloud & local |
| `WikiLogStore` | Postgres | Append-only changelog |
| `PresenceStore` | Postgres | Slug → UUID resolution |

## 7. Configuration

See [`docs/04-stack.md`](04-stack.md) §Configuration.

## 8. Latency budget (target)

| Stage | Target P50 |
|-------|-----------|
| Audio upstream (WebRTC) | <50 ms |
| Whisper STT (local, base.en) | 200–400 ms |
| pgvector cache hit | <5 ms |
| Ollama TTFT (gemma3:4b, M-series) | 300–600 ms |
| Piper TTS TTFA | 100–200 ms |
| Audio downstream (WebRTC) | <50 ms |
| **End-to-end perceived (warm cache)** | **~1–1.5 s** |

Cold-cache first turn may reach 2 s. Acceptable for the prototype.
