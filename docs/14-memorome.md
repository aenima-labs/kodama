# Kodama — Memorome data contract

> **Status:** Active contract (design + schema; subject isolation, derived tables, filters, expansion and recall levels are built)
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-01
> **Version:** 1.6

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.6     | 2026-12-01 | Anton  | Contradiction queue: two donor claims that cannot both be true become a `contradiction` void in `compiled/voids/` (filed at ingest or by a scheduled contradiction pass), the donor interviewer raises the top open one, and the memorizer closes it from the answer (§4, §5). Replaces the lint pass's revision candidates in `open-questions.md`. |
| 1.5     | 2026-11-29 | Anton  | Ingest rules enforced: the memorizer's write tool refuses a rewrite of a donor page that changes a claim without a new `revisions:` entry (§4), and a listener-mode `abstain` files a `listener_miss` void in that listener's own `voids/` folder (§5). OD-015 closed. |
| 1.4     | 2026-11-26 | Anton  | Phase 2 retrieval built: facet columns and the four derived tables, superseded and validity filters, cue-match seed, one-link expansion weighted by importance, `memorome_neighbors`, recall levels 0–2 (`internal/deeprecall`). Store at scale: cached cosine matrix, embedding provenance, snapshots. Choices where this contract was silent are listed in §6–§7. |
| 1.3     | 2026-11-25 | Anton  | Link kinds follow Schema.org where it has one: `involves` is now `mentions`, `chapter_of` is now `part_of`, and `about` / `mentions` / `same_as` / `part_of` mean Schema.org's `about` / `mentions` / `sameAs` / `isPartOf`. Type tags use Schema.org's type names (`organization`, not `organisation`). |
| 1.2     | 2026-11-02 | Anton  | Kodama compiled is one folder per named listener, `compiled/kodama/listeners/<listener>/`: search, reads, the briefing and interaction ingest stay inside it (OD-016 reopened and closed). |
| 1.1     | 2026-09-10 | Anton  | Two compiled subjects: donor (`compiled/` excluding `kodama/`) and Kodama (`compiled/kodama/`) from listener conversations. Same SCHEMA/indexer/tools; search and ingest isolated. No per-listener profile; no listener uploads. |
| 1.0     | 2026-09-09 | Anton  | Associations (typed links, importance vs relevance, cues), compact revisions, coverage voids. W-009. |

This is the **data** contract for one presence's memorome: how compiled pages store personalised associations, compact belief-change history, and coverage voids — for both the **donor** subject and Kodama's compiled memory of listener conversations. Runtime (fast path, backthoughts, working memory) stays in [`12-cognition.md`](12-cognition.md). Vocabulary: [`13-glossary.md`](13-glossary.md). Workstream: W-009 in [`11-worklog.md`](11-worklog.md).

Implementation status is called out per section. Frontmatter conventions in this document are **prompted** in `SCHEMA.md`; since 1.4 every page write derives the fields search uses (§6) from the page's metadata, and since 1.5 the write tool enforces no silent overwrite (§4) and the engine files listener misses (§5).

---

## 1. Why

Xiao et al. 2026, *Memory is Not Search*, §§4–5:

1. **Associative recall is not search.** Lexical and semantic similarity encode culturally shared meaning. Much of human memory links things that share no surface overlap — flashbulb memory (Brown & Kulik 1977). A generalised embedding cannot recover "the kitchen radio" as the cue for a news event unless the donor's *personal* association is stored.
2. **Most memory is dark matter.** Content exists but is only triggered by the right cues. Query-first RAG systematically under-accesses it. Kodama's `recall.*` and `topics` backthoughts exist to recall from **ambience**, not a listener's question.
3. **The memorome is dynamic.** New knowledge, stale beliefs updated, reinterpretation. Memory is a *specific form of compression*, not lossless storage and not summarisation: keep the idiosyncratic shape of a change, not the diff.

Kodama's twist: recall is for a **listener** who is not the donor, and every biographical claim must **cite or abstain**. World knowledge from model weights is not in the memorome ([`13-glossary.md`](13-glossary.md)). Voids (including **negative knowledge**: the donor never knew) exist so that hole is not filled from the model.

Kodama itself also compiles memory from those listener conversations — the same page shape, a second subject under `compiled/kodama/`, one folder per listener — so "what we talked about with Anton" is not a pile of raw turns, and nothing one listener said reaches another.

---

## 1a. Two compiled subjects

One presence, two compiled subjects, one SCHEMA, one indexer, one `memorome_*` tool family:

```
{slug}/
  compiled/            # donor subject — keep existing cite paths
    entities/ events/ themes/ voice/ voids/ synthesis/ …
  compiled/kodama/listeners/<listener>/   # Kodama subject, one folder per listener
    entities/ events/ themes/ synthesis/ voids/ index.md log.md synthesis/current.md
  raw/transcripts/     # both roles; mode in transcript frontmatter
  raw/media/           # donor uploads only
```

Donor pages stay at `compiled/events/…` (not `compiled/donor/`) so eval cases' `cite_paths` do not break.

| Isolation | Rule |
|----------|------|
| Default `memorome_search` | Donor compiled, **excluding** `compiled/kodama/` |
| `subject=kodama` | The session listener's own folder only. Donor/interviewer role ignores this (KDL-08). |
| `memorome_read` / `memorome_list` | A listener session reads no other listener's folder; a donor session no listener folder |
| Interaction ingest | Writes only `compiled/kodama/listeners/<listener>/` for the session's listener |
| Donation ingest | Must not write `compiled/kodama/` |
| `cite` | Donor compiled paths only for biographical claims |
| Listeners | Named catalog records (name, relationship) bound to a presence by a passkey; no per-listener presence, no listener material uploads, no new `compiled/listeners/<uuid>.md` |

`compiled/listeners/` is deprecated. `recall_listener` remains the raw-turn lookup for *this* listener; their Kodama compiled folder is the compressed memory across their conversations. Sessions without a named listener (anonymous, eval) get a folder by their session listener id, so nothing carries over.

---

## 2. Retrieval instruments

Pages stay the unit of storage. Retrieval is a **hybrid** over one compiled **subject**, not a second database. Typing (episodic / semantic / associative / voids) is a filter and packing policy ([`12-cognition.md`](12-cognition.md) §3). Default search is the donor subject; Kodama compiled is a separate query (`subject=kodama`).

| Instrument | What it is | Status |
|----------|------------|--------|
| Catalogue traversal | `compiled/index.md` (clickable in the donor reader; engine-refreshed after ingest so every compiled page is listed) | **Shipped** |
| Lexical (FTS5 / BM25) | `memorome_pages_fts`; one RRF leg | **Shipped** |
| Semantic (dense) | Whole-page **body** embedding BLOB (front matter excluded); cosine; other RRF leg | **Shipped** (OD-004 model mixing) |
| Metadata filtering | subject prefix, `status: superseded`, `valid_from` / `valid_to` | **Shipped** (1.4). Tags and folder filters: roadmap |
| Knowledge graph | Typed `links:` on pages → `memorome_links` | **Shipped** (1.4); `memorome_neighbors` walks it |
| Cue index | FTS over link `cues` → page | **Shipped** (1.4): `memorome_cues` + `memorome_cues_fts` |
| Graph expansion | 1-hop from seed hits, weighted by link `importance` | **Shipped** (1.4) in recall level 1 |
| Ambient recall | Same pipeline, ambience instead of a query | **Shipped, level 0** (W-003 recall placement: the fused search over the newest three utterances, `internal/recall`); level 1 is `deeprecall` behind the same interface (W-009) |

`memorome_search` is hybrid FTS5 + cosine RRF over the page body. The row is the record: `content` is the body, `metadata` is the only copy of the page fields (title, tags, status, links, and the rest). The markdown file is an export of that row; its YAML front matter is not indexed and is not embedded. A keyword hit returns the matched span (`excerpt`, `excerpt_start`, `excerpt_end`, byte offsets into the body). A title-only or embedding-only hit returns the leading window of the body. The embedding is that body, not the raw file. Since 1.4 the keyword leg and the cosine leg both apply the facet filters, a cue-match leg and a 1-hop expansion exist in recall level 1 (§7), and `memorome_neighbors` walks links without a query (catalogue-shaped, not search-shaped). The typed pack policy is still roadmap.

Superseded pages are **excluded from default recall** (every `memorome_search` since 1.4) and included when the question is historical ("what did you used to think") — KDL-02's dated positions with attribution fall out of this. How a question is read as historical or about a time is in §7.

**Embeddings at scale.** Each row records the model and dimension that wrote its vector (`embedding_model`, `embedding_dim`). A search whose query vector is from another model or dimension than the rows in scope is refused (`ErrEmbeddingMismatch`), not silently skipped. The cosine leg scores an in-memory copy of a presence's vectors, reloaded whenever `memorome_generations` (bumped by trigger on every page write, from any process) moves. A memorome compiled with one embedding model is moved to another with `kdctl memorome reembed`; `kdctl memorome export|import` moves a whole memorome (folder, and optionally vectors with their model) between stacks as one snapshot.

---

## 3. Associations

### Pages stay the unit

A **link** is typed data in page frontmatter, not a second store and not a markdown wikilink. `refs:` is deprecated (consistency hint only); `links:` is the association record. The indexer will parse `links:` into `memorome_links` (rebuildable, same as FTS/embeddings). Until that lands, the memorizer still *writes* them so a future parse has something to read.

The donor reader splits that frontmatter out of the markdown body and renders it as page chrome (tags, status, tappable `links:`). Relative markdown hyperlinks in the body are a separate **navigation** layer; they are how a person walks the catalog, not how recall is stored. `compiled/index.md` is rebuilt after ingest (`memorome.RefreshCatalog`) so a missed LLM catalog row cannot hide a page.

### Link kinds (controlled core — OD-012)

Five families. Closed core for the first implementation; extra kinds are an open decision (enum vs free-form with this core required).

| Family | Kinds | Typical use |
|--------|-------|-------------|
| Chronology | `before`, `after`, `during` | Event order |
| Causal | `led_to`, `because_of` | Cause / consequence the donor stated |
| Narrative | `part_of`, `turning_point_for`, `contrasts_with` | Story structure |
| Entity | `about`, `mentions`, `same_as` | People, places, organisations; alias merge |
| Association | `recalled_with`, `reminds_of` | **Flashbulb.** No lexical, semantic, or entity overlap required |
| Revision | `supersedes`, `contradicts` | Page-level replacement or unresolved clash |

`recalled_with` / `reminds_of` are how personalised relevance is stored without a learned retriever: the association *is* the model of "this cue brings that page".

**Schema.org.** Where Schema.org has the relation, the kind is its name in snake case and means the same thing:

| Kind | Schema.org | Meaning |
|------|------------|---------|
| `about` | `about` | The linked page is what this page is mainly about |
| `mentions` | `mentions` | This page refers to the linked page without being about it |
| `same_as` | `sameAs` | Both pages describe the same thing (alias merge) |
| `part_of` | `isPartOf` (pages), `superEvent` (events) | This page is a part or chapter of the linked one |

The other kinds have no Schema.org counterpart. `before` / `after` / `during` are Allen's interval relations (OWL-Time `before`, `after`, `intervalDuring`). Renamed kinds: `involves` → `mentions` and `chapter_of` → `part_of` (25 Nov 2026); pages written before then may still carry the old names until ingest rewrites them.

### Importance vs relevance

- **Relevance** is computed at query time from culturally shared similarity (FTS rank, cosine). It is not stored.
- **Importance** is donor-weighted salience, stored on the page and/or the link: `low | medium | high`, plus `importance_context` (why it matters) and `stated_by: donor | inferred`. How importance is assigned and whether it decays is OD-013.

A link also carries:

- `sources` — provenance of the *association*, not only of the two pages.
- `cues` — the donor's personal triggers ("kitchen radio", "smell of tar"). Cue text is what a future `memorome_cues` FTS index matches against the ambience.

```yaml
links:
  - to: compiled/events/meeting-aino.md
    kind: recalled_with
    importance: high
    importance_context: "Cottage kitchen radio playing a waltz brings back the Tampere dance"
    stated_by: donor
    cues: [kitchen radio, waltz, smell of the lake]
    sources: [raw/transcripts/session-12.md]
```

Bidirectional links are two records (one on each page). The memorizer should add the reverse when the donor's wording supports it; lint flags one-way `recalled_with` as a candidate, not an error.

---

## 4. Revisions

The **current** belief or fact lives in the page body. Change history is a compact `revisions:` list — one entry per change, a pointer plus one line, not a diff. Raw transcripts remain the fine-grained record. This is the compression the paper describes: the *shape* of the change, the way a person would tell it.

```yaml
revisions:
  - date: 2026-03-15
    session: raw/transcripts/session-31.md
    from: "Described the fireman years as just waiting to drive"
    to: "Now says those years taught him everything about the job"
    why: "Talking about a grandson starting work"
```

**Bi-temporal** fields on the page (and optionally on a revision):

| Field | Meaning |
|-------|---------|
| `asserted` | When the donor *said* the current body (session date) |
| `valid_from` / `valid_to` | When it *held in their life* (may predate capture) |

When a whole page is replaced: old page `status: superseded`, link `kind: supersedes` from the new page (and `superseded_by` on the old). Default recall skips `superseded`; historical questions include them and must attribute the date (KDL-02). Retention of superseded pages vs folding into `life-overview.md` is OD-014.

Ingest rule: **never silently overwrite** a stated belief. If the donor updates it, append a `revisions:` entry and rewrite the body to the new claim.

**A correction is not a contradiction (since 1.6).** When the donor says they are putting something right ("I said two looms, it was three"), they have settled it, and the memorizer revises the page. When a session only says something different from a page, the memorizer cannot know which is true. It leaves the page as it is and files a `contradiction` void (§5), which the interviewer puts to the donor. It never files the new version as a second page beside the old one. Contradictions no longer go to `open-questions.md`, which keeps stale claims only.

### Enforcement (since 1.5)

The memorizer's `memorome_write` refuses a rewrite that would overwrite silently, and the error tells it what to send instead (`memorome.checkRevisions`, `backend/internal/memorome/guard_revisions.go`). It is a word comparison, with no model call.

**Which pages.** An existing page in the donor subject. Not `compiled/synthesis/` (rewritten each pass by design), `compiled/voids/` and `compiled/implications/` (not stated beliefs), `open-questions.md` (a work list), or Kodama's compiled memory of listeners (not the donor's word). `memorome_append` only adds, so it is never checked.

**What counts as a changed claim.** Both bodies are cut into sentences: at `.` `!` `?`, and at blank lines, headings, list items, quotes and table rows. Each sentence becomes its words: lower case, letters and digits only, markdown marks dropped, a link kept as its text. A sentence of the old body **survives** when its words appear in the same order inside one sentence of the new body, or across two neighbouring ones, and that span holds no more negations (`not`, `no`, `never`, `n't`, `without`, …) than the old sentence did. Other words may come between. A claim changed when some old sentence does not survive. Headings are titles, not claims, and are not checked.

| Rewrite | Changed claim? |
|---------|----------------|
| Re-wrapping lines, bold, bullets, a link around a name, moving paragraphs | No |
| A new sentence, or new words inside one ("from 1967" → "from 1967 until he retired in 2001") | No |
| One sentence split in two | No |
| A heading renamed | No |
| A sentence deleted | Yes |
| A word changed or dropped: a year, a name, a "not" removed | Yes |
| A negation added ("Born in Tampere" → "Not born in Tampere") | Yes |
| A sentence reworded with the same meaning | Yes: keep the old wording, or record a revision |

**What the write must then carry.** At least one `revisions:` entry the page did not have (matched on date, from and to; dates compare as days), with `date`, `session`, `from` and `to` filled; `why` stays optional. Entries already on the page are history: a rewrite of a guarded page may not leave fewer of them, whether or not a claim changed (how to compact them later is OD-014).

The rule errs on the side of a revision: rewording a sentence for style is refused until the memorizer keeps the old words or records the change. The memorizer is told so in `SCHEMA.md` (factory `schema_default.md`, `revisions:`) and in the write tool's description, so a presence pinned to an older schema version still learns it from the tool and from the refusal. Detail the donor only added belongs around the old sentences or in `memorome_append`, with no revision.

---

## 5. Voids

A **void** is a named area the memorome is expected to cover but does not (or covers thinly). Stored as pages under `compiled/voids/` so they are one store: searchable, memorizer-writable, and citable ("Elias never spoke about siblings").

The onboarding graph is a **template** that seeds voids at presence scaffold time (`onboarding/voids.yaml`). The real memorome grows as voids are created, filled, declined, or marked unknown. Engine wiring (scaffold → files, `voids` contribution in the `control` slot, `on_request` growth nodes) is W-009 / Phase 6; the YAML exists now.

### Origins

| Origin | When |
|--------|------|
| `template` | Seeded from `onboarding/voids.yaml` |
| `orphan` | Entity mentioned in a transcript or page, no page (today's lint finding) |
| `deferral` | Donor: "I'll tell you another time" |
| `listener_miss` | A listener asked; Kodama abstained. Filed by the engine in that listener's own `voids/` only (OD-015, KDL-08/09) |
| `contradiction` | Two things the donor said cannot both be true; only the donor can settle it. Filed by the memorizer at ingest or by the contradiction pass, in `compiled/voids/` only (since 1.6) |
| `donor_unknown` | Donor said they never knew / never cared — **negative knowledge**. Kept so world knowledge cannot fill the hole (KDL-03; KDL-23) |

### Lifecycle

`open → scheduled → filled | declined | unknown_to_donor`

- `filled_by: [compiled/… paths]`
- `priority: low | medium | high`
- `cues` if the donor named a trigger for "ask me later"
- `covers:` tags aligning with template / L2 modules

`open-questions.md` keeps stale claims. **Coverage gaps and contradictions live in voids**, not in that file.

Ingest: create/close voids on deferrals, "I don't know", and orphan mentions.

### Listener misses (since 1.5; OD-015 closed)

When a listener-mode reply calls `abstain`, the engine files the question as a void in **that listener's own folder**: `compiled/kodama/listeners/<listener>/voids/asked-<words>.md` (`harness.noteListenerMiss` → `memorome.RecordListenerMiss`). The memorizer does not write these.

- **What the page holds.** `origin: listener_miss`, `lifecycle: open`, `priority: low`, `tags: [void, listener_miss]`, `sources:` the session transcripts, and `asked:` one entry per miss with `date`, `session`, `question` (the last sentence of the listener's turn that ends in `?`, or the whole turn) and `reason` (the abstain tool's, when given). The body says who asked and that Kodama had nothing to answer from. The page is stored, written to disk under the presence's folder, logged in the listener's own `log.md`, and derives its `memorome_voids` row like any other void; the embedding comes from the backfill scanner.
- **One page per question.** The file name is the question's first eight words after dropping fillers ("so", "um", "tell me about", "did", "the", …), so "So, where did Aina go to school?" and "Where did Aina go to school" land on one page. A repeat adds an `asked:` entry (none when the same session asks the same words again, as a retry does) and sets `lifecycle: open` again: Kodama abstaining means whatever was meant to cover it did not.
- **When.** Only from the reply the session keeps, after the turn is stored: a speculative reply that is dropped files nothing, since the abstain tool itself writes nothing. Only for a session whose listener memory is kept: a named listener (an anonymous or eval listener's folder is never read again), a presence without `listener_memory=session` (`SessionOnlyMemory`), a spoken session (text sessions are not compiled either), and not `memorizer_jobs=off` (an evaluation run leaves the memorome as it was).
- **Privacy (OD-015, KDL-08/09).** A listener's question never enters the donor subject. Donor search and read never see `compiled/kodama/`; another listener's session filters to its own folder (§1a), so neither a donor session nor another listener can search, read, list or be briefed from the void. The memorizer's write tools refuse `origin: listener_miss` anywhere but a listener's own `voids/` folder, so a donation pass cannot file one under `compiled/voids/` either. The listener's own later sessions may find it with `subject=kodama`.
- **Not done.** Nothing turns a listener miss into an interview question for the donor. Doing that would show the donor what a listener asked, which OD-015 leaves to a future decision with donor consent.

### Contradictions (since 1.6)

A contradiction is the donor's own queue of things to put right. It is a void, so it is stored, searched, logged and derived like any other (`memorome_voids`), and it has the same lifecycle.

- **The page.** `compiled/voids/conflict-<topic>.md` with `origin: contradiction`, `lifecycle: open`, `priority` (`medium`, or `high` for someone's life events), a one-line `question:` (what to find out) and `claims:`, one entry per thing the donor said: `page:` (the donor page that holds it), `said:` (their words, short), `session:` (the transcript). `memorome.Contradiction`, `backend/internal/memorome/contradiction.go`.
- **What the write tool checks** (no model call). Only under `compiled/voids/`, never in Kodama's memory of listeners. At least two claims, each with a `page:` under `compiled/` but not `compiled/kodama/`, and words in `said:`. No two claims that say the same thing. Each new claim's page and each `filled_by` entry must exist (`CheckClaimPages`, called with the link check). `lifecycle: filled` needs a non-empty `filled_by`. `claims:` is a kept field, so closing a void cannot drop it.
- **Who files them.** At ingest, the memorizer, when a session disagrees with a page and the donor did not say they were correcting it (§4). The **contradiction pass** catches the ones ingest missed. A small memorizer model tends to file a correction as a new page and leave the old claim standing, so the clash sits across two pages and no single session sees it (measured 2026-12-01 with gemma4:e4b on Aina). On an interval (`pipeline.contradiction_interval_ms`, default 6 h, negative turns it off), the pipeline worker gives the memorizer the donor pages changed since the presence's last pass (at most 25; synthesis, voids, implications and Kodama's memory excluded). The memorizer compares each with related pages and may write only `compiled/voids/conflict-*.md`: the pass never changes a donor page. The last pass is a `contradiction_pass` entry in `memorome_log`. A presence with `memorizer.jobs=off` is skipped. `memorome-compile --contradictions` runs the same pass on a laptop, so the local and hosted runtimes behave alike. `backend/internal/app/pipeline/contradiction_pass.go`.
- **How the donor is asked.** In a donor session the harness adds the top open (or `scheduled`) contradiction to the `control` slot of working memory, as an OPEN CONTRADICTION block below the onboarding state (`contradictionContribution`, `backend/internal/harness/contradiction_contribution.go`). It holds the question and what was said, with no page paths. It is left out while a form step or the donor's own material is on screen, and it is never offered in a listener session. How to raise it is in the interviewer's role file (`interviewer.md`), so it can be edited through the platform. Raise it once per session at a natural pause after the current step, as a wish to get it right rather than catching them out, and leave room for both claims to have been true at different times. The interviewer writes nothing.
- **How it is settled.** The memorizer compiles the session with the answer. It revises the page that was wrong (or dates both claims), then closes the void: `filled` with `filled_by`, `declined` if the donor would not say, `unknown_to_donor` if they do not remember. A closed contradiction stays as the record and is no longer raised.
- **Not done.** Which contradiction comes first is only priority, then path. On a laptop model the pass is too weak to rely on: gemma4:e4b read all 25 pages in one call and filed nothing for two planted clashes (2026-12-01); batching a few pages with their nearest neighbours per call is the next step, and no hosted memorizer has run it yet. Nothing ages a void the donor has been asked about and did not answer, and nothing marks one `scheduled`.

The interviewer (when wiring lands) receives open voids through the `control` slot as proactive elicitation — the same slot that already injects the onboarding frontier.

---

## 6. Derived tables

Rebuildable from frontmatter, same contract as `memorome_pages` / FTS / embeddings: every page write (indexer import, memorizer write, bulk import) rebuilds them from the page's metadata, keyed by the page row id, and the page's delete takes them with it. `derived_v` on the row is the version of the derivation; opening a store re-derives older rows.

| Table | Source | Role |
|-------|--------|-------|
| facet columns on `memorome_pages` | `status`, `valid_from`, `valid_to`, `importance` | Search filters; expansion weight |
| `memorome_links` | `links:` | Graph: from_path, to_path, kind, importance, importance_context, stated_by, sources, cues |
| `memorome_cues` + `memorome_cues_fts` | `links[].cues` | FTS5 over cue text → the link's target page |
| `memorome_revisions` | `revisions:` | Compact history for "what did you used to think" |
| `memorome_voids` | pages in a `voids/` folder | origin, lifecycle, priority, covers, filled_by, cues |

Choices made where this contract was silent:

- **Dates.** `valid_from` is stored as the first day it can mean and `valid_to` as the last (`2009` → 2009-01-01 … 2009-12-31; `2009-03`; a full date; a decade `1990s`). A placeholder or an unreadable value is unknown, and an unknown end is open.
- **Link targets** may be relative (`../entities/x.md`); they are resolved against the page's folder. An entry without `to` is skipped.
- **Link importance** `low | medium | high` is 1 | 2 | 3; unset is 0.
- **A void** is any page in a `voids/` folder (the donor's `compiled/voids/` or a listener's). Its state is the `lifecycle` field, `open` when absent; `priority` uses the importance scale.
- **Subject isolation holds in the graph.** A neighbour is returned only when its page passes the walk's filter, and a cue seeds a search only when both the page that carries the link and its target are in the search's subject: a listener's link or cue never reaches a donor search.

`memorome_neighbors(path, kind?, historical?)` returns the pages one link away in both directions (`out`: this page links to it; `in`: it links to this page), strongest link first, superseded pages only when `historical`. The handler is `tools.MemoromeNeighbors`; it joins the friend's tool list with the recall-placement merge.

---

## 7. Hybrid recall pipeline

```
ambience or query
    → seed legs: lexical | semantic | cue-match | metadata filter
    → 1-hop graph expansion (importance-weighted; skip status: superseded unless historical)
    → RRF fuse
    → typed pack (episodic / semantic / implied / associative / voids) into WM slots
```

Built in `backend/internal/deeprecall` as three levels behind one function, `Recall(presence, tail of the conversation, level)`, which loads 4 pages by default:

| Level | What it does |
|-------|--------------|
| 0 | The reply path's fused search (`recall.Fused`: FTS5 BM25 + cosine, RRF k=60) on the newest three utterances; superseded pages left out as in `memorome_search`, no time filter. |
| 1 | The same text, with the facet filters below, the cue-match leg fused in as a third RRF leg, and a one-link expansion of the best 8 of 20 seeds. |
| 2 | Level 1's best 12, then a reader (`deeprecall.Reader`, a model call; only a stub exists) keeps what the reply needs, at most 4. |

Choices made where this contract was silent:

- **About a time.** A question is about a time when its newest utterance names one: a year from 1800 to 2099, a month and year, or a decade ("the 1990s", "the '90s", "the nineties"); several make one span. When the newest utterance only points back ("that year", "back then", "at the time", "then"), the time is taken from the newest earlier utterance that names one. Ages ("in her twenties") are not read: they need a birth year.
- **Historical.** Phrases such as "used to", "at first", "originally", "no longer", "anymore", "changed her mind", "once thought" make a question historical.
- **Filters.** A question about a time keeps pages whose validity overlaps it, and pages that state no validity. A historical question keeps every superseded page; a question about a time keeps a superseded page only when it states a validity that overlaps; any other question leaves superseded pages out.
- **Cue match.** A cue fires when every word of three letters or more in it is in the query (a word with up to three more letters counts, "waltzes" for "waltz"), so "a waltz" does not fire on "a radio". The target of the n-th firing cue gains 1/(n + 60), as a search leg's hit does.
- **Expansion.** From the best 8 seeds after fusion, every link in either direction gives its neighbour 0.5 × the seed's score × the link's weight: high 1, medium 2/3, low 1/3, and the neighbour page's own importance when the link states none (low when neither does). A page reached several ways adds them up. Expansion is added to the fused score, not fused as another rank, so a neighbour ranks below the seed that brought it unless several seeds agree. A neighbour's excerpt is the head of its body.
- **Equal scores** break by path, and equal cosine scores keep row order, so one query has one answer.
- **Every level skips the same pages** as the reply path's level 0 (synthesis pages, which the session brief carries, the catalog and the log), and on the reply path falls back to keywords when embedding fails. `recall-bench` fails instead, so a measured level never silently loses its cosine leg.

`cmd/recall-bench` (`uv run inv memorome.recall-bench`) measures the levels on labelled queries: for each level, the share of queries with a needed page among the 4 loaded and the median and 90th percentile time.

Backthoughts (`recall.semantic`, `recall.episodic`, `topics`) feed this pipeline with the current conversation's **ambience** instead of a user query. That is how dark matter is reached. The fast path still never waits ([`12-cognition.md`](12-cognition.md) §4).

---

## 8. Status

| Element | Status | Tracked as |
|---------|--------|------------|
| Catalogue, FTS5, cosine RRF | Shipped | Phase 2 (existing) |
| `memorome_search` subject filter (`donor` / `kodama`) | **Shipped** | 1.1 |
| Interaction ingest → the listener's own folder only; donation cannot write `compiled/kodama/` | **Shipped** (2 Nov) | OD-016 |
| Per-listener compiled memory and briefing | **Shipped** (2 Nov) | OD-016 reopened and closed |
| Listener media upload | Not in scope | — |
| `links:` / `revisions:` / importance / bi-temporal / `superseded` in SCHEMA.md | **Prompted** | W-009 |
| `compiled/voids/` conventions + fixture pages | **Prompted** | W-009 |
| `onboarding/voids.yaml` template | **Schema-only** | engine does not load it |
| Frontmatter derivation on every write (facets, derived tables) | **Shipped** (26 Nov) | W-009 / Phase 2 |
| `memorome_links`, `memorome_cues`, `memorome_revisions`, `memorome_voids` | **Shipped** (26 Nov) | W-009 / Phase 2 |
| Superseded + validity filters in `memorome_search` | **Shipped** (26 Nov) | W-009 / Phase 2 |
| Cue seed + one-link expansion (recall level 1) | **Shipped** (26 Nov) | W-009 / Phase 2 |
| `memorome_neighbors` | **Built** (26 Nov); not yet in the friend's tool list | W-009 / Phase 2 |
| Recall levels 0–2, `recall-bench` | **Built** (26 Nov); level 2 has a stub reader only | W-009 |
| Embedding provenance, re-embed, snapshots | **Shipped** (26 Nov) | W-009 |
| Tag / folder / importance filters in search | Roadmap | W-009 |
| Typed pack policy into WM slots | Roadmap | W-003 + W-009 |
| No silent overwrite in ingest (`revisions:` required when a claim changes) | **Shipped** (29 Nov): write-tool guard, §4 | W-009 |
| Contradiction queue: `contradiction` voids, write-tool checks, the scheduled contradiction pass, the interviewer's OPEN CONTRADICTION block | **Built** (1 Dec), §5; replaces the lint pass's candidates in `open-questions.md` | W-009 |
| Void scaffold, `voids` contribution, `on_request` growth | Roadmap | W-009 / Phase 6 |
| `listener_miss` from `abstain` | **Shipped** (29 Nov): the listener's own `voids/`, §5 | W-009; OD-015 closed |
| Listener misses as donor elicitation | Not planned: needs a decision with donor consent | OD-015 |
| Graph-aware `recall.*` / `topics` | Roadmap | W-003 + Phase 7 |
| `kodama-recall` eval pack (Circumstances) | Roadmap | not written yet |

Open decisions: OD-012 (kind taxonomy), OD-013 (importance assignment/decay), OD-014 (revision compaction). OD-015 (`listener_miss` privacy) and OD-016 (per-listener Kodama compiled) are **closed**.

---

## 9. What is not this document

- Fast path, blackboard, memorizer pass *runtime*: [`12-cognition.md`](12-cognition.md).
- L0 / KDL prose: `docs/reference/l0-guardrail-spec.md`.
- Chunking granularity (still whole-page): archived Drive Product Roadmap v1.9 §8.
- Embedding-model mixing: OD-004.
