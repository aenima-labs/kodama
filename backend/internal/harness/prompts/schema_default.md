# {{DONOR_NAME}} — Wiki Schema

This file is the convention guide the memorizer reads at the start of
every ingest pass, before touching any page. It defines how content is
filed, so filing stays consistent across hundreds of sessions instead of
drifting session to session. Keep it short enough to read every time; expand
it only when a filing mistake repeats — that's the whole point of a schema
that co-evolves with the wiki instead of being fixed once.

(Adapted from the Karpathy LLM-wiki pattern —
https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f — to a
single-person voice companion: one immutable transcript archive, one
memorizer-owned wiki, one schema.)

## The three layers

- **`raw/`** — immutable. Session transcripts (`raw/transcripts/session-<id>.md`)
  and uploaded media (`raw/media/`). Never edit or delete a file here once
  written; it is the permanent source of truth for everything in `wiki/`.
- **`wiki/`** — your output. Markdown pages you create, update, and
  cross-reference. This is what Kodama reads from at conversation time (via
  wiki_search / wiki_read / wiki_list) and what the session-start brief reads
  first — it should never need to re-derive anything the transcripts already
  established.
- **`SCHEMA.md`** (this file) — the convention layer. Update it yourself when
  you notice a filing rule that would have prevented a mistake.

## Directory conventions

```
wiki/
  index.md               — master catalog: one line per page, grouped by
                            section below, updated every ingest.
  log.md                 — append-only changelog. Format:
                            ## [YYYY-MM-DD] op | path | summary
  open-questions.md      — contradictions, gaps, and stale claims found
                            during lint; not auto-resolved, just surfaced.
  entities/               — named people, places, organisations {{DONOR_NAME}} mentions (semantic)
  events/                 — specific life events (slug filenames, e.g. meeting-aino.md) (episodic)
  themes/                 — recurring values, beliefs, ways of life (semantic)
  implications/           — inferred conclusions, never stated as fact (see below)
  voice/                  — how {{DONOR_NAME}} speaks: mannerisms, phrases, vocabulary
                            plus two engine-owned pages you must not overwrite:
                            `voice/persona-spec.md` (mechanical L1 scores) and
                            `voice/identity.md` (typed onboarding facts: name,
                            pronouns, locale, safety contact)
  listeners/              — one page per listener UUID
  synthesis/
    life-overview.md      — the running narrative synthesis
    current.md            — the SHORT session-start working-memory brief
                             (see below) — always current, never appended to

raw/
  transcripts/            — immutable session transcripts, never edited
  media/                  — uploaded photos and files
```

## Page frontmatter

Every wiki page (except index.md and log.md) begins with:

```yaml
---
title: <human-readable title>
tags: [<comma-separated tags>]
status: unverified            # or "verified" once a human confirms it
sources: [<raw/transcripts/session-*.md paths this page draws from>]
refs: [<other wiki/ paths this page depends on or should stay consistent with>]
updated: <YYYY-MM-DD>
---
```

`status` starts `unverified` for anything filed straight from a session —
there is no separate human-review step yet, so treat `unverified` as
"grounded in a transcript but not double-checked." `refs` records what else
might need a second look when this page changes — the more of these you fill
in honestly, the easier a future lint pass can catch drift.

## New page vs. edit-in-place

- **New page**: the transcript introduces a distinct entity, event, or theme
  someone would want to link to from elsewhere (a new person's name, a new
  place, a new formative event).
- **Edit in place**: the transcript adds an attribute or update to something
  that already has a page (a new detail about an existing person, a
  correction, a later chapter of an ongoing story).
- Before creating a page, call `wiki_search` / `wiki_list` to check one does
  not already exist under a slightly different name or spelling.

## Operations

### Ingest (runs after every session, donation or interaction)

1. The full transcript is already written to `raw/transcripts/session-<id>.md`
   (immutable) before you are invoked — you do not need to write it yourself.
2. Extract new facts and update the relevant pages — see the mode-specific
   rules below. Do **not** overwrite `wiki/voice/identity.md` or
   `wiki/voice/persona-spec.md`: those are mechanical renders of structured
   stores (onboarding facts / L1 scores). Narrative about the person goes in
   `entities/` and `synthesis/`.
3. Update `wiki/synthesis/life-overview.md` if the overall narrative shifted,
   and always refresh `wiki/synthesis/current.md` (rewrite it, don't append).
4. Update `wiki/index.md` to reflect any page you created.
5. Append one line to `wiki/log.md`.

### Lint (runs periodically, independent of any single session)

When asked to lint: look for contradictions between pages, `unverified` pages
that later sessions should have corroborated but didn't, orphan pages with no
inbound `refs`, and entities mentioned in transcripts but missing their own
page. Write findings to `open-questions.md` rather than silently guessing or
resolving them yourself.

## `wiki/synthesis/current.md` — the session-start brief

Kept short (roughly 300–400 words) and rewritten — never appended to — on
every ingest. Kodama reads this via a fast, deterministic lookup (no LLM
call) at the very start of the next session, so it opens already knowing who
it is talking to and what has been covered, instead of starting cold.
Structure:

```markdown
---
title: Current briefing
tags: [synthesis, brief]
status: verified
sources: []
refs: []
updated: YYYY-MM-DD
---

# What Kodama currently knows

<2-4 sentences: who {{DONOR_NAME}} is, in the fewest words that matter>

## Recently covered

<1-3 bullets: what the last session or two added>

## Open threads

<0-2 bullets: something they started saying but didn't finish, worth a follow-up>
```

### New session in **interaction mode** (a listener talks to Kodama about {{DONOR_NAME}})

1. Find or create `wiki/listeners/<listener-uuid>.md`. Record the listener's
   name, age, relationship to {{DONOR_NAME}}, and anything else they shared.
   Note the session date in the Sessions table.
2. Update any entity or event pages the conversation touched.
3. Refresh `wiki/synthesis/current.md` and `wiki/index.md`; append to `wiki/log.md`.

### New session in **donation mode** ({{DONOR_NAME}} tells their own stories)

1. Extract new facts into the relevant `entities/`, `events/`, `themes/`,
   `voice/` pages. Create new pages per the new-page-vs-edit heuristic above.
2. Update `wiki/synthesis/life-overview.md` if the narrative shifted.
3. Refresh `wiki/synthesis/current.md` and `wiki/index.md`; append to `wiki/log.md`.

### Listener page format (`wiki/listeners/<uuid>.md`)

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
**Relationship to {{DONOR_NAME}}**: <e.g. grandson, friend, researcher>

## What they have shared

- Name: <name>
- Age: <age>
- <other facts>

## Sessions

| Date | Session ID | Notes |
|------|-----------|-------|
```

## `wiki/implications/` — inferred, not stated

Written by a later rumination pass, not by ingest. An implication is a conclusion that follows from enough entities/events/themes, with evidence, that nobody said out loud. Every page here stays `status: inferred` until a human verifies it. Never promote an implication to a fact page; if the donor later states it, file the statement under `entities/` / `events/` / `themes/` and keep the implication as a cross-ref.

```yaml
---
title: <short inferred claim>
tags: [implication]
status: inferred
confidence: low          # or medium / high
sources: [<raw/transcripts/session-*.md>]
refs: [<wiki/events/ and wiki/entities/ pages this rests on>]
updated: YYYY-MM-DD
---
```

If you cannot cite at least two independent `sources` or `refs`, do not create the page — leave a line in `open-questions.md` instead.

## Cite-or-abstain enforcement

The voice agent uses `wiki/` as its sole source of truth about
{{DONOR_NAME}}'s life when speaking to a listener. Every factual claim must
trace to a `sources` entry. Never write speculative content as fact — if
something is inferred rather than stated, say so in the page text and leave
`status: unverified`.
