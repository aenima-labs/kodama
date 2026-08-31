# Kodama — Agent Tool Schemas (current)

> **Last updated:** 2026-08-13

Tools actually registered on the live agents. Source of truth: `backend/internal/harness/tools/wiki.go` and `backend/internal/harness/tools/onboarding.go`. Historical v1 schemas: [`docs/archive/v1-decisions.md`](../archive/v1-decisions.md).

There is no `retrieve_evidence` tool. Retrieval is `wiki_search` / `wiki_read` / `wiki_list` against the markdown wiki + SQLite index.

---

## `wiki_search`

Hybrid FTS5 + embedding-BLOB cosine, fused with RRF.

```json
{
  "name": "wiki_search",
  "parameters": {
    "type": "object",
    "required": ["query"],
    "properties": {
      "query": { "type": "string" },
      "k": { "type": "integer", "default": 5, "minimum": 1, "maximum": 10 }
    }
  }
}
```

## `wiki_read`

```json
{
  "name": "wiki_read",
  "parameters": {
    "type": "object",
    "required": ["path"],
    "properties": {
      "path": { "type": "string", "description": "Relative wiki path, e.g. wiki/entities/aino-karvonen.md" }
    }
  }
}
```

## `wiki_list`

```json
{
  "name": "wiki_list",
  "parameters": {
    "type": "object",
    "required": ["folder"],
    "properties": {
      "folder": { "type": "string", "description": "Folder prefix, e.g. wiki/entities/" }
    }
  }
}
```

## `cite`

Bind a wiki page to the current assertion. **Must be called before every non-meta factual claim** on the listener/friend path. Token-level provenance enforcement in `respondToTurn` (`enforceProvenance = vs.role != "donor"`).

```json
{
  "name": "cite",
  "parameters": {
    "type": "object",
    "required": ["path"],
    "properties": {
      "path": { "type": "string", "description": "Wiki page path cited as evidence" }
    }
  }
}
```

## `abstain`

Emit a calibrated in-character abstention when the wiki is silent. Listener/friend only.

```json
{
  "name": "abstain",
  "parameters": {
    "type": "object",
    "required": ["reason"],
    "properties": {
      "reason": { "type": "string" }
    }
  }
}
```

Also registered (not expanded here): `recall_listener`, `recent_turns`, and the onboarding tools (`onboarding_record`, `onboarding_answer`, `onboarding_complete_node`, `onboarding_skip_node`). Memorizer ingest additionally has `wiki_write` / `wiki_append` / `log_append` — those tools are not on the fast-path agents.
