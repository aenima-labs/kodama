# Kodama &mdash; Product Surfaces

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-24 | Anton  | Initial description of the three product surfaces: donation, processing, retrieval |

---

## Vocabulary

Consistent terms for the rest of the architecture docs:

| Term | Definition |
|------|------------|
| **Donor** | The person whose stories, values, and worldview are being preserved. Always consents during their lifetime. |
| **Recipient** | A person who interacts with the finished presence (typically family). |
| **Interviewer** | Either a human (in-person donation session) or the AI interviewer agent. |
| **Presence** | The complete digital companion for one donor: persona, evidence corpus, Personal Knowledge Graph, policy state, lifecycle. Bound to a specific NFC key. |
| **Session** | One bounded interaction between one recipient (or donor, during donation) and the system. |
| **Evidence** | A citable segment of raw donor material: a transcript range, an audio segment, a video clip, a document passage, a photo. |
| **Turn** | One request/response exchange within a session. |

See also the corresponding language in `product-principles-questions.md`: data donor, data recipient, service interactant. "Service interactant" is what we call a recipient.

## The three surfaces

The product has three distinct surfaces. They share infrastructure (auth, storage, model layer) but have different primary users, different UX temperaments, and different engineering pressures.

| Surface | Primary user | Primary mode | Engineering pressure |
|---------|--------------|--------------|----------------------|
| 1. Donation | Donor | Studio / long-session | Capture fidelity, resumability, multi-track sync |
| 2. Processing | (system) | Background batch | Throughput, idempotency, quality of extraction |
| 3. Retrieval | Recipient | Realtime / conversational | Sub-second latency, provenance, emotional safety |

## Surface 1 &mdash; Data donation

### Purpose

Capture the donor's stories, values, decision patterns, humor, and specific wisdom at high fidelity, with explicit consent for each artifact, while keeping the process intimate rather than interrogational.

### Modes

Three complementary modes, each producing evidence into the same corpus:

1. **Structured questionnaires** &mdash; asynchronous, self-paced, on the phone. Designed to capture baseline temperament, values, and archetypal reactions. Evidence: text + optional voice memo per answer.
2. **AI-led interviews** &mdash; realtime voice conversation with an **interviewer agent** (different persona and tools from the recipient-facing agent). The interviewer asks, probes, follows threads, and knows when to stop. Evidence: recorded audio + transcript + per-utterance metadata.
3. **In-person studio interviews** &mdash; scheduled, multi-camera, multi-microphone sessions, optionally with a human interviewer. Evidence: multi-track A/V files (2&ndash;4 cameras, 2&ndash;4 mics), synchronized transcripts, per-speaker diarization.

Plus passive and semi-passive uploads:

4. **Media uploads** &mdash; photos, videos, voice memos, scanned documents, text notes, chat exports. Donor or (with consent) family members can add to the corpus.

### Key product requirements

- **Resumability.** A donor pauses mid-interview, comes back next week. The session resumes cleanly, the interviewer agent knows what was already covered, and nothing is double-asked.
- **Reviewable consent per artifact.** Every evidence item carries a consent record (what this is, where it will be used, whether voice cloning is permitted, whether it can be surfaced to minors, expiration if any). The donor can review and revoke at any time. Revocation is append-only (the revocation is a new event; the original evidence is hidden, not silently deleted, for audit).
- **Quality feedback.** After each interview session, the donor sees an automatic summary: what topics were covered, what is still sparse, what contradictions the system noticed. They can schedule follow-ups targeting the gaps.
- **Capture without performance pressure.** The system explicitly does *not* optimize for "interesting answers." The interviewer agent is trained to reward specificity and honesty, not drama. We accept silences.

### Components needed for donation

- Mobile app flows: questionnaire UI, interview launcher, upload queue, review-and-consent UI.
- Multi-track capture service (in-person sessions): ingests RTMP / NDI / local file uploads from cameras and mic arrays, writes synchronized media to object storage.
- **Interviewer agent**: a distinct agent harness instance (same framework, different persona, different tool set). Its tools include `recall_topic_coverage`, `schedule_followup`, `flag_sensitive`, `pause_session`. It does **not** have retrieval-time tools like `show_on_screen` (wrong surface).
- Realtime voice transport (same as retrieval &mdash; one transport, two agent personas).
- Evidence staging: uploaded or captured media sits in a staging area with `pending_consent` or `pending_processing` states before entering the evidence store proper.

### Out of scope for MVP donation

- Automatic enrichment from external sources (social media scraping, email imports). High risk, high complexity, unclear consent model. Defer to post-MVP.
- Multi-donor family joint sessions. Technically doable but doubles the consent surface; defer.

## Surface 2 &mdash; Data processing

### Purpose

Transform raw, heterogeneous donor material into a structured, searchable, provenance-preserving corpus suitable for sub-second retrieval and citation.

### Pipeline stages

Processing is a **job queue**, not a request path. Each stage is idempotent and retry-safe. Stages can re-run independently when models improve or evidence is revoked.

```mermaid
flowchart LR
    Ingest["Ingest<br/>(staged upload / capture)"]
    Normalize["Normalize<br/>format, codec, metadata"]
    Transcribe["Transcribe + diarize"]
    SegId["Speaker + face ID"]
    Chunk["Semantic chunking"]
    Embed["Multi-modal embedding"]
    Extract["Entity + relation<br/>extraction (PKG)"]
    Emotion["Emotion + sentiment<br/>tagging"]
    Index["Index<br/>vectors + FTS + graph"]
    Audit["Consent + provenance audit"]

    Ingest --> Normalize --> Transcribe --> SegId --> Chunk
    Chunk --> Embed
    Chunk --> Extract
    Chunk --> Emotion
    Embed --> Index
    Extract --> Index
    Emotion --> Index
    Index --> Audit
```

### Stage details

- **Ingest**: validates file integrity, captures upload metadata (donor id, session id, capture device, timestamp, consent manifest). Produces a `media_id`.
- **Normalize**: transcodes to canonical formats (audio to 16&nbsp;kHz mono PCM for transcription, video to a standard codec/container, images to a standard color space). Preserves originals untouched in raw storage.
- **Transcribe + diarize**: word-level timestamps, speaker turns. For multi-track in-person sessions, diarization has the easy mode (each speaker has a dedicated mic). For phone interviews, we rely on model-based diarization.
- **Speaker + face ID**: in multi-person corpora, identify who is speaking / visible in each segment, linked to PKG entities.
- **Semantic chunking**: not fixed-size. Chunks follow topic boundaries and speaker turns, target ~200&ndash;500 tokens of text equivalent, each with precise media offsets so the evidence store can point back to the exact moment in the source.
- **Multi-modal embedding**: text chunks, audio segments, and image frames all embedded. Text uses a general-purpose embedding model; audio and images use a cross-modal model aligned with the text space so a text query can retrieve a photo.
- **Entity + relation extraction**: an LLM populates the Personal Knowledge Graph. Entities (people, places, events, objects, values, beliefs), relations (lived in, married to, disagreed with), **temporal qualifiers** (1995&ndash;2002). Extraction runs per-chunk and reconciles against the existing graph to merge or split entities.
- **Emotion + sentiment tagging**: per-chunk tags (tone, topic sensitivity, content warnings). These feed the retrieval-time emotional temperature of the agent and the policy layer's safety checks.
- **Index**: writes to vector index, FTS index (BM25), and graph. All three hold the same `evidence_id` so tri-path retrieval with RRF can fuse results.
- **Consent + provenance audit**: checks that every produced artifact is covered by the donor's consent manifest. Artifacts not covered are quarantined, not discarded; the donor is asked.

### Key processing requirements

- **Idempotency everywhere.** Rerunning a stage on the same input produces the same output (modulo deliberate model upgrades). This is how we survive upstream model changes and consent revocations.
- **Revocation propagation.** Revoking consent on a media item fires a cascade that removes its derived artifacts from active indexes. The raw item stays in storage (for audit / possible restoration), but it disappears from retrieval.
- **Backpressure.** Heavy work (multi-hour video transcription, whole-corpus reindex after an embedding-model upgrade) runs on low-priority queues, never starves donation or retrieval.
- **Quality observability.** Per-stage metrics: transcription WER, chunk size distribution, graph-entity reconciliation confidence, embedding outlier rate. Bad inputs get flagged for human review, not silently indexed.

### Components needed for processing

- Job queue (Redis/RabbitMQ/Cloud Tasks-class) with priority lanes.
- Worker fleet (containerized, horizontally scalable).
- Transcription provider (hosted for MVP; swappable).
- Diarization, face/voice ID services (may be part of transcription provider or separate).
- **Extractor agent** &mdash; another agent harness instance, with tools like `propose_entity`, `merge_entities`, `add_relation`, `flag_contradiction`. Runs per-chunk, writes into the PKG.
- Vector index + FTS index + graph store. See [`03-architecture.md` &sect;6](03-architecture.md#6-data-layer--pluggable-interfaces) for the data-layer interfaces.
- Audit logger (append-only, per-artifact consent trail).

### Out of scope for MVP processing

- Real-time processing of retrieval-session audio into the long-term corpus. Retrieval sessions produce their own transcripts, which *can* feed back into the corpus later (with consent), but that is a post-MVP feature. MVP keeps retrieval sessions ephemeral.
- Cross-presence entity linking (one "Maria" spanning two donors in the same family). Useful eventually; high complexity, defer.

## Surface 3 &mdash; Interactive retrieval

### Purpose

Let a recipient have a warm, grounded, emotionally safe voice conversation with a preserved presence. Surface multimodal evidence on screen where it enriches the conversation. Never confabulate; always cite.

### The core ritual

1. Recipient approaches the bonsai at home.
2. Recipient taps their phone on the pot. The NFC tag authenticates, the app unlocks the specific presence bound to that tag.
3. The app transitions into **session mode**: voice-first UI, speaker + mic active, a visual reveal surface below.
4. Recipient speaks. The agent responds &mdash; in voice, with optional on-screen reveals (a photo the donor took in 1987, a short audio clip of the donor's laugh, a transcript excerpt with date and source).
5. The session ends when the recipient taps away, puts the phone down for a configurable duration, or when the policy layer suggests it is a good time to stop (rate limits, dependency detection).

### On-screen multimodal reveal

The screen is secondary but important. It is not a video of the donor; it is a **reveal surface** &mdash; evidence the voice is referring to, made visible when useful.

Reveal types (MVP):

- **Photo card**: a single photo, with a caption showing when it was taken and why it is being shown now.
- **Clip card**: a short (1&ndash;10 second) audio or video excerpt in the donor's actual voice, used sparingly, always labeled as a recording.
- **Transcript card**: "from an interview on 14 March 2027" &mdash; excerpt of the actual donor's words, with timestamp.
- **Source pane**: at any point the recipient can tap "where is this from?" and see the full evidence trail for the last assertion. This is our answer to both `product-principles-questions.md` &sect;6.5 (provenance surfacing) and &sect;8.2 (distinguishing actual donor words from generated paraphrase).

### Key retrieval requirements

- **Sub-second end-to-end** on warm cache. See [`00-overview.md`](00-overview.md#latency-retrieval-loop) for the budget.
- **Provenance-bound output.** Every non-meta assertion ("Dad worked at the railroad for 34 years") must be cited from evidence. Meta assertions ("I'm having trouble finding that in my memory") are always allowed.
- **Calibrated abstention.** When the corpus is silent on something, the agent says so in-character, briefly, without confabulating. See `product-principles-questions.md` &sect;2.4.
- **No claims about post-death events.** If the recipient asks "did you see my wedding?", the agent declines in-character and surfaces the reason (the donor died on such-and-such date; the wedding was later). See `product-principles-questions.md` &sect;2.5.
- **Emotional temperature awareness.** Emotion tagging on the recipient's voice input feeds the agent's tone; the agent does not crack jokes mid-tears, does not turn solemn mid-laughter. This is a soft signal, not a hard gate.
- **Rate limits and dependency detection.** The policy layer tracks session frequency and duration per recipient; on sustained high-frequency use it surfaces gentle off-ramps (suggests a break, mentions a person they could call, eventually suggests a therapist for cases flagged by content). See `product-principles-questions.md` &sect;2.7, &sect;5.1, &sect;5.2.
- **Retirement / fade lifecycle.** The presence has a lifecycle state that alters prompts, tool availability, and even model temperature over time. See `product-principles-questions.md` &sect;3 and [`05-open-decisions.md`](05-open-decisions.md).

### Components needed for retrieval

- Mobile app: NFC reader, voice UI, reveal surface, source pane, session controls.
- Realtime media transport (WebRTC).
- **Retrieval agent** (the "kodama" proper): the presence-facing agent harness instance. Its tools include `retrieve_evidence`, `cite`, `show_on_screen`, `abstain`, `read_room`, `escalate_to_human`.
- **Fast Talker / Slow Thinker** split (per VoiceAgentRAG): Fast Talker on the hot path, Slow Thinker prefetching during the recipient's speaking turn.
- STT + LLM + TTS streaming pipeline (the cascaded architecture).
- Policy layer gatekeeping every tool call and every model output.
- Read-only connection to the evidence store, vector index, and PKG.

### Out of scope for MVP retrieval

- Video avatar of the donor (the "talking head"). Voice-first is the design constraint.
- The agent asking the recipient follow-up questions as a "growth" mechanism. The presence is not learning from the recipient. Recipient corrections are logged as disputes for the donor (while alive) or as family-correction artifacts (otherwise), not as silent self-updates.
- Group sessions (multiple recipients in one call). Post-MVP.

## Surface interactions

The three surfaces share infrastructure but are separated by agent persona, tool set, and data permissions:

| | Donation | Processing | Retrieval |
|-|----------|------------|-----------|
| **Agent persona** | Interviewer | Extractor (per-chunk, scoped) | The presence itself |
| **Writes allowed** | Evidence staging, consent records | PKG, indexes, evidence metadata | Session transcript, dispute log |
| **Reads allowed** | Evidence from previous sessions with same donor | Raw media, previous PKG state | Evidence store, vector index, PKG (read-only) |
| **Hot path latency** | Conversational (&lt;2s) | Batch | Sub-second |
| **Tools available** | `recall_topic_coverage`, `schedule_followup`, `flag_sensitive`, `pause` | `propose_entity`, `merge_entities`, `add_relation`, `flag_contradiction` | `retrieve_evidence`, `cite`, `show_on_screen`, `abstain`, `read_room`, `escalate_to_human` |

Sharing the harness framework across all three means bugs in the harness are found three times faster, and improvements (e.g. a better context-compaction strategy) apply universally. Separating personas and tool sets prevents the retrieval agent from ever being able to, for example, write to the PKG &mdash; a boundary that matters for both safety and auditability.

## Next

See [`03-architecture.md`](03-architecture.md) for how these surfaces are implemented as concrete services, layers, and interfaces.
