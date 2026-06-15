# Kodama &mdash; Risk Register

> **Last updated:** 2026-04-28

---

## Prototype-blocking risks

### R-001 — Mic recording in Flutter on macOS

**Risk:** The `record` package's macOS desktop support may require entitlements (microphone permission) that need Xcode-level configuration. The current `_MicButton.onHoldEnd` has a TODO for WAV encoding.

**Likelihood:** Medium. macOS entitlements are well-documented but often forgotten the first time.

**Impact:** Blocks end-to-end smoke test.

**Mitigation:** Follow the `record` package README for macOS: add `NSMicrophoneUsageDescription` to `Info.plist`, enable the Microphone entitlement in the Runner target. Budget ~1 hour.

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

**Risk:** `uv run inv corpus.seed` inserts chunks with zero-vector embeddings. Dense ANN search (pgvector) will return random or empty results.

**Likelihood:** Certain — this is a known gap.

**Impact:** Tri-path retrieval falls back to BM25 only. Keyword queries work; semantic ("show me something hopeful") do not.

**Mitigation:** After seeding, run the pipeline worker to compute real embeddings:
```bash
# Pull an embedding model
ollama pull nomic-embed-text
# Run the pipeline worker manually against the corpus
# (pipeline-worker reads corpus seeds from the NATS queue)
```
Or implement a one-shot `uv run inv corpus.embed` task that embeds all chunks via `http://localhost:11434/api/embed`.

---

### R-005 — LiveKit audio format negotiation (OD-002)

**Risk:** LiveKit on macOS Flutter uses Opus 48 kHz stereo. The agent worker's `readAudioTrack` has a TODO; audio arrives via data channel (WAV bytes) for the prototype. RTP track reading is not yet implemented.

**Likelihood:** Certain for the current prototype.

**Impact:** Voice audio must be sent as a data packet (`topic="audio"`), not as a native WebRTC audio track. This is a prototype limitation, not a production design.

**Mitigation:** The prototype workaround (data channel WAV) is already implemented. For production, implement `readAudioTrack` using `pion/webrtc`'s `track.ReadRTP()` and a Go Opus decoder.

---

## Post-prototype risks (tracked but not blocking)

| ID | Risk | Notes |
|----|------|-------|
| R-006 | adk-go upstream API changes breaking our fork | Weekly `diff` against upstream; maintain a minimal local-changes list in `FORK.md` |
| R-007 | Gemma 4 multilingual quality gap vs. Qwen for non-English donors | Deferred to multilingual eval sprint (OD-001) |
| R-008 | PKG extraction quality (extractor agent on small models) | Extractor not built yet; deferred to post-prototype |
| R-009 | ParadeDB / pg_search compatibility with Cloud SQL | Cloud SQL supports custom extensions via `cloudsql.enable_pg_search`; validate before cloud sprint |
| R-010 | NATS JetStream message loss under pod restart | Use `JetStream.Publish` with ACK confirmation; add DLQ |
