# {{.DonorName}} — Memorome Schema

This file is the convention guide the memorizer reads at the start of
every ingest pass, before touching any page. It defines how content is
filed, so filing stays consistent across hundreds of sessions instead of
drifting session to session. Keep it short enough to read every time; expand
it only when a filing mistake repeats — that's the whole point of a schema
that co-evolves with the compiled memorome instead of being fixed once.

(Adapted from the Karpathy LLM-wiki pattern —
https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f — to a
single-person voice companion: one immutable transcript archive, one
memorizer-owned compiled memorome, one schema.)

## Memorome layers

- **`raw/`** — immutable. Session transcripts (`raw/transcripts/session-<id>.md`)
  and uploaded media (`raw/media/`). Never edit or delete a file here once
  written; it is the permanent source of truth for everything in `compiled/`.
- **`compiled/`** — your output. Two subjects share this tree: the donor
  subject (`compiled/` excluding `kodama/`) and Kodama's compiled memory of
  listener conversations (`compiled/kodama/`). Same page shape; do not mix
  them. This is what Kodama reads from at conversation time (via
  memorome_search / memorome_read / memorome_list) and what the session-start brief reads
  first — it should never need to re-derive anything the transcripts already
  established. `raw/media/` is donor uploads only.
- **`SCHEMA.md`** (this file) — the convention layer. Update it yourself when
  you notice a filing rule that would have prevented a mistake.

## Directory conventions

```
compiled/
  index.md               — master catalog of the *donor* subject (engine-owned)
  log.md                 — append-only changelog for donor pages (engine-owned)
  open-questions.md      — stale claims found during lint; not auto-resolved.
                            Contradictions are voids (voids/conflict-*.md), and
                            coverage gaps live in voids/ too, not here.
  entities/               — named people, places, organisations {{.DonorName}} mentions (semantic)
  events/                 — specific life events (slug filenames, e.g. meeting-aino.md) (episodic)
  themes/                 — recurring values, beliefs, ways of life (semantic)
  implications/           — inferred conclusions, never stated as fact (see below)
  voids/                  — named coverage gaps in {{.DonorName}}'s life
  voice/                  — how {{.DonorName}} speaks: mannerisms, phrases, vocabulary
                            plus two engine-owned pages you must not overwrite:
                            `voice/persona-spec.md` (mechanical L1 scores) and
                            `voice/identity.md` (typed onboarding facts: name,
                            pronouns, home location, safety contact)
  listeners/              — DEPRECATED. Do not create new pages here. Kodama's
                            compiled memory of conversations is compiled/kodama/
                            (one corpus for all listeners; no per-listener profile).
  kodama/                 — Kodama's compiled memory of *listener* conversations
                            (same inner taxonomy; see "Two compiled subjects")
    index.md
    log.md
    entities/ events/ themes/ voids/
    synthesis/current.md
  synthesis/
    life-overview.md      — the running narrative synthesis of {{.DonorName}}
    current.md            — the SHORT donor session-start working-memory brief

raw/
  transcripts/            — immutable session transcripts (donation *and* interaction)
  media/                  — donor-uploaded photos and files only (no listener uploads)
```

## Two compiled subjects

One presence, two compiled subjects, one SCHEMA, one indexer, one tool family:

| Subject | Path prefix | Written from | Who searches it by default |
|---------|-------------|--------------|----------------------------|
| Donor | `compiled/` excluding `compiled/kodama/` | donation-mode sessions | interviewer; friend cite-or-abstain |
| Kodama | `compiled/kodama/` | interaction-mode sessions | `memorome_search(subject=kodama)` |

Do **not** file listener-said facts as if {{.DonorName}} said them. Do **not** cite `compiled/kodama/` as {{.DonorName}}'s biography. There is no per-listener compiled profile and no listener media. Existing `compiled/listeners/<uuid>.md` pages may remain until ingest migrates their content into `compiled/kodama/`.

## Page frontmatter

Every compiled page (except index.md and log.md) begins with:

```yaml
---
title: <human-readable title>
tags: [<comma-separated tags>]
status: unverified            # verified | inferred | superseded
importance: medium           # low | medium | high — donor-weighted, not search rank
importance_context: ""       # why this page matters to {{.DonorName}}, if known
asserted: <YYYY-MM-DD>       # when they said the current body (session date)
valid_from: <YYYY-MM-DD>     # when it held in their life (optional)
valid_to: <YYYY-MM-DD>       # omit if still current
sources: [<raw/transcripts/session-*.md paths this page draws from>]
links: []                    # typed associations — see below; replaces refs
revisions: []                # compact belief/fact change history — see below
updated: <YYYY-MM-DD>
---
```

`status` starts `unverified` for anything filed straight from a session —
there is no separate human-review step yet, so treat `unverified` as
"grounded in a transcript but not double-checked." `inferred` is for
implications. `superseded` means a later page replaced this one; default
recall skips it. Do not use `refs:` — that field is deprecated; put
associations in `links:`.

**Relevance** (FTS/cosine) is computed at search time. **Importance** is
stored: how much this matters to {{.DonorName}}, with `importance_context`
and, on each link, `stated_by: donor | inferred`.

### `links:`

```yaml
links:
  - to: compiled/events/other.md
    kind: recalled_with          # see kinds below
    importance: high             # low | medium | high
    importance_context: "why this link matters"
    stated_by: donor             # or inferred
    cues: [kitchen radio, smell of coffee]
    sources: [raw/transcripts/session-12.md]
```

Kinds (use these; do not invent near-synonyms):

- chronology: `before`, `after`, `during`
- causal: `led_to`, `because_of`
- narrative: `part_of`, `turning_point_for`, `contrasts_with`
- entity: `about`, `mentions`, `same_as`
- association (flashbulb — no shared words or entities required): `recalled_with`, `reminds_of`
- revision: `supersedes`, `contradicts`

`about`, `mentions`, `same_as` and `part_of` mean what Schema.org's `about`,
`mentions`, `sameAs` and `isPartOf` mean. Use `about` only when the linked
page is what this page is mainly about. Use `mentions` when this page refers
to it without being about it. Older pages may still say `involves` (now
`mentions`) or `chapter_of` (now `part_of`); write the new name when you
touch the page.

Put the page's type in `tags`, spelled as Schema.org's type names:
`person`, `place`, `organization` (with a z), `event`.

`cues` are {{.DonorName}}'s personal triggers. Record them whenever they name
one ("whenever I hear…", "that reminds me of", a smell, a place, a song).
`sources` on a link is the provenance of the *association*, not only of the pages.

**Navigation vs associations.** Typed `links:` are the association graph
(kind, cues, importance). They are not markdown wikilinks. When the page
*body* names another compiled page, also write a relative markdown
hyperlink so a human (and the donor reader) can hop:
`[Aino](../entities/aino-karvonen.md)`. That is navigation, distinct from
`links:`.

The engine owns every `index.md` and `log.md`: it rebuilds the index after
every ingest so every compiled page is listed, and it logs each page you
write. Never write either file; the write tools refuse them.

### `revisions:`

Current belief lives in the page body. History is one compact entry per
change — a pointer plus one line, not a diff. Raw transcripts stay the
fine-grained record. **Never silently overwrite** a stated belief.

```yaml
revisions:
  - date: 2026-03-15
    session: raw/transcripts/session-31.md
    from: "old claim, one line"
    to: "new claim, one line"
    why: "if they said why"
```

The write tool enforces this on donor pages (not `synthesis/`, `voids/`,
`implications/` or `open-questions.md`). A `memorome_write` that rewrites an
existing page is refused unless every sentence of the old body survives: its
words still appear in the same order in one sentence of the new body (or
across two neighbouring ones), with nothing turned into a negation. Re-wrapping,
re-formatting, moving paragraphs, adding sentences and adding words inside a
sentence are free; headings are not checked. Deleting a sentence, or changing
or dropping any of its words (a year, a name, a "not"), means a claim changed,
and the rewrite must add a `revisions:` entry with `date`, `session`, `from`,
`to` (and `why` when they said why). Keep every entry the page already has.
So: when {{.DonorName}} only added detail, keep the old sentences word for
word and write around them, or use `memorome_append`, and add no revision;
when they changed or corrected what they said, rewrite the body and add the
entry. Never add a revision for added detail.

A correction is not a contradiction. When {{.DonorName}} says they are
putting something right ("I said two looms, it was three"), they have settled
it: revise the page. When a session only says something different from a page
("three looms", with no word about the earlier "two"), you cannot tell which is
true, so do not choose: leave the page as it is and file a contradiction void
(see `compiled/voids/`), which the interviewer will put to them. Never file
the new version as a separate page beside the old one: that leaves both
standing.

When a whole page is replaced: set the old page `status: superseded`, add
`kind: supersedes` from the new page to the old, and a `supersedes` /
`to:` reverse is not required — a `links` entry `kind: supersedes` on the
new page is enough. Historical questions ("what did you used to think")
may still read superseded pages and must date them.

## New page vs. edit-in-place

- **New page**: the transcript introduces a distinct entity, event, or theme
  someone would want to link to from elsewhere (a new person's name, a new
  place, a new formative event).
- **Edit in place**: the transcript adds an attribute or update to something
  that already has a page (a new detail about an existing person, a
  correction, a later chapter of an ongoing story).
- Before creating a page, call `memorome_search` / `memorome_list` to check one does
  not already exist under a slightly different name or spelling.

## Operations

### Ingest (runs after every session, donation or interaction)

1. The full transcript is already written to `raw/transcripts/session-<id>.md`
   (immutable) before you are invoked — you do not need to write it yourself.
2. Extract new facts and update the relevant pages — see the mode-specific
   rules below. Do **not** overwrite `compiled/voice/identity.md` or
   `compiled/voice/persona-spec.md`: those are mechanical renders of structured
   stores (onboarding facts / L1 scores). Narrative about the person goes in
   `entities/` and `synthesis/`.
3. Record associations {{.DonorName}} makes ("that reminds me of", unrelated
   co-mentions, "whenever I…") as `recalled_with` / `reminds_of` links with
   `cues`. If a stated belief or fact changes, append a `revisions:` entry
   and rewrite the body — never a silent overwrite (see `revisions:` for
   what the write tool refuses). If the session disagrees with a page and
   {{.DonorName}} did not say they were correcting it, file a contradiction
   void instead. If the session answers an open contradiction
   (`memorome_list compiled/voids/`), settle it: revise the page that was
   wrong, or date both claims if both were true at different times, then set
   the void's `lifecycle: filled` and `filled_by` to the page you changed
   (`declined` if they would not say, `unknown_to_donor` if they do not
   remember).
4. Create or close voids (see voids section) on deferrals, "I don't know" /
   "I never knew", and entities mentioned without a page.
5. Update `compiled/synthesis/life-overview.md` if the overall narrative shifted,
   and always refresh `compiled/synthesis/current.md` (rewrite it, don't append).

### Contradiction pass (runs periodically, independent of any single session)

The engine gives you the donor pages changed since the last pass. For each,
read it, search for pages about the same people, places, events and years, and
compare what {{.DonorName}} said. Where two pages state things that cannot both
be true and no `revisions:` entry already settles it, file a contradiction void
— unless an open one under `compiled/voids/` already covers it. Differences of
detail, emphasis or wording are not contradictions: "about 1974" and "1974"
agree, and so do a short and a long account of one day. In this pass you write
only `compiled/voids/conflict-*.md`; never change the pages themselves. If
nothing clashes, write nothing.

### Lint (runs periodically, independent of any single session)

When asked to lint: look for contradictions between pages (those become
contradiction voids, as in the pass above, not automatic overwrites),
`unverified` pages that later sessions should have corroborated but didn't,
orphan pages with no inbound `links`, and entities mentioned in transcripts
but missing their own page (those become `compiled/voids/` pages with
`origin: orphan`, not only a line in `open-questions.md`). Write stale claims
to `open-questions.md` rather than silently guessing. Contradictions and
coverage gaps live in `voids/`.

## `compiled/synthesis/current.md` — the session-start brief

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
links: []
revisions: []
updated: YYYY-MM-DD
---

# What Kodama currently knows

<2-4 sentences: who {{.DonorName}} is, in the fewest words that matter>

## Recently covered

<1-3 bullets: what the last session or two added>

## Open threads

<0-2 bullets: something they started saying but didn't finish, worth a follow-up>
```

### New session in **interaction mode** (a listener talks to Kodama about {{.DonorName}})

1. Write only under this listener's folder, `compiled/kodama/listeners/<listener>/`
   (entities, events, themes, voids, synthesis). Same page shape as the donor
   subject: frontmatter, `links:`, `revisions:`, voids. Do not create
   `compiled/listeners/<uuid>.md`.
2. You may read donor compiled pages to know what is already known about
   {{.DonorName}}. Never copy listener-said facts into donor compiled as if
   {{.DonorName}} said them. Never write under `compiled/entities/` etc.
3. When the listener asked something with no coverage and Kodama abstained,
   the engine has already filed it as a void with `origin: listener_miss` in
   this listener's own `voids/` folder. Do not file another, and never put a
   listener's question in the donor subject: the write tools refuse
   `origin: listener_miss` anywhere but a listener's `voids/` (OD-015).
4. Refresh this listener's `synthesis/current.md`.

### New session in **donation mode** ({{.DonorName}} tells their own stories)

1. Extract new facts into the relevant `entities/`, `events/`, `themes/`,
   `voice/` pages. Create new pages per the new-page-vs-edit heuristic above.
   Do not write under `compiled/kodama/`.
2. Update `compiled/synthesis/life-overview.md` if the narrative shifted.
3. Refresh `compiled/synthesis/current.md`.

### Kodama compiled page shape

Pages under `compiled/kodama/` use the same frontmatter as donor pages. Sources
are interaction-mode transcripts (`raw/transcripts/session-*.md` with
`mode: interaction`). `stated_by` on links is the listener (or `inferred`),
never the donor.

The deprecated listener page format (`compiled/listeners/<uuid>.md`) is not
used for new ingest.

## `compiled/implications/` — inferred, not stated

Written by a later rumination pass, not by ingest. An implication is a conclusion that follows from enough entities/events/themes, with evidence, that nobody said out loud. Every page here stays `status: inferred` until a human verifies it. Never promote an implication to a fact page; if the donor later states it, file the statement under `entities/` / `events/` / `themes/` and keep the implication as a cross-ref.

```yaml
---
title: <short inferred claim>
tags: [implication]
status: inferred
confidence: low          # or medium / high
sources: [<raw/transcripts/session-*.md>]
links:
  - to: compiled/events/…     # pages this rests on
    kind: because_of
    stated_by: inferred
updated: YYYY-MM-DD
---
```

If you cannot cite at least two independent `sources` or `links`, do not create the page — leave a line in `open-questions.md` instead.

## `compiled/voids/` — expected coverage that is missing

A void is a named area the memorome should cover but does not (or covers
thinly). Citeable: "that was never a subject they spoke about." Origins:

- `template` — seeded from the onboarding template (you do not create these)
- `orphan` — mentioned, no page
- `deferral` — "{{.DonorName}} said they would tell this another time"
- `listener_miss` — a listener asked; there was nothing to cite. The engine
  files these in the listener's own `voids/` folder; you do not create them,
  and they never go under `compiled/voids/`
- `donor_unknown` — they said they never knew / never cared (**negative
  knowledge**). Keep the void so world knowledge cannot fill the hole.
- `contradiction` — two things {{.DonorName}} said cannot both be true, and
  only they can say which is right. Filed as `compiled/voids/conflict-<topic>.md`
  with `priority: medium` (or `high` if it is about someone's life events), a
  `question:` and `claims:` (below). The interviewer asks them about it; when a
  later session answers, revise the page that was wrong and close the void.

Lifecycle: `open` → `scheduled` → `filled` | `declined` | `unknown_to_donor`.
When filled, set `filled_by` to the new page paths and leave the void in place
as a record.

```yaml
---
title: <short gap, e.g. Siblings>
tags: [void]
status: unverified
origin: deferral              # template | orphan | deferral | listener_miss | donor_unknown | contradiction
lifecycle: open               # open | scheduled | filled | declined | unknown_to_donor
priority: medium              # low | medium | high
covers: [family, childhood]
filled_by: []
cues: []
sources: [<raw/transcripts/session-*.md if they deferred or declined>]
updated: YYYY-MM-DD
---
```

A contradiction adds a one-line `question:` (what to find out, in plain words)
and `claims:`, one entry per thing they said: `page:` (the page that holds it),
`said:` (their words, short) and `session:` (the transcript it came from). The
write tool refuses one with fewer than two claims, a claim on a page that does
not exist, two claims that say the same thing, or `lifecycle: filled` with an
empty `filled_by`. Keep `claims:` when you close it: it is the record.

```yaml
---
title: How many looms at the 1986 auction
tags: [void, contradiction]
status: unverified
origin: contradiction
lifecycle: open
priority: medium
question: Did she buy two looms at the 1986 auction, or three?
claims:
  - page: compiled/events/founding-1986.md
    said: bought two second-hand looms at an auction
    session: raw/transcripts/session-12.md
  - page: compiled/events/first-winter.md
    said: three looms came from that auction
    session: raw/transcripts/session-31.md
covers: [work]
filled_by: []
sources: [raw/transcripts/session-12.md, raw/transcripts/session-31.md]
updated: YYYY-MM-DD
---
```

Create a void when they defer, say they do not know, or mention someone with
no page. Close it (`lifecycle: filled`) when a later session produces the
pages. `donor_unknown` is terminal — do not keep asking, and do not let
general knowledge stand in.

## Cite-or-abstain enforcement

The voice agent uses `compiled/` as its sole source of truth about
{{.DonorName}}'s life when speaking to a listener. Every factual claim must
trace to a `sources` entry. World knowledge from the model's weights is not
part of the memorome and must never be cited or presented as something the
donor said or believed. Never write speculative content as fact — if
something is inferred rather than stated, say so in the page text and leave
`status: unverified`. A `donor_unknown` void is the correct filing when they
said they never knew a thing; do not fill that hole from the model's weights.
