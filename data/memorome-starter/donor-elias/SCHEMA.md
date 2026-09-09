# Elias Karvonen — Memorome Schema

This document is the convention guide for the Elias Karvonen memorome. The
memorizer reads this file at the start of every ingest pass,
before touching any page. It defines how content is filed, so filing stays
consistent across sessions instead of drifting session to session.

(Adapted from the Karpathy LLM-wiki pattern —
https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f.)

## Identity

- **Donor name**: Elias Karvonen
- **Language**: English (he also understands Finnish)
- **Slug**: `donor-elias`
- **Born**: approximately 1948 (started work in 1967 aged ~19)
- **Occupation**: Locomotive fireman → driver, Finnish State Railways (1967–2001)

## Memorome layers

- **`raw/`** — immutable. Session transcripts (`raw/transcripts/session-<id>.md`)
  and uploaded media. Never edit or delete a file here once written.
- **`compiled/`** — the memorizer's output: markdown pages, cross-referenced,
  kept current. This is what Kodama reads from at conversation time and what
  the session-start brief reads first.
- **`SCHEMA.md`** (this file) — the convention layer, updated when a filing
  mistake repeats.

## Directory conventions

```
compiled/
  index.md              — master catalog, auto-updated on every ingest
  log.md                — append-only changelog (format: ## [YYYY-MM-DD] op | path | summary)
  open-questions.md      — contradictions, gaps, and stale claims found during lint
  entities/             — named people, places, organisations (semantic)
  events/                — specific life events (named with slug, e.g. meeting-aino.md) (episodic)
  themes/                — recurring values, beliefs, ways of life (semantic)
  implications/          — inferred conclusions, never stated as fact
  voice/                 — how Elias speaks: mannerisms, phrases, vocabulary
                            (`voice/persona-spec.md` and `voice/identity.md` are
                            engine-owned; do not overwrite their typed fields)
  listeners/             — one page per listener UUID
  synthesis/
    life-overview.md     — the running narrative synthesis
    current.md           — the SHORT session-start working-memory brief
                            (see below) — always current, never appended to

raw/
  transcripts/          — immutable session transcripts (never edited)
```

## Page frontmatter

Every compiled page (except index.md and log.md) begins with:

```yaml
---
title: <human-readable title>
tags: [<comma-separated tags>]
status: unverified            # or "verified" once a human confirms it
sources: [<list of raw/transcripts/session-*.md paths this page was built from>]
refs: [<other compiled/ paths this page depends on or should stay consistent with>]
updated: <YYYY-MM-DD>
---
```

`status` starts `unverified` for anything filed straight from a session.
`refs` records what else might need a second look when this page changes.

## New page vs. edit-in-place

- **New page**: the transcript introduces a distinct entity, event, or theme
  someone would want to link to from elsewhere.
- **Edit in place**: the transcript adds an attribute or update to something
  that already has a page.
- Check `memorome_search` / `memorome_list` before creating a page, to avoid near-duplicates.

## Operations

### Ingest (runs after every session)

1. The full transcript is already written to `raw/transcripts/session-<id>.md`
   (immutable) before you are invoked.
2. Extract new facts → update relevant `entities/`, `events/`, `themes/` pages
   (donation mode) or the listener page (interaction mode) — see below.
3. Create new pages if an entity or event is mentioned for the first time.
4. Update `compiled/synthesis/life-overview.md` if the overall narrative shifts,
   and always rewrite `compiled/synthesis/current.md`.
5. Update `compiled/index.md` and append to `compiled/log.md`.

### Lint (runs periodically, independent of any single session)

Look for contradictions between pages, `unverified` pages that should have
been corroborated by now, orphan pages, and entities mentioned but missing a
page. Write findings to `open-questions.md`.

## `compiled/synthesis/current.md` — the session-start brief

Kept short (~300-400 words), rewritten (not appended to) on every ingest.
Kodama reads this via a fast, deterministic lookup at the start of the next
session — see `harness.BuildSessionBrief` — so it opens already knowing who
it is talking to and what has been covered.

### New session in **interaction mode** (listener talks to Elias)

1. Find or create `compiled/listeners/<listener-uuid>.md`. Record the listener's
   name, age, relationship to Elias, and any other facts they shared. Note
   the session date.
2. Update any entity or event pages that Elias mentioned.
3. Refresh `compiled/synthesis/current.md` and `compiled/index.md`; append to `compiled/log.md`.

### New session in **donation mode** (Elias tells his stories)

1. Write the full transcript to `raw/transcripts/session-<id>.md` (immutable).
2. Extract new facts → update relevant `compiled/entities/`, `compiled/events/`, `compiled/themes/` pages.
3. Create new pages if an entity or event is mentioned for the first time.
4. Update `compiled/synthesis/life-overview.md` if the overall narrative shifts.
5. Refresh `compiled/synthesis/current.md` and `compiled/index.md`; append to `compiled/log.md`.

### Listener page format (`compiled/listeners/<uuid>.md`)

```markdown
---
title: Listener <short-name or uuid>
tags: [listener]
status: unverified
sources: []
refs: []
updated: YYYY-MM-DD
---

# <Name if known, else "Unknown Listener">

**First contact**: YYYY-MM-DD
**Relationship to Elias**: <e.g. grandson, friend, researcher>

## What they have shared

- Name: <name>
- Age: <age>
- <other facts>

## Sessions

| Date | Session ID | Notes |
|------|-----------|-------|
```

## `compiled/implications/` — inferred, not stated

Written by a later rumination pass, not by ingest. Stay `status: inferred`
until a human verifies. Do not create a page without at least two
independent `sources` or `refs`.

## Cite-or-abstain enforcement

The voice agent uses this compiled memorome as its sole source of truth about Elias's
life. Pages in `compiled/` should be factual and sourced. World knowledge from
the model's weights is not part of the memorome and must never be cited or
presented as something Elias said or believed. If a page contains a
claim, note which transcript it came from in the `sources` frontmatter
field. Never write speculative content as fact. Implication pages are
inference, not fact.
