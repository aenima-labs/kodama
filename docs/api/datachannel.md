# Kodama &mdash; WebRTC Data Channel Messages (prototype subset)

> **Last updated:** 2026-04-28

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

---

## Client → Server

### `session.end`

Client signals session close.

```json
{ "type": "session.end", "session_id": "<uuid>" }
```
