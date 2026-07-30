# Kodama &mdash; Prototype Scope

> **Last updated:** 2026-04-28

## Definition of "done" for the prototype

The prototype is complete when all of the following are true:

1. `uv run inv dev.up` starts all services and prints health-OK for each.
2. `uv run inv corpus.seed` loads both synthetic donors without error.
3. `uv run inv mobile.run` opens the Flutter app on macOS.
4. Holding the mic button and asking "Where did Elias work?" results in a spoken answer that cites the railroad evidence chunk &mdash; with zero confabulated facts.
5. Asking "What did Elias think about spaceflight?" returns an in-character abstention (corpus is silent).
6. A transcript clip card appears on screen for the cited chunk.
7. P50 end-to-end TTFA on a warm cache is under 2 s on an M-series Mac.

---

## Surface 1 &mdash; Interactive Retrieval

### IN

| Feature | Notes |
|---------|-------|
| Voice in / voice out | Mic → whisper → Ollama → Piper |
| `retrieve_evidence` (dense + BM25 + RRF) | pgvector + pg_search |
| `cite` + provenance binding | No uncited assertions |
| `abstain` | When corpus is silent |
| Transcript clip reveal card | Via LiveKit data channel |
| Session transcript persisted | Postgres `sessions.transcript` |

### OUT

| Feature | Reason |
|---------|--------|
| NFC unlock | No hardware + no auth infra |
| Presence / recipient access control | Auth deferred |
| Rate limiting / dependency detection | Policy layer deferred |
| Fade / lifecycle state | Deferred |
| Voice cloning | Needs consent infra |
| Photo reveal card | Multi-modal corpus not seeded |
| Barge-in | Audio format OD-002 unresolved |
| Slow Thinker prefetcher (dual-agent semantic-cache prefetch, see `01-references.md`) | Fast Talker sufficient for prototype |
| Donor onboarding UI | Replaced by corpus.seed script |

> Note: "Slow Thinker" above refers specifically to the deferred Fast-Talker/
> Slow-Thinker *latency prefetch cache* pattern. It is unrelated to the wiki
> **maintainer**, which is implemented and — since the identity/continuity
> work in `03-architecture.md` — runs continuously in the background
> (`internal/app/pipeline.runMaintenanceScanner`), not just at session end.

---

## Surface 2 &mdash; Corpus (seed script only)

### IN

| Feature | Notes |
|---------|-------|
| `uv run inv corpus.seed` | Loads `eval/corpus/synthetic.json` |
| 2 fictional donors, 2 languages | Elias (EN), Marta (ES) |
| Evidence chunks in pgvector | Zero-vector placeholder; real embeddings from `pipeline-worker` |

### OUT

| Feature | Reason |
|---------|--------|
| AI-led interview | Deferred |
| Questionnaire flows | Deferred |
| Media upload | Deferred |
| Consent management | Deferred |
| Processing pipeline (automatic) | Manual seed only for prototype |

---

## How to run the first smoke test

```bash
# 1. Start Ollama on the Mac host (GPU inference)
ollama serve &
uv run inv llm.pull --model=gemma3:4b

# 2. Copy and fill in secrets
cp config/secrets.example.yaml config/secrets.yaml
# Edit config/secrets.yaml:
#   livekit.api_secret: devsecret   (dev mode default)
#   storage.secret_key: minioadmin  (MinIO default)

# 3. Start the backend stack
uv run inv dev.up

# 4. Seed the synthetic donor corpus
uv run inv corpus.seed

# 5. Verify backend health
curl http://localhost:8080/health  # → {"status":"ok"}

# 6. Launch the Flutter app on macOS
uv run inv mobile.run --device=macos

# 7. In the Flutter app:
#    a. Tap the play button — the app calls POST /v1/sessions
#    b. The agent worker joins the LiveKit room
#    c. Hold the mic button and say: "Where did Elias work?"
#    d. Release. The app sends the WAV to the agent worker.
#    e. The agent: transcribes → retrieves railroad chunk → cites → replies via Piper
#    f. Hear the reply. A transcript clip card should appear on screen.
#    g. Hold mic again and say: "What did Elias think about space travel?"
#    h. Hear the agent abstain (corpus is silent).
```

## Acceptance measurements (to be filled in after smoke test)

| Metric | Target | Measured |
|--------|--------|---------|
| P50 TTFA (warm cache, gemma3:4b, M-series Mac) | &lt;2 s | TBD |
| Citation accuracy on synthetic corpus | 100% | TBD |
| Abstention on out-of-corpus questions | 100% | TBD |
| Corpus seed success | Both donors loaded | TBD |

## Known open items before the smoke test can pass

1. **Mic recording** — `_MicButton.onHoldEnd` in `mobile/lib/screen/session_screen.dart` has a TODO for WAV encoding via the `record` package. Implement this to send real audio.
2. **Audio loop** — `readAudioTrack` in `voice_session.go` has a TODO for RTP sample reading (OD-002). For the prototype, audio arrives via the data channel; the Flutter app sends WAV bytes on topic `"audio"`.
3. **Embedding** — `corpus.seed` loads zero-vector embeddings. Dense ANN search will return empty results until real embeddings are computed (run `pipeline-worker` against the corpus, or embed locally via Ollama `/api/embed`).
4. **agent-worker session routing** — `cmd/api` creates sessions but does not yet publish to `sessions.start` NATS subject. Add `nc.Publish("sessions.start", payload)` to the API handler after the LiveKit token is issued.
