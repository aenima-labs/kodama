# Kodama &mdash; Local Prototype Architecture

> **Last updated:** 2026-04-28

---

## Layer map

```mermaid
flowchart TB
    subgraph L1 [1. Mobile app - Flutter on macOS]
        VoiceUI[Mic button + reveal surface]
        LKClient[LiveKit client-sdk-flutter]
    end
    subgraph L2 [2. Realtime transport]
        LKServer[LiveKit SFU - self-hosted]
    end
    subgraph L3 [3. Backend services]
        API[cmd/api\nREST + session token]
        AW[cmd/agent-worker\nadk-go + harness]
        PW[cmd/pipeline-worker\ningestion + embedding]
    end
    subgraph L4 [4. Agent harness]
        ADK[adk-go core\nrunner + session + tool]
        HarnessLayers[harness/provenance\nharness/dualagent\nharness/lanes]
    end
    subgraph L5 [5. Model layer - pluggable interfaces]
        STT[SttClient\nwhisper.cpp HTTP]
        LLM[LlmClient\nOllama OpenAI-compat]
        TTS[TtsClient\nPiper HTTP]
        Emb[Embedder\nOllama /api/embed]
    end
    subgraph L6 [6. Data layer - pluggable interfaces]
        PG[Postgres 16\npgvector + pg_search]
        Minio[MinIO\nmedia files]
        NATS[NATS JetStream\njob queue + session state]
    end

    VoiceUI --> LKClient
    LKClient <--> LKServer
    VoiceUI --> API
    LKServer <--> AW
    API --> PG
    API --> NATS
    AW --> ADK
    ADK --> HarnessLayers
    AW --> STT
    AW --> LLM
    AW --> TTS
    AW --> PG
    NATS --> PW
    PW --> STT
    PW --> Emb
    PW --> PG
    PW --> Minio
```

---

## 1. Mobile app (Flutter)

- **Single screen** for the prototype: mic button, agent-state indicator (listening / thinking / speaking), reveal panel for transcript clips.
- **LiveKit** carries audio both ways and a data channel for control messages (reveal events, VAD hints).
- **Config generated** at build time by `uv run inv mobile.config-gen` into `mobile/lib/generated/config.dart` (gitignored).
- No NFC, no auth, no presence selection for the prototype.

## 2. Realtime transport (LiveKit)

- `livekit-server --dev` in docker. Fixed API key `devkey` / secret from `config/secrets.yaml`.
- The agent worker joins the session room as a backend participant via `server-sdk-go`.
- Audio transport: WebRTC / Opus 48 kHz. The agent worker decodes Opus to PCM before passing to whisper.cpp.

## 3. Backend services

### cmd/api

- Minimal REST server (Go).
- `POST /v1/sessions` &rarr; creates a session row, issues a LiveKit join token for the caller.
- `GET /healthz`, `GET /readyz`.
- Reads config via Viper (`backend/internal/config/`).

### cmd/agent-worker

- Subscribes to LiveKit rooms via NATS session events.
- Per-session goroutine runs the adk-go runner with the harness layers.
- Hot path per turn: audio decode &rarr; whisper STT &rarr; Fast Talker (pgvector cache) &rarr; adk runner &rarr; Ollama LLM &rarr; Piper TTS &rarr; audio to LiveKit.
- Provenance binding: runner events are inspected by `harness/provenance`; any token emitted without a preceding `cite()` call is rejected.

### cmd/pipeline-worker

- Listens to a NATS `pipeline.*` subject for ingestion jobs.
- For the prototype, only called by `uv run inv corpus.seed` (synthetic data; no real upload).
- Stages: normalize &rarr; chunk &rarr; embed &rarr; index (pgvector + pg_search).

## 4. Agent harness (adk-go + kodama layers)

```mermaid
flowchart TB
    Turn[User utterance]
    Lanes[harness/lanes\nper-session serial queue]
    FastTalker[Fast Talker\nadk Agent]
    SlowThinker[Slow Thinker\nadk Agent - parallel]
    Prov[harness/provenance\ncite-or-abstain validator]
    LLM[LlmClient]
    Tools[Tool registry\nretrieve_evidence, cite, abstain, show_on_screen]
    Cache[In-process pgvector cache]

    Turn --> Lanes
    Lanes --> FastTalker
    FastTalker --> Cache
    FastTalker --> LLM
    LLM --> Prov
    Prov --> Tools
    FastTalker -.->|"parallel prefetch"| SlowThinker
    SlowThinker --> Cache
```

The **provenance binding** state machine tracks citations within each inner-loop iteration. If the LLM emits text tokens in a response without a preceding `cite()` tool call, `harness/provenance` intercepts and the harness either forces an `abstain` or rolls back the TTS stream.

## 5. Model layer

All model access goes through narrow Go interfaces in `backend/internal/model/`:

| Interface | Prototype impl | Future swap |
|-----------|---------------|-------------|
| `SttClient` | whisper.cpp FastAPI sidecar | Deepgram / Gemini Live |
| `LlmClient` | Ollama `http://host.docker.internal:11434/v1` (OpenAI-compat) | Vertex AI Gemini |
| `TtsClient` | Piper HTTP sidecar | ElevenLabs / F5-TTS |
| `Embedder` | Ollama `/api/embed` | Vertex AI Embeddings |

## 6. Data layer

All data access goes through narrow Go interfaces in `backend/internal/data/`:

| Interface | Prototype impl | Notes |
|-----------|---------------|-------|
| `EvidenceStore` | Postgres + pg_search (BM25) | Same schema cloud & local |
| `VectorIndex` | Postgres + pgvector HNSW | Same schema cloud & local |
| `MediaStore` | MinIO (S3-compatible) | GCS in cloud via same Go SDK |
| `Relational` | Postgres | Users, sessions, audit log |
| `Queue` | NATS JetStream | Same binary cloud & local |

## 7. Configuration

See [`docs/04-stack.md`](04-stack.md) &sect;Configuration and [`.cursor/rules/config-yaml.mdc`](../.cursor/rules/config-yaml.mdc).

## 8. Latency budget (target)

| Stage | Target P50 |
|-------|-----------|
| Audio upstream (WebRTC) | &lt;50 ms |
| Whisper STT (local, base.en) | 200&ndash;400 ms |
| pgvector cache hit | &lt;5 ms |
| Ollama TTFT (gemma3:4b, M-series) | 300&ndash;600 ms |
| Piper TTFA | 100&ndash;200 ms |
| Audio downstream (WebRTC) | &lt;50 ms |
| **End-to-end perceived (warm cache)** | **~1&ndash;1.5 s** |

Cold-cache first turn may reach 2 s. Acceptable for the prototype.
