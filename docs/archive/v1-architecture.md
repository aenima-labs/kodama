# Kodama &mdash; Architecture

> **Status:** Draft &mdash; deployment topology updated 2026-04-27
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-27
> **Version:** 1.1

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.1     | 2026-04-27 | Anton  | Section 10: redraw deployment topology with GCP service names (GKE, Cloud SQL, GCS, Vertex AI, NATS, Firebase, KMS, Secret Manager); reflect ADR-100/101 decisions |
| 1.0     | 2026-04-24 | Anton  | Initial architecture spanning physical layer, mobile, transport, backend, agent harness, data layer, model layer, latency budget |

---

This document describes the kodama system architecture in layers. Read [`00-overview.md`](00-overview.md) for the one-page version and [`02-product-surfaces.md`](02-product-surfaces.md) for what each surface has to do. This doc answers **how**.

## Layer map

```mermaid
flowchart TB
    subgraph L1 [1. Physical layer]
        Pot["Bonsai pot with signed NFC tag"]
    end
    subgraph L2 [2. Mobile app]
        App["Voice-first UI + reveal surface<br/>NFC, realtime client, optional Fast Talker"]
    end
    subgraph L3 [3. Realtime + API transport]
        RT["Realtime media gateway (WebRTC)"]
        Api["Request/response API (HTTP + gRPC)"]
    end
    subgraph L4 [4. Backend services]
        Auth["Auth + NFC verification"]
        Donation["Donation service"]
        Capture["Capture ingestion"]
        Pipeline["Processing pipeline"]
        Policy["Policy + safety"]
        Harness["Agent harness (gateway)"]
    end
    subgraph L5 [5. Agent harness]
        Loop["Turn loop (outer + inner)"]
        Ctx["Context assembly"]
        Tools["Tool registry + validation"]
        Mem["Session memory (working + full)"]
        Sub["Subagent coordinator"]
        Prov["Provenance binding"]
    end
    subgraph L6 [6. Data layer]
        MediaStore["MediaStore"]
        EvidenceStore["EvidenceStore"]
        VectorIndex["VectorIndex"]
        Graph["Graph (PKG)"]
        Relational["Relational"]
    end
    subgraph L7 [7. Model layer]
        SttClient["SttClient"]
        LlmClient["LlmClient"]
        TtsClient["TtsClient"]
        Embedder["Embedder"]
        VisionClient["VisionClient"]
    end

    L1 --> L2 --> L3 --> L4
    L4 --> L5
    L5 --> L6
    L5 --> L7
```

The rest of this document walks each layer.

## 1. Physical layer &mdash; the pot as key

The bonsai pot's only electronic component is a **signed NFC tag** embedded in its base or rim. No compute, no microphone, no camera, no power.

### Tag choice

- **Baseline: NTAG 424 DNA** (NFC Forum Type 2, with AES-CMAC-based message authentication code and a tap counter).
  - Each tap produces a unique `SUN` URL (Secure Unique NFC message) with a rolling counter and an AES-CMAC.
  - The backend verifies the MAC, checks the counter is monotonically increasing (replay defense), and maps the tag UID to a presence.
  - Anti-clone: a straight copy of a tap payload will fail counter validation on the second use.
  - Passive power from the phone &mdash; no battery in the pot.

### Binding a pot to a presence

- At donation onboarding, the donor (or our provisioning flow) associates a tag UID to a newly created `presence_id`.
- A single presence may be bound to multiple tags (a spare pot for a recipient across the world) &mdash; this is a policy decision captured per-family, not a technical limit.
- Tags can be revoked. A revoked tag's UID is on a deny list; taps are rejected.

### What the pot is not

- Not a speaker. Not a microphone. Not a camera. Not a GPU host. Not a sensor hub.
- Not required for retrieval to work at all. In development, an NFC simulator in the app substitutes for the physical tap. The physical object is an emotional and access-control anchor, not a technical dependency.

### Future extensions (non-MVP)

- A passive soil-moisture QR sticker or a Bluetooth-LE sensor might later let the presence "know" the tree needs water. Not in MVP.
- A local DGX Spark (or similar) might later take over model inference, co-located with the pot. The NFC-key architecture works unchanged in that world; the inference endpoints are just a shorter hop away.

## 2. Mobile app

### Platform decision

Listed as [ADR-001](05-open-decisions.md#adr-001-mobile-platform) in open decisions. Current recommendation: **Flutter** (reuses the team's prior Flutter experience from the `spirited` project, ships iOS and Android from one codebase, mature WebRTC and NFC plugin ecosystems). Final decision remains open pending a spike on iOS-native vs. Flutter audio latency.

### App responsibilities

```mermaid
flowchart LR
    NFC["NFC reader"]
    Auth["Auth / session manager"]
    RtClient["WebRTC client"]
    Voice["Voice UI<br/>(speaker, mic, VAD)"]
    Reveal["Reveal surface<br/>(photo / clip / transcript cards)"]
    Source["Source pane<br/>(provenance drill-down)"]
    Donor["Donation flows<br/>(questionnaire, interview, upload)"]
    Fast["Optional client Fast Talker<br/>(post-MVP)"]

    NFC --> Auth
    Auth --> RtClient
    RtClient --> Voice
    RtClient --> Reveal
    Voice --> Source
    Reveal --> Source
    Auth --> Donor
    RtClient --> Fast
```

Key modules:

- **NFC reader** &mdash; reads the signed tag, sends the payload to the backend for verification, receives a short-lived session token tied to `presence_id + recipient_id + device_id`.
- **WebRTC client** &mdash; carries the voice stream both ways, plus a data channel for control messages (VAD hints, reveal events, source pane requests).
- **Voice UI** &mdash; speaker/mic controls, visual indicator of agent state (listening / thinking / speaking), barge-in (user interrupts agent), push-to-talk option for noisy environments.
- **Reveal surface** &mdash; renders photo / clip / transcript cards sent by the agent over the data channel. Cards are referenced by `evidence_id`; media is streamed on-demand from `MediaStore` via signed URLs.
- **Source pane** &mdash; on-demand provenance drill-down for the last N assertions in the session. Each line has a "where is this from?" affordance.
- **Donation flows** &mdash; questionnaire forms, interview launcher, upload queue, consent review. Separate navigation stack from retrieval.

### What lives on the device vs. on the backend

| Concern | Device | Backend |
|---------|--------|---------|
| Raw audio stream | Yes (microphone) | Transits through transport, persisted only if the session is a recorded donation interview |
| Full donor corpus | No | Yes |
| Agent harness | No (see note) | Yes |
| Current session state | Ephemeral UI state | Authoritative |
| Cached reveal media | Short-term cache | Origin store |
| Consent decisions | Displayed | Authoritative, append-only |

**Note on the client-side Fast Talker.** VoiceAgentRAG puts the Fast Talker in-process with the conversation loop, reading a sub-millisecond FAISS cache. In a mobile/cloud topology, the Fast Talker most naturally lives *at the realtime-gateway / agent-harness edge* &mdash; not on the device &mdash; because the cache needs to read from the vector index, and the LLM still runs in the cloud. Running a Fast Talker *on device* would only help if the LLM also ran on device. This is captured as [ADR-005](05-open-decisions.md#adr-005-fast-talker-placement).

## 3. Realtime + API transport

Two transport channels, used for very different things:

### Realtime media (WebRTC)

- Primary channel for voice interaction during donation interviews and retrieval sessions.
- Managed via a media gateway: a WebRTC SFU or an orchestrator like LiveKit / Pipecat that handles the STT &rarr; agent &rarr; TTS plumbing.
- Carries:
  - Audio stream recipient &rarr; backend (for STT).
  - Audio stream backend &rarr; recipient (TTS output).
  - Data channel for control messages (reveal events, VAD hints, session metadata).
- Region-pinned to the same cloud region as the primary STT, LLM, and TTS endpoints. See [&sect;8 latency](#8-latency--parallelism-budget).

### Request / response (HTTPS, REST-ish / gRPC)

- Everything non-realtime: donation uploads, questionnaire submission, consent management, history browsing, account management, source pane queries.
- Payloads are typed (OpenAPI or protobuf). This is the boring, reliable half of the system.
- Upload channel supports **resumable uploads** (TUS or equivalent) so a dropped connection during a multi-hour in-person interview upload does not lose data.

### Why two transports and not one

- Realtime has hard latency and jitter requirements; it is a different networking posture than a REST API.
- Mixing them means voice frame handling contends with large uploads or long-poll queries on the same connection. We keep them separate so one can't starve the other.

## 4. Backend services &mdash; and why we need them

The user's explicit question: **do we need a backend?** Yes. Here is what it does and why none of it can reasonably live on the phone:

### Auth + NFC verification

- **Why backend:** the NFC tag's AES-CMAC must be verified with a key that cannot be on the phone (a phone with the key could forge any tap). The counter must also be tracked server-side to detect replays.
- **What it does:** accepts a tap payload, verifies MAC, checks counter, maps UID to presence, evaluates per-recipient access policy, issues a short-lived session token.

### Donation service

- **Why backend:** manages questionnaire state across sessions and devices; hosts the interviewer agent (which is itself backend-side); coordinates consent records; gates evidence staging.
- **What it does:** owns `donor`, `questionnaire_run`, `interview_session`, `evidence_stage`, `consent_record` entities. Provides the realtime interviewer agent endpoint and the upload endpoints.

### Capture ingestion

- **Why backend:** multi-track A/V uploads are large and must land in object storage without transiting the app server's memory. Requires signed upload URLs, chunked uploads, checksums, and post-upload verification.
- **What it does:** issues signed upload URLs, accepts webhooks on upload completion, validates integrity, moves artifacts from staging to raw storage, enqueues processing jobs.

### Processing pipeline

- **Why backend:** transcription, diarization, embedding, and graph extraction need GPU / managed services, hours of wall-clock time for long sources, and retry-safe queueing. None of this can or should run on a phone.
- **What it does:** orchestrates the stages defined in [`02-product-surfaces.md` &sect;Processing](02-product-surfaces.md#pipeline-stages). Writes into `EvidenceStore`, `VectorIndex`, `Graph`.

### Agent harness (gateway)

- **Why backend:** the harness owns provenance binding, policy enforcement, tool execution, and the authoritative session transcript. If the agent ran on the phone, a compromised or modified client could bypass the "no citation, no output" constraint &mdash; unacceptable.
- **What it does:** hosts the retrieval agent instance per active session, runs the Fast Talker / Slow Thinker split, executes tools, streams responses back through the realtime gateway.

### Policy + safety

- **Why backend:** rate limits and dependency detection are cross-session and cross-device. A recipient talking to their presence for three hours on their phone and another hour on a tablet must be detected as one person. That requires server-side state.
- **What it does:** tracks session history per recipient, enforces rate limits, evaluates dependency-detection heuristics, gates generative output against content policies, runs the retirement/fade lifecycle state machine.

### Observability, billing, consent audit

- **Why backend:** auditable history of consents and retentions is a regulatory and product requirement. Billing for extended-life top-ups (per `product-vision.md`) needs a source of truth.
- **What it does:** append-only audit log, metering, billing integration, dashboards for operators.

### Backend shape (services or modules?)

For MVP we use a **one Go module, three Deployments** shape (ADR-010 default): `cmd/api`, `cmd/agent-worker`, and `cmd/pipeline-worker` are compiled from the same Go module and share internal packages, but run as separate Kubernetes Deployments with independent autoscaling rules on GKE. This is:

- **Faster to iterate** during the phase where module boundaries are not yet proven.
- **Easier to keep latency tight** &mdash; cross-module calls within the same binary are function calls, not network hops.
- **Independently scalable** from day one &mdash; realtime workers, pipeline workers, and the API server each scale on their own axis.

The backend language is Go (ADR-102). Python sidecars are used only for ML-heavy preprocessing steps where no mature Go SDK exists; they are exposed to the Go workers via gRPC.

Future splitting into separate Go modules / services happens along proven boundaries, not imagined ones.

## 5. Agent harness

The agent harness is the heart of the product. It is a **from-scratch, narrowly-targeted** framework &mdash; see [`01-references.md` &sect;5](01-references.md#5-why-we-build-from-scratch) for why.

### Core loop (outer + inner, per OpenClaw's dual-loop insight)

```mermaid
flowchart TB
    Turn["Turn arrives<br/>(user utterance / event)"]
    Outer["Outer loop<br/>select next task"]
    Inner["Inner loop<br/>execute task"]
    Tool{"Tool call?"}
    Exec["Validate + policy-gate + execute"]
    Result["Append result to transcript"]
    Stream["Stream tokens to TTS + UI"]
    Persist["Persist transcript, update working memory"]

    Turn --> Outer --> Inner --> Tool
    Tool -- yes --> Exec --> Result --> Inner
    Tool -- no --> Stream --> Persist
```

The **outer loop** decides what the agent is trying to do on this turn (respond to the user, follow up on an earlier thread, surface a reveal, gracefully end the session). The **inner loop** executes one task to completion, generally a streaming LLM call with interleaved tool calls. Separating them keeps "what next" out of "how to finish this one" and shrinks the blast radius of a single bad reasoning step.

### Seven components (the Raschka six + provenance)

| # | Component | Kodama specifics |
|---|-----------|------------------|
| 1 | Live Presence Context | Presence summary, recipient profile, consent state, lifecycle state, last N session summaries. Assembled lazily (only what's relevant) and cached. |
| 2 | Prompt Shape and Cache Reuse | Stable prefix = system persona + tool schemas + presence-level summary. Churning tail = recent turns + current retrieval payload + user utterance. Prompt caching is mandatory on providers that support it. |
| 3 | Structured Tools | `retrieve_evidence`, `cite`, `show_on_screen`, `abstain`, `read_room`, `escalate_to_human`, `summarize_session`, `mark_sensitive`. Each has a JSON Schema, an approval policy, and an audit record. |
| 4 | Context Reduction | Clipping of long retrieval payloads, deduplication of repeated evidence reads within a session, older-turn summarization with recency weighting. |
| 5 | Structured Session Memory | Working memory (per turn, distilled) + full transcript (durable, searchable, FTS5). Post-session, a summary is written into the presence-level summary. |
| 6 | Bounded Subagents | Slow Thinker (prefetch), PKG writer (processing), emotion reader (real-time voice tone), interviewer (donation). Each with an iteration budget shared with its parent. |
| 7 | Provenance-bound Generation | No assertion without a `cite(evidence_id)` tool call in the same inner-loop iteration. Uncited prose is rejected at the harness boundary; the agent must either cite or emit `abstain`. |

### Tool registry

Every tool is registered declaratively:

```
name: retrieve_evidence
description: Search the evidence store for material supporting a claim or question.
input_schema: { query, modality_preference, max_results, recency_weight }
output_schema: { results: [{ evidence_id, excerpt, media_ref, confidence }] }
policy: { requires_session: true, requires_consent_ok: true, rate_limit: 20/turn }
audit: log_input + log_output
```

Same shape for all tools. The harness's only "freedom" in how tools work is that validated tools execute; everything else is declarative.

### Fast Talker / Slow Thinker split

On each user utterance:

- The **Fast Talker** runs the hot path. It checks the in-process semantic cache (FAISS or pgvector-in-memory), builds the prompt, calls the LLM, streams tokens to TTS. If it gets a cache hit, the retrieval step is sub-millisecond.
- In parallel, the **Slow Thinker** (a lightweight LLM call with a cheaper model) predicts 3&ndash;5 likely next-turn topics from the conversation context, pre-retrieves evidence for each, and warms the cache for the *next* user utterance.
- On cache miss, the Fast Talker falls back to the full vector/graph retrieval pipeline and emits a priority event so the Slow Thinker can catch up.

Both agents share one transcript but have separate iteration budgets and separate LLM clients (potentially different models: a fast, latency-optimized model for Fast Talker; a cheaper, slower model for Slow Thinker).

### Lane queues (per OpenClaw)

Each session has a primary serial lane for the Fast Talker turn. Additional lanes for: Slow Thinker prefetch (parallel, bounded), PKG-write back (background, not on the hot path), cron-style presence-level background work (e.g. summary rollups). Serial-by-default prevents race conditions in the transcript; explicit parallel lanes opt in where they are safe.

### Provenance binding (kodama-specific)

The LLM cannot emit free-text assertions directly to the user. It emits a stream where text tokens must be preceded, within the same inner-loop iteration, by a `cite(evidence_id)` tool call whose evidence is currently in the retrieval payload. The harness verifies this as tokens stream. If the model drifts into uncited assertion, the harness intercepts, injects a "you must cite or abstain" correction, and rolls back the TTS stream to the last citation boundary.

In practice this is enforced as a small grammar / state machine on top of the streaming output, plus a tool-calling discipline in the system prompt.

## 6. Data layer &mdash; pluggable interfaces

The agent harness never talks to a concrete database. It talks to five interfaces.

### `MediaStore`

- Raw audio, video, images, documents.
- Operations: `put`, `get_signed_url`, `range_read`, `delete` (soft), `mark_revoked`.
- MVP: S3 or GCS bucket with KMS-managed encryption.
- Later: a local mount on the DGX Spark. The interface does not change.

### `EvidenceStore`

- Transcripts, chunks, per-chunk metadata (speaker, timestamps, emotion tags, consent id, processing lineage).
- Operations: `put_chunk`, `get_chunk`, `search_fts`, `get_range`, `list_for_media`.
- MVP: Postgres with full-text search.

### `VectorIndex`

- Dense embeddings for text, audio, and image chunks. Cross-modal.
- Operations: `upsert`, `search(query_vec, k, filter)`, `delete_by_evidence_id`.
- MVP candidate: pgvector (co-located with `EvidenceStore`) or Qdrant Cloud. See [ADR-004](05-open-decisions.md#adr-004-vector-db).

### `Graph` (Personal Knowledge Graph)

- Entities, relations, hyperedges, temporal qualifiers.
- Operations: `upsert_entity`, `upsert_edge`, `traverse(start, predicate_filter, depth)`, `resolve_entity`, `merge_entities`.
- MVP candidate: Postgres with recursive CTEs for traversal, or a dedicated graph DB (Neo4j / Memgraph) if the Postgres approach blows up. Start simple.

### `Relational`

- Users, recipients, presences, consent records, session logs, audit trail, billing.
- Postgres.

### One database instance or many?

MVP: one Postgres instance with multiple schemas (relational, evidence, pgvector extension, graph tables). Co-location keeps joins cheap and cross-store transactions easy. The *interfaces* are separated so that splitting them into separate stores later is a wiring change, not a code change.

### Encryption, retention, revocation

- All artifacts encrypted at rest.
- Per-tenant (per-presence) key derivation so a presence's material can be cryptographically erased on retirement.
- Revocation of consent triggers: hide from `EvidenceStore` reads, `delete_by_evidence_id` from `VectorIndex`, remove derived graph facts (recording the dispute), keep the raw file in `MediaStore` in a revoked state for the legal retention window, then hard-delete.

## 7. Model layer &mdash; pluggable interfaces

Like the data layer, the agent harness never calls a provider SDK directly. Five interfaces.

### `SttClient`

- Streaming speech-to-text with end-of-turn detection.
- Operations: `open_stream`, `push_audio`, `events()` &rarr; `{ partial, final, end_of_turn }`.
- MVP: Deepgram (streaming, low P50 TTFP, Flux-style end-of-turn detection). Later: self-hosted Whisper for on-prem.

### `LlmClient`

- Streaming LLM with tool calling.
- Operations: `chat(messages, tools, stream=True)` &rarr; event stream of `{ token, tool_call, done }`.
- Abstracts over three provider shapes (OpenAI chat-completions, OpenAI Responses, Anthropic Messages) &mdash; per Hermes's approach.
- MVP: one primary provider, with at least one fallback. Provider router allows per-agent-persona model selection (the Fast Talker may use a different model from the Slow Thinker from the Interviewer).

### `TtsClient`

- Streaming text-to-speech.
- Operations: `open_stream(voice_id)`, `push_text`, `events()` &rarr; `{ audio_chunk, done }`.
- MVP: ElevenLabs (streaming, voice cloning gated by consent per [ADR-006](05-open-decisions.md#adr-006-voice-cloning-gate)). Later: Piper or F5-TTS for local.
- Voice cloning is the donor's actual voice only after an explicit consent gate; the default voice for MVP is a warm neutral voice (not the donor's) until the gate is satisfied.

### `Embedder`

- Text / audio / image embeddings, shared space.
- Operations: `embed_text`, `embed_audio`, `embed_image`.
- MVP: a hosted embedding service with cross-modal support (one of the OpenAI / Cohere / Voyage / Nomic options; choice deferred to the tech-stack doc).

### `VisionClient`

- On-demand vision for "look at this photo" during retrieval or processing.
- Operations: `describe(image)`, `answer(image, question)`, `detect_faces(image)`.
- MVP: GPT-4o-mini-vision or Gemini Flash, whichever is closest to our primary-region `LlmClient` endpoint (shared RTT matters).

### Provider failure handling

- Retry with jitter, then fall back to the secondary provider on a per-`LlmClient`-call basis.
- Tight timeouts on the hot path (if the LLM doesn't TTFT within 1.5&times; the budgeted TTFT, we interrupt and try the fallback or surface a graceful "let me take a moment" to the user).
- All failures are logged with enough context to reproduce.

## 8. Latency + parallelism budget

### End-to-end budget (warm cache)

| Stage | Budget (P50) | Who is on the hot path |
|-------|--------------|------------------------|
| Audio upstream (WebRTC) | &lt;50 ms | Transport |
| STT first partial | ~150 ms | `SttClient` |
| End-of-turn signal | ~200 ms | `SttClient` |
| Retrieval (warm cache) | &lt;5 ms | In-process FAISS/pgvector |
| Prompt assembly | &lt;20 ms | Harness |
| LLM TTFT | ~300 ms | `LlmClient` |
| First tool call resolution (if any) | &lt;50 ms | Harness |
| TTS TTFA | ~200 ms | `TtsClient` |
| Audio downstream (WebRTC) | &lt;50 ms | Transport |
| **End-to-end perceived** | **&lt;1 s** | |

On cold cache (first turn of a session), retrieval falls back to the full pipeline: embedding the query (~30 ms), vector search (~50&ndash;150 ms), optional graph walk (~50 ms), RRF fusion (~5 ms). This pushes the first turn to ~1.3&ndash;1.5 s. Acceptable for the first turn; unacceptable as the steady state.

### Parallelism map

```mermaid
sequenceDiagram
    participant User
    participant STT
    participant Fast as Fast Talker
    participant LLM
    participant TTS
    participant Slow as Slow Thinker
    participant Idx as Vector + PKG

    User->>STT: speaking
    activate STT
    STT->>Fast: first partial
    Fast->>Fast: check in-process cache
    Note over Fast: cache hit &rarr; skip index
    User->>STT: end of turn
    STT->>Fast: final
    deactivate STT
    Fast->>LLM: stream chat(messages, tools)
    activate LLM
    LLM-->>TTS: first sentence
    activate TTS
    TTS-->>User: first audio
    par Slow Thinker (parallel)
        Fast->>Slow: conversation context
        Slow->>LLM: predict next topics
        Slow->>Idx: prefetch for predicted topics
        Idx-->>Slow: results
        Slow->>Fast: warm cache for next turn
    end
    LLM-->>TTS: continued tokens
    TTS-->>User: continued audio
    deactivate LLM
    deactivate TTS
```

Key parallelisms:

1. **STT streams partials** while the user is still speaking; the Fast Talker can start prompt assembly as soon as a stable partial arrives (optimistic prefill, cancelled on revision).
2. **LLM streams to TTS by sentence**. First audio goes out as soon as the first complete sentence is ready, not when the full response is done.
3. **Slow Thinker runs during the agent's spoken response**. By the time the recipient speaks again, the cache is warm for the next topic.
4. **Prefetch tools run off the hot path** and never block TTS output.

### Region colocation

All hot-path components &mdash; realtime gateway, agent-harness worker, `SttClient`, `LlmClient`, `TtsClient`, `VectorIndex`, `EvidenceStore` &mdash; deploy in one primary region, with inter-component RTT &lt;10 ms. See [ADR-003](05-open-decisions.md#adr-003-primary-llm-provider--region). Global clients connect via the realtime gateway's nearest edge; the 50 ms WebRTC transport budget absorbs the user-to-edge hop.

### What we do not optimize for (MVP)

- **Offline retrieval.** The app without network is a "sorry, I need a connection" screen. Acceptable for MVP; a post-MVP offline cache is conceivable but not a priority.
- **Sub-500 ms TTFA.** The research literature shows this is achievable (Groq-hosted Llama 3, hyper-fast TTS) but only by sacrificing model quality. We target 700&ndash;900 ms P50 at higher model quality, not 500 ms at worse quality.
- **Multi-region active-active.** One primary region for MVP. Disaster recovery is backup + rebuild.

## 9. Security and privacy boundaries

A brief enumeration &mdash; full threat model lives in a future security doc.

- **Transport:** TLS 1.3 for HTTPS, DTLS-SRTP for WebRTC.
- **Auth:** short-lived session tokens tied to `presence:recipient:device`, rotated per session. Tokens never stored at rest on the device beyond the session's life.
- **At rest:** all donor media encrypted with per-presence data keys, wrapped by a KMS master key.
- **Key erasure:** presence retirement destroys the per-presence data key; encrypted material is then cryptographically unreadable even if restore-from-backup recovers the ciphertext. This is stronger than "deletion" for our retention promises.
- **Access scoping:** every `EvidenceStore` and `VectorIndex` query is scoped to `presence_id` and checked against the session's access policy; this is enforced in the data-layer interface, not trusted to the caller.
- **PII handling:** donor-identifying fields (legal name, DOB, addresses) are stored separately from evidence and redacted in logs by default.
- **Audit:** all tool calls, all consent changes, all retrieval queries are logged with enough detail to reconstruct a session.

## 10. Deployment topology (MVP)

```mermaid
flowchart LR
    Users["Recipients + donors<br/>(global)"]
    Edge["Global WebRTC edge<br/>(LiveKit TURN / STUN PoPs)"]
    subgraph GKE [GKE - primary GCP region]
        subgraph AutopilotPool [Autopilot pods]
            Api["API server<br/>(cmd/api)"]
            PipeWorkers["Pipeline workers<br/>(cmd/pipeline-worker)"]
        end
        subgraph RealtimePool ["Dedicated node pool (n2-standard-4)"]
            RtWorkers["LiveKit SFU workers"]
            AgentWorkers["Agent harness workers<br/>(cmd/agent-worker)"]
        end
        subgraph GpuPool ["GPU node pool (g2-standard-4, min 0)"]
            GpuSidecar["ML sidecars / vLLM<br/>(future)"]
        end
        Nats["NATS JetStream"]
        KMS["Cloud KMS<br/>per-presence data keys"]
        SM["Secret Manager"]
    end
    subgraph GCPManaged [GCP managed services]
        DB["Cloud SQL Postgres 16<br/>pgvector + pg_search"]
        Gcs["GCS buckets<br/>raw media"]
        Firebase["Firebase Auth"]
        OTel["Cloud Operations<br/>(OTel destination)"]
    end
    subgraph VertexAI [Vertex AI - same region]
        Stt["Deepgram STT<br/>(or Gemini Live audio-in)"]
        Llm["Gemini LLM"]
        Emb["Embeddings"]
    end
    subgraph ExtSaaS [External SaaS]
        Tts["ElevenLabs TTS"]
    end

    Users --> Edge
    Edge <--> RtWorkers
    Users --> Api
    RtWorkers <--> AgentWorkers
    AgentWorkers <--> DB
    AgentWorkers <--> Gcs
    AgentWorkers <--> Nats
    AgentWorkers <--> Stt
    AgentWorkers <--> Llm
    AgentWorkers <--> Tts
    AgentWorkers <--> KMS
    Api <--> DB
    Api <--> Nats
    Api <--> Firebase
    Nats <--> PipeWorkers
    PipeWorkers <--> DB
    PipeWorkers <--> Gcs
    PipeWorkers <--> Stt
    PipeWorkers <--> Llm
    PipeWorkers <--> Emb
    Api --> OTel
    AgentWorkers --> OTel
    PipeWorkers --> OTel
    SM --> AgentWorkers
    SM --> Api
```

- **GCP region** is deferred to ADR-003 &mdash; the LLM endpoint anchors the choice; `europe-west4` (Netherlands) for EU-first donors, `us-central1` for US-first. Everything co-locates in one region.
- **One primary region** for MVP. LiveKit TURN / STUN PoPs handle the global user-to-region first hop.
- **Containers orchestrated by GKE Autopilot + dedicated node pools** (ADR-101). Autopilot manages stateless pods; the dedicated `n2-standard-4` pool gives realtime workers stable scheduling; the GPU pool (`g2-standard-4`, min 0) is provisioned but empty for MVP.
- **NATS JetStream** runs as a StatefulSet on the dedicated node pool (or Autopilot for small deployments); same binary as the local dev environment.
- **Cloud KMS + Secret Manager** accessed via Workload Identity &mdash; no long-lived credentials in the cluster.

## Next

- [`04-tech-stack-options.md`](04-tech-stack-options.md) turns these interfaces into concrete concrete vendor / library choices with trade-offs.
- [`05-open-decisions.md`](05-open-decisions.md) tracks the calls still to make.
