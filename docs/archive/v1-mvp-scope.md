# Kodama &mdash; MVP Scope

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-27
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-27 | Anton  | Initial MVP scope derived from architecture and locked decisions |

---

## Purpose

The architecture covers three product surfaces (donation, processing, retrieval) in full depth. This document narrows to exactly what ships in the **prototype / MVP milestone** and what is explicitly deferred. Nothing omitted here is forgotten — it lands in a later milestone.

**Definition of "prototype":** a running system that a real donor can use to record themselves and a real recipient can use to have a voice conversation with the resulting presence. It does not need to be polished. It does need to be correct end-to-end, provenance-preserving, and safe.

---

## Surface 1 &mdash; Data Donation

### IN for prototype

| Feature | Notes |
|---------|-------|
| **AI-led voice interview** | Interviewer agent persona; realtime voice via LiveKit; resumable sessions; knows what topics have been covered |
| **Structured questionnaires** | Async, self-paced on mobile; text answers; optional voice memo per answer |
| **Media upload** | Photos and audio files via the app; TUS resumable upload to GCS |
| **Per-artifact consent flags** | Standard consent on all donated material; voice-cloning flag shown but off by default (ADR-006) |
| **Session coverage summary** | After each interview session the donor sees which topic areas are covered and which are sparse |

### OUT (deferred)

| Feature | Reason |
|---------|--------|
| In-person studio sessions (multi-track A/V) | High ops complexity; not required for first donors; ADR-011 deferred |
| Family / third-party uploads | Consent surface doubles; deferred to post-MVP |
| External-source imports (social media, email) | High regulatory complexity; out of scope |
| Multi-donor joint sessions | Consent surface doubles |
| Voice cloning opt-in flow | ADR-006: default neutral voice; cloning feature gated post-MVP |

---

## Surface 2 &mdash; Data Processing

### IN for prototype

| Stage | Notes |
|-------|-------|
| **Ingest + normalize** | Audio/video codec normalization; file integrity check; `media_id` assignment |
| **Transcribe + diarize** | Deepgram (or Gemini Live) for interview audio; word-level timestamps; speaker turns |
| **Semantic chunking** | Topic + speaker-turn boundaries; 200–500 token target; precise media offsets |
| **Multi-modal embedding** | Text chunks via Vertex AI Embeddings; image embeddings via SigLIP-class model (for uploaded photos); both written to pgvector |
| **BM25 indexing** | pg_search index on chunk text for tri-path retrieval |
| **Entity + relation extraction (PKG)** | Per-chunk LLM-driven extraction of people, places, events, beliefs, relationships; temporal qualifiers; written to `pkg_entities` / `pkg_edges` tables |
| **Emotion + sensitivity tagging** | Per-chunk tone tag; content-warning flags; feeds policy layer |
| **Consent audit** | Every produced artifact checked against donor's consent manifest; uncovered artifacts quarantined, donor notified |
| **Revocation propagation** | Revoking an evidence item cascades to hide from EvidenceStore reads, delete from vector index, remove derived PKG facts, mark raw file revoked in GCS |
| **Idempotent retry-safe stages** | All stages restartable from a NATS JetStream job; dead-letter queue for bad inputs |

### OUT (deferred)

| Feature | Reason |
|---------|--------|
| Speaker + face ID across multiple sessions | Complex; not required for single-donor prototype |
| Cross-presence entity linking | ADR scope: one presence only |
| Retrieval-session feedback loop into corpus | Requires post-MVP consent design (recipient-session transcripts feeding back into donor corpus) |
| Real-time (streaming) processing of interview audio during session | Interview audio processed as a batch job post-session for prototype |

---

## Surface 3 &mdash; Interactive Retrieval

### IN for prototype

| Feature | Notes |
|---------|-------|
| **NFC tap &rarr; presence unlock** | NTAG 424 DNA signed tap; MAC + counter verification; presence resolution; Firebase session token; LiveKit join token |
| **Voice conversation** | Cascade A (Deepgram STT + Gemini LLM + ElevenLabs TTS); streaming end-to-end |
| **Fast Talker / Slow Thinker split** | In-process FAISS/pgvector warm cache on agent-harness worker; Slow Thinker prefetch during user's speaking turn |
| **Tri-path retrieval with RRF** | Dense (pgvector) + BM25 (pg_search) + cross-modal (photo embeddings); Reciprocal Rank Fusion |
| **Provenance-bound generation** | No assertion without `cite(evidence_id)`; uncited prose intercepted at harness boundary; agent emits `abstain` when evidence is absent |
| **Photo reveal card** | `show_on_screen` tool sends a single photo to the Flutter reveal surface via LiveKit data channel |
| **Transcript clip card** | Short excerpt from the donor's transcript, with date and source label |
| **Source pane** | "Where is this from?" tap on any reveal card; shows full evidence trail for the last assertion |
| **Calibrated abstention** | Agent says "I don't have anything in my memory about that" rather than confabulating |
| **No post-death claims** | Agent declines to speak about events after the donor's recorded date |
| **Rate limiting** | Per-recipient daily session cap (configurable); soft off-ramp after sustained high-frequency use |
| **Policy layer** | All tool calls gated; emotion + sensitivity tags feed tone adjustment |

### OUT (deferred)

| Feature | Reason |
|---------|--------|
| Audio clip reveal (donor's actual voice) | Voice cloning ADR-006 gate deferred; audio clips available in source pane raw but not agent-surfaced |
| Video reveal | No video avatar for prototype; voice-first |
| Dependency-detection heuristics | Policy hooks for therapist referral; deferred to post-MVP (requires user research) |
| Fade / retirement lifecycle | Prompt-attenuation option (ADR-007) deferred to post-MVP |
| Group sessions (multiple recipients) | Post-MVP |
| Recipient corrections / disputes | Data model supports it; UX deferred |
| NFC simulator in-app (dev mode) | Needed for CI; implemented but not user-visible |
| Barge-in (user interrupts agent) | Protocol-level barge-in deferred; push-to-talk available as a fallback |

---

## Cross-cutting

### IN for prototype

| Concern | What ships |
|---------|------------|
| **Auth** | Firebase Auth for account-level auth (email/magic link); NFC tap creates a presence-scoped session token |
| **Data encryption** | All GCS objects encrypted with per-presence Cloud KMS data keys; Postgres at rest encrypted by Cloud SQL default |
| **Consent events** | Append-only event log per artifact; revocation propagates |
| **Audit log** | All tool calls, all consent changes, all retrieval queries logged with session + evidence references |
| **Observability** | OTel traces + logs + metrics &rarr; Google Cloud Operations; per-stage processing metrics; P50/P95 voice-loop TTFA |
| **Local dev environment** | `docker-compose.yml` with Postgres+pgvector+pg_search, NATS, MinIO, LiveKit; mock STT/LLM/TTS for offline dev |
| **Eval harness** | Synthetic two-donor corpus; recall@k, citation accuracy, abstention precision, TTFA, per-language WER/MOS |

### OUT (deferred)

| Concern | Reason |
|---------|--------|
| Billing / payments | No paying users in prototype |
| Family account management (multiple recipients per presence) | Data model supports it; UX deferred |
| Donor-facing coverage dashboard beyond session summary | Post-MVP |
| Mobile push notifications | Not required for prototype sessions |
| Offline mobile retrieval | Network required for MVP; offline cache is post-MVP |
| Multi-region active-active | One primary region for MVP |

---

## Prototype success criteria

A prototype is complete when all of the following are true:

1. A donor can complete an AI-led interview session on the Flutter app, upload two photos, and see the session-coverage summary.
2. The processing pipeline transcribes, chunks, embeds, and indexes the interview session's audio within 5 minutes of upload completion, with no manual intervention.
3. Tapping an NFC-tagged pot with the Flutter app (or tapping "simulate tap" in dev mode) opens a voice session with the correct presence.
4. The recipient can ask at least three factual questions about the donor and receive cited, grounded answers &mdash; zero confabulated facts &mdash; at P50 end-to-end TTFA under 1.5 seconds on a warm cache.
5. Asking about a post-death event returns an in-character abstention.
6. Tapping a reveal card shows the source evidence with timestamp.
7. Revoking one evidence item removes it from retrieval within 60 seconds without a system restart.
8. All of the above pass on the synthetic corpus in the eval harness, gating CI.

---

## What comes next (milestone 2 scope candidates)

- Voice cloning opt-in (ADR-006 option 2)
- Dependency-detection heuristics and therapist-referral off-ramps
- Fade lifecycle (prompt attenuation, ADR-007 option 1)
- In-person studio session ingest (ADR-011 option 1: TUS upload)
- Audio clip reveal (donor's actual voice as a direct quote)
- Family account management (multiple recipients per presence)
- Barge-in (agent interruption on user speech)
- Multi-language eval coverage expansion
