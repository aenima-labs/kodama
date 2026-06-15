# Kodama &mdash; Tech Stack Options

> **Status:** Draft &mdash; locked decisions updated 2026-04-27
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-27
> **Version:** 2.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 2.0     | 2026-04-27 | Anton  | Lock GCP / GKE / Flutter / Go; swap to NATS JetStream, pg_search, GCS/MinIO, LiveKit OSS, Firebase Auth; add model strategy section; refresh evolution path |
| 1.0     | 2026-04-24 | Anton  | Initial side-by-side evaluation with MVP recommendation |

---

## How to read this document

For each architectural slot the document offers:

- **Candidates** with plus / minus notes.
- A **recommendation for MVP**, chosen for pragmatic reasons (team fit, ecosystem maturity, latency, operational cost).
- An **"acceptable alternate"** to make migration later feel realistic rather than terrifying.

Slots marked **&mdash; Decided** have been locked (see [`05-open-decisions.md`](05-open-decisions.md)); the recommendation is not a default but a commitment.

## Summary: MVP recommendation

| Slot | Recommendation | Status | Acceptable alternate |
|------|----------------|--------|----------------------|
| Mobile app | Flutter | **Decided** (ADR-001) | &mdash; |
| NFC | NTAG 424 DNA + flutter_nfc_kit | Decided | &mdash; |
| Realtime transport / orchestrator | LiveKit OSS self-hosted on GKE | ADR-002 default | LiveKit Cloud (fallback) |
| Backend language | **Go** | **Decided** (ADR-102) | Python sidecar for ML-heavy steps |
| Backend deployment | **GKE Autopilot + dedicated node pools** | **Decided** (ADR-101) | &mdash; |
| Cloud provider | **GCP** | **Decided** (ADR-100) | &mdash; |
| Job queue | **NATS JetStream** | Decided | &mdash; |
| Relational + Evidence + Vector + FTS | **Cloud SQL Postgres 16 + pgvector + pg_search** | Decided | &mdash; |
| Graph (PKG) | Postgres recursive CTEs (path to Apache AGE) | Decided | Apache AGE if traversal depth demands it |
| Object storage | **GCS (cloud) / MinIO (local)** | Decided | &mdash; |
| STT | Deepgram (with Flux turn detection) | ADR-003 default | AssemblyAI; Gemini Live audio-in (Cascade B) |
| LLM (primary) | Vertex AI &mdash; Gemini (model TBD by eval) | ADR-003 default | Gemma 4 self-hosted on GKE GPU pool |
| TTS | ElevenLabs (streaming) | ADR-006 gate | Cartesia Sonic; Piper (local future) |
| Embeddings | Vertex AI Embeddings (text) + SigLIP-class (cross-modal) | Open | Voyage-3 + SigLIP |
| Vision (on-demand) | Gemini Flash vision (co-located on Vertex) | Open | GPT-4o-mini vision |
| Auth | **Firebase Auth / Identity Platform** | Decided | &mdash; |
| Secrets / keys | **Google Secret Manager + Cloud KMS** | Decided | &mdash; |
| Observability | **OTel &rarr; Google Cloud Operations** | Decided | Grafana Cloud (swap is config-only) |

## Detailed evaluation

### Mobile app platform

| Option | + | - |
|--------|----|----|
| **Flutter** | One codebase for iOS + Android; team has `spirited` Flutter experience; `flutter_webrtc` and `flutter_nfc_kit` are mature; Dart isolates handle audio without blocking UI; good fit for the app's custom visual style | Audio latency tuning is one layer further from the metal than native; some platform-specific friction around NFC callbacks and background modes |
| iOS-native (Swift/SwiftUI) | Best raw audio latency (CoreAudio + AVFoundation); cleanest NFC and CallKit integrations | iOS only; team not fluent |
| React Native | Large ecosystem | Audio / realtime stack less proven; more bridge overhead |
| Capacitor / PWA | Fastest to code | WebRTC on iOS Safari finicky; NFC is a Core NFC bridge; not a premium experience |

**Decided: Flutter** (ADR-001). Leverages existing team skill, ships both platforms, mature realtime + NFC ecosystem. Audio latency measured in a spike before full-stack voice work begins.

### NFC chip + library

| Option | + | - |
|--------|----|----|
| **NTAG 424 DNA** (NFC Forum Type 2 + SUN + AES-CMAC) | Signed, anti-clone taps; counter-based replay defense; passive; cheap (&lt;$2/unit at volume); supported by `flutter_nfc_kit` | Requires backend MAC verification (a feature, not a bug) |
| NTAG 213/215/216 | Cheapest; simplest | Not anti-clone; weak for authentication |
| Apple DFU / AirTag-style secure element | Very secure | Inaccessible for third parties |

**Recommendation: NTAG 424 DNA.** The price per pot is rounding error; authentication is non-negotiable.

### Realtime transport / orchestrator

| Option | + | - |
|--------|----|----|
| **LiveKit OSS** (self-hosted on GKE) | Same SDKs as LiveKit Cloud; no vendor pricing; runs on a local network for future on-prem; Flutter + Go server SDKs mature | We own ops of the LiveKit cluster; need UDP-friendly GKE node pool |
| LiveKit Cloud | Zero SFU ops | Vendor pricing; adds a network hop outside GCP; complicates data-residency story |
| Pipecat | Python-native; 68+ integrations | Smaller community; transport via Daily adds a vendor; language mismatch with Go backend |
| OpenAI Realtime API | One-provider simplicity | Locks STT/LLM/TTS; no guaranteed streaming tool-call fidelity; conflicts with pluggability constraint |

**Default: LiveKit OSS on GKE** (ADR-002 default). LiveKit Cloud remains the fallback if GKE self-host hits operational issues before the first user-facing milestone.

### Backend language and framework

| Option | + | - |
|--------|----|----|
| **Go** | Best concurrency story; fast cold start; native gRPC; strong standard library; no GIL; natural for the agent-harness turn loop | Thinner ML library ecosystem; Python sidecars needed for some preprocessing steps |
| Python (FastAPI + arq or Celery) | Largest ML ecosystem; every LLM/STT/TTS provider has a first-class Python SDK | GIL; higher latency overhead on hot path; two languages if Go is anywhere in the stack |
| TypeScript (Node + NestJS or Hono) | Shared language with a potential web companion | Fewer first-class SDKs for numerics |
| Rust | Fastest | Velocity is lower; provider SDKs mostly unofficial |

**Decided: Go** (ADR-102). The agent harness, API server, realtime workers, and pipeline orchestrator are Go. Two carve-outs: (a) ML-heavy preprocessing steps (embedding service shims, VLM calls, faster-whisper) may be Python sidecars exposed via gRPC if no mature Go SDK exists; (b) the eval harness is Python.

### Backend deployment

| Option | + | - |
|--------|----|----|
| **GKE Autopilot + node pools** | Managed Kubernetes on GCP; Autopilot for stateless pods (API, pipeline workers); dedicated standard node pool for long-lived realtime + agent-harness processes; GPU node pool reserved but empty for MVP | More ops than Cloud Run; team needs Kubernetes fluency |
| Google Cloud Run | Serverless; auto-scales to zero | Not suitable for long-lived WebRTC sessions |
| Fly Machines | Simple; WebRTC-friendly | Not GCP; adds a cloud vendor; no GPU story |
| AWS ECS Fargate | Mature | Wrong cloud |

**Decided: GKE on GCP** (ADR-100 + ADR-101). Autopilot for everything stateless; a dedicated `n2-standard-4` node pool (min 1, max 10) for realtime workers; a GPU node pool (`g2-standard-4`, min 0) kept empty for MVP and used for Gemma / vLLM experiments.

### Job queue for processing pipeline

| Option | + | - |
|--------|----|----|
| **NATS JetStream** | Single Go binary (~128–256 MB); durable streams + work queues + KV + object store; Helm chart for GKE; identical on laptop; native Go client; no separate Redis needed | Smaller community than Kafka/Redis |
| Redis Streams + arq | Simple; team knows Redis | Redis adds an extra service; language-coupled to Python arq |
| Temporal | Durable workflows; great visibility | Extra service; over-engineered for current scope |
| Cloud Tasks / SQS | Fully managed | Vendor-locked; complicates local dev |

**Decided: NATS JetStream.** Single binary that runs identically on GKE and a developer laptop. Also replaces the Redis session-state store from the previous design.

### Relational + Evidence + Vector + FTS store

| Option | + | - |
|--------|----|----|
| **Cloud SQL Postgres 16 + pgvector + pg_search** | One database; one backup story; pgvector for ANN; pg_search (ParadeDB, Apache-2.0) for native BM25 without manual tsvector plumbing; tri-path retrieval (dense + BM25 + cross-modal) in one query | pgvector ceiling at 100M+ chunks &mdash; we are nowhere near that for MVP |
| Postgres + separate Qdrant Cloud | Qdrant has excellent filtering + hybrid search | Extra service; dual-write consistency |
| Postgres + separate Weaviate | Good schema story | Heavier footprint |
| MongoDB + Atlas Vector | Flexible schema | Not our natural fit |

**Decided: Cloud SQL Postgres 16 + pgvector + pg_search.** Identical extension set on Cloud SQL and on a local Postgres 16 container. Migration to Qdrant (or a sharded pgvector) is a well-trodden path via the `VectorIndex` interface.

### Personal Knowledge Graph

| Option | + | - |
|--------|----|----|
| **Postgres recursive CTEs** | One DB; easy to ship; no extra service | Traversal in SQL is clunky past 3&ndash;4 hops |
| Apache AGE (Postgres extension) | Cypher queries; sits inside Postgres; same ACID guarantees | Not available on Cloud SQL today; requires self-managed Postgres if used |
| Memgraph | In-memory; Cypher; fast deep traversals | Extra service |
| Neo4j | Industry standard | Licensing considerations at scale |

**Decided: Postgres recursive CTEs for MVP.** A single donor's PKG will not need 10-hop traversals at this scale. The `Graph` interface is narrow; if traversal complexity outgrows SQL, we add Apache AGE on a self-managed Postgres and wire it in without touching the agent harness.

### Object storage

| Option | + | - |
|--------|----|----|
| **GCS (cloud) / MinIO (local)** | GCS is native on GCP; MinIO speaks the same S3-compatible API; the Go AWS SDK v2 talks to both via endpoint override | &mdash; |
| S3 | Gold standard; every SDK speaks it | AWS dependency for a GCP-first stack |
| Local disk | Zero ops locally | Needs extra abstraction layer |

**Decided: GCS on GCP, MinIO for local dev.** Same `MediaStore` interface, different backend URL in the environment config.

### STT

| Option | + | - |
|--------|----|----|
| **Deepgram** (Nova-3 + Flux for end-of-turn) | Low P50 TTFP (~150 ms); combined transcription + turn-detection; solid WER | SaaS dependency; per-minute cost |
| AssemblyAI | Strong WER; good speaker diarization | Typically higher TTFP |
| Self-hosted Whisper | No per-minute cost at scale | Infra + tuning; diarization is its own project |
| Gemini Live (audio-in mode) | Folds STT into LLM &mdash; Cascade B | Evaluated as a `LlmClient` variant, not a standalone `SttClient` |

**Default (ADR-003): Deepgram** for Cascade A. Cascade B (Gemini Live with direct audio input) is a tracked eval path; see model strategy below.

### LLM (primary)

Three tracked evaluation paths sit behind the same `LlmClient` interface:

| Path | Description | Notes |
|------|-------------|-------|
| **Cascade A** | Deepgram STT + Vertex AI Gemini (text in, text out) + ElevenLabs TTS | Latency and multilingual baseline |
| **Cascade B** | Vertex AI Gemini Live (audio in &rarr; text out) + ElevenLabs TTS | Removes one upstream network hop; `SttClient` becomes a no-op pass-through |
| **Future / local** | Gemma 4 E4B (audio in) self-hosted on GKE GPU pool or local box + Piper / F5-TTS | Local-port viability path |

Multilingual quality is a first-class eval axis across all three paths.

**Default (ADR-003): Cascade A on Vertex AI** until benchmarks validate Cascade B latency + quality. Model selection within Cascade A (Gemini 2.5 Flash, Gemini 3.x, etc.) is driven by the eval harness.

### TTS

| Option | + | - |
|--------|----|----|
| **ElevenLabs** (streaming, voice cloning gated) | Best-in-class voice quality; streaming with low TTFA; robust voice cloning when consented | SaaS cost; cloned-voice governance in our policy layer |
| Cartesia Sonic | Very low TTFA; improving quality | Smaller voice catalog |
| Piper (local) | Cheap; self-hostable | Quality below hosted competitors |
| F5-TTS (local) | Strong quality for a local model | Newer; less production-tested |

**Default (ADR-006): ElevenLabs** for MVP. Cartesia as secondary for latency-critical cases. Piper / F5-TTS as the local future. Voice cloning is behind an explicit consent gate; default voice is a warm neutral (not the donor's) until the gate is satisfied.

### Embeddings (text + cross-modal)

| Option | + | - |
|--------|----|----|
| **Vertex AI Embeddings** (text-embedding-005 or equivalent) | Same provider as LLM; co-located; no extra API contract | Cross-modal requires a separate service |
| Voyage-3 (text) + SigLIP-class cross-modal | Voyage has strong retrieval benchmarks | Two API contracts; not GCP-native |
| OpenAI text-embedding-3-large | One provider for LLM + embeddings if OpenAI primary | Cross-modal still needs a separate pipeline |
| Nomic Embed Text v1.5 | Self-host friendly | Quality just behind top hosted |

**Default: Vertex AI Embeddings + a SigLIP-class cross-modal model.** Choice validated against retrieval recall@k on a sample donor corpus. The `Embedder` interface keeps this a wiring swap.

### Vision (on-demand VLM)

| Option | + | - |
|--------|----|----|
| **Gemini Flash vision** | Co-located on Vertex; consistent GCP billing; fast; good with photos | Google dependency |
| GPT-4o-mini vision | Fast; cheap; widely available | OpenAI dependency + RTT from GCP |
| Claude 3.5 Sonnet vision | Best visual reasoning quality | Higher latency |

**Default: Gemini Flash vision via Vertex AI.** Co-location with the LLM endpoint matters more than raw quality at MVP.

### Auth

| Option | + | - |
|--------|----|----|
| **Firebase Auth / Identity Platform** | GCP-native; Flutter SDK is first-class (`firebase_auth`); handles email/magic link/OAuth; mobile SDKs battle-tested | Adds a Firebase dependency; local future likely needs no account auth at all |
| Clerk or Supabase Auth | Fast to MVP; good mobile SDKs | Not GCP-native; adds a third-party to the trust chain |
| Roll our own | Full control | Time tax |
| Auth0 | Mature | Pricing ramps quickly |

**Decided: Firebase Auth / Identity Platform.** The *interesting* auth (NFC tap &rarr; presence session) is built by us; Firebase handles only the account-level layer.

### Secrets and keys

**Decided: Google Secret Manager + Cloud KMS, accessed via Workload Identity from GKE.**

- Application secrets (DB passwords, API keys, signing secrets) live in Secret Manager and are mounted as environment variables via the Kubernetes Secret Store CSI driver.
- Per-presence data-encryption keys are wrapped by a Cloud KMS key ring. Presence retirement destroys the KMS key; encrypted material in GCS is then cryptographically unreadable (key erasure, per [`03-architecture.md` &sect;9](03-architecture.md#9-security-and-privacy-boundaries)).
- GKE Workload Identity binds Kubernetes service accounts to GCP IAM service accounts; no long-lived credentials stored in the cluster.

### Observability

| Option | + | - |
|--------|----|----|
| **OTel &rarr; Google Cloud Operations** | No extra vendor for MVP; traces, logs, and metrics in one pane; natively integrated with GKE / Cloud SQL / GCS; cost included in GCP bill | Less powerful UI than Honeycomb or Datadog for distributed tracing exploration |
| OTel &rarr; Grafana Cloud / Honeycomb | Best-in-class trace UI | Extra vendor relationship; cost |
| Self-hosted (Grafana + Tempo + Loki) | Cheap at scale | Ops burden |

**Decided: OTel &rarr; Google Cloud Operations for MVP.** The OTel emission is portable; swapping the backend later is a Collector exporter config change. We emit metadata only; raw donor content never enters the observability pipeline.

## What this doc deliberately does not pick

- **Primary GCP region** &mdash; depends on the primary LLM endpoint choice; see ADR-003.
- **Exact LLM model within Cascade A** &mdash; driven by the eval harness on a real (or synthetic) donor corpus.
- **Exact voice to use as the default non-cloned voice** &mdash; a design and ethics choice, not a tech one; see ADR-006.

## Evolution path (MVP &rarr; local Kodama instance)

| Slot | MVP (GCP) | Local Kodama box | How the swap happens |
|------|-----------|------------------|----------------------|
| LLM | Vertex AI Gemini (Cascade A or B) | Gemma 4 via Ollama / vLLM | `LlmClient` impl swap |
| STT | Deepgram (Cascade A) or Gemini Live (Cascade B) | Whisper on-device via gRPC sidecar | `SttClient` impl swap |
| TTS | ElevenLabs | Piper / F5-TTS | `TtsClient` impl swap |
| Vector + FTS | Cloud SQL pgvector + pg_search | Local Postgres pgvector + pg_search | Configuration change (same extensions) |
| Evidence + Relational | Cloud SQL Postgres | Local Postgres | Configuration change |
| Media store | GCS | MinIO (or local disk) | `MediaStore` config &mdash; same S3 API |
| Realtime transport | LiveKit OSS on GKE | LiveKit OSS on host | Same binary, different network config |
| Job queue | NATS JetStream on GKE | NATS JetStream on host | Same binary, different connect URL |
| Auth | Firebase Auth | No auth (single-household) | Auth middleware config flag |
| Observability | GCloud Operations | Self-hosted Grafana / Tempo / Loki | OTel Collector exporter swap |

The point of this table: every line is a swap of a small, interface-bound adapter or a config change. None of them touch the agent harness, the processing pipeline, the policy layer, or the mobile app.
