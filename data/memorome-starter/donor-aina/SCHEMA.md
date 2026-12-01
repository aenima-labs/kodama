# Aina Kaarnisto — Memorome Schema

> **Synthetic demo presence.** Aina Kaarnisto, her family and Kaarnisto Kutomo Oy
> are invented for demonstrations and evals. They do not describe any real person
> or company. See `docs/16-demo.md`.

This document is the convention guide for the Aina Kaarnisto memorome. The
memorizer reads this file at the start of every ingest pass,
before touching any page. It defines how content is filed, so filing stays
consistent across sessions instead of drifting session to session.

(Adapted from the Karpathy LLM-wiki pattern —
https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f.)

## Identity

- **Donor name**: Aina Kaarnisto
- **Language**: English (she also speaks Finnish)
- **Slug**: `donor-aina`
- **Born**: 1953, Tampere
- **Occupation**: Pattern designer at a Tampere cotton mill (1973–1985); founder and
  managing director of Kaarnisto Kutomo Oy, a linen and wool weaving mill (1986–2026)
- **Trigger**: planned retirement; her daughter Kaisa becomes managing director on 2027-01-01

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
  index.md              — master catalog of the *donor* subject (engine-owned)
  log.md                — append-only changelog for donor pages (engine-owned)
  open-questions.md      — stale claims found during lint (contradictions are voids/conflict-*.md)
  entities/             — named people, places, organisations (semantic)
  events/                — specific life events (named with slug, e.g. meeting-elias.md) (episodic)
  themes/                — recurring values, beliefs, ways of life (semantic)
  implications/          — inferred conclusions, never stated as fact
  voids/                 — named coverage gaps in Aina's life
  voice/                 — how Aina speaks: mannerisms, phrases, vocabulary
                            (`voice/persona-spec.md` and `voice/identity.md` are
                            engine-owned; do not overwrite their typed fields)
  listeners/             — DEPRECATED. Do not create new pages here.
  kodama/                — Kodama's compiled memory of listener conversations
    index.md
    log.md
    entities/ events/ themes/ voids/
    synthesis/current.md
  synthesis/
    life-overview.md     — the running narrative synthesis of Aina
    current.md           — the SHORT donor session-start working-memory brief

raw/
  transcripts/          — immutable session transcripts (donation and interaction)
```

One presence, two compiled subjects. Donation-mode ingest writes donor compiled
(not `compiled/kodama/`). Interaction-mode ingest writes only `compiled/kodama/`.
Never file listener-said facts as if Aina said them. Never cite `compiled/kodama/`
as Aina's biography. No per-listener profile; no listener media.

## Page frontmatter

Every compiled page (except index.md and log.md) begins with:

```yaml
---
title: <human-readable title>
tags: [<comma-separated tags>]
status: unverified            # verified | inferred | superseded
importance: medium           # low | medium | high — donor-weighted, not search rank
importance_context: ""
asserted: <YYYY-MM-DD>       # when Aina said the current body
valid_from: <YYYY-MM-DD>     # when it held in her life (optional)
valid_to: <YYYY-MM-DD>       # omit if still current
sources: [<list of raw/transcripts/session-*.md paths this page was built from>]
links: []                    # typed associations; do not use refs
revisions: []                # compact belief/fact change history
updated: <YYYY-MM-DD>
---
```

`status` starts `unverified` for anything filed straight from a session.
`inferred` is for implications. `superseded` pages are skipped in default
recall. Do not use `refs:`.

### `links:`

```yaml
links:
  - to: compiled/events/meeting-elias.md
    kind: recalled_with          # chronology: before|after|during
    importance: high             # causal: led_to|because_of
    importance_context: "…"      # narrative: part_of|turning_point_for|contrasts_with
    stated_by: donor             # entity: about|mentions|same_as
    cues: [kitchen radio]        # association: recalled_with|reminds_of
    sources: [raw/transcripts/session-12.md]  # revision: supersedes|contradicts
```

`cues` are Aina's personal triggers. `sources` on a link is the provenance
of the *association*. Flashbulb links (`recalled_with`, `reminds_of`)
need no shared words or entities.

**Navigation vs associations.** Typed `links:` are the association graph.
When the body names another compiled page, also write a relative markdown
hyperlink (`[Elias](../entities/elias-kaarnisto.md)`). The engine owns every
`index.md` and `log.md`: it rebuilds the index after ingest so every page is
listed, and it logs each page you write. Never write either file; the write
tools refuse them.

### `revisions:`

Current belief lives in the page body. One compact entry per change — not a
diff. **Never silently overwrite** a stated belief.

```yaml
revisions:
  - date: 2026-03-15
    session: raw/transcripts/session-31.md
    from: "old claim, one line"
    to: "new claim, one line"
    why: "if she said why"
```

The write tool refuses a rewrite of a donor page (not `synthesis/`, `voids/`,
`implications/`, `open-questions.md`) that changes a claim without a new entry.
A claim changed when a sentence of the old body no longer appears, its words in
the same order, in one sentence of the new body (or two neighbouring ones), or
gained a negation. Re-wrapping, formatting, moving paragraphs and added words
or sentences are free; headings are not checked. A new entry needs `date`,
`session`, `from`, `to` (and `why` if she said why); keep every old entry.
When she only added detail, keep the old sentences and write around them,
or use `memorome_append`, and add no revision.

A correction is not a contradiction. When she says she is putting something
right ("I said two looms, it was three"), she has settled it: revise the page.
When a session only says something different from a page, with no word about
the earlier version, do not choose and do not file the new version as a second
page beside the old one: leave the page and file a contradiction void (below),
which the interviewer will put to her.

When a whole page is replaced: old page `status: superseded`, new page
`links` entry `kind: supersedes`.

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
4. Record associations Aina makes ("that reminds me of", "whenever I…") as
   `recalled_with` / `reminds_of` links with `cues`. If a stated belief
   changes, append a `revisions:` entry and rewrite the body. If the session
   disagrees with a page and Aina did not say she was correcting it, file a
   contradiction void instead. If it answers an open contradiction
   (`memorome_list compiled/voids/`), revise the page that was wrong (or date
   both claims if both were true at different times) and close the void:
   `lifecycle: filled` with `filled_by`, or `declined` / `unknown_to_donor`.
5. Create or close voids on deferrals, "I don't know" / "I never knew", and
   entities with no page. A listener-session abstain is filed by the engine as a
   `origin: listener_miss` void in that listener's own `voids/` folder; do not
   create one, and never under `compiled/voids/`.
6. Update `compiled/synthesis/life-overview.md` if the overall narrative shifts,
   and always rewrite `compiled/synthesis/current.md`.

### Contradiction pass (runs periodically, independent of any single session)

The engine gives you the donor pages changed since the last pass. Read each,
search for pages about the same people, places, events and years, and file a
contradiction void where two pages state things that cannot both be true and no
`revisions:` entry or open void already covers it. Differences of detail or
wording are not contradictions. Write only `compiled/voids/conflict-*.md`;
never change the pages themselves. If nothing clashes, write nothing.

### Lint (runs periodically, independent of any single session)

Look for contradictions between pages (contradiction voids, as above, not
automatic overwrites), `unverified` pages that should have
been corroborated by now, orphan pages, and entities mentioned but missing a
page (file as `compiled/voids/` with `origin: orphan`). Coverage gaps live in
`voids/`, and so do contradictions; stale claims go in `open-questions.md`.

## `compiled/synthesis/current.md` — the session-start brief

Kept short (~300-400 words), rewritten (not appended to) on every ingest.
Kodama reads this via a fast, deterministic lookup at the start of the next
session — see `harness.BuildSessionBrief` — so it opens already knowing who
it is talking to and what has been covered.

### New session in **interaction mode** (listener talks to Kodama about Aina)

1. Write only under `compiled/kodama/` (same inner taxonomy). One corpus for all
   listeners — do not create `compiled/listeners/<uuid>.md`.
2. You may read donor compiled to know what is already known about Aina.
   Never copy listener-said facts into donor compiled. Never write under
   `compiled/entities/` etc.
3. Refresh `compiled/kodama/synthesis/current.md`.

### New session in **donation mode** (Aina tells her stories)

1. Write the full transcript to `raw/transcripts/session-<id>.md` (immutable).
2. Extract new facts → update relevant `compiled/entities/`, `compiled/events/`, `compiled/themes/` pages.
3. Create new pages if an entity or event is mentioned for the first time.
   Do not write under `compiled/kodama/`.
4. Update `compiled/synthesis/life-overview.md` if the overall narrative shifts.
5. Refresh `compiled/synthesis/current.md`.

## `compiled/implications/` — inferred, not stated

Written by a later rumination pass, not by ingest. Stay `status: inferred`
until a human verifies. Do not create a page without at least two
independent `sources` or `links`.

## `compiled/voids/` — expected coverage that is missing

Named gaps, citeable ("Aina never spoke about that"). Origins: `template`
(onboarding seed), `orphan`, `deferral`, `listener_miss`, `contradiction`, `donor_unknown`
(negative knowledge — she said she never knew; do not fill from world
knowledge). Lifecycle: `open` → `scheduled` → `filled` | `declined` |
`unknown_to_donor`. When filled, set `filled_by` and leave the void.

A contradiction lives at `compiled/voids/conflict-<topic>.md` with
`origin: contradiction`, `lifecycle: open`, `priority: medium`, a one-line
`question:` (what to find out) and `claims:`, one entry per thing she said,
each with `page:`, `said:` (short) and `session:`. The write tool refuses fewer
than two claims, a claim on a missing page, two claims that say the same thing,
or `filled` with an empty `filled_by`. Keep `claims:` when you close it.

## Cite-or-abstain enforcement

The voice agent uses this compiled memorome as its sole source of truth about Aina's
life. Pages in `compiled/` should be factual and sourced. World knowledge from
the model's weights is not part of the memorome and must never be cited or
presented as something Aina said or believed. If a page contains a
claim, note which transcript it came from in the `sources` frontmatter
field. Never write speculative content as fact. Implication pages are
inference, not fact. A `donor_unknown` void is the correct filing when she
said she never knew a thing.
