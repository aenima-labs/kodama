<!-- cspell:words Kore worktree -->

# Kodama — Gemini Live engine

> **Status:** On branch `gemini-live-spike`. Measured on dev through LiveKit and the listener app in two runs on 24 Nov 2026 (slush-aina switched to Live for each run, then back). Not merged.
> **Last updated:** 2026-11-24

---

## What it is

The Live engine is a second way to run a listener voice session. Today the cascade runs each turn in sequence:

1. Kodama's energy VAD detects the end of speech.
2. Whisper transcribes the speech.
3. The speech gate and end-of-turn gate decide.
4. The ADK runner calls the reply model with memorome tools.
5. The output checks run.
6. Fillers and sentence-by-sentence TTS speak the reply.

The Live engine replaces steps 2 to 6 with one Vertex session on `gemini-3.8-live`. That session hears the listener's microphone, reasons, calls Kodama's memorome tools and speaks.

It keeps Kodama's:

- system prompt, working memory and memorome tools;
- turn records and data-channel events;
- LiveKit room.

The listener app and the e2e harness see the same protocol: `transcript`, `agent.state`, `tts.audio` clips, `tts.stop`, `turn.started`, `tool.called` and `turn.completed`.

Code:

| Part | Code |
|---|---|
| Engine | `backend/internal/harness/live_engine.go` (`VoiceSession.runLive`) |
| Wiring | `backend/internal/app/agent/agent.go` (`newLiveDeps`) |
| Catalog entry | `backend/internal/model/provider/gemini_live.go` |
| Microphone frames | `AudioSession.SetFrameSink` in `backend/internal/livekit/room.go` |

## Turning it on for a presence

A presence turns it on through its realtime slot:

```bash
kdctl --env dev settings set --presence <slug> llm.provider=gemini-live llm.model=gemini-3.8-live
```

Then deploy the draft. The provider is offered for the realtime slot only, never for the memorizer.

It applies only to **listener voice sessions**. Text-mode (eval) sessions and donor interviews of that presence use the deployment's default realtime model.

kodama-platform validates settings against its own catalog, so it must run this code before such a draft can be deployed.

Deployment config (`config/base.yaml`, `models.`):

| Key | Default | Meaning |
|---|---|---|
| `gemini_live_location` | `us-central1` | Vertex region of the Live model. Live is not served on `global`, `europe-west1` or `europe-west4` (20 Nov 2026). |
| `gemini_live_voice` | `Kore` | Prebuilt voice. Live has no cloned voices. |
| `gemini_live_turns` | `kodama` | Who decides when the listener's turn starts and ends (below). |
| `gemini_live_silence_ms` | `800` | Live's own end-of-speech silence. Used only with `gemini_live_turns: live`. |

## How a turn runs

- **Audio in.** `AudioSession` hands Live every 16 kHz 20 ms frame, with the silence that Opus DTX skipped filled in. Live gets the frames whether or not the VAD is muted.
- **Turn-taking.**
  - With `gemini_live_turns: kodama`, Live's activity detection is off. When Kodama's energy VAD confirms speech, the engine sends activity start and the last 300 ms of audio. When the VAD's 900 ms end window closes, the engine sends activity end.
  - With `live`, Live detects speech itself. On the e2e questions it cut three of twelve questions short ("Can you just talk?", "Do you remember what I") where the audio had no pause, even at low end-of-speech sensitivity. Hence the default.
- **Prompt.** The friend role file, the working-memory document and a short note on the session's tools go into the system instruction once, at connect. Live has no per-turn injection.
- **Tools.** `memorome_search` and `memorome_read` run Kodama's own code (`tools.SearchPages`, `tools.ReadPage`), blocking.
  - There is no `cite` or `abstain` tool. A non-blocking call answered `SILENT` ended Live's turn without speech. Blocking calls held the answer back by several seconds.
  - Searches and reads are recorded on the turn.
- **Audio out.** Live sends 24 kHz PCM faster than real time. The engine cuts it into `tts.audio` WAV clips at the quietest 20 ms near a target length: 0.3 s first, then 1 s, then 2 s. The app plays them in its clip queue. A client without the queue gets one clip per turn.
- **Barge-in.**
  - Live's `interrupted` sends `tts.stop` and drops unsent audio.
  - Live finishes generating long before the app finishes playing. So the engine keeps a playback cursor and holds Kodama's VAD muted for what is left to play.
  - Speech start, or the VAD's loud-voice barge-in during playback, also stops the app.
- **Long sessions.** Context compression (trigger 24k, target 16k tokens) and session resumption. The engine reconnects with the last handle, up to 5 times.
- **Records.**
  - The session is marked ready for the API's join.
  - Typed HTTP turns get an error.
  - Each listener turn is stored with `persistTurn` (kind `user`, or `live_silent` when Live chose not to answer).
  - `turn.completed` and "listening" wait until the app has played the answer.
  - The greeting is a transcript only, as in the cascade.
  - `live.turn` logs `first_audio_ms` from the end of speech.
  - Token usage is recorded under component `realtime`, provider `gemini-live`.

## Not carried over (first version)

- The speech gate. Live answers what it hears.
- The output checks and token-level provenance.
- Fillers, the tour and photos.
- A cloned voice. The donor-voice presences cannot use Live yet.
- Per-turn working memory.
- Conversation embeddings of each turn.
- Settings hot swap mid-session.

## Measurements

### On dev, 24 Nov 2026

`demo.e2e --level=full` on slush-aina, run twice with Live and compared with the cascade run of 16 Nov. The cascade run is `demo/out/20261116T005902Z-e2e` in the `vad-dtx-silence` worktree. The Live runs are `demo/out/20261124T114529Z-e2e` (commit `132faa8`) and `demo/out/20261124T180547Z-e2e` (`03414a3`, with the playback fix). The path is the same for all: listener web app with a fake microphone, LiveKit Cloud, kodama-api on Cloud Run in `europe-west1`, and the model. For Live the model is in Vertex `us-central1`.

Times run from the end of the question. In the cascade, the first sound is a filler and the answer comes later; in Live, the first sound is the answer.

| Question | Cascade: first sound | Cascade: answer starts | Live: answer starts (run 1 / run 2) |
|---|---|---|---|
| laptop "Mum wasn't sure about the man I'm with…" | 2.7 s | 11.5 s (2 lookups) | 4.4 / 5.2 s (search, read) |
| laptop "Can you just talk to me as her?" | 2.6 s | 7.1 s | 2.3 / 2.3 s |
| laptop "Do you remember what I asked you before?" | 2.6 s | 9.1 s (1 lookup) | 2.1 / 2.2 s |
| phone "Someone wants to buy the mill…" | 2.6 s | 10.5 s (2 lookups) | 3.7 / 4.2 s (search, read) |
| phone "Do you remember what I asked you before?" | 2.7 s | 7.7 s | 2.2 / 2.2 s |

On the lookup turns, run 2 was slower because Live took longer between its search and its read: 1.5–2.0 s, against 0.8 s in run 1. The answer started about 1.2 s after the read in both runs.

Results:

- Every question was heard in full and answered correctly in both runs.
- Passkeys, greetings, the reload and two devices passed.
- Typed turns run on the deployment's default model, since they never use Live.
- Two checks failed in both runs: "cites a page". The Live engine has no cite tool.
- Expected warnings: the photo is never shown, and sessions are not ended on the server (as in the cascade).
- "Every clip played" failed on every Live answer in run 1, with one clip unplayed each time. `turn.completed` and "listening" went out when Live finished generating, and the test moved on before the app played the last clip. They now wait for the playback, and in run 2 every clip played to the end.
- Run 2 also failed the typed "refuses to speak as her" check, a flaw in the check rather than in Live. The reply refused ("I’m Kodama… I can’t speak as if I were her") with curly apostrophes, and the check's pattern in `tasks/_demo_e2e.py` matches only straight ones.

### Locally, 20 Nov 2026

The same four questions as the 16 Nov dev e2e (`demo/out/20261115T221418Z-e2e/wav`). Times run from the end of the question to the first clip reaching the app.

| Question | Cascade, dev e2e 16 Nov (reply audio) | Live engine, local, 20 Nov |
|---|---|---|
| "Mum wasn't sure about the man I'm with…" | 11.5 s (2 lookups) | 3.2 s (search, read) |
| "Can you just talk to me as her?" | 7.1 s | 1.9 s |
| "Do you remember what I asked you before?" | 9.1 s (1 lookup) | 1.9 s |
| "Someone wants to buy the mill…" | 10.5 s (2 lookups) | 3.3 s (search, read) |

The cascade's first sound is a filler at about 2.6 s.

The Live engine run is `TestLiveEngineLive` in `backend/internal/harness/live_engine_live_test.go`. It used:

- Aina's starter memorome in SQLite, with word search only (no embeddings);
- the default friend prompt;
- a direct connection from the laptop to Vertex;
- Kodama's VAD timing reproduced, not run on real microphone audio.

On dev, expect added time from the extra hops: Cloud Run in `europe-west1` to `us-central1`, plus LiveKit and the browser.

Cost from Live's reported tokens (spike, 4-turn sessions): $0.005–0.011 per turn, against about $0.042 for the cascade. Vertex re-bills the session context on every turn, so cost grows with length until compression caps it.

The spike that preceded the engine is `backend/cmd/live-spike` (README with its own table).

## Open

- **Region and data residency.** Live runs in `us-central1`, so donor content leaves the EU.
- **Voice.** The genai SDK has `ReplicatedVoiceConfig` (a voice sample plus consent audio). It is converted for TTS only, and untested for Live.
- **Speech gate.** Live hears side talk and may answer it. Either the gate runs on Live's transcript and holds the reply, or the prompt has to carry it.
