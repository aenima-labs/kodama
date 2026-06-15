# Kodama &mdash; Open Decisions (ADR backlog)

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-27
> **Version:** 2.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 2.0     | 2026-04-27 | Anton  | Mark ADR-001 Decided; add ADR-100/101/102/103 (GCP, GKE, Go, cascade); refresh ADR-002/003/004/012 defaults |
| 1.0     | 2026-04-24 | Anton  | Initial ADR backlog derived from architecture + stack docs |

---

This document tracks architectural decisions that **meaningfully change the plan**. Entries marked **Decided** are locked; their full context is kept here for the record. Entries marked **Open** still need resolution.

Format per entry:

- **Status:** Open / Decided
- **Context:** what forces the decision
- **Decision / Options:** what was chosen, or the live options
- **Rationale:** why (for decided entries) or open questions (for open entries)
- **Impact if delayed:** what breaks or gets expensive (for open entries)

---

## Decided ADRs

### ADR-001 &mdash; Mobile platform

- **Status:** **Decided &mdash; Flutter**
- **Context:** The mobile app is the sole client for both donation and retrieval. Choice drives audio-latency ceiling, NFC integration cost, deployment velocity, and engineering hiring.
- **Decision:** Flutter &mdash; single codebase iOS + Android, leverages prior team experience on the `spirited` project; `flutter_webrtc` and `flutter_nfc_kit` mature; Dart isolates handle audio.
- **Rationale:** Existing team skill, both platforms from one codebase, mature realtime + NFC ecosystem. Audio latency is confirmed with a spike on the real pipeline before full-stack voice work begins.
- **Date decided:** 2026-04-27

---

### ADR-100 &mdash; Primary cloud provider

- **Status:** **Decided &mdash; GCP**
- **Context:** MVP needs a cloud home. Choice drives every downstream infra decision: Kubernetes flavor, managed database, object storage, model endpoints, KMS, IAM.
- **Decision:** Google Cloud Platform.
- **Rationale:** Vertex AI provides the GCP-native path to Gemini + Gemma; Cloud SQL + pgvector + pg_search run natively; Firebase Auth and Cloud KMS integrate via Workload Identity from GKE; single-cloud reduces the number of control planes. Region TBD by ADR-003 (co-locate with LLM endpoint).
- **Date decided:** 2026-04-27

---

### ADR-101 &mdash; Container orchestration

- **Status:** **Decided &mdash; GKE Autopilot + dedicated node pools**
- **Context:** The system has at least three distinct scaling axes: stateless API/pipeline pods, long-lived WebRTC / agent-harness processes, and (future) GPU inference. Each has different autoscaling, networking, and resource requirements.
- **Decision:** GKE Autopilot for stateless pods (API server, pipeline workers); a dedicated `n2-standard-4` standard node pool (min 1, max 10) for realtime-gateway and agent-harness workers (long-lived, need stable UDP ports); a GPU node pool (`g2-standard-4`, min 0, max 4) reserved but empty for MVP and activated for Gemma / vLLM experiments.
- **Rationale:** GKE is the managed Kubernetes offering on GCP. Autopilot eliminates node-level ops for pods that can tolerate scheduling latency. Dedicated node pools give the realtime workers stable scheduling without competing with pipeline batch work. The GPU pool is provisioned-but-empty so we can activate self-hosted model experiments without cluster changes.
- **Date decided:** 2026-04-27

---

### ADR-102 &mdash; Backend language

- **Status:** **Decided &mdash; Go**
- **Context:** The backend includes a latency-critical agent-harness turn loop, a realtime WebRTC worker, a pipeline batch processor, and a REST/gRPC API server. Language choice drives the hot-path concurrency story and ecosystem access.
- **Decision:** Go for all of the above. Two carve-outs: (a) ML-heavy preprocessing steps (embedding shims, faster-whisper, VLM calls) may use Python sidecars exposed over gRPC if no mature Go SDK exists; (b) the eval harness is Python.
- **Rationale:** Go's concurrency model (goroutines, channels) is the best fit for the multi-lane agent-harness design. Fast cold start matters for Autopilot pods. The gRPC-sidecar pattern isolates Python's GIL to preprocessing steps where it has no real-time impact.
- **Date decided:** 2026-04-27

---

### ADR-103 &mdash; Model-layer architecture

- **Status:** **Decided &mdash; Cascaded STT + LLM + TTS (three pluggable interfaces); model choice experimentally driven**
- **Context:** The system requires voice input, reasoning with tool calling, and voice output. Native speech-to-speech models (Gemma 4, Gemini Live) are maturing but the cascaded architecture gives more control over tool-calling fidelity, intermediate signal access, and multilingual benchmarking.
- **Decision:** Preserve the cascaded architecture from [`03-architecture.md` &sect;7](03-architecture.md#7-model-layer--pluggable-interfaces): `SttClient`, `LlmClient`, `TtsClient` are three separate pluggable interfaces. Three paths are tracked and A/B-tested via the eval harness:
  1. **Cascade A** &mdash; Deepgram (STT) + Vertex AI Gemini (LLM) + ElevenLabs (TTS). Baseline.
  2. **Cascade B** &mdash; Vertex AI Gemini Live with audio input (folds STT into LLM) + ElevenLabs (TTS).
  3. **Future / local** &mdash; Gemma 4 E4B self-hosted + Piper / F5-TTS.
- **Rationale:** Multilingual quality is a first-class constraint not yet benchmarked. Keeping the seams preserves our ability to swap based on data rather than speculation. Native multimodal models become `LlmClient` implementations, not architectural commitments.
- **Date decided:** 2026-04-27

---

## Open ADRs

### ADR-002 &mdash; Realtime transport + orchestrator

- **Status:** Open
- **Context:** We need streaming WebRTC + STT/TTS plumbing. Every option is opinionated about how the agent loop connects. We want to keep the loop ours. GCP is now the cloud (ADR-100), and Go is the backend (ADR-102), which rules out Python-native options.
- **Options:**
  1. **LiveKit OSS self-hosted on GKE** &mdash; same SDKs as LiveKit Cloud; Flutter + Go server SDKs are mature; runs on a local network for the future on-prem story; no vendor pricing.
  2. **LiveKit Cloud** &mdash; zero SFU ops; higher cost; adds a network hop outside GCP.
  3. **Daily + custom orchestration** &mdash; transport only, everything else us.
- **Default:** LiveKit OSS self-hosted on GKE (replaces the earlier "LiveKit cloud first" default). LiveKit Cloud remains the fallback if GKE self-host hits operational issues before the first user-facing milestone.
- **Open questions:**
  - Does LiveKit's Go server SDK expose enough hooks for barge-in and provenance-streaming?
  - UDP / STUN / TURN configuration on GKE — does Autopilot or the dedicated node pool handle this cleanly?
  - Cost comparison: LiveKit Cloud vs. GKE node-pool overhead for the dedicated realtime pool.
- **Impact if delayed:** keeps the mobile app stubbed against a mock voice pipeline; full E2E voice work cannot start.

---

### ADR-003 &mdash; Primary LLM provider + GCP region

- **Status:** Open
- **Context:** The orchestrator, STT, LLM, and TTS endpoints must sit within ~10 ms of each other. GCP is locked (ADR-100); the primary LLM anchors the region. This is also the most exposed dependency (pricing, rate limits, content policy surprises).
- **Options:**
  1. **Vertex AI &mdash; Gemini 2.5 Flash, `europe-west4`** &mdash; GCP-native; close to EU donors; Gemini has audio-in (Cascade B) available.
  2. **Vertex AI &mdash; Gemini 2.5 Flash, `us-central1`** &mdash; lower latency for US donors; farther from EU.
  3. **OpenAI, `us-east-1`** via API key &mdash; strongest tool calling; off GCP; adds network hop.
  4. **Anthropic, `us-east-1`** via API key &mdash; strong reasoning; off GCP.
- **Default:** Vertex AI Gemini, region TBD by GDPR posture (EU donors → `europe-west4`; US-first → `us-central1`). Provider router with at least one non-Vertex fallback for resilience.
- **Open questions:**
  - GDPR / data-residency requirements for EU donors — does donor audio transit a US region?
  - Streaming tool-call ergonomics on Vertex AI Gemini vs. OpenAI — which handles provenance-binding better?
  - Price-per-minute-of-conversation at MVP projected usage (both providers).
- **Impact if delayed:** every infra component is region-provisional until resolved.

---

### ADR-004 &mdash; Vector DB implementation

- **Status:** Open
- **Context:** `VectorIndex` interface is stable. Concrete impl drives operability, retrieval quality, query latency, and whether BM25 + dense + cross-modal fusion works in a single query.
- **Options:**
  1. **Cloud SQL Postgres 16 + pgvector + pg_search** &mdash; single database; BM25 natively via pg_search; no extra service.
  2. **Cloud SQL Postgres + separate Qdrant** (self-hosted or managed) &mdash; better ANN performance; hybrid search built-in; dual-write complexity.
- **Default:** Cloud SQL pgvector + pg_search. Migration to Qdrant via the `VectorIndex` interface is well-trodden if recall@k or concurrent-session latency demands it.
- **Open questions:**
  - Measured recall@k on a sample donor corpus with pgvector HNSW tuning.
  - Query latency under ~10 concurrent sessions.
- **Impact if delayed:** low. pgvector + pg_search is a safe default up to ~20M chunks.

---

### ADR-005 &mdash; Fast Talker placement

- **Status:** Open
- **Context:** VoiceAgentRAG's dual-agent pattern assumes the Fast Talker lives in-process with the conversation loop and reads a sub-ms FAISS cache. In a cloud architecture the natural home is the *backend agent-harness worker*. An on-device Fast Talker helps only if the LLM is also on device.
- **Options:**
  1. **Backend-hosted Fast Talker only.** Cache warmed by Slow Thinker on the same GKE worker. All LLM calls remain backend.
  2. **Hybrid** &mdash; a small on-device cache for "known hot" evidence (frequently referenced photos, key facts) surfaces instantly in the UI (reveal cards), LLM still backend.
  3. **On-device agent loop with local Gemma (non-MVP).**
- **Default:** option 1 for MVP.
- **Open questions:**
  - Does option 2 give measurable perceived-latency wins on the reveal surface?
  - Is a "pre-cached reveal package" worth shipping down to the device at session start?
- **Impact if delayed:** low. Option 1 is a clean default.

---

### ADR-006 &mdash; Voice cloning gate

- **Status:** Open
- **Context:** ElevenLabs makes it trivial to clone the donor's voice. Doing so changes the product's emotional contract and has regulatory exposure (EU AI Act).
- **Options:**
  1. **Never clone for MVP.** Warm neutral default voice; donor's actual voice available only as direct audio-clip reveals.
  2. **Opt-in after explicit consent flow.** Recording thresholds, disclosure labels, revocation all gated.
  3. **Default to cloned voice on donor consent.** Maximum fidelity; maximum regulatory exposure.
- **Default:** option 1 for MVP; option 2 as a gated post-MVP feature once the consent flow is reviewed by legal.
- **Open questions:**
  - EU AI Act classification for cloned vs. non-cloned voice.
  - User research: how does the consistent neutral voice affect the recipient experience?
- **Impact if delayed:** low if we default to neutral voice.

---

### ADR-007 &mdash; Fading-presence lifecycle mechanics

- **Status:** Open
- **Context:** The presence fades over time. Implementation shape has significant data-retention and UX implications.
- **Options:**
  1. **Prompt-level attenuation.** System prompt presence-summary gets shorter and looser over time. No data destroyed.
  2. **Data decay.** Evidence ages out of the vector index (but not raw store). Destructive but restorable.
  3. **Hybrid.** Attenuation years 1–3, decay thereafter, "final letter" at the end.
  4. **Seasonal / calendar-driven.** Retirement accelerates on anniversary events.
- **Default:** option 1 for MVP (minimum viable fade).
- **Open questions:** user research; whether option 2's destructiveness is acceptable; how the agent communicates fading in-character.
- **Impact if delayed:** low for MVP. Should be firm by month 6 (affects data-layer retention design).

---

### ADR-008 &mdash; Consent model implementation

- **Status:** Open
- **Context:** Consent is rich: lifetime donor consent, contemporaneous capacity, recipient consent, minors, revocation. Needs a concrete data-layer model.
- **Options:**
  1. **Per-artifact consent manifest** with a revocation event stream. Each artifact flagged, not deleted on revocation.
  2. **Consent group per session** &mdash; simpler, coarser.
  3. **Tiered consent** &mdash; standard + voice-cloning + video-quoting + minors-facing, each separately togglable.
- **Default:** option 1 with option 3 layered on.
- **Open questions:** Per-artifact granularity at scale (hundreds of items); legal hold / retention windows by jurisdiction.
- **Impact if delayed:** blocks donation-surface implementation. Should be closed early.

---

### ADR-009 &mdash; Recipient correction model

- **Status:** Open
- **Context:** `product-principles-questions.md` §4.6 (Ship of Theseus). Corrections must be audited; original evidence must persist.
- **Options:**
  1. **Corrections as disputes.** Logged event; original evidence unchanged.
  2. **Corrections as donor-only actions.** Recipients flag; only the (living) donor alters.
  3. **Family-consensus corrections.** Multiple recipients must agree.
- **Default:** option 1.
- **Open questions:** UX of "disputed fact" in retrieval; whether disputes close.
- **Impact if delayed:** medium. Data model must accommodate; we can ship option 1 and evolve.

---

### ADR-010 &mdash; Backend process topology

- **Status:** Open
- **Context:** The system has at least three distinct process roles: stateless API server, long-lived realtime + agent-harness workers (WebRTC sessions), and batch pipeline workers. GKE with dedicated node pools is locked (ADR-101), so the question is how these map to Kubernetes Deployments and whether they share a binary.
- **Options:**
  1. **One Go module, three Deployments** &mdash; `cmd/api`, `cmd/agent-worker`, `cmd/pipeline-worker` all compiled from the same module; separate Kubernetes Deployments with separate scaling rules.
  2. **Fully modular monolith** &mdash; one binary, role selected by env var; only one Deployment (harder to scale independently).
  3. **Separate Go modules per service** &mdash; independent binaries; pre-emptive service split.
- **Default:** option 1. Shared internal packages; separate binaries for the three roles; enables independent autoscaling from day one.
- **Open questions:** Whether `cmd/pipeline-worker` genuinely needs its own scaling axis from day one.
- **Impact if delayed:** low. Option 1 scales a long way.

---

### ADR-011 &mdash; Multi-track capture ingest format

- **Status:** Open
- **Context:** In-person donation sessions produce 2–4 camera tracks + 2–4 microphone tracks, 1–2 hours each, potentially tens of GBs per session.
- **Options:**
  1. **Post-session upload** via TUS resumable uploads from a studio laptop to GCS.
  2. **Live RTMP / SRT push** to a media server during recording.
  3. **Offline shipping** (physical SSD) for very large sessions.
- **Default:** option 1 for MVP.
- **Open questions:** Reliable egress bandwidth at typical studio locations.
- **Impact if delayed:** low.

---

### ADR-012 &mdash; Observability backend

- **Status:** Open
- **Context:** OTel is the emission standard (locked). Backend choice affects trace exploration UX and cost.
- **Options:** Google Cloud Operations (Trace/Logging/Monitoring) / Grafana Cloud / Honeycomb / Datadog / self-hosted.
- **Default:** Google Cloud Operations for MVP (GCP-native, no extra vendor). Swap to Grafana Cloud or Honeycomb post-MVP if trace-exploration UX is insufficient; the change is an OTel Collector exporter config.
- **Open questions:** Privacy posture of third-party backends (we emit metadata, never raw donor content).
- **Impact if delayed:** none. Swap is a config change.

---

## Summary table

| Priority | ADR | Status | Reason |
|----------|-----|--------|--------|
| **Decided** | ADR-001 Mobile | Decided &mdash; Flutter | &mdash; |
| **Decided** | ADR-100 Cloud | Decided &mdash; GCP | &mdash; |
| **Decided** | ADR-101 Orchestration | Decided &mdash; GKE | &mdash; |
| **Decided** | ADR-102 Backend language | Decided &mdash; Go | &mdash; |
| **Decided** | ADR-103 Model layer | Decided &mdash; Cascade + pluggable | &mdash; |
| P0 (close this month) | ADR-003 LLM provider/region | Open | Anchors every region + infra choice |
| P0 (close this month) | ADR-008 Consent model | Open | Blocks donation-surface data model |
| P1 (close within 2 months) | ADR-002 Transport | Open | Blocks E2E voice work |
| P1 (close within 2 months) | ADR-010 Process topology | Open | Affects repo + Kubernetes scaffold |
| P2 (close within 3 months) | ADR-004 Vector DB | Open | Default (pgvector + pg_search) is safe |
| P2 (close within 3 months) | ADR-005 Fast Talker placement | Open | Default (backend-only) is safe |
| P2 (close within 3 months) | ADR-006 Voice cloning gate | Open | Default (neutral voice) is safe |
| P3 (close within 6 months) | ADR-007 Fade mechanics | Open | Product-dependent; low technical urgency |
| P3 (close within 6 months) | ADR-009 Corrections | Open | Can ship option 1 and evolve |
| P3 (close within 6 months) | ADR-011 Capture ingest | Open | Default (TUS upload) is fine |
| P3 (close within 6 months) | ADR-012 Observability backend | Open | Config-only swap whenever |

Once decided, each ADR moves to `kodama/docs/adr/` as an accepted record, this doc links forward, and the relevant call-outs in other docs are updated.
