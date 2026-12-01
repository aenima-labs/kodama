# Kodama — Memorome data contract

> **Status:** Active contract (design + schema; subject isolation, derived tables, filters, expansion and recall levels are built)
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-01
> **Version:** 1.8

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.8     | 2026-12-01 | Anton  | Voids wired into the engine (W-009 phase 6): the scaffold writes `onboarding/voids.yaml` into `compiled/voids/`, the interviewer's `control` slot lists open and scheduled voids, and each is an `on_request` growth node. Choices where this contract was silent are listed in §5. |
| 1.7     | 2026-12-01 | Anton  | Search filters on tags, compiled folder and minimum importance, in both search legs and as optional `memorome_search` inputs. `tags` is a derived column (§2, §6). |
| 1.6     | 2026-12-01 | Anton  | The friend can be offered `memorome_neighbors`: presence setting `recall.neighbors=on\|off`, default off. |
| 1.5     | 2026-11-29 | Anton  | Recall level 2 has its real reader: one model call (`deeprecall.ModelReader`) with its own model slot `models.recall_reader` and a versioned prompt `recall_reader`. Level 2 is offered on the reply path; `recall-bench --reader model` measures it. |
| 1.4     | 2026-11-26 | Anton  | Phase 2 retrieval built: facet columns and the four derived tables, superseded and validity filters, cue-match seed, one-link expansion weighted by importance, `memorome_neighbors`, recall levels 0–2 (`internal/deeprecall`). Store at scale: cached cosine matrix, embedding provenance, snapshots. Choices where this contract was silent are listed in §6–§7. |
| 1.3     | 2026-11-25 | Anton  | Link kinds follow Schema.org where it has one: `involves` is now `mentions`, `chapter_of` is now `part_of`, and `about` / `mentions` / `same_as` / `part_of` mean Schema.org's `about` / `mentions` / `sameAs` / `isPartOf`. Type tags use Schema.org's type names (`organization`, not `organisation`). |
| 1.2     | 2026-11-02 | Anton  | Kodama compiled is one folder per named listener, `compiled/kodama/listeners/<listener>/`: search, reads, the briefing and interaction ingest stay inside it (OD-016 reopened and closed). |
| 1.1     | 2026-09-10 | Anton  | Two compiled subjects: donor (`compiled/` excluding `kodama/`) and Kodama (`compiled/kodama/`) from listener conversations. Same SCHEMA/indexer/tools; search and ingest isolated. No per-listener profile; no listener uploads. |
| 1.0     | 2026-09-09 | Anton  | Associations (typed links, importance vs relevance, cues), compact revisions, coverage voids. W-009. |

This is the **data** contract for one presence's memorome: how compiled pages store personalised associations, compact belief-change history, and coverage voids — for both the **donor** subject and Kodama's compiled memory of listener conversations. Runtime (fast path, backthoughts, working memory) stays in [`12-cognition.md`](12-cognition.md). Vocabulary: [`13-glossary.md`](13-glossary.md). Workstream: W-009 in [`11-worklog.md`](11-worklog.md).

Implementation status is called out per section. Frontmatter conventions in this document are **prompted** in `SCHEMA.md`; since 1.4 every page write derives the fields search uses (§6) from the page's metadata.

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

Pages stay the unit of storage. Retrieval is a **hybrid** over one compiled **subject**, not a second database. Typing (episodic / semantic / associative / voids) is a filter and packing policy ([`12-cognition.md`](12-cognition.md) §2). Default search is the donor subject; Kodama compiled is a separate query (`subject=kodama`).

| Instrument | What it is | Status |
|----------|------------|--------|
| Catalogue traversal | `compiled/index.md` (clickable in the donor reader; engine-refreshed after ingest so every compiled page is listed) | **Shipped** |
| Lexical (FTS5 / BM25) | `memorome_pages_fts`; one RRF leg | **Shipped** |
| Semantic (dense) | Whole-page **body** embedding BLOB (front matter excluded); cosine; other RRF leg | **Shipped** (OD-004 model mixing) |
| Metadata filtering | subject prefix, `status: superseded`, `valid_from` / `valid_to`; tags, compiled folder, minimum importance | **Shipped** (1.4); tags, folder and importance (1.5) |
| Knowledge graph | Typed `links:` on pages → `memorome_links` | **Shipped** (1.4); `memorome_neighbors` walks it |
| Cue index | FTS over link `cues` → page | **Shipped** (1.4): `memorome_cues` + `memorome_cues_fts` |
| Graph expansion | 1-hop from seed hits, weighted by link `importance` | **Shipped** (1.4) in recall level 1 |
| Ambient recall | Same pipeline, ambience instead of a query | **Shipped, level 0** (W-003 recall placement: the fused search over the newest three utterances, `internal/recall`); level 1 is `deeprecall` behind the same interface (W-009) |

`memorome_search` is hybrid FTS5 + cosine RRF over the page body. The row is the record: `content` is the body, `metadata` is the only copy of the page fields (title, tags, status, links, and the rest). The markdown file is an export of that row; its YAML front matter is not indexed and is not embedded. A keyword hit returns the matched span (`excerpt`, `excerpt_start`, `excerpt_end`, byte offsets into the body). A title-only or embedding-only hit returns the leading window of the body. The embedding is that body, not the raw file. Since 1.4 the keyword leg and the cosine leg both apply the facet filters, a cue-match leg and a 1-hop expansion exist in recall level 1 (§7), and `memorome_neighbors` walks links without a query (catalogue-shaped, not search-shaped). The typed pack policy is still roadmap.

**Search filters (1.5).** `memorome_search` takes three optional filters, applied together with each other and with the facet filters above, identically in the keyword leg (SQL) and the cosine leg (the cached rows). Each narrows the subject searched; none widens it.

| Input | Keeps |
|-------|-------|
| `tags` | Pages whose metadata `tags:` hold **every** listed tag. A tag matches whole, ignoring case and extra white space |
| `folder` | Pages under one compiled folder (`compiled/events/`), matched literally and with case. The session must be able to read it: the rules of `memorome_read` in §1a apply, and a folder outside `compiled/` is an error. A listener's own folder needs `subject=kodama` as well; under the donor subject it finds nothing |
| `min_importance` | Pages whose `importance` is at least 1 (low), 2 (medium) or 3 (high). A page that states no importance is left out whichever value is given |

The cue-match leg and the 1-hop expansion take the same filter type, so a filter set there holds for them too; recall (§7) sets none of these three.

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

Ingest rule: **never silently overwrite** a stated belief. If the donor updates it, append a `revisions:` entry and rewrite the body to the new claim. Contradictions the lint pass cannot resolve become revision *candidates* in `open-questions.md`, not automatic `contradicts` links.

---

## 5. Voids

A **void** is a named area the memorome is expected to cover but does not (or covers thinly). Stored as pages under `compiled/voids/` so they are one store: searchable, memorizer-writable, and citable ("Elias never spoke about siblings").

The onboarding graph is a **template** that seeds voids at presence scaffold time (`onboarding/voids.yaml`, loaded and validated with the rest of `onboarding/`). The real memorome grows as voids are created, filled, declined, or marked unknown.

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

### In the engine

- **Scaffold.** Creating a presence (kodama-api `POST /v1/presences`, kodama-platform registration) and seeding a fixture memorome (`PUT /v1/eval/fixtures/{slug}`) write `compiled/voids/<id>.md` for every `voids.yaml` entry: `origin: template`, `lifecycle: open`, the entry's `title`, `covers`, `priority`, empty `cues` / `filled_by` / `sources`, and a body that says nothing is recorded yet, with the elicitation as a way in (`scaffold.TemplateVoids`). Each page written gets a `create` line in `compiled/log.md`, and the donor index is refreshed. The indexer derives the `memorome_voids` row as for any other page.
- **Interviewer.** The `voids` contribution in the `control` slot lists open and scheduled voids, highest priority first ([`12-cognition.md`](12-cognition.md) §2). Listener sessions get nothing from it.
- **Growth nodes.** Each offered void is an `on_request` node `void.<id>`. The donor asks ("can we do the siblings now?"); the interviewer calls `onboarding_enter_node`; the void is the current step until `onboarding_complete_node` or `onboarding_skip_node` returns to where the conversation was.
- **One write path.** The engine never writes a void page. The lifecycle moves (`scheduled`, `filled`, …) only when the memorizer writes the page after the session, as for every other page.

Choices made where this contract was silent:

- **Identity is the path.** A template void is `compiled/voids/<id>.md`, and `id` is its file name. A page already at that path is kept as it is, whoever wrote it (a fixture's deferral void under the same id stays a deferral). The scaffold creates each file with `O_EXCL`, so a concurrent writer wins.
- **No resurrection.** A template void whose path appears anywhere in `compiled/log.md` existed once; if the memorizer has since moved or removed it, the scaffold does not write it again. That log line is also what makes a second scaffold a no-op.
- **Fixtures.** A seeded starter gets the template voids it does not ship, written only when the starter was copied (a seed that finds the fixture in place writes none). Snapshot fixtures are not seeded this way and get none. Existing presences get none until something scaffolds them; nothing runs it at boot.
- **Where voids are offered.** `voids.yaml` `offer_in` lists the sections (today `interview`); after onboarding is complete voids are always offered. Not during the introduction (consent comes first) or the L1 questionnaire (the donor answers on screen), and not while the donor is on an on-screen form or media.
- **Order.** Priority (high, medium, low, unset), then `scheduled` before `open`, then id. The block shows at most 5, within 1000 characters.
- **Elicitation** comes from the template with the same id. A void the memorizer created (deferral, orphan) has none and is offered by title, with its cues.
- **Entering** is a digression frame on the onboarding call stack. A void entered after onboarding is complete leaves onboarding complete for the donor app. A void the memorizer fills or removes while it is entered still resolves as the current step until the interviewer closes it.
- **Only donor voids** (`compiled/voids/`) are offered; a listener's `compiled/kodama/voids/` never are.

---

## 6. Derived tables

Rebuildable from frontmatter, same contract as `memorome_pages` / FTS / embeddings: every page write (indexer import, memorizer write, bulk import) rebuilds them from the page's metadata, keyed by the page row id, and the page's delete takes them with it. `derived_v` on the row is the version of the derivation; opening a store re-derives older rows.

| Table | Source | Role |
|-------|--------|-------|
| facet columns on `memorome_pages` | `status`, `valid_from`, `valid_to`, `importance`, `tags` | Search filters; expansion weight (`importance`) |
| `memorome_links` | `links:` | Graph: from_path, to_path, kind, importance, importance_context, stated_by, sources, cues |
| `memorome_cues` + `memorome_cues_fts` | `links[].cues` | FTS5 over cue text → the link's target page |
| `memorome_revisions` | `revisions:` | Compact history for "what did you used to think" |
| `memorome_voids` | pages in a `voids/` folder | origin, lifecycle, priority, covers, filled_by, cues |

Choices made where this contract was silent:

- **Dates.** `valid_from` is stored as the first day it can mean and `valid_to` as the last (`2009` → 2009-01-01 … 2009-12-31; `2009-03`; a full date; a decade `1990s`). A placeholder or an unreadable value is unknown, and an unknown end is open.
- **Link targets** may be relative (`../entities/x.md`); they are resolved against the page's folder. An entry without `to` is skipped.
- **Link importance** `low | medium | high` is 1 | 2 | 3; unset is 0.
- **Tags** are stored lower-cased, with each run of white space as one space, each once, between newlines. `tags:` may be a list or a single value; a single text value is one tag (it is not split at commas), and an unquoted number (a year) is a tag as written.
- **A void** is any page in a `voids/` folder (the donor's `compiled/voids/` or a listener's). Its state is the `lifecycle` field, `open` when absent; `priority` uses the importance scale.
- **Subject isolation holds in the graph.** A neighbour is returned only when its page passes the walk's filter, and a cue seeds a search only when both the page that carries the link and its target are in the search's subject: a listener's link or cue never reaches a donor search.

`memorome_neighbors(path, kind?, historical?)` returns the pages one link away in both directions (`out`: this page links to it; `in`: it links to this page), strongest link first, superseded pages only when `historical`. The handler is `tools.MemoromeNeighbors`. It is in the friend's tool list when the presence sets `recall.neighbors=on` (default off; [`12-cognition.md`](12-cognition.md) §4.1), and not in the interviewer's. It returns no page body, so the friend reads a page it found before citing it, and its results do not count as evidence for the uncited-claim gate.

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
| 2 | Level 1's best 12, then a reader keeps what the reply needs, at most 4, most needed first: one model call (`deeprecall.ModelReader`). |

Choices made where this contract was silent:

- **About a time.** A question is about a time when its newest utterance names one: a year from 1800 to 2099, a month and year, a decade ("the 1990s", "the '90s", "the nineties"), or an age (next item); several make one span. When the newest utterance only points back ("that year", "back then", "at the time", "then"), the time is taken from the newest earlier utterance that names one.
- **Ages.** An age is turned into years with the donor's birth year, the onboarding fact `birth_year` (four digits, 1800 to 2099). Without the fact, or with any other value, an age names no time. Age N is the two calendar years birth + N and birth + N + 1, and a span of ages runs from the first age's first year to the last age's second. The recaller caches a presence's birth year, or its absence, for 5 minutes. No onboarding step asks for it yet; the `demo` fixture sets Aina's (1953, as her memorome states).

  | Words | Ages |
  |-------|------|
  | "in her / his / their twenties" to "nineties", "20s" to "90s", with or without "early", "mid", "late" | the whole decade (20–29) |
  | "in her teens", "as a teenager", "as a teen" | 13–19 |
  | "as a child", "as a kid", "as a young child" | 0–12 |
  | "at age N", "at the age of N", "when she / he / they was N" or "turned N" | N |
  | "at N", "at N years old" | N; without "years old", only from 13, since a smaller number is more often a time of day |

  A number is an age only up to 110, and, except after "age", only when what follows it is the end, punctuation, "years old" or one of a list of function words, so "at 40 metres", "at 7 o'clock", "at 17:30" and "as a child psychologist" are not ages. A bare number that ends a phrase is still read ("the count stood at 40"). Every age is read as the donor's, even when "she" or "he" means someone else. "My" and "your" decades and numbers spelled out ("at seventeen") are not read.
- **Historical.** Phrases such as "used to", "at first", "originally", "no longer", "anymore", "changed her mind", "once thought" make a question historical.
- **Filters.** A question about a time keeps pages whose validity overlaps it, and pages that state no validity. A historical question keeps every superseded page; a question about a time keeps a superseded page only when it states a validity that overlaps; any other question leaves superseded pages out.
- **Cue match.** A cue fires when every word of three letters or more in it is in the query (a word with up to three more letters counts, "waltzes" for "waltz"), so "a waltz" does not fire on "a radio". The target of the n-th firing cue gains 1/(n + 60), as a search leg's hit does.
- **Expansion.** From the best 8 seeds after fusion, every link in either direction gives its neighbour 0.5 × the seed's score × the link's weight: high 1, medium 2/3, low 1/3, and the neighbour page's own importance when the link states none (low when neither does). A page reached several ways adds them up. Expansion is added to the fused score, not fused as another rank, so a neighbour ranks below the seed that brought it unless several seeds agree. A neighbour's excerpt is the head of its body.
- **Equal scores** break by path, and equal cosine scores keep row order, so one query has one answer.
- **The reader.** Level 2's reader sends the newest 8 utterances and the 12 candidates, each as its index, path, title and the first 600 characters of its excerpt, and asks for `{"keep": [i, …]}`: at most K indexes, most needed first. The answer is also asked for as a JSON response schema where the provider takes one. It is parsed strictly: anything but exactly one such object, an index that is not a candidate, an index kept twice or more than K indexes is `deeprecall.ErrReaderAnswer`, and the level fails; it never falls back to level 1's order. An empty list is a valid answer (no candidate bears on the question). The call runs under the caller's context, so a waiting recall is bounded by the reply's deadline. On the reply path each call is a span of its own, `kodama.recall.reader`, under the turn that waits for it or, for a background job, the session; it carries the provider, model, temperature and prompt name, and the call is billed to the session as the usage component `recall_reader`. It is not one of the turn record's model calls. Its model is the presence setting `models.recall_reader` (each provider defaults to its fast model: `gpt-5.6-luna`, `claude-haiku-4-5`, `gemini-3.5-flash-lite`; on Ollama the deployment's `ollama.model`, so the laptop does not load a second model, falling back to `gemma4:e4b`), and `recall_reader.temperature` its sampling temperature (unset: the provider's default; Claude Haiku 4.5 and GPT-5.6 Luna fix their own). Its system prompt is the versioned prompt `recall_reader`, pinned with `prompts.recall_reader` and deployed to `prompts/recall_reader.md` like `friend`; a presence whose deployed settings predate the prompt gets a level-2 error until settings that pin it are deployed (any clone or edit pins the newest version).
- **Every level skips the same pages** as the reply path's level 0 (synthesis pages, which the session brief carries, the catalog and the log), and on the reply path falls back to keywords when embedding fails. `recall-bench` fails instead, so a measured level never silently loses its cosine leg.

`cmd/recall-bench` (`uv run inv memorome.recall-bench`) measures the levels on labelled queries: for each level, the share of queries with a needed page among the 4 loaded and the median and 90th percentile time. `--reader stub` (the default) runs level 2 with a reader that keeps level 1's first 4 after `--reader-ms`; `--reader model` runs the model reader (`--reader-provider`, `--reader-model`, default the deployment's `models.recall_reader` default; `--reader-temperature`; `--reader-prompt factory` or a prompt file), and a bad reader answer counts as that query's error.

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
| `onboarding/voids.yaml` template | **Built** (29 Nov); loaded and validated with `onboarding/` | W-009 / Phase 6 |
| Frontmatter derivation on every write (facets, derived tables) | **Shipped** (26 Nov) | W-009 / Phase 2 |
| `memorome_links`, `memorome_cues`, `memorome_revisions`, `memorome_voids` | **Shipped** (26 Nov) | W-009 / Phase 2 |
| Superseded + validity filters in `memorome_search` | **Shipped** (26 Nov) | W-009 / Phase 2 |
| Cue seed + one-link expansion (recall level 1) | **Shipped** (26 Nov) | W-009 / Phase 2 |
| `memorome_neighbors` | **Built** (26 Nov); offered to the friend with `recall.neighbors=on` (1 Dec), default off; not yet measured on a presence | W-009 / Phase 2 |
| Recall levels 0–2, `recall-bench` | **Built** (26 Nov) | W-009 |
| Level 2's model reader, `models.recall_reader`, prompt `recall_reader`; levels 1 and 2 on the reply path (`recall.wait_level`, `recall.background_level`) | **Built** (29 Nov); not yet measured on a presence | W-009 |
| Embedding provenance, re-embed, snapshots | **Shipped** (26 Nov) | W-009 |
| Tag / folder / importance filters in search | **Shipped** (29 Nov) | W-009 |
| Typed pack policy into WM slots | Roadmap | W-003 + W-009 |
| Revision handling in ingest/lint (no silent overwrite) | Prompted now; enforcement | W-004 + Phase 6 |
| Void scaffold, `voids` contribution, `on_request` growth | **Built** (29 Nov); existing presences not back-filled | W-009 / Phase 6 |
| `listener_miss` from `abstain` | Rule written; not enforced | Phase 6; OD-015 |
| Graph-aware `recall.*` / `topics` | Roadmap | W-003 + Phase 7 |
| `kodama-recall` eval pack (Circumstances) | Roadmap | not written yet |

Open decisions: OD-012 (kind taxonomy), OD-013 (importance assignment/decay), OD-014 (revision compaction), OD-015 (`listener_miss` privacy). OD-016 (per-listener Kodama compiled) is **closed**.

---

## 9. What is not this document

- Fast path, blackboard, memorizer pass *runtime*: [`12-cognition.md`](12-cognition.md).
- L0 / KDL prose: `docs/reference/l0-guardrail-spec.md`.
- Chunking granularity (still whole-page): archived Drive Product Roadmap v1.9 §8.
- Embedding-model mixing: OD-004.
