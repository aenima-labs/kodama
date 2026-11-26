# Kodama — Memorome data contract

> **Status:** Active contract (design + schema; subject isolation in search/ingest is built)
> **Owner:** Anton Chernov
> **Last updated:** 2026-11-25
> **Version:** 1.3

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.3     | 2026-11-25 | Anton  | Link kinds follow Schema.org where it has one: `involves` is now `mentions`, `chapter_of` is now `part_of`, and `about` / `mentions` / `same_as` / `part_of` mean Schema.org's `about` / `mentions` / `sameAs` / `isPartOf`. Type tags use Schema.org's type names (`organization`, not `organisation`). |
| 1.2     | 2026-11-02 | Anton  | Kodama compiled is one folder per named listener, `compiled/kodama/listeners/<listener>/`: search, reads, the briefing and interaction ingest stay inside it (OD-016 reopened and closed). |
| 1.1     | 2026-09-10 | Anton  | Two compiled subjects: donor (`compiled/` excluding `kodama/`) and Kodama (`compiled/kodama/`) from listener conversations. Same SCHEMA/indexer/tools; search and ingest isolated. No per-listener profile; no listener uploads. |
| 1.0     | 2026-09-09 | Anton  | Associations (typed links, importance vs relevance, cues), compact revisions, coverage voids. W-009. |

This is the **data** contract for one presence's memorome: how compiled pages store personalised associations, compact belief-change history, and coverage voids — for both the **donor** subject and Kodama's compiled memory of listener conversations. Runtime (fast path, backthoughts, working memory) stays in [`12-cognition.md`](12-cognition.md). Vocabulary: [`13-glossary.md`](13-glossary.md). Workstream: W-009 in [`11-worklog.md`](11-worklog.md).

Implementation status is called out per section. Frontmatter conventions in this document are **prompted** in `SCHEMA.md` as of this version; the indexer does not parse them yet.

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
| Metadata filtering | tags, `status`, folder, dates, `importance` | **Roadmap** (today: `presence_id` + compiled-subject prefix) |
| Knowledge graph | Typed `links:` on pages → `memorome_links` | **Schema-only** (this pass); tables/tools W-009 |
| Cue index | FTS over link `cues` → page | **Schema-only**; table W-009 |
| Graph expansion | 1-hop from seed hits, weighted by link `importance` | **Roadmap** (Phase 2) |
| Ambient recall | Same pipeline, ambience instead of a query | **Shipped, level 0** (W-003 recall placement: the fused search over the newest three utterances, `internal/recall`); graph-aware levels roadmap (W-009) |

`memorome_search` is hybrid FTS5 + cosine RRF over the page body. The row is the record: `content` is the body, `metadata` is the only copy of the page fields (title, tags, status, links, and the rest). The markdown file is an export of that row; its YAML front matter is not indexed and is not embedded. A keyword hit returns the matched span (`excerpt`, `excerpt_start`, `excerpt_end`, byte offsets into the body). A title-only or embedding-only hit returns the leading window of the body. The embedding is that body, not the raw file. Planned: extra seed legs (cue match, metadata filters), then 1-hop expansion, then RRF fuse, then the typed pack policy. A `memorome_neighbors` tool walks links without a query (catalogue-shaped, not search-shaped).

Superseded pages are **excluded from default recall** and included when the question is historical ("what did you used to think") — KDL-02's dated positions with attribution fall out of this.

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

Ingest rule: **never silently overwrite** a stated belief. If the donor updates it, append a `revisions:` entry and rewrite the body to the new claim. Contradictions the lint pass cannot resolve become revision *candidates* in `open-questions.md`, not automatic `contradicts` links.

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
| `listener_miss` | A listener asked; Kodama abstained. Privacy: OD-015 (KDL-08/09) |
| `donor_unknown` | Donor said they never knew / never cared — **negative knowledge**. Kept so world knowledge cannot fill the hole (KDL-03; KDL-23) |

### Lifecycle

`open → scheduled → filled | declined | unknown_to_donor`

- `filled_by: [compiled/… paths]`
- `priority: low | medium | high`
- `cues` if the donor named a trigger for "ask me later"
- `covers:` tags aligning with template / L2 modules

`open-questions.md` keeps contradictions and stale claims. **Coverage gaps live in voids**, not in that file.

Ingest: create/close voids on deferrals, "I don't know", and orphan mentions. Listener-mode `abstain` creating a `listener_miss` void is a SCHEMA rule now; **enforcement is roadmap** (the `abstain` tool does not write pages).

The interviewer (when wiring lands) receives open voids through the `control` slot as proactive elicitation — the same slot that already injects the onboarding frontier.

---

## 6. Derived tables (roadmap)

Rebuildable from frontmatter, same contract as `memorome_pages` / FTS / embeddings. Not created in this pass.

| Table | Source | Role |
|-------|--------|-------|
| `memorome_links` | `links:` | Graph: from_path, to, kind, importance, stated_by, sources |
| `memorome_cues` | `links[].cues` | FTS5 over cue text → link/page |
| `memorome_revisions` | `revisions:` | Compact history for "what did you used to think" |
| `memorome_voids` | `compiled/voids/*.md` | Origin, lifecycle, priority, filled_by — or a view over pages |

Indexer parse of YAML frontmatter is a prerequisite (extends W-004). `memorome_search` then: metadata filters; cue-match seed; 1-hop expansion weighted by importance; RRF. `memorome_neighbors(path, kind?)` for catalogue walk.

---

## 7. Hybrid recall pipeline (roadmap)

```
ambience or query
    → seed legs: lexical | semantic | cue-match | metadata filter
    → 1-hop graph expansion (importance-weighted; skip status: superseded unless historical)
    → RRF fuse
    → typed pack (episodic / semantic / implied / associative / voids) into WM slots
```

Backthoughts (`recall.semantic`, `recall.episodic`, `topics`) feed this pipeline with the current conversation's **ambience** instead of a user query. That is how dark matter is reached. The fast path still never waits ([`12-cognition.md`](12-cognition.md) §4).

---

## 8. Status

| Element | Status | Tracked as |
|---------|--------|------------|
| Catalogue, FTS5, cosine RRF | Shipped | Phase 2 (existing) |
| `memorome_search` subject filter (`donor` / `kodama`) | **Shipped** | this pass |
| Interaction ingest → the listener's own folder only; donation cannot write `compiled/kodama/` | **Shipped** (2 Nov) | OD-016 |
| Per-listener compiled memory and briefing | **Shipped** (2 Nov) | OD-016 reopened and closed |
| Listener media upload | Not in scope | — |
| `links:` / `revisions:` / importance / bi-temporal / `superseded` in SCHEMA.md | **Schema-only** | W-009 |
| `compiled/voids/` conventions + Elias fixture page | **Schema-only** | W-009 |
| `onboarding/voids.yaml` template | **Schema-only** | engine does not load it |
| Frontmatter parser in indexer | Roadmap | W-004 + W-009 |
| `memorome_links`, `memorome_cues`, `memorome_revisions`, `memorome_voids` | Roadmap | W-009 / Phase 2 |
| Metadata filters + graph expansion in `memorome_search` | Roadmap | W-009 / Phase 2 |
| `memorome_neighbors` | Roadmap | W-009 / Phase 2 |
| Revision handling in ingest/lint (no silent overwrite) | Prompted now; enforcement | W-004 + Phase 6 |
| Void scaffold, `voids` contribution, `on_request` growth | Roadmap | W-009 / Phase 6 |
| `listener_miss` from `abstain` | Rule written; files under the listener's `voids/` | Phase 6; OD-015 |
| Graph-aware `recall.*` / `topics` | Roadmap | W-003 + Phase 7 |
| `kodama-recall` eval pack (Circumstances) | Roadmap | not written yet |

Open decisions: OD-012 (kind taxonomy), OD-013 (importance assignment/decay), OD-014 (revision compaction), OD-015 (`listener_miss` privacy). OD-016 (per-listener Kodama compiled) is **closed**: one shared corpus.
| `links:` / `revisions:` / importance / bi-temporal / `superseded` in SCHEMA.md | **Schema-only** | this pass |
| `compiled/voids/` conventions + Elias fixture page | **Schema-only** | this pass |
| `onboarding/voids.yaml` template | **Schema-only** | this pass; engine does not load it |
| Frontmatter parser in indexer | Roadmap | W-004 + W-009 |
| `memorome_links`, `memorome_cues`, `memorome_revisions`, `memorome_voids` | Roadmap | W-009 / Phase 2 |
| Metadata filters + graph expansion in `memorome_search` | Roadmap | W-009 / Phase 2 |
| `memorome_neighbors` | Roadmap | W-009 / Phase 2 |
| Revision handling in ingest/lint (no silent overwrite) | Prompted now; enforcement | W-004 + Phase 6 |
| Void scaffold, `voids` contribution, `on_request` growth | Roadmap | W-009 / Phase 6 |
| `listener_miss` from `abstain` | Rule written; not enforced | Phase 6; OD-015 |
| Graph-aware `recall.*` / `topics` | Roadmap | W-003 + Phase 7 |
| `kodama-recall` eval pack (Circumstances) | Roadmap | not written yet |

Open decisions: OD-012 (kind taxonomy), OD-013 (importance assignment/decay), OD-014 (revision compaction), OD-015 (`listener_miss` privacy).

---

## 9. What is not this document

- Fast path, blackboard, memorizer pass *runtime*: [`12-cognition.md`](12-cognition.md).
- L0 / KDL prose: `docs/reference/l0-guardrail-spec.md`.
- Chunking granularity (still whole-page): archived Drive Product Roadmap v1.9 §8.
- Embedding-model mixing: OD-004.
