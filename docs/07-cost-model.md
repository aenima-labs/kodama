# Kodama &mdash; Cost Model

> **Last updated:** 2026-11-02

---

## Local prototype (current stack)

| Component | Run cost | Notes |
|-----------|----------|-------|
| Ollama (gemma4:e4b) | $0 | Runs on Mac host GPU; electricity only |
| whisper.cpp (base.en) | $0 | ARM64 CPU inference in docker |
| Piper TTS | $0 | ARM64 CPU in docker |
| LiveKit OSS | $0 | Self-hosted |
| SQLite + FTS5 + embedded NATS | $0 | Local docker volumes |
| **Total per session** | **$0** | Bounded only by Mac hardware |

**Latency targets (M-series Mac, warm cache):**
- Whisper base.en: ~300 ms for a 5s utterance
- Ollama gemma4:e4b TTFT: 400&ndash;700 ms
- Piper TTS TTFA: 100&ndash;200 ms
- **End-to-end (P50):** ~1&ndash;1.5 s

---

## GCP-dev today (estimated 2026-11-02)

Estimated from the deployed configuration, not from billing (the project has no BigQuery billing export; the console's Billing reports are the source of truth).

| Component | Configuration | Approx. per month |
|-----------|---------------|-------------------|
| `kodama-api-dev` (Cloud Run) | min 1, max 1 instance, 2 vCPU, 2 GiB, CPU always allocated | ~$105 |
| `kodama-catalog-dev` (Cloud SQL Postgres) | `db-f1-micro`, 10 GB, zonal | ~$10–12 |
| `kodama-platform-dev` (Cloud Run; frontend + catalog API in one container) | min 0, 1 vCPU, 1 GiB | a few dollars at platform traffic |
| `circumstances-run-dev` (Cloud Run Job) | per eval run | cents per run |
| Artifact Registry | ~4.5 GB of images | <$1 |
| Cloud Storage (memoromes, media, web apps, state) | small | <$1 |
| **GCP total** | | **~$120–130** |

Billed elsewhere, by usage: LiveKit Cloud, OpenAI (LLM, STT, embeddings, eval judges), ElevenLabs (TTS), Vertex Gemini when a presence uses it. A production copy of the same shape would roughly double the GCP line; none is planned; the demo runs on dev ([`16-demo.md`](16-demo.md) §6).

## Cloud path (GCP dev already runs a cheaper variant)

These numbers were a 2026-04 sketch (Vertex + Deepgram + Cloud SQL + GKE). What actually runs on GCP dev is Cloud Run + SQLite/Litestream + LiveKit Cloud + OpenAI/ElevenLabs. Treat the table as order-of-magnitude only.

### Per-session unit costs

A session = 30-minute voice conversation, ~60 turns, ~200 tokens/turn average.

| Component | Unit | Rate (est.) | Per-session |
|-----------|------|-------------|-------------|
| Deepgram STT (Nova-3) | per minute | $0.0059/min | $0.177 |
| Vertex AI Gemini 2.5 Flash | per 1M tokens | $0.15/M in + $0.60/M out | ~$0.025 |
| ElevenLabs TTS | per 1K chars | $0.18/1K chars | ~$0.090 |
| SQLite hybrid retrieval | negligible at this scale | — | ~$0.001 |
| LiveKit OSS (GKE egress) | ~50 MB/session | $0.08/GB | ~$0.004 |
| **Total per 30-min session** | | | **~$0.30** |

### Monthly fixed cost (small-scale pilot, 200 sessions/month)

| Component | Monthly cost |
|-----------|-------------|
| GKE Autopilot (API + workers) | ~$40 |
| Cloud SQL Postgres (db-custom-2-7680) | ~$120 |
| GCS storage (50 GB media) | ~$1 |
| NATS (within GKE) | $0 |
| Variable (200 sessions × $0.30) | $60 |
| **Total** | **~$221/month** |

At 1000 sessions/month the variable cost grows but fixed cost is shared:
~$40 + $120 + $1 + $300 (variable) = **~$461/month**.

### Break-even vs. cost crossover

The local stack beats cloud until the Mac hardware becomes the bottleneck (~4 concurrent sessions on an M3 Pro). At that point, one Cloud Run instance for the agent-worker replaces the Mac at ~$20/month (without STT/LLM/TTS costs).

---

## Next steps for cost modeling

- Benchmark actual Ollama TTFT and whisper latency on the specific Mac model.
- Measure Gemini Flash token counts on the synthetic corpus to calibrate the cloud path.
- Evaluate a larger/slower cloud model for the memorizer slot ($0 model cost on Gemma, GPU at ~$0.0002/hour).
