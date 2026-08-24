# Kodama &mdash; WebRTC Data Channel Messages (prototype subset)

> **Last updated:** 2026-08-24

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

Emitted after every donor-role turn once onboarding is active for that presence (see the onboarding graph, `backend/internal/onboarding`). Informational — the live overlay for the donor-app self-portrait status screen. The durable record is `onboarding_node_visits` (queried via `SectionDurations` for per-stage timing), not this message. When the frontier is a form, the payload also carries `answered` / `total` / `ref` so the in-session chip does not need to poll REST.

```json
{ "type": "onboarding.progress", "complete": false, "section": "introduction", "node_id": "ask_preferred_name", "goal": "Ask what the donor would like to be called..." }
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

### `user.text` (topic: `user.text`)

Text-mode / eval ingress. Bypasses STT. Payload may be plain UTF-8 or a JSON envelope:

```json
{ "type": "user.text", "text": "What is Elias's favorite color?" }
```

---

## Server → Client (eval / text mode)

### Topic `kodama.session`

Session lifecycle and turn outcomes for graders. Events:

| `type` | Meaning |
|--------|---------|
| `session.ready` | Agent joined; ready for turns |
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
  "tool_calls": [{"name": "search_wiki", "args": "..."}]
}
```
