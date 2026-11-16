# Kodama — Latency Analysis

> **Status:** Hosted baseline filled from Cloud Run `turn.latency` (A7). Filling the silence (speculation, parallel gates, fillers, chunked TTS) built 2026-11-03, ported onto main 2026-11-15; hosted numbers not measured yet.
> **Last updated:** 2026-11-15 (filler levels)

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

## Filling the silence (2026-11-03)

In the demo the guide was silent for several seconds after each question: VAD tail, STT, two classifier round trips, the whole LLM reply, the whole TTS clip, in that order. The voice turn now keeps the conversation moving while the reply is prepared. Each part is a `voice:` switch in `config/base.yaml` (`config.VoiceConfig`); all are on by default, and all off is the old sequential turn.

| Part | What it does | Code |
|---|---|---|
| `speculate` | As soon as a speech chunk is transcribed, the listener reply starts on a **fork** of the ADK session, with the text the turn would carry if dispatched now. It runs while the gates decide and while Kodama waits for the rest of a paused thought. Dispatching exactly that text adopts the fork (its events are appended to the live session, its tool callbacks replayed). A new chunk restarts it; "not addressed" or an end-of-turn gate error drops it (an addressing gate error answers anyway, so the fork stays). Donor sessions never speculate: onboarding tools write state. | `speculation.go`, `adk_fork.go` |
| `parallel_gates` | Addressing and end-of-turn classifiers run at once under one speech-cancel watch (two watchers would race for the one coalesced `SpeechStartCh` signal). | `turn_gates.go` |
| `fillers` | Short phrases ("Hmm.", "Let me look into that.", "I'd need to dig into this. Hold on.") are synthesized once per session in the session's voice. How many, and when, is the presence's filler level (below). A memorome lookup turns the next filler into a lookup phrase: the first one at its usual time, or, after "Hmm.", a short gap after it ends rather than right behind it. A reply already written gets 1 s of grace. A question, or a turn the listener closed by hand, starts its fillers while the end-of-turn gate still decides; for a listener, only once the speech gate has let it through, so a question between visitors gets no "Hmm." before it is held back. Any other chunk waits for the gates, so a paused thought is not talked over. Never saved as a turn, never in the transcript. | `filler.go` |
| `chunked_tts` | The reply is spoken sentence by sentence (first chunk 40–160 chars, later ≤320). Chunk n+1 is synthesized while the client plays chunk n. | `speech_chunks.go` |

All turn audio — fillers and reply chunks — goes through one `turnSpeaker` (`speaker.go`). It serializes sends, keeps VAD capture muted until everything queued has played (`MuteFor` from a running playback cursor, not per clip), and owns the barge-in watch for the whole turn, so a barge-in during a filler also drops the reply. The playback cursor starts a clip once its paced send is done, since the client plays a clip only when all of it has arrived.

**Client contract.** Fillers and chunks need a client that plays `tts.audio` clips in order instead of replacing the playing one. `kodama_core` `TtsQueue` does, and says so with `"tts": "queue"` on `listen.mode` (sent when the agent joins). An older client gets one whole clip and no fillers. `tts.stop` clears the queue.

**Transport.** Every clip goes out as 792-byte `tts.audio` messages (`maxDataMessage`, `data_limit.go`), paced by one session-wide token bucket (`ttsPacer`: 32 KB burst, then 400 KB/s), so a filler and the reply's sentences sent back to back do not each get a fresh burst. A clip that lost a chunk on the way plays with the gap silent when the next clip of the turn starts or when the agent goes back to listening (`TtsChunkAssembler.startsNewClip` / `takePartial`).

**Filler level per presence.** `models.fillers` in the presence's settings document: `level` is `off`, `light` (one phrase, after 2.5 s), `normal` (the default: up to two, the first after `voice.filler_after_ms`, 1.5 s, the next 4 s after it ends) or `heavy` (up to three, the first after 1 s, then every 3 s); `after_ms` overrides the level's first wait. Set it with `kdctl settings set --presence <slug> fillers=light fillers.after_ms=2000`, or under Fillers in the platform's settings editor. A deployed change reaches live sessions without a restart. The deployment switch below still turns fillers off for every presence.

On hosted dev (15 Nov, before the level, the gap and the early start) two of five spoken turns said "Hmm." and the lookup phrase back to back and were then silent for 8–10 s, and one turn whose gates took 5 s heard nothing until 6.7 s.

**Switching it off.** Each switch is also an env var on the agent, e.g. `KODAMA_VOICE__FILLERS=false`, `KODAMA_VOICE__CHUNKED_TTS=false`, `KODAMA_VOICE__SPECULATE=false`, `KODAMA_VOICE__PARALLEL_GATES=false`.

**Also fixed.** `cmd/kodama` (`internal/app/agent`) never wired `OnSpeechStart`, `OnBargeIn`, or `MuteFor`; only the legacy `cmd/agent-worker` did. Hosted sessions had no barge-in, no speech-supersede cancellation, and unmuted the mic the moment the reply was sent rather than after it played.

**`turn.latency` fields.** `first_audio_ms` (end of speech → first clip, a filler included) is the silence the listener sits through. `reply_audio_ms` is end of speech → first reply clip. `send_ms` is now the whole speak loop (synthesis of every chunk plus sends), since synthesis overlaps playback. `fillers` and `speculation_adopted` say what happened.

**Simulated effect** (`TestSimTurn_ShortensTheSilence`, hosted delays ÷4: STT 1.3 s, each classifier 0.5 s, a 3 s reply with a lookup, ElevenLabs ~3 ms/char, a 420-char reply):

| | First audio | First reply audio |
|---|---|---|
| Sequential (all off) | 7.4 s | 7.4 s |
| All on | 1.8 s (filler) | 5.5 s |

What is left between "reply written" and "reply audio" is the output gate (the uncited-claim classifier runs after the reply) and the first chunk's TTS. Streaming STT would let speculation start mid-utterance through the same `speculate` call.

## Sentence-chunk TTS — go / no-go (A7)

> Superseded 2026-11-03 by "Filling the silence" above: chunking is now worth it because it also carries fillers, and the client queue it needed exists.

Outbound audio was one complete WAV on `tts.audio`, played when `received == total` (`voice_session.go` `sendTtsAudio`; donor `_handleTtsChunk`). RTP (`tts_track.go`) is test-only and stays Horizon B.

**Decision (2026-09-15): no-go.**

Hosted P50 from Cloud Run `turn.latency` (22 voice turns with `stt_ms > 0`, 2026-08-24 → 2026-09-03, `kodama-api-dev`):

- STT P50 ≈ **1.3 s**
- LLM total P50 ≈ **1.0 s** (and `llm_ttft_ms` equals `llm_total_ms` in every sample — first-token is not actually split out today)
- TTS P50 ≈ **0.5 s**
- send P50 ≈ **5 ms**
- end-to-end P50 ≈ **3.3 s** (P90 ≈ 6 s)

TTS is ~15% of P50 total. Sentence-chunking on the data channel would be a **small** change (sequential `Synthesize` per sentence + a client playback queue, because `offset == 0` resets the buffer) but would not move Patient-0 feel. STT + LLM dominate. Do not spend the week on it. RTP stays Horizon B. Revisit only if a later model/voice makes `tts_ms` the majority of `total_ms`.

See also OD-002 (inbound RTP closed; outbound remains data-channel).

---

## Known bottlenecks (hosted)

1. **VAD end-of-silence window (900 ms)**: inherent to the energy-based VAD (`EndSilenceFrames = 45` in `config/base.yaml`, each 20 ms). Barge-in or streaming STT would remove it; both are deferred. The window is counted in RTP time, not in packets received. Clients publish the mic with Opus DTX, so once the listener stops talking the browser sends about 5 packets a second instead of 50. Counting packets stretched the 900 ms to about 7.4 s on every spoken turn until 15 Nov 2026 (`rtpClock` in `internal/livekit/room.go`). Every `turn.latency` field starts at the VAD flush, so none of them showed it. `vad: utterance captured` shows it as `vad_duration_ms` far above `duration_ms` plus the window.

2. **Full-reply TTS before first audio** — addressed by `chunked_tts` (see "Filling the silence"); older clients still get the whole clip.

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
2. **Done (2026-11-03)** — speculation, parallel gates, fillers, and sentence-chunked TTS on the existing data channel ("Filling the silence"). Supersedes the A7 no-go. RTP stays Horizon B.
3. **M1c** — strip markdown before TTS to reduce token count and avoid synthesis artifacts.
4. **Horizon B** — outbound RTP track (`tts_track.go`); streaming STT to cut the 600 ms VAD window and the ~1.3 s Whisper P50.
