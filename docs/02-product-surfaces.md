# Kodama &mdash; Product Surfaces (prototype scope)

> **Last updated:** 2026-04-28

For the prototype only two surfaces are active. Everything else is deferred.

---

## Surface 1 &mdash; Interactive Retrieval (primary, fully in)

A user has a voice conversation with a seeded presence. The agent grounds every assertion in cited evidence from the corpus.

### Prototype flow

1. User opens the Flutter app on their Mac.
2. User holds the mic button and speaks.
3. The agent transcribes (whisper.cpp), retrieves relevant evidence chunks (pgvector + pg_search), generates a grounded response (Ollama), and speaks it back (Piper).
4. A reveal card (transcript excerpt) appears on screen for cited evidence.
5. Repeat.

### In scope for prototype

| Feature | Status |
|---------|--------|
| Voice in &rarr; voice out loop | In |
| `retrieve_evidence` tool (dense + BM25 + RRF) | In |
| `cite` tool + provenance binding (no uncited assertions) | In |
| `abstain` tool (corpus is silent) | In |
| Transcript clip reveal card on screen | In |
| Session transcript persisted to Postgres | In |

### Out of scope for prototype

| Feature | Why |
|---------|-----|
| NFC tap unlock | No hardware; requires auth infrastructure |
| Presence / recipient access control | No auth for prototype |
| Rate limiting / dependency detection | Policy layer deferred |
| Fade / lifecycle state | No lifecycle for prototype |
| Voice cloning | Needs consent infra + ElevenLabs |
| Photo reveal card | Needs multi-modal corpus (not yet seeded) |
| Barge-in (user interrupts agent) | Audio format negotiation needs spike |
| Slow Thinker prefetcher (dual-agent semantic-cache prefetch, see `01-references.md`) | Fast Talker alone is sufficient for prototype |

> Note: distinct from the wiki **maintainer**, which is implemented and runs
> continuously in the background (session-end trigger + a periodic scanner,
> see `03-architecture.md`), not just the deferred latency-prefetch pattern above.

---

## Surface 2 &mdash; Data Donation (minimal, seed-file only)

For the prototype, donation = running `uv run inv corpus.seed`. There is no donor-facing UI.

The corpus seed script (`tasks/corpus.py`) reads `eval/corpus/synthetic.json` and inserts:
- 2 fictional donors with 4&ndash;5 evidence chunks each
- Two languages (English + Spanish) to validate multilingual paths

The full donation surface (AI-led interview, questionnaire, media upload, consent management) is designed in detail in [`docs/archive/v1-product-surfaces.md`](archive/v1-product-surfaces.md) and will be built in a later sprint.
