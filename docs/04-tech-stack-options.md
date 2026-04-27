# Kodama &mdash; Tech Stack Options

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-24 | Anton  | Initial side-by-side evaluation with MVP recommendation |

---

## How to read this document

For each architectural slot, the document offers:

- **Candidates** with plus / minus notes.
- A **recommendation for MVP**, chosen for pragmatic reasons (team fit, ecosystem maturity, latency, operational cost).
- An **"acceptable alternate"** to make migration later feel realistic rather than terrifying.

Recommendations here are not binding until they land in [`05-open-decisions.md`](05-open-decisions.md) as accepted ADRs.

## Summary: MVP recommendation

| Slot | Recommendation | Acceptable alternate |
|------|----------------|----------------------|
| Mobile app | Flutter | iOS-native (Swift/SwiftUI) |
| NFC | NTAG 424 DNA + flutter_nfc_kit | &mdash; |
| Realtime transport / orchestrator | LiveKit (self-hosted or cloud) | Pipecat |
| Backend language | Python (FastAPI + workers) | TypeScript (Node + NestJS) |
| Backend deployment | Managed containers (Fly Machines or Cloud Run) | ECS Fargate |
| Job queue | Redis Streams via arq or Celery | Cloud Tasks |
| Relational + Evidence + Vector | Postgres + pgvector + FTS | Postgres + Qdrant Cloud |
| Graph (PKG) | Postgres (recursive CTE traversals) | Memgraph |
| Object storage | S3 (or GCS, per region choice) | &mdash; |
| STT | Deepgram (with Flux turn detection) | AssemblyAI |
| LLM (primary) | Provider router over OpenAI + Anthropic + Google | +Groq for latency-critical small models |
| TTS | ElevenLabs (streaming) | Cartesia Sonic / Rime |
| Embeddings | Voyage-3 (text) + a cross-modal model (CLIP-class) | OpenAI text-embedding-3 + SigLIP |
| Vision (on-demand) | Whichever VLM is closest to the primary LLM region | &mdash; |
| Observability | OpenTelemetry &rarr; hosted backend | Grafana Cloud |
| Auth | Clerk or Supabase Auth | Roll own on FastAPI + Postgres |

## Detailed evaluation

### Mobile app platform

| Option | + | - |
|--------|----|----|
| **Flutter** | One codebase for iOS + Android; team has `spirited` Flutter experience; `flutter_webrtc` and `flutter_nfc_kit` are mature; Dart isolates handle audio without blocking UI; good fit for the app's custom visual style | Audio latency tuning is one layer further from the metal than native; some platform-specific friction around NFC callbacks and background modes |
| iOS-native (Swift/SwiftUI) | Best raw audio latency (CoreAudio + AVFoundation); cleanest NFC and CallKit integrations; SwiftUI is fast to build in | iOS only at MVP; second codebase later; team would be spinning up SwiftUI muscle from scratch |
| React Native | Large ecosystem; TypeScript shared with potential web companion | Audio / realtime stack is less proven than Flutter's; more bridge overhead than Flutter |
| Capacitor / PWA | Fastest to MVP; web tech only | WebRTC on iOS Safari is workable but finicky; NFC read APIs are a Core NFC bridge at best; not a premium experience |

**Recommendation: Flutter.** Leverages existing team skill, ships both platforms, has a mature realtime + NFC ecosystem, and gives us plenty of room for a distinctive UI. The risk is audio latency; we will measure it in a focused spike before committing.

### NFC chip + library

| Option | + | - |
|--------|----|----|
| **NTAG 424 DNA** (NFC Forum Type 2 + SUN + AES-CMAC) | Signed, anti-clone taps; counter-based replay defense; passive; cheap (&lt;$2/unit at volume); supported by `flutter_nfc_kit` and `core-nfc` | Requires backend verification of MACs (a feature, not a bug) |
| NTAG 213/215/216 | Cheapest; simplest | Not anti-clone; weak for authentication |
| Apple's DFU / AirTag-style secure element | Very secure | Inaccessible for third parties |

**Recommendation: NTAG 424 DNA.** The price per pot is rounding error; authentication is non-negotiable.

### Realtime transport / orchestrator

| Option | + | - |
|--------|----|----|
| **LiveKit** | Open source + cloud option; excellent Flutter + Swift SDKs; LiveKit Agents framework for cascaded STT&rarr;LLM&rarr;TTS pipelines; well-documented; strong global edge network if we go the cloud route | The orchestrator's opinions may conflict with our custom harness; we'd use LiveKit for transport + STT/TTS plumbing, not for agent logic |
| Pipecat | Frame-based pipeline, 68+ service integrations, Python-native, works well with custom tools | Smaller community; transport is WebRTC via Daily or similar, adding a vendor |
| Daily + Bring-Your-Own-Orchestration | Good transport; flexible | More moving parts, more to build and maintain |
| OpenAI Realtime API (native S2S) | One-provider simplicity; low latency when the stars align | Locks us into OpenAI; we lose control over the STT/LLM/TTS seams; no guaranteed tool calling fidelity at streaming rates; conflicts with our pluggability constraint |

**Recommendation: LiveKit** for transport + media plumbing, used alongside &mdash; not as &mdash; our agent harness. We call LiveKit's STT/TTS handlers through our `SttClient` / `TtsClient` adapters; we do not use LiveKit Agents as the harness.

### Backend language and framework

| Option | + | - |
|--------|----|----|
| **Python** (FastAPI + arq or Celery workers) | Biggest ML ecosystem; every STT / LLM / TTS provider has a first-class Python SDK; numerics, embedding, processing pipelines all natural in Python; team is fluent | Raw latency overhead on the hot path vs. Go/Rust; GIL concerns at high concurrency, mitigated by ASGI + async everywhere |
| TypeScript (Node + NestJS or Hono) | Same language as the app if React Native; decent realtime ecosystem | Fewer first-class SDKs for numerics; bigger gap for the processing pipeline |
| Go | Best concurrency story; fast cold start | Thin ML / agent library ecosystem |
| Rust | Fastest; already a team theme (the archived prototype was Rust) | Velocity is lower; provider SDKs mostly unofficial |

**Recommendation: Python.** For a voice agent with a cloud LLM in the loop, network and model latencies dominate; language overhead is noise. The gain in iteration speed and ecosystem access is substantial. We can introduce Rust or Go for narrow hot-path components if profiling demands.

### Backend deployment

| Option | + | - |
|--------|----|----|
| **Fly Machines** | Single-region focus is straightforward; per-app private networking; WebRTC-friendly; cheap | Smaller than the hyperscalers; own learning curve |
| Google Cloud Run | Serverless, auto-scales to zero; solid for API server | Less ideal for long-lived WebRTC workers; region availability depends on LLM endpoint |
| AWS ECS Fargate | Mature; strong region coverage | Configuration surface is large |
| Kubernetes (anywhere) | Most flexible | Operational tax not justified at MVP scale |

**Recommendation: Fly Machines** or **Cloud Run**, whichever has a region that co-locates with our chosen primary LLM provider (see ADR-003). Either keeps us on managed containers without the Kubernetes tax.

### Job queue for processing pipeline

| Option | + | - |
|--------|----|----|
| **Redis Streams + arq** (if Python) | Simple; fast; natural retries; consumer groups | Redis ops; backup/restore of queue state |
| Celery + RabbitMQ | Battle-tested | Heavy; RabbitMQ adds ops |
| Temporal | Durable workflows, great for multi-step processing | Extra service to run; over-engineered for current scope |
| Cloud Tasks / SQS | Fully managed; zero ops | Vendor lock per region |

**Recommendation: Redis Streams + arq** for MVP. We already need a Redis for session state and FAISS index persistence; queue reuses it. Revisit Temporal if the pipeline grows into long multi-step workflows.

### Relational + Evidence + Vector store

| Option | + | - |
|--------|----|----|
| **Postgres (16+) + pgvector + FTS + tables for graph** | One database; one backup story; cheap cross-store joins; pgvector is mature enough for our scale; FTS is solid | pgvector scaling ceiling is real at 100M+ chunks &mdash; we are nowhere near that for MVP |
| Postgres + separate Qdrant Cloud | Qdrant is a best-in-class vector DB; excellent filtering; hybrid search | One more service to operate; dual-write consistency to worry about |
| Postgres + separate Weaviate | Good schema story; strong hybrid search | Heavier footprint |
| MongoDB + Atlas Vector | Flexible schema | Not our natural fit |

**Recommendation: Postgres + pgvector.** Start simple. Migration to Qdrant (or a sharded pgvector) is a well-trodden path if we need it. Keep the `VectorIndex` interface clean so the migration is an implementation swap.

### Personal Knowledge Graph

| Option | + | - |
|--------|----|----|
| **Postgres (recursive CTEs on relations tables)** | One DB; easy to ship | Graph traversal in SQL is clunky past 3&ndash;4 hops |
| Memgraph | In-memory, Cypher, fast | Extra service |
| Neo4j | Industry standard | Licensing considerations at scale |
| ArangoDB | Multi-model | Smaller community |

**Recommendation: Postgres** for MVP. We are not going to need 10-hop traversals on a single donor's graph, and at this scale recursive CTEs are fine. The `Graph` interface is narrow enough that we can port to Memgraph if the shape changes.

### STT

| Option | + | - |
|--------|----|----|
| **Deepgram** (Nova-3 + Flux for end-of-turn) | Low P50 TTFP (~150 ms); combined transcription + turn-detection in one stream; function-call friendly; solid WER | SaaS dependency; per-minute cost adds up at scale |
| AssemblyAI | Strong WER; good speaker diarization | Typically higher TTFP than Deepgram |
| Self-hosted Whisper (faster-whisper + vLLM) | No per-minute cost once at scale | Infra + tuning work; diarization is its own project |
| OpenAI gpt-4o-transcribe | Nearest to the LLM; possible single-provider simplicity | Streaming API ergonomics not as mature for turn detection |

**Recommendation: Deepgram** for MVP. Self-hosted Whisper enters the picture once MVP traffic reaches the cost crossover and once we control a co-located GPU.

### LLM (primary)

| Option | + | - |
|--------|----|----|
| **Provider router over OpenAI + Anthropic + Google Gemini** | Best-in-class models + failover + per-persona model selection; prompt caching on all three; tool calling well-supported | Three contracts to maintain; different tool-call formats normalized by our `LlmClient` |
| Single provider (e.g. OpenAI only) | Simplicity | No failover; exposure to a single provider's outages and price changes |
| Groq (Llama family hosted) | Very fast TTFT | Smaller model family; quality gap for nuanced biographical work |
| Self-hosted (vLLM on GPU) | No per-token cost; full control | Ops burden; latency typically worse than frontier APIs for small scale |

**Recommendation: Provider router over OpenAI + Anthropic + Google.** Primary for the retrieval agent = a frontier reasoning model. Primary for the Slow Thinker = a cheaper/faster model (possibly from a different provider). The router is our own code behind `LlmClient`; it is not a third-party gateway (we don't want the extra hop).

### TTS

| Option | + | - |
|--------|----|----|
| **ElevenLabs** (streaming, voice cloning gated) | Best-in-class voice quality; streaming with low TTFA; robust voice cloning when consented | SaaS cost; cloned-voice governance lives in our policy layer |
| Cartesia Sonic | Very low TTFA; improving quality | Smaller voice catalog |
| Rime / OpenVoice / Zonos | Various open-source options | Quality and streaming ergonomics mixed |
| Piper (local) | Cheap; self-hostable | Quality below hosted competitors; not good enough as the default |

**Recommendation: ElevenLabs** for MVP. The voice *is* the product on the retrieval surface. We can add Cartesia as a secondary for pure-latency cases, and Piper as the DGX-Spark fallback.

### Embeddings (text + cross-modal)

| Option | + | - |
|--------|----|----|
| **Voyage-3** (text) + a cross-modal model (CLIP-class) | Voyage has strong retrieval benchmarks for text; cross-modal via a separate service with an aligned space | Two models to manage |
| OpenAI text-embedding-3-large | One provider for LLM and embeddings | Cross-modal requires a separate pipeline anyway |
| Cohere embed-v3 | Strong multilingual | Similar trade-off to Voyage |
| Nomic Embed Text v1.5 | Open; self-host friendly | Quality just behind top hosted |

**Recommendation: Voyage-3 + SigLIP-class** cross-modal for MVP, both hit through the `Embedder` interface. Tune by measuring retrieval recall on a donor corpus sample.

### Vision (on-demand VLM)

| Option | + | - |
|--------|----|----|
| **GPT-4o-mini vision** | Fast, cheap, widely available | OpenAI dependency |
| Gemini Flash vision | Cheap, fast, good with photos | Google dependency |
| Claude 3.5 Sonnet vision | Best visual reasoning quality | Higher latency |

**Recommendation:** match the vision provider to the **region** of the primary LLM endpoint. Co-location matters more than raw quality at MVP.

### Observability

| Option | + | - |
|--------|----|----|
| **OpenTelemetry &rarr; hosted backend** (Grafana Cloud / Honeycomb / Datadog) | Standard, portable | Vendor-by-choice; cost |
| Self-hosted (Grafana + Tempo + Loki) | Cheap at scale | Ops burden |

**Recommendation: OTel &rarr; Grafana Cloud or Honeycomb** for MVP. Instrumentation is portable; we can change the destination without touching the code.

### Auth

| Option | + | - |
|--------|----|----|
| **Clerk** or **Supabase Auth** | Fastest to MVP; handles email/magic link/OAuth; mobile SDKs | SaaS dependency on the auth path |
| Roll our own | Full control | Time tax |
| Auth0 | Mature, flexible | Pricing ramps quickly |

**Recommendation: Clerk or Supabase Auth.** The auth that matters most to us (the NFC-gated presence session) is something we *build* on top of whichever baseline we choose; the baseline just handles account-level auth.

## What this doc deliberately does not pick

- **Primary cloud region** &mdash; it depends on the primary LLM endpoint choice, captured in [ADR-003](05-open-decisions.md#adr-003-primary-llm-provider--region).
- **The exact Fast Talker model** &mdash; depends on the retrieval benchmark on a real donor corpus (we do not have one yet).
- **Exact voice to use as the default non-cloned voice** &mdash; a design and ethics choice, not a tech one.

## Evolution path (MVP &rarr; local DGX Spark future)

| Slot | MVP | DGX Spark future | How the swap happens |
|------|-----|------------------|----------------------|
| LLM | Cloud provider | Gemma 4 / local open-weight via vLLM | `LlmClient` impl swap |
| STT | Deepgram | Whisper on-device | `SttClient` impl swap |
| TTS | ElevenLabs | Piper / F5-TTS | `TtsClient` impl swap |
| Vector | pgvector (cloud Postgres) | pgvector (local Postgres) | Configuration change |
| Evidence + Relational | Cloud Postgres | Local Postgres | Configuration change |
| Media store | S3 | Local disk under `MediaStore` interface | `MediaStore` impl swap |
| Realtime transport | LiveKit Cloud | Self-hosted LiveKit on the local network | Same SDKs |

The point of this table: every line is a swap of a small, interface-bound adapter. None of them touch the agent harness, the processing pipeline, the policy layer, or the mobile app.
