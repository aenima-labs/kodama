# Kodama &mdash; Architecture Overview

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-24 | Anton  | Initial overview following the pivot from "supercomputer in the pot" to "NFC key + mobile app + cloud MVP" |

---

## TL;DR

Kodama is a voice-first companion that preserves a person's knowledge, stories, and way of seeing the world, and makes that presence available to the people who come after them. The product has three surfaces &mdash; **data donation**, **data processing**, and **interactive retrieval** &mdash; connected by a purpose-built agent harness.

The MVP is cloud-native:

- **Physical ritual** stays: a real bonsai tree at home. Its pot contains a signed **NFC tag**, not a computer. Tapping the pot with a phone unlocks a specific presence in the app.
- **Client** is a mobile app (voice-first, with a secondary multimodal "reveal" surface for photos, clips, and provenance).
- **Backend** runs the agent harness, the donation and processing pipelines, and the consent/policy layer.
- **Models** (STT, LLM, TTS, embeddings, vision) and **data** (raw media, evidence store, vector index, Personal Knowledge Graph, relational) sit behind narrow, pluggable interfaces so the same system can later run against a local DGX Spark without rewriting.

This document is the map. Detailed treatments live in the rest of [`docs/`](./).

## The pivot

The earlier plan (see [`anima-device-v1-implementation.md`](../../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/04%20-%20Hardware/anima-device-v1-implementation.md) in the Google Drive workspace) put a DGX Spark, microphones, a camera, and a fan array inside the pot itself. That plan is **superseded**. The reasons:

1. **Heat and noise are product-hostile.** 70&ndash;100W sustained inference under a living tree is an engineering project of its own, and the living-room noise floor is already a hard constraint.
2. **The supercomputer undersold the tree.** The bonsai's job is symbolic, ritual, and biological. Burying a heating element in it complicates the care story and competes with the plant for attention.
3. **We are not shipping hardware first.** The hardest and most novel work is the agent &mdash; the harness, the memory, the conversation &mdash; and that work is platform-independent.
4. **Cloud is faster, not slower, for MVP.** Managed STT, LLM, and TTS endpoints comfortably beat our local-only prototype on latency *today* (see [latency budget](03-architecture.md#8-latency--parallelism-budget)).

What we keep from the old plan: the bonsai's presence in the home, NFC as the authentication ritual, the premium of "you come to it, it does not come to you," and the long-term ambition to run inference locally on a DGX Spark once the model/data abstractions are mature.

What we change: the pot becomes a **key**, not a compute host. The phone becomes the client. The compute moves to managed cloud services for MVP.

## System context (C4 level 1)

```mermaid
flowchart LR
    Donor["Donor<br/>(person shaping the presence)"]
    Recipient["Recipient<br/>(family, loved ones)"]
    Interviewer["Human interviewer<br/>(optional, for in-person donation)"]
    Pot["Bonsai pot<br/>signed NFC tag"]
    Phone["Kodama mobile app"]
    Platform["Kodama backend + agent harness"]
    Models["Model providers<br/>STT / LLM / TTS / embeddings / vision"]
    Storage["Data layer<br/>media, evidence, vectors, PKG, relational"]

    Donor -- questionnaires, interviews, uploads --> Phone
    Interviewer -- multi-cam / multi-mic session --> Platform
    Recipient -- taps pot --> Pot
    Pot -- NFC unlock --> Phone
    Recipient -- voice conversation + multimodal reveal --> Phone
    Phone <--> Platform
    Platform <--> Models
    Platform <--> Storage
```

## Container view (C4 level 2)

```mermaid
flowchart TB
    subgraph physical [Physical ritual]
        Pot["Bonsai pot<br/>NTAG 424 DNA or similar<br/>signed taps, anti-clone"]
    end
    subgraph client [Mobile app]
        UI["Voice-first UI + multimodal reveal"]
        NfcReader["NFC reader"]
        RtClient["Realtime media client<br/>WebRTC"]
        FastClient["Optional client-side Fast Talker"]
    end
    subgraph edge [Edge / transport]
        RT["Realtime media gateway<br/>WebRTC SFU / WS"]
        ApiGw["HTTP / gRPC API gateway"]
    end
    subgraph backend [Backend services]
        Auth["Auth + NFC verification<br/>consent + access control"]
        Donation["Donation service<br/>questionnaires + interview agent"]
        Capture["Capture ingestion<br/>resumable uploads, multi-track A/V"]
        Harness["Kodama agent harness<br/>Fast Talker + Slow Thinker + tools"]
        Pipeline["Processing pipeline<br/>transcribe / diarize / chunk / embed / extract"]
        Policy["Policy + safety<br/>rate limits, dependency hooks, lifecycle"]
    end
    subgraph models [Model layer - pluggable]
        STT["STT<br/>(Deepgram / Whisper)"]
        LLM["LLM<br/>(provider router)"]
        TTS["TTS<br/>(ElevenLabs / Piper)"]
        Emb["Embeddings + VLM"]
    end
    subgraph data [Data layer - pluggable]
        Raw["Object store<br/>raw A/V media"]
        Evidence["Evidence store<br/>transcripts + chunks + FTS"]
        VDB["Vector index"]
        PKG["Personal Knowledge Graph"]
        Rel["Relational store<br/>users, consents, sessions, keys, billing"]
    end

    Pot -- "tap" --> NfcReader
    NfcReader --> Auth
    UI --> RtClient
    RtClient <--> RT
    UI --> ApiGw
    RT <--> Harness
    ApiGw <--> Auth
    ApiGw <--> Donation
    ApiGw <--> Capture
    Donation --> Harness
    Capture --> Pipeline
    Harness <--> Policy
    Pipeline --> Raw
    Pipeline --> Evidence
    Pipeline --> VDB
    Pipeline --> PKG
    Harness <--> STT
    Harness <--> LLM
    Harness <--> TTS
    Harness <--> Emb
    Harness <--> VDB
    Harness <--> PKG
    Harness <--> Evidence
    Auth <--> Rel
    Donation <--> Rel
```

## Hard constraints

These are the constraints every component must respect. Deviations require an explicit ADR.

### Latency (retrieval loop)

A conversation feels natural under 1 second of end-to-end latency from "user stops speaking" to "agent starts speaking." Target budget for MVP, matching the LiveKit / cascaded-voice-agent literature (see [references](01-references.md)):

| Stage                                   | Budget (P50) |
|-----------------------------------------|--------------|
| Audio transport (WebRTC)                | &lt;50 ms  |
| STT first partial / end-of-turn         | 100&ndash;200 ms |
| Retrieval on warm cache (Fast Talker)   | &lt;5 ms   |
| LLM time-to-first-token                 | 200&ndash;400 ms |
| TTS time-to-first-audio                 | 100&ndash;300 ms |
| **End-to-end perceived**                | **&lt;1 s** |

Cold-cache retrieval (first turn of a session) may exceed the budget; the dual-agent Fast/Slow pattern hides vector-DB latency on subsequent turns.

### Privacy and provenance

- Every generative assertion the agent makes at retrieval time must be backed by a `donor_evidence_id` pointing into the evidence store. When no evidence supports an answer, the agent says so; it does not confabulate. (See `product-principles-questions.md` &sect;2.4, &sect;2.5.)
- The donor's raw materials are stored encrypted at rest. Access is scoped per recipient and enforced at the backend, not trusted to the client.
- Consent changes are append-only events with audit trail. Revocation propagates to retrieval (future queries exclude revoked material) and to any derived artifacts (re-embedding / re-indexing jobs).
- The mobile app never holds the full donor corpus. It holds only what the current session has already been shown, plus any explicitly cached fast-talker context.

### Pluggability

- The **model layer** is accessed only through narrow interfaces (`SttClient`, `LlmClient`, `TtsClient`, `Embedder`, `VisionClient`). Adding a provider is implementing an interface; no changes in the agent harness.
- The **data layer** is accessed only through narrow interfaces (`MediaStore`, `EvidenceStore`, `VectorIndex`, `Graph`, `Relational`). Swapping pgvector for Qdrant, or S3 for local disk on a DGX Spark, is a wiring change.
- The **transport** layer (realtime and request/response) is a seam. The client is the only place that deals with WebRTC specifics.

### Safety and lifecycle

- The agent harness is wrapped by a **Policy** layer that enforces rate limits, dependency-detection hooks, calibrated abstention, and the retirement/fade lifecycle state (per `product-principles-questions.md` &sect;3, &sect;5).
- No tool the agent can call is allowed to bypass the policy layer. Tools are registered, named, schema-validated, and auditable &mdash; borrowing the shape of Raschka's "Tool Access and Use" component, adapted for a non-coding domain.

### Parallelism and responsiveness

- Voice pipelines are **streaming end-to-end**: STT streams partial transcripts to the agent, the agent streams tool calls and tokens to TTS, TTS streams audio back.
- Retrieval is **decoupled** from the hot path via a Slow Thinker subagent that prefetches likely context during the user's next speaking turn.
- The processing pipeline is a **job queue** with idempotent, retry-safe stages. Heavy work (long videos, whole-corpus reindex) never happens on the request path.

## Mental model: agent + harness

Kodama is an **agent** with a **harness** around it. We are adopting the Raschka six-component mental model, deliberately remapped from coding to biographical interaction:

1. **Live Presence Context** &mdash; before any turn, the harness gathers who the recipient is, which presence they are speaking with, what has already been discussed in this session, what the current consent/lifecycle state is. (Analogue to "Live Repo Context.")
2. **Prompt Shape and Cache Reuse** &mdash; a stable prefix (system persona, tool schemas, presence-level summary) that the model provider can prompt-cache, plus a churning tail (recent turns, active retrieval evidence, user request).
3. **Structured Tools** &mdash; `retrieve_evidence`, `cite`, `show_on_screen`, `remember`, `escalate_to_human`, `schedule`, `flag_sensitive`. Each is schema-validated and policy-gated.
4. **Context Reduction** &mdash; transcript compaction, clip of long retrieved passages, deduplication of repeated evidence reads across a session.
5. **Structured Session Memory** &mdash; working memory (distilled) + full session transcript (durable) + long-term PKG updates extracted asynchronously.
6. **Bounded Subagents** &mdash; Slow Thinker prefetcher, PKG extractor, emotion reader; each inherits scoped context and cannot recurse without budget.

We add a seventh component specific to kodama:

7. **Provenance-bound Generation** &mdash; every assertion must bind to evidence or be marked as an abstention. This is enforced structurally (the LLM emits `cite` tool calls referencing evidence ids; uncited prose is rejected at the harness boundary).

## What this document intentionally does not cover

- **Business model, pricing, channel strategy** &mdash; see the Google Drive workspace (`04 - Business/`).
- **Ethics positions on consent, fading, voice cloning** &mdash; see `product-principles-questions.md`. This architecture must *support* whatever positions are taken there; it does not decide them.
- **Hardware for the bonsai pot beyond "NFC tag"** &mdash; covered in a future hardware doc once the digital product is firm.
- **On-premise / DGX Spark deployment specifics** &mdash; listed as a future deployment target in [architecture](03-architecture.md); an ADR will capture it when we get there.

## Next docs to read

1. [`01-references.md`](01-references.md) &mdash; the prior art we lean on, and what we take from each.
2. [`02-product-surfaces.md`](02-product-surfaces.md) &mdash; what each of the three product areas actually has to do.
3. [`03-architecture.md`](03-architecture.md) &mdash; the layers, interfaces, and latency budget in detail.
4. [`04-tech-stack-options.md`](04-tech-stack-options.md) &mdash; concrete component choices with trade-offs.
5. [`05-open-decisions.md`](05-open-decisions.md) &mdash; what still needs to be locked down.
