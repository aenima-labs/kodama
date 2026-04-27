# Kodama &mdash; Open Decisions (ADR backlog)

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-24 | Anton  | Initial ADR backlog derived from architecture + stack docs |

---

This document tracks architectural decisions that **meaningfully change the plan** and that we have not locked in yet. Each entry will later become an accepted Architecture Decision Record (ADR) in a dedicated folder once decided. Until then, the recommendations in the architecture and stack docs are *defaults, not commitments*.

Format per entry:

- **Status:** Open / Proposed / Decided
- **Context:** what forces the decision
- **Options:** at least two
- **Default:** the recommendation carried in other docs if the ADR is not yet decided
- **Open questions:** what we need to know to close it
- **Impact if delayed:** what breaks or gets expensive

## ADR-001 &mdash; Mobile platform

- **Status:** Open
- **Context:** The mobile app is the sole client for both donation and retrieval. Choice drives audio-latency ceiling, NFC integration cost, deployment velocity, and engineering hiring.
- **Options:**
  1. **Flutter** &mdash; single codebase iOS + Android, leverages prior team experience on the `spirited` project.
  2. **iOS-native (Swift/SwiftUI)** &mdash; lowest audio latency, cleanest NFC and CallKit integration, but iOS-only at MVP.
  3. **React Native** &mdash; shared TS with a potential web companion later.
- **Default (per [`04-tech-stack-options.md`](04-tech-stack-options.md#mobile-app-platform)):** Flutter.
- **Open questions:**
  - Measured P50 audio latency on Flutter vs. iOS-native in our real pipeline (needs a spike).
  - Android launch timeline &mdash; if iOS-only for first 12 months is acceptable, Swift becomes viable.
  - Team hiring plans: a Flutter-heavy team vs. an iOS-heavy team.
- **Impact if delayed:** blocks serious UI prototyping. Low-fi prototypes can proceed on either stack, but real voice-loop work needs the choice made.

## ADR-002 &mdash; Realtime transport + orchestrator

- **Status:** Open
- **Context:** We need streaming WebRTC + STT/TTS plumbing. Every option is opinionated about how the agent loop connects. We want to keep the loop ours.
- **Options:**
  1. **LiveKit** (cloud or self-hosted) &mdash; transport + media pipelines, our harness adapts via `SttClient`/`TtsClient`.
  2. **Pipecat** &mdash; Python-native frame pipeline, tighter fit to Python backend, smaller community.
  3. **Daily + custom orchestration** &mdash; transport only, everything else us.
  4. **OpenAI Realtime API** &mdash; single provider, lower flexibility, loses the cascaded-streaming seams.
- **Default:** LiveKit (cloud first, self-host option later).
- **Open questions:**
  - Does LiveKit's client SDK expose enough low-level hooks for our barge-in and provenance-streaming needs?
  - Cost at expected donation-session duration + retrieval-session frequency.
  - Ability to run LiveKit co-located with the primary LLM endpoint.
- **Impact if delayed:** keeps the mobile app stubbed against a mock voice pipeline; full E2E voice work cannot start.

## ADR-003 &mdash; Primary LLM provider + region

- **Status:** Open
- **Context:** Per the voice-latency literature, the orchestrator, STT, LLM, and TTS endpoints must sit within ~10 ms of each other. The *primary LLM* is the anchor; everything else co-locates. This is also the most exposed dependency (pricing, rate limits, content policy surprises).
- **Options:**
  1. **OpenAI, `us-east-1`** &mdash; strongest tool calling today, widest model selection.
  2. **Anthropic, `us-east-1`** &mdash; strong reasoning, excellent prompt caching.
  3. **Google Gemini, `us-central1` or `europe-west1`** &mdash; good multilingual, close to EU users.
  4. **Router with automatic failover across 2&ndash;3 providers.**
- **Default:** provider router with a single primary (tbd) and a hot failover, region pinned to the primary.
- **Open questions:**
  - Which provider has tool-calling streaming ergonomics that play well with our provenance-binding enforcement?
  - Data-processing / GDPR posture for EU donors &mdash; does that push us to a specific region?
  - Price-per-minute-of-conversation at MVP projected usage.
- **Impact if delayed:** keeps the region choice open, which keeps every other infra choice provisional.

## ADR-004 &mdash; Vector DB

- **Status:** Open
- **Context:** The `VectorIndex` interface is stable; the concrete impl is not. Choice drives operability, retrieval quality, and per-query latency.
- **Options:**
  1. **Postgres + pgvector** (co-located with `EvidenceStore`, `Relational`) &mdash; one DB to run, cheap joins, proven for our scale.
  2. **Qdrant Cloud** &mdash; best-in-class filtering + hybrid search, extra service.
  3. **Weaviate** &mdash; schema-first, good hybrid.
  4. **Self-hosted Qdrant** &mdash; on ops but no vendor.
- **Default:** pgvector.
- **Open questions:**
  - Measured recall@k on a sample donor corpus with pgvector HNSW index tuning.
  - Query latency under concurrent retrievals from ~dozen parallel sessions.
  - Operational cost of a separate vector service vs. the engineer-time cost of scaling pgvector.
- **Impact if delayed:** low. pgvector is a safe default and the swap later is well-trodden.

## ADR-005 &mdash; Fast Talker placement

- **Status:** Open
- **Context:** VoiceAgentRAG's dual-agent pattern assumes the Fast Talker lives in-process with the conversation loop and reads a sub-ms FAISS cache. In a cloud architecture the natural home is the *backend agent-harness worker*, because the LLM is in the cloud. An on-device Fast Talker would only help if the LLM were also on device.
- **Options:**
  1. **Backend-hosted Fast Talker only.** Cache warmed by Slow Thinker on the same worker or a nearby process. All LLM calls remain backend.
  2. **Hybrid** &mdash; a small on-device cache for "known hot" evidence (e.g. frequently referenced photos, key facts) surfaces instantly in the UI (reveal cards), but the LLM still runs backend.
  3. **On-device agent loop with a local small model (non-MVP).** A post-MVP option pending a local-model decision.
- **Default:** option 1 for MVP.
- **Open questions:**
  - Does the hybrid (option 2) give measurable perceived-latency wins for the reveal surface without adding material complexity?
  - Is a "pre-cached reveal package" worth shipping down to the device at session start?
- **Impact if delayed:** low. Option 1 is a clean default.

## ADR-006 &mdash; Voice cloning gate

- **Status:** Open
- **Context:** ElevenLabs (and others) make it trivial to clone the donor's voice. Doing so changes the product's emotional contract and has direct regulatory exposure. This is both a product-ethics decision (per `product-principles-questions.md` &sect;2.3, &sect;4.4) and a technical decision about when to enable voice cloning in the pipeline.
- **Options:**
  1. **Never clone the donor's voice for MVP.** Use a warm, neutral, consistent default voice. The donor's actual voice is available only as direct quotes via the `show_on_screen` audio clip reveal.
  2. **Opt-in voice clone after a separate, explicit consent flow** on top of the standard donation consent. Recording thresholds (minutes of clean audio), disclosure labels, and revocation all gated.
  3. **Default to cloned voice once the donor consents.** Maximum fidelity; maximum regulatory and uncanny-valley exposure.
- **Default:** option 1 for MVP launch, option 2 gated-on feature immediately post-MVP once the consent flow is reviewed.
- **Open questions:**
  - Regulatory / EU AI Act classification implications of the cloned vs. non-cloned voice path.
  - How the recipient experience is affected by the consistent neutral voice (user research needed).
  - Whether the "actual donor voice as direct quotes only" compromise actually plays well emotionally.
- **Impact if delayed:** low if we default to neutral voice. The feature doesn't block MVP.

## ADR-007 &mdash; Fading-presence lifecycle mechanics

- **Status:** Open
- **Context:** Per `product-vision.md`, the presence fades over time &mdash; this is a core design principle. Implementation has several plausible shapes with different implications.
- **Options:**
  1. **Prompt-level attenuation.** The system prompt's presence-summary gets shorter and looser over time. Retrieval still works, but generation is instructed to be terser, less certain, more "memory-like." No data is destroyed.
  2. **Data decay.** Evidence ages out of the vector index (but not the raw store). Older, less-accessed material drops first. Destructive but restorable.
  3. **Hybrid.** Prompt attenuation for the first phase (years 1&ndash;3), data decay for the later phase. At the final phase, only a small curated "final letter" remains.
  4. **Seasonal / calendar-driven.** Retirement accelerates on specific anniversary events (per family choice).
- **Default:** option 1 for MVP (minimum viable fade). Option 3 becomes the target once the product has a track record.
- **Open questions:**
  - What families actually want (user research).
  - Whether option 2's destructiveness is acceptable without recipient warning.
  - How the agent communicates that it is fading &mdash; does it acknowledge it in-character? (`product-principles-questions.md` &sect;3.2)
- **Impact if delayed:** low for MVP if option 1 is the default. But the answer changes the data-layer retention story, so it should be firm by month 6.

## ADR-008 &mdash; Consent model implementation

- **Status:** Open
- **Context:** The consent architecture from `product-principles-questions.md` &sect;1 is rich (lifetime donor consent, contemporaneous capacity, recipient consent, minors, revocation). We need to decide how it is *modeled* in the data layer without re-litigating the ethics positions.
- **Options:**
  1. **Per-artifact consent manifest,** with a revocation stream of events that flags artifacts as excluded without deleting them from raw storage.
  2. **Consent group per session** &mdash; simpler, coarser.
  3. **Tiered consent** &mdash; standard + voice-cloning + video-quoting + minors-facing, each separately togglable.
- **Default:** option 1 with option 3 layered on (per-artifact + tiered). Each artifact has a consent manifest; the manifest has standard and tiered flags.
- **Open questions:**
  - Does per-artifact granularity scale (donors tagging hundreds of items)? A good default + bulk edit UI may be sufficient.
  - Legal hold: retention windows for revoked items (jurisdiction-dependent).
- **Impact if delayed:** blocks the donation-surface implementation sooner than others. Should be closed early.

## ADR-009 &mdash; Recipient correction model

- **Status:** Open
- **Context:** `product-principles-questions.md` &sect;4.6 flags the Ship-of-Theseus problem for recipient corrections. Our architecture proposes "corrections are audited, unedited original stays in the evidence store." We need to decide the exact flow.
- **Options:**
  1. **Corrections as disputes.** Recipient correction becomes a logged event, visible to other recipients (or the donor, if alive), but does not silently overwrite the evidence.
  2. **Corrections as donor-only actions.** Recipients can flag; only the donor (alive) can alter.
  3. **Family-consensus corrections.** Multiple recipients must agree.
- **Default:** option 1.
- **Open questions:**
  - UX of "disputed fact" in the retrieval surface &mdash; how does the agent talk about it?
  - Whether disputes ever close, or live forever.
- **Impact if delayed:** medium. The data model has to support whatever we pick; we can ship option 1 and evolve.

## ADR-010 &mdash; Backend modular monolith vs. service split

- **Status:** Open
- **Context:** [`03-architecture.md` &sect;4](03-architecture.md#backend-shape-services-or-modules) proposes a modular monolith for MVP, with an opinionated path to splitting later. But the agent harness workers are long-lived WebRTC-attached processes, and processing workers are GPU-heavy. These want separation.
- **Options:**
  1. **One deployable + two worker pools** (API, agent-harness workers, processing workers). Still monolithic-ish.
  2. **Fully modular monolith** &mdash; one binary, all roles in one process, scaled horizontally.
  3. **Pre-emptive service split** &mdash; API, donation, retrieval, processing, policy as separate services.
- **Default:** option 1.
- **Open questions:**
  - Whether the agent-harness workers genuinely need their own horizontal scaling axis distinct from the API server from day one.
  - Ops budget for running 3+ separate services at MVP.
- **Impact if delayed:** low. Option 1 scales a long way.

## ADR-011 &mdash; Multi-track capture ingest format

- **Status:** Open
- **Context:** In-person donation sessions produce 2&ndash;4 camera tracks + 2&ndash;4 microphone tracks, each 1&ndash;2 hours per session, potentially tens of GBs per session. How does this get from the studio to our backend?
- **Options:**
  1. **Post-session upload** via TUS resumable uploads from a studio laptop.
  2. **Live RTMP / SRT push** to a media server during recording.
  3. **Offline shipping** (physical SSD) for very large sessions.
- **Default:** option 1 for MVP; option 2 is a later enhancement.
- **Open questions:**
  - Reliable egress bandwidth at typical studio locations.
  - Whether the donor or a family member is present at upload time (affects whose network is used).
- **Impact if delayed:** low; uploading is a solved problem and the default works.

## ADR-012 &mdash; Observability vendor

- **Status:** Open
- **Context:** OpenTelemetry is the emission protocol; the backend is a choice.
- **Options:** Grafana Cloud / Honeycomb / Datadog / self-hosted.
- **Default:** Grafana Cloud for MVP.
- **Open questions:** operational cost at expected volume; privacy posture of the backend vendor (we emit metadata, never raw donor content).
- **Impact if delayed:** none &mdash; swap is cheap because we standardize on OTel.

## Summary table (priority order for closing)

| Priority | ADR | Reason |
|----------|-----|--------|
| P0 (close this month) | ADR-001 Mobile platform, ADR-003 LLM provider/region, ADR-008 Consent model | Blocks serious app, backend, and donation-surface work. |
| P1 (close within 2 months) | ADR-002 Transport, ADR-010 Backend shape | Blocks end-to-end voice work and deployment topology. |
| P2 (close within 3 months) | ADR-004 Vector DB, ADR-005 Fast Talker placement, ADR-006 Voice cloning gate | Defaults are safe; refinement based on measurements. |
| P3 (close within 6 months) | ADR-007 Fade mechanics, ADR-009 Corrections, ADR-011 Capture ingest, ADR-012 Observability | Either deeply product-dependent or cheap to swap. |

Once decided, each ADR moves to `kodama/docs/adr/` as an accepted record, this doc links forward, and the relevant "Default" call-outs in other docs are updated.
