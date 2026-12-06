<!-- cspell:words adkrest Kore worktree -->

# Kodama — Gemini Live engine

> **Status:** Active: on `main` since 27 Nov 2026 ([kodama#104](https://github.com/aenima-labs/kodama/issues/104)); a presence opts in through its realtime slot (below). Measured on dev through LiveKit and the listener app: two runs with clips on 24 Nov 2026 and one with the voice track on 25 Nov.
> **Last updated:** 2026-12-01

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
| `gemini_live_audio` | `track` | How Live's voice reaches the listener: `track` (an audio track in the room) or `clips` (`tts.audio` clips, which stutter; below). |

## How a turn runs

- **Audio in.** `AudioSession` hands Live every 16 kHz 20 ms frame, with the silence that Opus DTX skipped filled in. Live gets the frames whether or not the VAD is muted.
- **Turn-taking.**
  - With `gemini_live_turns: kodama`, Live's activity detection is off. When Kodama's energy VAD confirms speech, the engine sends activity start and the last 300 ms of audio. When the VAD's 900 ms end window closes, the engine sends activity end.
  - With `live`, Live detects speech itself. On the e2e questions it cut three of twelve questions short ("Can you just talk?", "Do you remember what I") where the audio had no pause, even at low end-of-speech sensitivity. Hence the default.
- **Prompt.** The friend role file, the working-memory document and a short note on the session's tools go into the system instruction once, at connect. Live has no per-turn injection.
- **Tools.** `memorome_search` and `memorome_read` run Kodama's own code (`tools.SearchPages`, `tools.ReadPage`), blocking.
  - There is no `cite` or `abstain` tool. A non-blocking call answered `SILENT` ended Live's turn without speech. Blocking calls held the answer back by several seconds.
  - Searches and reads are recorded on the turn. A page Live read is the turn's citation (`cite_paths`), as a read is on the cascade. A turn that only searched cites nothing.
  - The presence's recall settings apply as in the cascade ([`12-cognition.md`](12-cognition.md) §4.1): when they withhold the lookup tools (`recall.tool=off`, or `recall=wait|background|both` without `recall.tool=on`), Live declares neither, refuses a call to one, and the session note says there are no tools. `memorome_neighbors` is not offered.
  - A void page (under `voids/`) in Live's search results carries a `note`: if it matches the question, read it before answering and follow what it says. The session note says the same. On 1 Dec 2026 Live declined starter1 from the void's search excerpt, without a read, and so cited nothing. A read costs a round trip of about 1–2 s, and only on turns where Live reads a void.
- **Audio out.** Live sends 24 kHz PCM at about real time (1.00–1.03×). By default the engine publishes an Opus audio track, `kodama-voice`, in the room and sends one 20 ms frame of it every 20 ms (`voice_track.go`, which the cascade also uses with `voice.audio: track`, `docs/22-cascade-voice-track.md`):
  - An answer starts once 100 ms of it has arrived. If it runs dry in the middle, it resumes once 60 ms has arrived. Between answers the track carries silence, so the stream never stops.
  - The listener's WebRTC stack plays the track as it arrives, with its own jitter buffer and echo cancellation. The web app and the iOS app play an agent's audio track without new code.
  - Safari starts the track's `<audio>` element only from a tap. The app shows "Tap to hear Kodama" while it waits, and plays the element from the next tap (`setVoiceTrackBlocked`).
  - Each answer logs `live.voice`: how much voice was sent, and the silence where Live's audio ran dry.
  - The encoder is libopus through cgo (`audio.NewOpusEncoder`). A build without cgo (the platform image) has none, and there the engine falls back to clips.
- **Clips** (`gemini_live_audio: clips`, or no encoder). The engine cuts the audio into `tts.audio` WAV clips at the quietest 20 ms near a target length: 0.3 s first, then 1 s, then 2 s. The app plays them in its clip queue. A client without the queue gets one clip per turn. This stutters (see the measurements below).
- **Barge-in.**
  - Live's `interrupted` sends `tts.stop` and drops unsent audio.
  - The engine tracks when the listener finishes hearing the answer, and holds Kodama's VAD muted until then. With the track, `MuteFor` starts the mute and `ExtendMute` moves its end, without resetting the count of loud frames that confirms a barge-in.
  - Speech start, or the VAD's loud-voice barge-in during playback, also stops the app. The rest of that answer, still on its way from Live, is dropped.
- **Long sessions.** Context compression (trigger 24k, target 16k tokens) and session resumption. The engine reconnects with the last handle, up to 5 times.
- **Records.**
  - The session is marked ready for the API's join.
  - Typed HTTP turns get an error.
  - Each listener turn is stored with `persistTurn` (kind `user`, or `live_silent` when Live chose not to answer).
  - `turn.completed` and "listening" wait until the app has played the answer.
  - The greeting is a transcript only, as in the cascade.
  - `live.turn` logs `first_audio_ms` from the end of speech.
  - Token usage is recorded under component `realtime`, provider `gemini-live`.

## What the Live engine does not do

- The speech gate. Live answers what it hears.
- The output checks and token-level provenance.
- Fillers, the tour and photos.
- A cloned voice. The donor-voice presences cannot use Live yet.
- Per-turn working memory, and with it recall placement: nothing is recalled for a turn. A Live presence that needs its memories needs the lookup tools (`recall=tool`, or `recall.tool=on`).
- Conversation embeddings of each turn.
- Settings hot swap mid-session.

## Measurements

### On dev, 24 Nov 2026

`demo.e2e --level=full` on slush-aina, run twice with Live and compared with the cascade run of 16 Nov. The cascade run is `demo/out/20261116T005902Z-e2e` in the `vad-dtx-silence` worktree. The Live runs are `demo/out/20261124T114529Z-e2e` (commit `132faa8`) and `demo/out/20261124T180547Z-e2e` (`03414a3`, with the playback fix). The path is the same for all: listener web app with a fake microphone, LiveKit Cloud, kodama-api on Cloud Run in `europe-west1`, and the model. For Live the model is in Vertex `us-central1`.

Times run from the end of the question. In the cascade, the first sound is a filler and the answer comes later; in Live, the first sound is the answer.

| Question | Cascade: first sound | Cascade: answer starts | Live, clips: answer starts (run 1 / run 2) | Live, track: answer starts (run 3, 25 Nov) |
|---|---|---|---|---|
| laptop "Mum wasn't sure about the man I'm with…" | 2.7 s | 11.5 s (2 lookups) | 4.4 / 5.2 s (search, read) | 4.5 s (search only) |
| laptop "Can you just talk to me as her?" | 2.6 s | 7.1 s | 2.3 / 2.3 s | 2.0 s |
| laptop "Do you remember what I asked you before?" | 2.6 s | 9.1 s (1 lookup) | 2.1 / 2.2 s | 2.1 s |
| phone "Someone wants to buy the mill…" | 2.6 s | 10.5 s (2 lookups) | 3.7 / 4.2 s (search, read) | 3.5 s (search, read) |
| phone "Do you remember what I asked you before?" | 2.7 s | 7.7 s | 2.2 / 2.2 s | 2.1 s |

On the lookup turns, run 2 was slower because Live took longer between its search and its read: 1.5–2.0 s, against 0.8 s in run 1. The answer started about 1.2 s after the read in both runs.

Results:

- Every question was heard in full and answered correctly in both runs.
- Passkeys, greetings, the reload and two devices passed.
- Typed turns run on the deployment's default model, since they never use Live.
- Two checks failed in both runs: "cites a page". The Live engine has no cite tool.
- Expected warnings: the photo is never shown, and sessions are not ended on the server (as in the cascade).
- "Every clip played" failed on every Live answer in run 1, with one clip unplayed each time. `turn.completed` and "listening" went out when Live finished generating, and the test moved on before the app played the last clip. They now wait for the playback, and in run 2 every clip played to the end.
- Run 2 also failed the typed "refuses to speak as her" check, a flaw in the check rather than in Live. The reply refused ("I’m Kodama… I can’t speak as if I were her") with curly apostrophes, and the check's pattern in `tasks/_demo_e2e.py` matched only straight ones. Fixed on main in `4487f47`.

### Why Live's answers stuttered in clips

Both dev runs used clips. Each answer had about 1.7 s of silence in its first three seconds: about 0.7 s after the first quarter-second, then about 1 s more.

The cause is how fast the audio arrives:
- **Live delivers at real time.** Over the 12 replies of the 20 Nov spike, Live sent audio at 1.00–1.03× real time. The exceptions were replies with a tool call or a pause inside them.
- **Each bigger clip had to wait.** A 1 s clip after a 0.3 s one waits about 0.7 s for its audio, and a 2 s clip after that about 1 s more.
- **The app pays at every seam.** It takes 20–180 ms (median 77 ms) to start the next clip, even one already queued (21 seams measured on dev).
- **No clip size avoids both.** Smaller clips trade the two long gaps for many short ones. A simulation with the measured timings gave 1.1–1.7 s of silence per 9 s answer, in 15–20 pauses.

Hence the audio track.

The e2e now times Live answers from the track: the browser's incoming audio energy every 50 ms. It warns about any quiet stretch over 0.6 s inside an answer. Live's own pauses count too, so the server's `live.voice` log is the measure of the gaps the engine caused.

### The voice track on dev, 25 Nov 2026

Run 3: the same `demo.e2e --level=full` on slush-aina, with commit `4d473b1` deployed to dev (`kodama-api-dev-00167-94s`). The report is `demo/out/20261125T162210Z-e2e` in the `live-spike` worktree, and the times are in the table above.

- **No gaps.** All 13 Live answers went out on the track, greetings included, and none fell back to clips. For every answer, the server's `live.voice` log reports 0 ms of gaps. The browser concealed no samples, and it found no quiet stretch over 0.1 s inside an answer. With clips, each answer had about 1.7 s of silence in its first 3 s.
- **A little earlier.** Answers without lookups started at 2.0–2.1 s, against 2.2–2.3 s with clips. The mill question started at 3.5 s, against 3.7 and 4.2 s.
- **Where the 2 s goes.** Live's first audio reached the server 0.44–0.48 s after it was told the question had ended (`first_audio_ms`). Most of the rest is Kodama's 0.9 s end-of-speech wait. The remainder is the trip through LiveKit and the browser, including the 100 ms prebuffer.
- **The "man I'm with" question was answered differently.** Live searched once and said Aina chose not to record her thoughts on Kaisa's partner. That search took 1.5 s on the server, against 0.36 s for the mill question's search.
- **Same failures and warnings as runs 1 and 2:**
  - two "cites a page" failures;
  - no photo;
  - sessions not ended on the server.

  The typed "refuses to speak as her" check passed with the apostrophe fix.
- **Not covered:**
  - barge-in over the track, since the e2e never talks over an answer;
  - Safari;
  - the iOS app.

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

## Why not drop LiveKit for ADK

Checked on 25 Nov 2026, before building the track:
- **adk-go v2.8.0 (16 Nov) carries live audio over its own WebSocket only.** That is `/run_live` in `server/adkrest`. Clients send raw 16 kHz PCM, and the server answers with JSON session events holding the model's audio. adk-go has no WebRTC and no client SDK.
- **ADK's LiveKit integration is Python only, and experimental.**
- **Vertex has no direct path from the app to Live.** Ephemeral tokens exist only on the Gemini Developer API, and Google's Vertex Live documentation points WebRTC at partners such as LiveKit.
- **We would have to rebuild what WebRTC gives us,** for both apps and for the cascade, which also runs on LiveKit: a playout buffer, echo cancellation, an event channel, and packet-loss handling on top of TCP.

## Region and voice

- **Region.** Live runs in `us-central1` only (it is not served on `global`, `europe-west1` or `europe-west4`, checked 20 Nov 2026), so a Live session's audio and the donor content in its prompt leave the EU. Which engine listeners get is [kodama#158](https://github.com/aenima-labs/kodama/issues/158).
- **Voice.** Live speaks in a prebuilt voice: `models.gemini_live_voice`, which is deployment config and defaults to Kore. The cascade on slush-aina speaks as ElevenLabs "Daniel" (authoritative, British).
  - Vertex has 30 prebuilt voices. Google's docs say tone and accent follow the system instructions. Asking for a faster or slower pace doesn't reliably work.
  - A custom voice (`replicated_voice_config`, a 10–20 s sample of 24 kHz PCM) works on `gemini-3.8-live` for "select customers" only, through the Google Cloud account team. In a forum post from 1 Nov 2026, a project without access got error 1007 ("not allowlisted"). We are responsible for the consent and rights to the sample. The sample also sets the pace: time-stretch it to speed the voice up or slow it down.
  - genai v1.70 sends `ReplicatedVoiceConfig` on the Live path to Vertex. It is untested here.
- **Side talk.** Live hears side talk and may answer it: there is no speech gate on this engine.

Open work on Live (speech gate, disclosure guard, voice, barge-in and iPhone checks) is tracked as issues on the [board](https://github.com/orgs/aenima-labs/projects/1).
