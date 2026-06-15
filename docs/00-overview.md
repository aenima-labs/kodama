# Kodama &mdash; Prototype Overview

> **Status:** Active prototype
> **Last updated:** 2026-04-28
> **Version:** 2.0 (local-first pivot)

---

## What this prototype does

Kodama is a voice-first companion that knows a person's stories and speaks about them to the people who come after. This prototype validates the core interaction loop on a single machine before any cloud infrastructure is introduced.

**Success criterion:** a user holds the mic button on a Flutter app running on a Mac, asks a question whose answer is in the seed corpus, and hears a grounded cited reply within roughly one second. No cloud calls, no NFC, no auth.

## Why local-first

1. **Fastest path to a real conversation.** Cloud deployment adds 2&ndash;4 weeks of infra work before the first voice loop runs. The product question ("does this feel meaningful?") is answerable locally.
2. **Model experimentation is cheaper.** Gemma 4 and Qwen 2.5 run on Apple Silicon with Metal acceleration via Ollama. Swapping models is a config change.
3. **The interfaces are identical.** Every SttClient, LlmClient, TtsClient, and data-store call goes through the same pluggable Go interfaces. Swapping a local service for a cloud endpoint later is an implementation swap, not a design change.

## System diagram

```mermaid
flowchart LR
    Mac[Flutter on macOS]
    subgraph Docker [docker-compose stack]
        LK[LiveKit SFU]
        API[cmd/api :8080]
        AW[cmd/agent-worker]
        PW[cmd/pipeline-worker]
        PG[Postgres 16\npgvector + pg_search]
        NATS[NATS JetStream]
        MinIO[MinIO]
        Whisper[whisper.cpp HTTP]
        Piper[Piper HTTP]
    end
    Ollama["Ollama on Mac host\ngemma3:4b"]

    Mac -->|"WebRTC audio + data channel"| LK
    Mac -->|"REST"| API
    LK <--> AW
    AW --> PG
    AW --> Whisper
    AW --> Ollama
    AW --> Piper
    AW --> NATS
    API --> PG
    API --> NATS
    NATS --> PW
    PW --> PG
    PW --> MinIO
```

**Ollama runs on the Mac host directly** (not in docker) so it has access to the Apple-Silicon GPU via Metal. Docker containers reach it at `http://host.docker.internal:11434`.

## Quick start

```bash
# 1. Pull the LLM (runs on Mac GPU)
uv run inv llm.pull --model=gemma3:4b

# 2. Copy secrets template
cp config/secrets.example.yaml config/secrets.yaml

# 3. Start everything
uv run inv dev.up

# 4. Seed corpus
uv run inv corpus.seed

# 5. Launch app
uv run inv mobile.run
```

## V1 cloud architecture

The previous architecture (GCP / GKE / Cloud SQL / Vertex AI) is preserved in [`docs/archive/`](archive/) as a historical record and a target for a later cloud deployment sprint.
