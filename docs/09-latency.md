# Kodama — Latency Analysis

> **Status:** Instrumentation added — measurements pending (fill in after running with dev stack)
> **Last updated:** 2026-06-25

---

## How to measure

Every completed turn now emits two artefacts:

1. **Structured slog record** (`turn.latency`) on the backend — search logs with:
   ```bash
   uv run inv dev.logs --service=kodama | grep turn.latency
   ```

2. **`agent.metrics` data-channel message** — visible in the donor app's activity log (tap the bug icon in the top-right of the Kodama app).

Fields logged:

| Field | Meaning |
|---|---|
| `stt_ms` | Whisper transcription wall time |
| `llm_ttft_ms` | Time to first text token from the LLM |
| `llm_total_ms` | Full LLM call (tool calls + text generation) wall time |
| `tts_ms` | TTS synthesis wall time |
| `send_ms` | Data-channel chunked delivery time |
| `total_ms` | End-to-end from VAD utterance dispatch to audio sent |

The VAD itself also logs `vad_duration_ms` (the wall time of the speech segment,
including the trailing silence window that confirms end-of-turn) in
`vad: utterance captured` events. Add this to `total_ms` to get perceived latency
from the listener's perspective.

---

## Target latency budget

| Stage | P50 target | Current measurement |
|---|---|---|
| VAD end-of-turn silence | ~600 ms (inherent: 30 frames × 20 ms) | — |
| Audio upstream (WebRTC) | <50 ms | — |
| Whisper STT (`base.en`, CPU int8) | 200–400 ms | — |
| LLM TTFT (Ollama gemma4:e4b, M-series) | 300–600 ms | — |
| LLM total (including tool calls) | 500–1500 ms | — |
| Piper TTS | 100–200 ms | — |
| Data-channel delivery | <50 ms | — |
| **End-to-end perceived (warm cache)** | **~1.5–2.5 s** | — |

---

## Known bottlenecks (before measurement)

1. **VAD end-of-silence window (600 ms)** — this is inherent to the energy-based
   VAD design (`EndSilenceFrames = 30`, each 20 ms). It cannot be reduced
   without risking premature cut-off. Barge-in or streaming STT (Gemini Live /
   Deepgram) would eliminate this entirely by transcribing in real-time while
   the user speaks.

2. **Piper TTS quality vs speed** — Piper is fast (100–200 ms) but the voice is
   robotic. Cloud TTS (ElevenLabs, Gemini) will be slower (~300–600 ms) but
   sound much better. Streaming TTS (text → audio chunk by chunk) would reduce
   perceived TTFA dramatically.

3. **Ollama LLM (local)** — `gemma4:e4b` on an M-series Mac should reach TTFT of
   300–600 ms. Gemini / OpenAI cloud models typically return TTFT in 200–400 ms
   with better quality. Switching to a cloud model (M1b) will likely save
   200–400 ms and dramatically improve answer quality.

4. **Whisper STT (`base.en`, CPU)** — `faster-whisper` on CPU is 200–400 ms for
   short utterances. Cloud STT (Deepgram, Gemini) is typically 100–200 ms and
   supports streaming.

---

## Measurements (fill in after running)

Run a session with the dev stack and collect latency logs:

```bash
# Start the stack
uv run inv dev.up

# Watch latency logs in real-time
docker logs -f kodama-kodama-1 2>&1 | grep -E 'turn.latency|vad: utterance'
```

| Date | Turn | VAD ms | STT ms | LLM TTFT ms | LLM total ms | TTS ms | Total ms | Notes |
|---|---|---|---|---|---|---|---|---|
| | | | | | | | | |

---

## Optimisation roadmap

1. **M1b** — switch to cloud LLM (Gemini/OpenAI) and cloud TTS (ElevenLabs).
   Expected saving: 200–600 ms on LLM, better voice quality immediately.
2. **M1c** — strip markdown before TTS to reduce token count and avoid synthesis
   artifacts ("asterisk asterisk").
3. **Future** — streaming STT (Deepgram or Gemini Live) to eliminate the 600 ms
   VAD silence window. This requires the realtime pipeline rewrite (deferred).
