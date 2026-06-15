# Kodama &mdash; Agent Tool Schemas (prototype subset)

> **Last updated:** 2026-04-28

Only the tools active in the prototype. Full v1 schemas in [`docs/archive/v1-decisions.md`](../archive/v1-decisions.md).

---

## `retrieve_evidence`

Search evidence chunks via tri-path retrieval (dense + BM25 + RRF).

```json
{
  "name": "retrieve_evidence",
  "description": "Search the evidence store for material relevant to the current question or claim.",
  "parameters": {
    "type": "object",
    "required": ["query"],
    "properties": {
      "query": { "type": "string" },
      "max_results": { "type": "integer", "default": 5, "minimum": 1, "maximum": 10 },
      "recency_weight": { "type": "number", "default": 0.0, "minimum": 0.0, "maximum": 1.0 }
    }
  }
}
```

---

## `cite`

Bind an evidence chunk to the current assertion. **Must be called before every non-meta factual claim.**

```json
{
  "name": "cite",
  "description": "Bind an evidence item to the current assertion.",
  "parameters": {
    "type": "object",
    "required": ["evidence_id"],
    "properties": {
      "evidence_id": { "type": "string", "description": "UUID of the chunk from retrieve_evidence." }
    }
  }
}
```

---

## `abstain`

Emit a calibrated in-character abstention when the corpus is silent.

```json
{
  "name": "abstain",
  "description": "Emit a calibrated in-character abstention. Use when the corpus has no supporting evidence.",
  "parameters": {
    "type": "object",
    "required": ["reason"],
    "properties": {
      "reason": {
        "type": "string",
        "enum": ["no_evidence", "post_death_event", "sensitivity_high"]
      }
    }
  }
}
```

---

## `show_on_screen`

Send a reveal card to the Flutter app via the LiveKit data channel.

```json
{
  "name": "show_on_screen",
  "description": "Surface an evidence item visually on the recipient's phone screen.",
  "parameters": {
    "type": "object",
    "required": ["evidence_id", "card_type"],
    "properties": {
      "evidence_id": { "type": "string" },
      "card_type": { "type": "string", "enum": ["transcript_clip"] },
      "caption": { "type": "string" }
    }
  }
}
```

For the prototype, only `transcript_clip` cards are implemented. Photo cards require a multi-modal corpus.
