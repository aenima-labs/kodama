# Kodama — Local Prototype Architecture

> **Last updated:** 2026-07-24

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
- Maintainer ("slow thinker"): a post-session LLM agent that reads a transcript and updates the markdown wiki, following the conventions in the presence's `SCHEMA.md`. It runs on two paths that both call the same `maintainSession`, guarded by an atomic claim on `sessions.maintained_at` so a session is only ever maintained once:
  - **Fast path** — event-triggered. `VoiceSession.maybePublishMaintainJob` publishes a `wiki.maintain.session` NATS message when a session ends (donor or listener side); a serial JetStream consumer (`MaxAckPending: 1`) picks it up immediately.
  - **Continuous path** — `runMaintenanceScanner` runs on a fixed interval (`pipeline.maintain_interval_ms`, default 60s) independent of any session-end signal. It looks for sessions whose turns have gone quiet for at least `pipeline.maintain_settle_ms` (default 30s) but were never maintained — e.g. the process restarted, the NATS message was dropped, or the client disconnected uncleanly — and folds them in. This is what makes the wiki converge continuously rather than depending on every session ending cleanly.
- Kodama does not wait for the maintainer at conversation time: continuity is provided separately by `harness.BuildSessionBrief` (see below), a fast, deterministic read built directly from the wiki + conversation stores at session start.

### Session-start continuity brief (`internal/harness/brief.go`)

- Built once per session in `VoiceSession.Run`, before the opening greeting — no LLM call, just a handful of `WikiPages.Get` / `Conversations.Recent(ByPresence)` reads.
- Donor sessions: reads `wiki/synthesis/current.md` (falling back to `life-overview.md`) plus the donor's most recent donation-mode turns, so a returning donor is greeted by name and the interview picks up rather than restarting.
- Listener sessions: reads the same `current.md` plus the listener's own `wiki/listeners/<uuid>.md` page and recent turns with that listener.
- The result is prepended to the synthetic speak-first prompt and shares processTurn's adk in-memory session key, so it (and the greeting) stay in context for the rest of the live conversation.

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

## 9. Planned: background thinkers & the guardrail monitor

Not yet implemented — recorded here so the pipeline-worker patterns above are followed rather than reinvented when this work starts (see the Kodama Product Roadmap v1.2, §2, for the full design).

The maintainer's dual-path pattern (§3 above — event-triggered via NATS JetStream, plus `runMaintenanceScanner`'s fixed-interval scan as a backstop, both funnelling into one idempotent operation guarded by an atomic claim column) is the template for a general **background thinkers** framework: any process that continuously reviews live conversation state and feeds it back into the harness without sitting on the per-turn hot path. Two thinkers already exist in spirit — the maintainer/slow-thinker (§3) and the planned listener thought-preparation job — and the **guardrail monitor** (L0 enforcement) is planned as the third, and the first with a control interface beyond pure content contribution:

- **Trigger.** A dedicated JetStream stream/consumer (alongside `KODAMA_EMBEDDINGS` and `KODAMA_WIKI_MAINTAIN` in `internal/queue/jetstream.go`) fed by turn events as they're persisted, plus a periodic scanner backstop matching `runMaintenanceScanner`'s claim-column idempotency pattern.
- **Output.** Rather than writing to the wiki like the maintainer, the guardrail monitor emits *context contributions* — prioritized, budgeted text blocks — consumed by a new context-assembler step ahead of `VoiceSession.processTurn`'s adk-go run. `harness.BuildSessionBrief` (§3 above) becomes the first such contribution under this model; a future listener thought-preparation job would be a second.
- **Control.** Unlike the maintainer, the guardrail monitor can also act on the live session directly: interrupt in-flight TTS output, close a session, and arm/disarm a synchronous safety-hook check in the hot path for a specific conversation once its severity state (tracked per-conversation, decaying over time) crosses a configurable threshold. This hybrid — async by default, synchronous only while a conversation is actively escalating — avoids adding guardrail latency to every turn while still bounding the async-detection risk window.
- **S0 handling.** On a crisis/child-safety flag the monitor abruptly closes the conversation, fires the configured human-escalation path, and places a 24-hour answer override on the affected donor–listener pairing.
- **Flag-event log.** A new append-only log distinct from `WikiLogStore` and ordinary turn logs, one row per flagged event, carrying the triggering guardrail, severity, trigger excerpt, the monitor's reasoning, the active L0 version, and the action taken — the durable audit trail L0 governance requires.
