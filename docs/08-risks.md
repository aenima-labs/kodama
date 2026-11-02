# Kodama &mdash; Risk Register

> **Last updated:** 2026-08-13
>
> Prototype-blocking items that have shipped (mic/RTP inbound, embed worker, `sessions.start`) are closed below. Remaining gaps: [`docs/06-mvp-scope.md`](06-mvp-scope.md). Cognition / async detection: [`docs/12-cognition.md`](12-cognition.md).

---

## Prototype-blocking risks

### R-001 — Mic recording in Flutter on macOS

**Status:** Closed. Inbound audio is a LiveKit Opus RTP track, not a WAV encoded by the `record` package. Microphone entitlements are in place for the donor/listener apps. Remaining audio-path item is outbound TTS as an RTP track (data channel `tts.audio` works).

---

### R-002 — Ollama / whisper latency on the developer's specific Mac

**Risk:** Benchmarks in the architecture doc are for M-series (Metal). If the developer Mac is Intel or an older M1, Ollama TTFT may be 2–4× slower.

**Likelihood:** Low (most modern Macs are M-series).

**Impact:** TTFA target of &lt;2 s may not be met; experiment feels slow.

**Mitigation:** Run `uv run inv llm.bench` first. If TTFT > 1 s, switch to `gemma3:2b` or `qwen2.5:3b` via `KODAMA__OLLAMA__MODEL=gemma3:2b`.

---

### R-003 — Provenance binding with Ollama function calling

**Risk:** Smaller open models (Gemma 3 4B, Qwen 2.5 7B) may not reliably follow the "always call `cite()` before speaking" instruction. The provenance validator would then reject most tokens.

**Likelihood:** Medium. Instruction-following quality varies.

**Impact:** Replies are silently dropped; the user hears nothing.

**Mitigation:**
1. Tune the system prompt to be more explicit about the tool-call requirement.
2. In the harness, if provenance rejection rate > 50%, fall back to allowing uncited tokens with a logged warning, and route the session to human review via `escalate_to_human`.
3. Evaluate `gemma3:12b` or `qwen2.5:14b` for higher compliance.

---

### R-004 — Zero-vector embeddings in the corpus seed

**Status:** Closed. `corpus.seed` is a deprecated no-op; there is no evidence-chunk corpus. Memorome and conversation embeddings are `BLOB` columns filled asynchronously by the pipeline embed workers. A page with a NULL embedding is skipped by the dense half of hybrid RRF and still searchable via FTS5.

---

### R-005 — LiveKit audio format negotiation (OD-002)

**Status:** Closed for inbound (OD-002). `internal/livekit/room.go` reads Opus RTP, resamples to 16 kHz PCM, and runs energy VAD with barge-in. Outbound TTS remains a data channel (`tts.audio`); tracked as known-gap 1 in `docs/06-mvp-scope.md`.

---

## Post-prototype risks (tracked but not blocking)

| ID | Risk | Notes |
|----|------|-------|
| R-006 | adk-go major-version API changes | Pin `google.golang.org/adk/v2` in `go.mod`; read the release notes before bumping; open PRs upstream rather than re-forking |
| R-007 | Gemma 4 multilingual quality gap vs. Qwen for non-English donors | Deferred to multilingual eval sprint (OD-001) |
| R-008 | PKG extraction quality (extractor agent on small models) | Extractor not built yet; deferred to post-prototype |
| R-009 | ~~ParadeDB / pg_search compatibility with Cloud SQL~~ | Closed — the stack is SQLite + FTS5 + embedding BLOB, Litestream to GCS. No Cloud SQL. |
| R-010 | NATS JetStream message loss under pod restart | Use `JetStream.Publish` with ACK confirmation; add DLQ |

---

### R-011 — Asynchronous guardrail detection window (S0)

**Risk:** The planned L0 guardrail backthought (`docs/12-cognition.md`, archived Drive Product Roadmap v1.9 §2) evaluates turn events off the hot path rather than as a synchronous per-turn gate, chosen specifically to avoid adding guardrail-check latency to every turn. This means an S0-triggering reply (crisis, child safety) could in principle already be generated — and spoken — before the monitor reacts, at minimum on the very first flagged turn of a conversation.

**Likelihood:** Low per-conversation, but non-zero by design; this is the accepted tradeoff of moving off synchronous gates rather than a bug.

**Impact:** A harmful reply reaches the listener/donor before the abrupt session close, escalation, and 24-hour override fire.

**Mitigation:**
1. Minimize monitor lag (event-to-flag latency) — tracked as its own metric per `docs/12-cognition.md` and the roadmap's observability section. `max_turn_lag` for `guardrail` is proposed as 0 (OD-008): a stale warning is omitted, not spoken as current.
2. The hybrid synchronous safety hook: once a conversation's severity state crosses a configurable threshold, arm a lightweight synchronous check in the hot path for that conversation only, bounding the risk window to conversations that are already escalating rather than paying the cost on every turn everywhere.
3. On S0 detection, interrupt in-flight TTS/streaming output immediately rather than waiting for the current utterance to finish.
4. Track false-negative/near-miss incidents via the dedicated flag-event log for Ethics Council audit (see the L0 review notes, §1.5).
