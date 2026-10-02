# Kodama &mdash; WebRTC Data Channel Messages (prototype subset)

> **Last updated:** 2026-09-20

Messages are JSON objects over the LiveKit data channel. Full catalog in v1 archive; only what's implemented in the prototype is listed here.

---

## Server → Client

### `reveal.transcript_clip`

Show a short transcript excerpt card on the reveal surface.

```json
{
  "type": "reveal.transcript_clip",
  "evidence_id": "<uuid>",
  "excerpt": "\"The best thing about that job was the people.\"",
  "speaker_label": "Elias",
  "source_label": "Synthetic interview, 2027",
  "start_ms": 8200,
  "end_ms": 15400
}
```

### `onboarding.progress`

Emitted after every donor-role turn once onboarding is active for that presence (see the onboarding graph, `backend/internal/onboarding`). Informational — the live overlay for the donor-app self-portrait status screen. The durable record is `onboarding_node_visits` (queried via `SectionDurations` for per-stage timing), not this message. When the frontier is a form, the payload also carries `answered` / `total` / `ref` so the in-session chip does not need to poll REST. `node_type` is the graph node type (`ask`, `form`, `say`, …) so the donor app can offer a native form for ask-nodes without stuffing fields onto the data channel.

```json
{ "type": "onboarding.progress", "complete": false, "section": "introduction", "node_id": "ask_preferred_name", "node_type": "ask", "goal": "Ask what the donor would like to be called..." }
```

Form sitting (same type):

```json
{ "type": "onboarding.progress", "complete": false, "section": "questionnaire", "node_id": "hexaco_form", "goal": "Work through the statements at the donor's pace.", "ref": "hexaco-pi-r", "answered": 12, "total": 100 }
```

Once a presence has finished every section, subsequent messages carry only `complete: true`.

### `agent.state`

Agent processing state indicator for the mic-button animation.

```json
{ "type": "agent.state", "state": "thinking" }
```

### `settings.apply`

Tells the client to change a device setting. The donor app applies `listen_mode` and republishes `listen.mode` (including `device`), which is what updates the VAD gate. Unknown settings are ignored. The listener app does not handle this yet.

```json
{ "type": "settings.apply", "setting": "listen_mode", "value": "hold" }
```

`value` is `auto`, `hold`, or `tap`.

| `state` | Meaning |
|---------|---------|
| `listening` | Waiting for user to speak |
| `thinking` | Processing utterance |
| `speaking` | Streaming TTS audio |

### `kodama.session` (eval only)

Topic `kodama.session` carries eval-harness events (`session.ready`, `turn.started`, `tool.called`, `turn.completed`, `turn.failed`). Voice clients ignore this topic.

---

## Client → Server

### `session.pause` / `session.resume`

Topic `session`. The client sends these when the OS takes the audio session (incoming call, backgrounding) so the agent freezes VAD, idle nudges, and pending turns, then thaws on return without starting a new session.

```json
{ "type": "session.pause" }
```

```json
{ "type": "session.resume" }
```

### `session.end`

Client signals session close.

```json
{ "type": "session.end", "session_id": "<uuid>" }
```

### `listen.mode` / `listen` (topic: `listen`)

Device-local listen switch. **Auto** (the default) keeps server-side energy VAD. **Hold** and **tap** both wire as `manual`: the backend discards frames until the client arms capture, then flushes on end. The microphone track stays published for the whole session so arming has no LiveKit unmute delay.

Published on connect and whenever the setting changes mid-session. `mode` is the VAD gate (`auto` or `manual`). `device` is the setting the session remembers (`auto`, `hold`, or `tap`), so hold and tap stay distinct. A packet that only says `mode: auto` is treated as device auto. Manual without `device` does not change the stored device.

```json
{ "type": "listen.mode", "mode": "auto", "device": "auto" }
```

```json
{ "type": "listen.mode", "mode": "manual", "device": "hold" }
```

```json
{ "type": "listen.mode", "mode": "manual", "device": "tap" }
```

While `mode` is `manual`, the session-screen mic button starts and ends an utterance:

```json
{ "type": "listen", "state": "start" }
```

```json
{ "type": "listen", "state": "end" }
```

`start` arms capture immediately (and barges in if TTS is playing). `end` flushes the buffered audio as an explicit end of turn (`ptt_end`) and returns to gated. Accidental taps still have to clear `MinUtteranceFrames` before STT.

PTT start/end are ignored unless the session is already in manual mode, so older listener builds that still send dead PTT while speaking via VAD keep working.

### `ptt` (topic: `ptt`, alias)

Same gate as `listen` start/end. The listener app still publishes this alongside `listen` so one client path covers both topics.

```json
{ "type": "ptt", "state": "start" }
```

```json
{ "type": "ptt", "state": "end" }
```

### `user.text` (topic: `user.text`)

Text-mode / eval ingress. Bypasses STT. Payload may be plain UTF-8 or a JSON envelope:

```json
{ "type": "user.text", "text": "What is Elias's favorite color?" }
```

### `questionnaire.focus` / `questionnaire.clear` (topic: `questionnaire`)

Sent by the donor app's self-portrait form (not the voice UI) while a
questionnaire item is on screen, so the agent doesn't compete with the
donor's own progress by proactively raising a new topic — and, if the
donor does speak, knows exactly what's in front of them. While active, the
backend suppresses idle nudges and injects the item text into
`ONBOARDING STATE` (see `clientFocusLine` in
`backend/internal/harness/context_contributions.go`). Sent when the
current item changes, on screen open/close, and replayed on LiveKit
(re)connect / agent join so a form that loaded before the room existed
(or a reconnect that built a new `VoiceSession`) still has focus:

```json
{ "type": "questionnaire.focus", "ref": "hexaco-pi-r", "item_id": "42", "text": "I enjoy being around other people." }
```

```json
{ "type": "questionnaire.clear" }
```

### `media.focus` / `media.clear` (topic: `media`)

Sent by the donor app while the media staging review screen is open, so
Kodama pauses the current onboarding step (without completing or skipping
it) and helps gather who / when / where / why the files matter. Idle
life-story nudges stay suppressed. When `nudge` is true — after the
background analysis pass finishes, if it found something worth asking
about — the harness fires one polite synthetic turn. Sent on screen
open, when analysis arrives, and replayed on LiveKit (re)connect:

```json
{ "type": "media.focus", "filenames": ["picnic.jpg"], "text": "family picnic", "analysis": "A picnic blanket under pine trees.", "nudge": true }
```

```json
{ "type": "media.clear" }
```

---

## Server → Client (eval / text mode)

### Topic `kodama.session`

Session lifecycle and turn outcomes for graders. Events:

| `type` | Meaning |
|--------|---------|
| `session.ready` | Agent joined; ready for turns. Voice clients wait on this packet. Eval waits on `POST /v1/sessions/{id}/join` (worker subscribed to `sessions.{id}.turn`). Text-mode sessions do not join LiveKit. |
| `turn.started` | User text accepted; agentic loop running |
| `tool.called` | Tool invocation during the turn |
| `turn.completed` | Final answer + outcome fields |
| `turn.failed` | Turn error |

```json
{
  "type": "turn.completed",
  "text": "...",
  "cited": true,
  "abstained": false,
  "searched": true,
  "read": true,
  "tool_calls": [{"name": "search_memorome", "args": "..."}]
}
```
