# Elias Karvonen — Wiki Schema

This document is the convention guide for the Elias Karvonen wiki.
The maintainer agent reads this file at the start of every session to understand
how to file new content.

## Identity

- **Donor name**: Elias Karvonen
- **Language**: English (he also understands Finnish)
- **Slug**: `donor-elias`
- **Born**: approximately 1948 (started work in 1967 aged ~19)
- **Occupation**: Locomotive fireman → driver, Finnish State Railways (1967–2001)

## Directory conventions

```
wiki/
  index.md              — master catalog, auto-updated on every ingest
  log.md                — append-only changelog (format: ## [YYYY-MM-DD] op | path | summary)
  entities/             — named people, places, organisations
  events/               — specific life events (named with slug, e.g. meeting-aino.md)
  themes/               — recurring values, beliefs, ways of life
  voice/                — how Elias speaks: mannerisms, phrases, vocabulary
  listeners/            — one page per listener UUID
  synthesis/            — cross-cutting analyses and overviews

raw/
  transcripts/          — immutable session transcripts (never edited)
```

## Page frontmatter

Every wiki page must begin with YAML frontmatter:

```yaml
---
title: <human-readable title>
tags: [<comma-separated tags>]
sources: [<list of raw/transcripts/session-*.md paths this page was built from>]
updated: <YYYY-MM-DD>
---
```

## Filing rules for the maintainer agent

### New session in **interaction mode** (listener talks to Elias)

1. Write the full transcript to `raw/transcripts/session-<id>.md` (immutable).
2. Find or create `wiki/listeners/<listener-uuid>.md`. Record the listener's name, age,
   relationship to Elias, and any other facts they shared. Note the session date.
3. Update any entity or event pages that Elias mentioned.
4. Update `wiki/index.md` to reflect any new pages created.
5. Append an entry to `wiki/log.md`.

### New session in **donation mode** (Elias tells his stories)

1. Write the full transcript to `raw/transcripts/session-<id>.md` (immutable).
2. Extract new facts → update relevant `wiki/entities/`, `wiki/events/`, `wiki/themes/` pages.
3. Create new pages if an entity or event is mentioned for the first time.
4. Update `wiki/synthesis/life-overview.md` if the overall narrative shifts.
5. Update `wiki/index.md` and append to `wiki/log.md`.

### Listener page format (`wiki/listeners/<uuid>.md`)

```markdown
---
title: Listener <short-name or uuid>
tags: [listener]
sources: []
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

## Cite-or-abstain enforcement

The voice agent uses this wiki as its sole source of truth about Elias's life.
Pages in `wiki/` should be factual and sourced. If a page contains a claim,
note which transcript it came from in the `sources` frontmatter field.
Never write speculative content as fact.
