<!-- cspell:words worktree sinc resampler runbook -->

# Kodama — the cascade on the voice track

> **Status:** Merged to main on 29 Nov 2026 (PR 52). Tested locally on 27 Nov 2026 and on dev on 28 Nov 2026. The default is now `voice.audio: track`; `clips` remains as the switch back. Trimming the reply to what was heard is on branch `reply-trim`, tested locally on 1 Dec 2026.
> **Last updated:** 2026-12-01

---

## What changed

With `voice.audio: track` the cascade (STT → text LLM → TTS) speaks on the agent's Opus voice track, `kodama-voice`, the track Gemini Live already uses (`docs/21-gemini-live.md`). It no longer sends `tts.audio` clips on the data channel, the path the 13–14 Nov Slush incidents came from (`docs/18-slush-runbook.md` §2.1). Replies chunk by chunk, fillers, greetings, nudges and settings confirmations all go on the track.

- **Decoding.** Each synthesised clip is decoded to 24 kHz mono PCM (`audio.SpeechPCM`): WAV from Piper, MP3 from ElevenLabs and OpenAI through the pure-Go `go-mp3`, then a windowed-sinc resampler. `voiceTrack` (formerly `liveTrack`) encodes it to Opus and sends one 20 ms frame every 20 ms.
- **Why decode rather than ask for PCM.** One path covers every provider, the OpenAI fallback and the pre-synthesised fillers. Clips keep their small MP3. Decoding costs about 67 ms per 10 s of speech, and resampling 15 ms.
- **Fallbacks.** The session falls back to clips when the track can't start: no Opus encoder, which needs cgo, or a failed publish. A clip that does not decode goes out as `tts.audio`.

## What the client used `tts.audio` for, and the track's equivalent

| Use | Clips | Track |
|---|---|---|
| Order of clips | The app's `TtsQueue`; fillers and chunked replies only for clients that send `tts:"queue"` | The track plays clips back to back; fillers and chunked replies work for any client |
| Speaking indicator | `speaking` at the first reply clip, `listening` once the last clip was sent, while it still played | `speaking` the same; `listening` once the listener has heard the end. The orb's level comes from the track's RTP audio level |
| A lost chunk | The client plays a partial clip with the gap silent | WebRTC's jitter buffer and Opus concealment. The server logs each answer as `cascade.voice voiced_ms gap_ms gaps`, with fillers counted as answers of their own |
| VAD mute | `MuteFor` per clip, estimated from the pacing | `MuteFor` once, then `ExtendMute` as clips are queued, until the listener has heard them. A press in hold-to-talk mode during that time counts as a barge-in |
| Barge-in | `tts.stop`; the client stops its player | The track's queue is flushed the moment the barge-in is heard; `tts.stop` is still sent. Pausing the session also flushes it |
| e2e `plays(dev)` | The clip `play()` calls | `track_sound`: the incoming audio energy. The gap check counts from `speaking`, so the wait between a filler and the reply isn't counted as a stutter. Before the next line, the e2e waits for `listening` with the track quiet for 1.5 s, and reports "heard to the end" for every answer and greeting |
| Safari tap-to-start | Web Audio unlock | `setVoiceTrackBlocked` and the "Tap to hear Kodama" cue, as for Live |

A spoken turn on the track lasts until its reply has been heard (`turnSpeaker.waitPlayed`). This puts a barge-in inside the turn, so it lands on the turn's record. While a reply plays, the Run loop doesn't handle pause, focus or typed text until the reply ends or is cut. With clips, the turn ended once the last clip was sent. Greetings and nudges don't wait. Their `listening` is held back until the track has played out.

## Playback cursor

A barge-in on the track records a `ReplyCut`:

- **Sent:** `played_ms`, everything sent before the cut. The listener's app plays all of it, including what was sent between their first word and the cut.
- **Queued:** `queued_ms`, the speech queued so far.
- **Position:** the chunk the cut fell in and how far into it.
- **Text:** `heard_chars` of `speech_chars`. These count in the spoken text, `sanitizeForSpeech` of the reply.

The cut is recorded in three places:

- On the turn record (`TurnTiming.heard` on `kodama.turn.record`).
- In the log, as `reply.cut`.
- From `VoiceSession.LastReplyCut()`.

A barge-in during a filler records `heard_chars: 0`. Cuts of greetings and nudges are logged and kept in `LastReplyCut`, but they aren't on a turn record. Clips don't record a cursor, except in the filler case. The turn then trims the reply in the model's history to what was heard (next section).

## The reply as heard

A cut trims the reply in the model's history to what the listener heard. The next turn's model then knows what it said, rather than believing it said the whole answer. A reply the listener heard none of is trimmed too.

- **Mapping.** `heard_chars` counts in the spoken text. `alignSpeech` places it in the reply. The sanitizer only deletes markup and link URLs, turns "…" into "...", and collapses whitespace, so a greedy match finds the place. The cut rounds down to the last word heard in full, as adk-python's `CascadeLive` does (`_played_prefix`). `heard_chars` is prorated by time within a chunk. Keeping too little costs a repeated word; keeping too much has the model believe it said something the listener never heard. Markup that closes the last word stays with it (`**`, `](url)`).
- **History.** ADK's session services only append, and the runner has stored the whole reply before it is spoken. So the turn appends an event whose `StateDelta` records the cut under `kodama.heard.<event id>` (`StoreHeardReply`). A `BeforeModelCallback` runs before the history trim and puts the heard text in place of that reply in every later request. The stored event isn't changed, any session backend keeps the record, and a speculation's fork copies it. `CascadeLive` keeps its own history and appends a reply only as heard. Kodama's runner has already written the reply, so the edit happens when each request is built. (`StoreGuardedReply` still edits the event in place.)
- **Mark.** The kept words end with an em dash, a script's mark for speech cut off: `I can't put words in their voice. —`. A reply cut before its first word becomes `—` alone, so the roles still alternate. A bracketed note would not be safe: the model could copy it into replies, which go to TTS.
- **Nothing heard.** The listener hears none of the reply in three cases:
  - **Speech while the reply is prepared.** Speech cancels the run (`withSpeechCancel`). ADK stores each finished event before it hands it on, and a model call that is cut off stores nothing, not even a response that arrives after the cancel. So the history holds whatever had finished: tool calls and their results, text said beside a tool call, or the whole reply if it was done just before the speech. The turn record's cut has `reason: speech`.
  - **Barge-in during a filler.** None of the reply was sent.
  - **Barge-in before the first reply clip.** On the track, the cut has `heard_chars` 0. On clips, a barge-in before the first reply clip was sent means nothing was heard.

  This reply is found by its ADK invocation (`StoreUnheardReply`), not by its text. The run may have stopped before its last text, and the reply the turn holds can differ from the stored text (provenance strips lines, the gates replace replies). The invocation's last text becomes `—`. Text said before a tool call goes, and the calls stay. A run cancelled during its first model call stored no model text, so there is nothing to trim. The next request then holds the listener's two turns in a row. With speculation on, speech while the turn waits for its speculation drops the speculation and its fork, so the history holds neither the reply nor the question it answered. That has always been so: the question is in the conversation transcript only.
- **Rest of the session.** The recall tail gets the heard words. The speech and tour gates see the marked text as the last reply. Greetings and nudges are trimmed in their own ADK sessions the same way.
- **Kept whole.** These still hold the whole reply:
  - the turn document (`reply`);
  - the conversation transcript, which the memorizer, briefs and listener recall read;
  - the trace.

  The turn record's `timing.heard.history` says what the model's history holds. Whether the transcript, which later sessions see, should hold the heard text is open.
- **Citations stay.** `cite_paths` say which pages the model drew on. The photo and `turn.completed` used them before the reply played. The history keeps the turn's `memorome_search`, `memorome_read` and `cite` calls: the model did read those pages, and a call can't be dropped without its result. Only the words the listener didn't hear leave the history.
- **Clips.** No cursor, so a reply heard in part is not trimmed. Nothing heard is known on clips too: speech while the reply is prepared, a barge-in during a filler, or one before the first reply clip was sent.
- **Gemini Live.** Not trimmed, only recorded. Live keeps the conversation on Google's server, and nothing can edit it there. Google's documentation says an interruption discards the generation in progress and keeps what was already sent to the client. Here the client is the backend, which receives audio ahead of playback. So a reply interrupted before any of its audio reached the backend is not in Live's history at all. Kodama records the interruption on the turn (`interrupted by the listener`) with the transcript of what Live generated. A reply interrupted before its first audio usually has no transcript yet. The turn is then recorded as `live_silent`, which also stands for a turn that Live chose not to answer.

**Local run, 1 Dec 2026.** Everything ran locally, with no paid calls:

- **Models:** Ollama `gemma4:e4b` for the reply and `gemma3:4b` for the gates.
- **Speech:** the Whisper/Piper sidecar.
- **Transport:** a private LiveKit server.
- **Listener:** a LiveKit Python bot.

The listener asked about work and spoke over the answer 1.5 s in. The answer was "I can't put words in their voice. I can help you say it in your own." The cut came at `played_ms` 1,880 of 3,726, with `heard_chars` 34 of 68. A proxy in front of Ollama captured the next request to the reply model. After the turn's memorome search, read and cite, it held `I can't put words in their voice. —`.

Later that evening, the same setup ran two cuts at or before the reply's start:

- **At the first word.** The listener spoke as the reply began to play. The cut came at `played_ms` 340 of 3,657, with `heard_chars` 6 of 68. The history kept `I—`, and the next request held it after the search, read and cite. Detecting a barge-in takes about a quarter of a second, so even an immediate one lets the first short word through.
- **While the reply was prepared.** Fillers and speculation were off, so the speech reached the turn's own run. The listener spoke 6 s into it, during its first model call. The turn record's cut has `reason: speech` and no history, because the run had stored nothing. The next request held the question and then the listener's next words with no reply between them, and the model answered "Of course. Take all the time you need."

## How the Live track ran on dev

`backend/Dockerfile.api` builds with `CGO_ENABLED=0`, but nothing deploys it: it builds the standalone `cmd/api`. Cloud Run's `kodama-api-<env>` runs `backend/Dockerfile` (`infra/terraform/main.tf`, `.github/workflows/deploy.yml`, `tasks/deploy.py`). That is `cmd/kodama`, which runs the API, the agent and the workers in one binary. It is built in `golang:alpine` with `gcc`, `musl-dev` and `opus-dev`, where cgo is on by default, and runs on `alpine` with `opus`. `go-mp3` is pure Go, so the image doesn't change.

## Measured locally, 27 Nov 2026

The setup:

- **Backend:** this branch, run natively, with a private LiveKit server in Docker and the Whisper/Piper sidecar.
- **Models:** Ollama for the reply and the gates, so the run made no paid calls.
- **Presence:** `donor-elias`.
- **Listener:** a bot (LiveKit Python SDK) on the same clock as the server. It was adapted from `evals/recall/listener/bot.py`.
- **Safari:** the listener web app in Mobile Safari, in the iOS Simulator (iOS 27.2).

Each turn was timed from `speaking`, which the agent sends just before it hands the first reply clip to the transport.

| | Clips | Track |
|---|---|---|
| Reply audible after `speaking` (3 questions) | 299–323 ms: the first clip, about 155 KB of WAV for 3.5 s, can play only once complete | 34–105 ms to first sound |
| `listening` | about 0.3 s after `speaking`, with about 3.3 s of the clip left to play | 0.27–0.37 s after the last sound |
| Gaps the server caused | — | 0 ms in every answer and filler |
| Barge-in, hands-free | `tts.stop` 235 ms after the listener started talking | `tts.stop` 227 ms after; last sound 284 ms after |
| Barge-in, hold-to-talk | — | cut at the press (`played_ms` 1026 of 10,228) |
| Safari | — | "Tap to hear Kodama" until the first tap; then Safari's audio indicator came on and the greeting went out on the track (not listened to) |

The pauses of 0.2–0.43 s that the listener heard inside answers are the silences in Piper's own audio. The server sent the audio without a break.

These numbers come from Piper's WAV, about 44 KB/s. ElevenLabs' MP3 is about 16 KB/s, so a 3–10 s first chunk is 48–160 KB. Paced at 400 KB/s after a 32 KB burst, that takes about 0.04–0.32 s to send, and then the data channel and the decode add their own delay. The track drops all of that; its own costs are the 20 ms tick and the jitter buffer. The dev numbers are below.

## Dev e2e, 28 Nov 2026

Dev ran the branch with the track as the default (`kodama-api-dev-00171-n4h`, de2f56a). slush-aina was switched to its cascade settings (a2639a58) for the runs and then put back on Live (b28fff20). There were two full runs, laptop and phone, with ElevenLabs voices. Reports: `demo/out/20261128T160339Z-e2e` and `demo/out/20261128T161312Z-e2e`.

- **Every answer was on the track.** The server logged `speech on the voice track` for every session and fell back to clips nowhere. `cascade.voice` showed 0 ms of gaps the server caused, for every answer, filler and greeting: 19 in the second run.
- **Answers heard to the end.** In the second run every spoken answer and greeting ended with `listening` after it had played out. The browser concealed 0.07 s over a 32 s answer, and nothing anywhere else. No pause inside an answer reached 0.6 s.
- **Reply start.** The reply was audible 0.2–0.3 s after `speaking` on the laptop, and 0.25–0.67 s on the phone profile. The first sound, a filler, came 2.8–4.4 s after the question ended. The reply itself came 7.5–16.7 s after it, which is the model's time: the transport accounts for under a second of that. No earlier dev run timed clips per turn, so there is no same-day dev comparison. The local one is above.
- **Barge-in on dev.** The first run's harness spoke its next line while Kodama was still talking. Each such barge-in flushed the track and recorded a cut: three in that run, one during a reply (`played_ms` 11,719 of 25,573, `heard_chars` 160 of 350, on the turn record) and two during greetings. The cause was the e2e's wait, which treated 8 s without a data message as "done". The track sends none while it plays. The wait now also listens to the track (see the table above).
- **Hard failures, both not audio.** "starter1 cites themes/approval.md" fails on every run since 13 Nov; the guide abstains instead. That decline is right: her view of Kaisa's partner is a declined void. Since 1 Dec the check passes a reply that cites the void (`voids/kaisas-partner.md`) or the approval page, and citing the approval page is only a soft check. "unlock (laptop stays open)" failed in both runs: the passkey sign-in began (`login/begin` 200) but `login/finish` never came. It passed on 15, 24 and 25 Nov. The cause was the e2e, not the app or the wake lock (109d231): the harness released the tree after a fixed 2.4 s, while headless Chromium completes the 1.6 s hold only after 2.0–2.3 s for a lone page, and later with a second page painting beside it. A release that came first undid the hold, so the app never asked for the passkey. The e2e now holds until the app logs that the hold took. With that, a full dev run on 29 Nov (main 7bfeaf7, `demo/out/20261129T164004Z-e2e`) passed both two-device unlocks (4.7 and 4.9 s) and every other unlock and lock.

## Next

- Decide whether the conversation transcript should hold the heard text. The memorizer, the next session's brief and listener recall read it.
- Record a playback cursor for Gemini Live: `played_ms` of the answer on the track.
- Make a spoken decline on Live cite its void. On 29 Nov, spoken starter1 and starter2 both had empty `cite_paths`, because Live recorded no citations at all. Since PR 54, Live cites a page it reads, and spoken starter2 cites its page (dev, 1 Dec). Spoken starter1 still cites nothing: Live declines after a search alone and never opens the void.
- The listener's browser and the iOS app now have the agent's voice as an echo-cancellation reference. This may allow a lower barge-in threshold than `interrupt_threshold: 1800` over 8 frames.
- `cmd/agent-worker`, which isn't deployed, is not wired for the track.
