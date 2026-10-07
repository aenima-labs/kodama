# Kodama — Agent Tool Schemas (current)

> **Last updated:** 2026-08-13

Tools actually registered on the live agents. Source of truth: `backend/internal/harness/tools/memorome.go` and `backend/internal/harness/tools/onboarding.go`. Historical v1 schemas: [`docs/archive/v1-decisions.md`](../archive/v1-decisions.md).

There is no `retrieve_evidence` tool. Retrieval is `memorome_search` / `memorome_read` / `memorome_list` against the compiled memorome + SQLite index.

---

## `memorome_search`

Hybrid FTS5 + embedding-BLOB cosine over the page body, fused with RRF. The markdown front matter is an export of the row's `metadata` and is not part of the embedding or the excerpt.

Each hit is `path`, `metadata`, `excerpt`, `excerpt_start`, `excerpt_end` (byte offsets into the body), and `score`. A keyword hit's excerpt is the matched span. A title-only or embedding-only hit's excerpt is the leading window of the body.

```json
{
  "name": "memorome_search",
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

## `memorome_read`

Returns `path`, `content` (the body), and `metadata`. `content` does not include the YAML front matter.

```json
{
  "name": "memorome_read",
  "parameters": {
    "type": "object",
    "required": ["path"],
    "properties": {
      "path": { "type": "string", "description": "Relative compiled-memorome path, e.g. compiled/entities/aino-karvonen.md" }
    }
  }
}
```

## `memorome_list`

```json
{
  "name": "memorome_list",
  "parameters": {
    "type": "object",
    "required": ["folder"],
    "properties": {
      "folder": { "type": "string", "description": "Folder prefix, e.g. compiled/entities/" }
    }
  }
}
```

## `cite`

Bind a compiled page to the current assertion. **Must be called before every non-meta factual claim** on the listener/friend path. Token-level provenance enforcement in `respondToTurn` (`enforceProvenance = vs.role != "donor"`).

```json
{
  "name": "cite",
  "parameters": {
    "type": "object",
    "required": ["path"],
    "properties": {
      "path": { "type": "string", "description": "Compiled memorome page path cited as evidence" }
    }
  }
}
```

## `abstain`

Emit a calibrated in-character abstention when the compiled memorome is silent. Listener/friend only.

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

Also registered (not expanded here): `recall_listener`, `recent_turns`, and the onboarding tools (`onboarding_record`, `onboarding_answer`, `onboarding_complete_node`, `onboarding_skip_node`). Memorizer ingest additionally has `memorome_write` / `memorome_append` / `log_append` — those tools are not on the fast-path agents.
