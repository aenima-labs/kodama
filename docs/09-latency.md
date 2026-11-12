# Kodama — Latency Analysis

> **Status:** Hosted baseline filled from Cloud Run `turn.latency` (A7). Sentence-chunk TTS is a no-go.
> **Last updated:** 2026-09-15

---

## How to measure

Every completed **voice** turn emits two artefacts (text-mode `/turns` skips TTS — do not use it for this baseline):

1. **Structured slog record** (`turn.latency`) on the backend — search hosted logs with:
   ```bash
   uv run inv deploy.logs --env=dev | grep turn.latency
   ```

2. **`agent.metrics` data-channel message** — visible in the donor app's activity log (tap the bug icon in the top-right of the Kodama app).

Fields logged:

| Field | Meaning |
|---|---|
| `stt_ms` | Whisper transcription wall time |
| `llm_ttft_ms` | Time to first text token from the LLM |
| `llm_total_ms` | Full LLM call (tool calls + text generation) wall time |
| `tts_ms` | TTS synthesis wall time (full reply today) |
| `send_ms` | Data-channel chunked delivery time |
| `total_ms` | End-to-end from VAD utterance dispatch to audio sent |

The VAD itself also logs `vad_duration_ms` (the wall time of the speech segment,
including the trailing silence window that confirms end-of-turn) in
`vad: utterance captured` events. Add this to `total_ms` to get perceived latency
from the listener's perspective.

Hosted stack (`config/gcp.yaml`): OpenAI `whisper-1` + `gpt-5.6-luna` + ElevenLabs `eleven_turbo_v2_5`. Do not fill this table from a local Piper/Ollama session.

---

## Target latency budget (hosted)

These replace the 2026-06 local-stack numbers (Whisper `base.en` / Ollama `gemma4:e4b` / Piper). They are **targets**, not measurements.

| Stage | P50 target (hosted) | Current measurement |
|---|---|---|
| VAD end-of-turn silence | ~600 ms (inherent: 30 frames × 20 ms) | not in `turn.latency` |
| Audio upstream (WebRTC / LiveKit Cloud) | <80 ms | not isolated |
| Whisper STT (`whisper-1`) | 400–900 ms | **P50 ≈ 1.3 s** (high variance; outliers >2 s) |
| LLM TTFT (`gpt-5.6-luna`) | 400–1200 ms | **not split** (`llm_ttft_ms` == `llm_total_ms`) |
| LLM total (including tool calls) | 1500–4000 ms | **P50 ≈ 1.0 s** (P90 ≈ 3.2 s when tools/long) |
| ElevenLabs TTS (full reply) | 800–2500 ms | **P50 ≈ 0.5 s** |
| Data-channel delivery | <100 ms | **P50 ≈ 5 ms** |
| **End-to-end (`total_ms`, voice turns)** | **~4–8 s** | **P50 ≈ 3.3 s, P90 ≈ 6 s** |

---

## Sentence-chunk TTS — go / no-go (A7)

Outbound audio is still one complete WAV on `tts.audio`, played when `received == total` (`voice_session.go` `sendTtsAudio`; donor `_handleTtsChunk`). RTP (`tts_track.go`) is test-only and stays Horizon B.

**Decision (2026-09-15): no-go.**

Hosted P50 from Cloud Run `turn.latency` (22 voice turns with `stt_ms > 0`, 2026-08-24 → 2026-09-03, `kodama-api-dev`):

- STT P50 ≈ **1.3 s**
- LLM total P50 ≈ **1.0 s** (and `llm_ttft_ms` equals `llm_total_ms` in every sample — first-token is not actually split out today)
- TTS P50 ≈ **0.5 s**
- send P50 ≈ **5 ms**
- end-to-end P50 ≈ **3.3 s** (P90 ≈ 6 s)

TTS is ~15% of P50 total. Sentence-chunking on the data channel would be a **small** change (sequential `Synthesize` per sentence + a client playback queue, because `offset == 0` resets the buffer) but would not move Patient-0 feel. STT + LLM dominate. Do not spend the week on it. RTP stays Horizon B. Revisit only if a later model/voice makes `tts_ms` the majority of `total_ms`.

See also OD-002 (inbound RTP closed; outbound remains data-channel).

### Clause speech (speech.clauses, 2026-11-12, off by default)

Revisited for a different reason than TTS time: the output checks (uncited claim, greeting, advice) run on the whole reply after the model has finished, so nothing is spoken until the slowest part of the turn is over. With the presence setting `speech.clauses=on` (`kdctl settings set speech.clauses=on`), a voice turn streams the model reply. Its first sentence (at least 40 characters) is checked as soon as it is written and, when it passes, is synthesized and sent as its own clip while the model goes on writing. The whole reply is then checked exactly as before:
- **The checked reply still starts with the spoken sentence:** the rest follows as a second clip.
- **The checks changed the reply:** the rest is withheld. What was spoken is never taken back, and nothing is spoken before its check.
- **The first sentence fails its check, or the turn has an advice topic:** the turn falls back to one clip after the whole-reply checks.

The turn document records it under `speech` (early clip, check time, whether the rest was withheld). The client must queue clips: `kodama_core` does from `ClipQueue`, and older app builds cut the first clip off when the second arrives. The gain depends on the model server running the check beside the still-streaming reply; a local Ollama with `OLLAMA_NUM_PARALLEL=1` runs them one after the other.

---

## Known bottlenecks (hosted)

1. **VAD end-of-silence window (600 ms)** — inherent to the energy-based VAD (`EndSilenceFrames = 30`, each 20 ms). Barge-in or streaming STT would remove it; both are deferred.

2. **Full-reply TTS before first audio** — ElevenLabs synthesises the whole turn, then the client waits for every `tts.audio` packet. This is the sentence-chunk candidate above.

3. **LLM total with tools** — listener turns that `memorome_search` will sit well above the no-tool target. That is quality, not a bug.

4. **Whisper batch STT** — cloud Whisper is still utterance-at-once, not streaming.

---

## Measurements

Hit TestFlight (or `uv run inv donor.run --hosted`) for a handful of short turns, then:

```bash
uv run inv deploy.logs --env=dev 2>&1 | grep -E 'turn.latency|vad: utterance'
```

Hosted `kodama-api-dev` `turn.latency` (jsonPayload). Rows with `stt_ms = 0` are speak-first / idle (no Whisper) and are omitted from P50. Query:

```bash
gcloud logging read \
  'resource.type="cloud_run_revision" AND resource.labels.service_name="kodama-api-dev" AND jsonPayload.msg="turn.latency"' \
  --project=kodama-500509 --limit=30 --freshness=30d \
  --format='csv(timestamp,jsonPayload.stt_ms,jsonPayload.llm_ttft_ms,jsonPayload.llm_total_ms,jsonPayload.tts_ms,jsonPayload.send_ms,jsonPayload.total_ms)'
```

| Date | Turn | VAD ms | STT ms | LLM TTFT ms | LLM total ms | TTS ms | Total ms | Notes |
|---|---|---|---|---|---|---|---|---|
| 2026-09-03 | 1 | — | 1226 | 1503 | 1503 | 645 | 3386 | session `8a66f4f1` |
| 2026-09-03 | 2 | — | 2704 | 988 | 988 | 525 | 4224 | same session |
| 2026-09-02 | 1 | — | 867 | 804 | 804 | 466 | 2725 | session `1537e8be` |
| 2026-09-02 | 2 | — | 2881 | 991 | 991 | 502 | 5084 | |
| 2026-09-02 | 3 | — | 1520 | 927 | 927 | 404 | 2857 | |
| 2026-09-01 | 1 | — | 785 | 3181 | 3181 | 452 | 4429 | long LLM |
| 2026-09-01 | 2 | — | 536 | 1012 | 1012 | 388 | 2463 | session `bdca8acc` |
| 2026-09-01 | 3 | — | 2131 | 922 | 922 | 545 | 4172 | |
| 2026-09-01 | 4 | — | 1030 | 4347 | 4347 | 322 | 5709 | tool-heavy |
| **P50 (n=22, stt>0, 30d)** | | — | **1259** | **= total** | **1035** | **498** | **3348** | see go/no-go |

STT P50 is above the 400–900 ms target; TTS is *faster* than the hosted target. The local-stack 1.5–2.5 s end-to-end target is not realistic for Patient 0.

---

## Optimisation roadmap

1. **Done (hosted models)** — OpenAI Whisper + `gpt-5.6-luna` + ElevenLabs on GCP. Local Piper/Ollama remains the compose default.
2. **No-go (A7)** — sentence-chunked TTS on the existing data channel. Hosted P50 is STT+LLM bound, not TTS. RTP stays Horizon B.
3. **M1c** — strip markdown before TTS to reduce token count and avoid synthesis artifacts.
4. **Horizon B** — outbound RTP track (`tts_track.go`); streaming STT to cut the 600 ms VAD window and the ~1.3 s Whisper P50.
