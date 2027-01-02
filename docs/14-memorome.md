# Kodama — Memorome data contract

> **Status:** Active contract
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-02
> **Version:** 1.15

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.15    | 2026-12-02 | Anton  | Recall level 1 no longer lets a page many seeds link to outrank the page the question is about (§7): its rank legs use k = 1 instead of 60, so the search's order survives fusion, and a neighbour takes the best of the seeds that link it, × 0.25, not their sum. On the starter pages it puts the target first as often as level 0. |
| 1.14    | 2026-12-02 | Anton  | Search fuses its two legs by score, not rank (§2 "Fusion"): a page scores its best chunk's cosine plus 0.05 × its BM25 over the query's best, and a keyword hit scoring about 0 adds nothing. Recall level 1 fuses the search's order by rank, as before. |
| 1.13    | 2026-12-01 | Anton  | Pages are embedded in chunks (§2 "Chunks"): a versioned, structure-aware chunker (`md1`) whose every chunk provably fits the smallest embedder context; one vector a chunk in `memorome_chunks`; the cosine leg rolls chunks up to their page by max, and a hit names its best chunk. Re-embedding resumes mid-page; snapshots (version 2) carry chunk vectors. Pages stay the unit search returns. |
| 1.12    | 2026-12-01 | Anton  | The §8 status table is gone: what is planned or open is on the Ænima Labs board, and decision ids link their issues. |
| 1.11    | 2026-12-01 | Anton  | A session whose bearer names no listener cannot take a named listener's id, or an id that shares another folder: `POST /v1/sessions` vets the `identity` a client sends (§1a). |
| 1.10    | 2026-12-01 | Anton  | Contradiction queue: two donor claims that cannot both be true become a `contradiction` void in `compiled/voids/` (filed at ingest or by a scheduled contradiction pass), it reaches the interviewer through the voids contribution like any other donor void, and the memorizer closes it from the answer (§4, §5). Replaces the lint pass's revision candidates in `open-questions.md`. |
| 1.9     | 2026-11-29 | Anton  | Ingest rules enforced: the memorizer's write tool refuses a rewrite of a donor page that changes a claim without a new `revisions:` entry (§4), and a listener-mode `abstain` files a `listener_miss` void in that listener's own `voids/` folder (§5). OD-015 closed. |
| 1.8     | 2026-12-01 | Anton  | Voids wired into the engine (W-009 phase 6): the scaffold writes `onboarding/voids.yaml` into `compiled/voids/`, the interviewer's `control` slot lists open and scheduled voids, and each is an `on_request` growth node. Choices where this contract was silent are listed in §5. |
| 1.7     | 2026-12-01 | Anton  | Search filters on tags, compiled folder and minimum importance, in both search legs and as optional `memorome_search` inputs. `tags` is a derived column (§2, §6). |
| 1.6     | 2026-12-01 | Anton  | The friend can be offered `memorome_neighbors`: presence setting `recall.neighbors=on\|off`, default off. |
| 1.5     | 2026-11-29 | Anton  | Recall level 2 has its real reader: one model call (`search.ModelReader`) with its own model slot `models.recall_reader` and a versioned prompt `recall_reader`. Level 2 is offered on the reply path; `recall-bench --reader model` measures it. |
| 1.4     | 2026-11-26 | Anton  | Phase 2 retrieval built: facet columns and the four derived tables, superseded and validity filters, cue-match seed, one-link expansion weighted by importance, `memorome_neighbors`, recall levels 0–2 (`memorome/search`). Store at scale: cached cosine matrix, embedding provenance, snapshots. Choices where this contract was silent are listed in §6–§7. |
| 1.3     | 2026-11-25 | Anton  | Link kinds follow Schema.org where it has one: `involves` is now `mentions`, `chapter_of` is now `part_of`, and `about` / `mentions` / `same_as` / `part_of` mean Schema.org's `about` / `mentions` / `sameAs` / `isPartOf`. Type tags use Schema.org's type names (`organization`, not `organisation`). |
| 1.2     | 2026-11-02 | Anton  | Kodama compiled is one folder per named listener, `compiled/kodama/listeners/<listener>/`: search, reads, the briefing and interaction ingest stay inside it (OD-016 reopened and closed). |
| 1.1     | 2026-09-10 | Anton  | Two compiled subjects: donor (`compiled/` excluding `kodama/`) and Kodama (`compiled/kodama/`) from listener conversations. Same SCHEMA/indexer/tools; search and ingest isolated. No per-listener profile; no listener uploads. |
| 1.0     | 2026-09-09 | Anton  | Associations (typed links, importance vs relevance, cues), compact revisions, coverage voids. W-009. |

This is the **data** contract for one presence's memorome: how compiled pages store personalised associations, compact belief-change history, and coverage voids — for both the **donor** subject and Kodama's compiled memory of listener conversations. Runtime (fast path, backthoughts, working memory) stays in [`12-cognition.md`](12-cognition.md). Vocabulary: [`13-glossary.md`](13-glossary.md). Planned work on it is on the [board](https://github.com/orgs/aenima-labs/projects/1).

Implementation status is called out per section. Frontmatter conventions in this document are **prompted** in `SCHEMA.md`; since 1.4 every page write derives the fields search uses (§6) from the page's metadata, and since 1.9 the write tool enforces no silent overwrite (§4) and the engine files listener misses (§5).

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
| Donor app (memorome files, stored sessions) | No transcript of a listener session, nothing under `compiled/kodama/` or `compiled/listeners/`. Operators read them on the platform |
| `cite` | Donor compiled paths only for biographical claims |
| Listeners | Named catalog records (name, relationship) bound to a presence by a passkey; no per-listener presence, no listener material uploads, no new `compiled/listeners/<uuid>.md` |

Why one folder per listener (decided 2 Nov 2026): the Sep 2026 design, one Kodama corpus for all listeners, let one listener's words surface to another, which a family archive cannot allow, and left Kodama unable to remember a person across sessions. `compiled/listeners/` is deprecated. `recall_listener` remains the raw-turn lookup for *this* listener; their Kodama compiled folder is the compressed memory across their conversations. Sessions without a named listener (anonymous, eval) get a folder by their session listener id, so nothing carries over.

**Which listener a session is.** A device token minted for a named listener carries that listener's id, which wins over anything the client sends. A QR handoff carries what the approving phone's token carries. Any other bearer (a static token, an invite without `listener_id`, a donor passkey, an admin passkey away from its own presence, the eval token) joins under the `identity` it sends, or under an id the server makes up. A sent `identity` is 1 to 64 of `a-z`, `0-9`, `-` and `_`, so it is spelled as its folder is and no two share one; it does not start with `anonymous-`; and it is not the id of a catalog listener, on any presence, revoked or not. Otherwise `POST /v1/sessions` answers 400 (spelling) or 403 (a listener's id), and 500 when the catalog cannot say. An unnamed listener's id is still self-asserted: whoever knows it can join under it.

---

## 2. Retrieval instruments

Pages stay the unit of storage. Retrieval is a **hybrid** over one compiled **subject**, not a second database. Typing (episodic / semantic / associative / voids) is a filter and packing policy ([`12-cognition.md`](12-cognition.md) §2). Default search is the donor subject; Kodama compiled is a separate query (`subject=kodama`).

| Instrument | What it is | Status |
|----------|------------|--------|
| Catalogue traversal | `compiled/index.md` (clickable in the donor reader; engine-refreshed after ingest so every compiled page is listed) | **Shipped** |
| Lexical (FTS5 / BM25) | `memorome_pages_fts`; one search leg, fused by score | **Shipped**; fused by score since 1.14 |
| Semantic (dense) | One vector per **chunk** of the body (front matter excluded; title and heading path as context), rolled up to the page by max; cosine; the other search leg | **Shipped**; chunks since 1.13; each vector records its embedding model, dimension and chunker, and search never mixes models (§6) |
| Metadata filtering | subject prefix, `status: superseded`, `valid_from` / `valid_to`; tags, compiled folder, minimum importance | **Shipped** (1.4); tags, folder and importance (1.5) |
| Knowledge graph | Typed `links:` on pages → `memorome_links` | **Shipped** (1.4); `memorome_neighbors` walks it |
| Cue index | FTS over link `cues` → page | **Shipped** (1.4): `memorome_cues` + `memorome_cues_fts` |
| Graph expansion | 1-hop from seed hits, weighted by link `importance` | **Shipped** (1.4) in recall level 1 |
| Ambient recall | Same pipeline, ambience instead of a query | **Shipped, level 0** (recall placement, [`12-cognition.md`](12-cognition.md) §4.1: the fused search over the newest three utterances, `internal/recall`); level 1 is `memorome/search` behind the same interface |

`memorome_search` is hybrid FTS5 + cosine search over the page body, the two legs fused by score ("Fusion" below). The row is the record: `content` is the body, `metadata` is the only copy of the page fields (title, tags, status, links, and the rest). The markdown file is an export of that row; its YAML front matter is not indexed and is not embedded. A keyword hit returns the matched span (`excerpt`, `excerpt_start`, `excerpt_end`, byte offsets into the body). An embedding-only hit returns the window at the start of the chunk that matched best, and every hit the cosine leg ranked carries that chunk's span (`chunk_start`, `chunk_end`); a title-only hit returns the leading window of the body. What is embedded is the body in chunks, not the raw file. Since 1.4 the keyword leg and the cosine leg both apply the facet filters, a cue-match leg and a 1-hop expansion exist in recall level 1 (§7), and `memorome_neighbors` walks links without a query (catalogue-shaped, not search-shaped). The typed pack policy is still roadmap.

**Fusion (1.14).** `MemoromePageRepo.Search` reads the best 2k pages of each leg and scores every page either leg found: the cosine of its best chunk with the query, plus 0.05 (`data.KeywordWeight`) × its BM25 over the best BM25 among the query's keyword hits. A page that leg did not rank still gets its cosine, and a page with no vector from the query's model scores only its keyword part. A keyword hit with a BM25 of 0.01 (`data.KeywordFloor`) or less adds nothing: FTS5 gives a term found in more than half the pages an IDF of 1e-6, so such a hit matched only common words. Without a query vector the order is BM25's, and without keywords it is cosine's. Equal scores break by BM25, then path. The keyword query is every word of the query joined by OR. Under rank fusion (RRF, k = 60, until 1.13) that gave a full vote to pages matching only common words, and the search ranked below its cosine leg alone. On the starter pages, at level 0's k of 7, RRF put the target first for 39 (English) and 43 (Finnish) of the spike's 71 questions; score fusion puts it first for 55 and 54. No question of 26 built on names, dates and rare words lost its first place ([`research/hybrid-fusion/`](../research/hybrid-fusion/README.md), kodama#253). The weight is in bge-m3 cosine units, so changing the embedding model means measuring it again. A hit's `score` is this fused score.

**Search filters (1.5).** `memorome_search` takes three optional filters, applied together with each other and with the facet filters above, identically in the keyword leg (SQL) and the cosine leg (the cached rows). Each narrows the subject searched; none widens it.

| Input | Keeps |
|-------|-------|
| `tags` | Pages whose metadata `tags:` hold **every** listed tag. A tag matches whole, ignoring case and extra white space |
| `folder` | Pages under one compiled folder (`compiled/events/`), matched literally and with case. The session must be able to read it: the rules of `memorome_read` in §1a apply, and a folder outside `compiled/` is an error. A listener's own folder needs `subject=kodama` as well; under the donor subject it finds nothing |
| `min_importance` | Pages whose `importance` is at least 1 (low), 2 (medium) or 3 (high). A page that states no importance is left out whichever value is given |

The cue-match leg and the 1-hop expansion take the same filter type, so a filter set there holds for them too; recall (§7) sets none of these three.

Superseded pages are **excluded from default recall** (every `memorome_search` since 1.4) and included when the question is historical ("what did you used to think") — KDL-02's dated positions with attribution fall out of this. How a question is read as historical or about a time is in §7.

**Embeddings at scale.** Each chunk records the model and dimension that wrote its vector, and its page records them (with the chunker) once every chunk has one (`embedding_model`, `embedding_dim`, `embedding_chunker`). A search whose query vector is from another model or dimension than the rows in scope is refused (`ErrEmbeddingMismatch`), not silently skipped. The cosine leg scores an in-memory copy of a presence's chunk vectors (one copy per presence; subject and path filters are applied while scoring), reloaded whenever `memorome_generations` (bumped by trigger on every page or chunk write, from any process) moves. A memorome compiled with one embedding model is moved to another with `kdctl memorome reembed`; `kdctl memorome export|import` moves a whole memorome (folder, and optionally vectors with their model) between stacks as one snapshot.

**Chunks (1.13).** A page is embedded as chunks; search still returns pages.

- **Cut.** `memorome/chunk`, version `md1`, a pure function of the page title and body: markdown blocks (ATX headings, fenced code, runs of non-blank lines), packed to a target of 500 units (about 130–150 tokens of English or Finnish) with a maximum of 1,400; a heading starts a new chunk unless the chunk so far is under a quarter of the target, and never ends one (it moves on with the text it heads); a block over the maximum is split at sentence ends, then line ends, then white space, then code points. Chunks partition the body (byte spans, contiguous, covering it). Each chunk's embedded text is its context — the page title and heading path, at most 160 units — then its span without surrounding white space. A body with no text is one chunk of the title, or none.
- **Fit.** A unit is a code point of a rune's NFKD decomposition. bge-m3's tokenizer (XLM-R SentencePiece unigram) emits non-empty pieces of the NFKC text, so tokens ≤ units + 3; checked against the pinned llama.cpp server on every assigned code point below U+30000. A chunk is at most 1,560 units (≤ 1,563 tokens against the laptop's 2,048) and 2,800 bytes (inside the client's 3,000-character cap, in bytes or characters), so no page, turn or query sends an over-long request and the client cap never cuts one. Search queries keep their newest end within the same bound.
- **Storage.** `memorome_chunks`: page, ordinal, count, byte span, context, SHA-256 of the embedded text, modality (`text` for the body), source (a media file, empty for the body), vector space (`text`), chunker, model, dimension, vector. The text is not stored; it is rebuilt from the page. A page is **complete** when every chunk of its current chunking has a vector from one model; its row then carries model, dimension and chunker, and only complete pages are searched. A change of body or title clears that; other metadata does not. A page's delete deletes its chunks.
- **Embedding.** One path (`memorome.EmbedPage`) for the embed worker, re-embed, `memorome-compile` and the contradiction pass. Each chunk is stored when it is embedded, and a stored chunk whose text, model and chunker match is reused, so a cut-short call resumes mid-page and an edit near the end of a long page re-embeds only the end. A chunk write is refused once the page's body or title has changed. Changing the chunker is treated as changing the model: `ClearStaleEmbeddings` clears both and the backfill refills. Opening a database drops the whole-page vectors stored before 1.13.
- **Recall.** The cosine leg scores every chunk in scope; a page takes its best chunk's score (max), which is its cosine in the fused score ("Fusion" above). Levels 0–2, filters, cue match and expansion are unchanged.
- **Conversation turns** use the same cutter without a title: a turn of one chunk is embedded as it is; a longer one per chunk, stored as the normalised mean of its chunk vectors.
- **Media.** A media memory becomes text chunks of the page that holds it — a caption card (caption, people, place, time), and a transcript or OCR text cut like a body — with `modality` and `source` naming the file; vectors of another modality (an image embedding) would be rows in their own `space` with their own model, scored only against queries in that space. Schema only; nothing writes media chunks yet.
- **Snapshots** (version 2) carry chunk vectors with span, hash and chunker. Import keeps a page's vectors only when they are every chunk of the page as the importing build cuts it; version 1 whole-page vectors import as text only.

Measured on the embedding spike's 71 English and 71 Finnish questions, over the 28-page starter memorome and over long pages that hide each answer behind 4–5 KB of other text ([`research/page-chunking/`](../research/page-chunking/README.md), `chunkbench_test.go`): on the starter pages chunks match whole pages (vector leg, first place 51 and 54 of 71 against 50 and 50; no difference significant); when the answer is the last section of a long page, the whole-page vector cut at 3,000 characters finds it first 0 and 1 times, chunks 45 and 49. The target of 500 and the context prefix were chosen on the same measurements.

---

## 3. Associations

### Pages stay the unit

A **link** is typed data in page frontmatter, not a second store and not a markdown wikilink. `refs:` is deprecated (consistency hint only); `links:` is the association record. The indexer will parse `links:` into `memorome_links` (rebuildable, same as FTS/embeddings). Until that lands, the memorizer still *writes* them so a future parse has something to read.

The donor reader splits that frontmatter out of the markdown body and renders it as page chrome (tags, status, tappable `links:`). Relative markdown hyperlinks in the body are a separate **navigation** layer; they are how a person walks the catalog, not how recall is stored. `compiled/index.md` is rebuilt after ingest (`memorome.RefreshCatalog`) so a missed LLM catalog row cannot hide a page.

### Link kinds (controlled core)

Five families. Closed core for the first implementation; the write tools refuse any other kind. Whether extra kinds should ever be allowed is open ([kodama#137](https://github.com/aenima-labs/kodama/issues/137)).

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
- **Importance** is donor-weighted salience, stored on the page and/or the link: `low | medium | high`, plus `importance_context` (why it matters) and `stated_by: donor | inferred`. How importance is assigned and whether it decays is open ([kodama#180](https://github.com/aenima-labs/kodama/issues/180)).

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

When a whole page is replaced: old page `status: superseded`, link `kind: supersedes` from the new page (and `superseded_by` on the old). Default recall skips `superseded`; historical questions include them and must attribute the date (KDL-02). Retention of superseded pages vs folding into `life-overview.md` is open ([kodama#181](https://github.com/aenima-labs/kodama/issues/181)).

Ingest rule: **never silently overwrite** a stated belief. If the donor updates it, append a `revisions:` entry and rewrite the body to the new claim.

**A correction is not a contradiction (since 1.10).** When the donor says they are putting something right ("I said two looms, it was three"), they have settled it, and the memorizer revises the page. When a session only says something different from a page, the memorizer cannot know which is true. It leaves the page as it is and files a `contradiction` void (§5), which the interviewer puts to the donor. It never files the new version as a second page beside the old one. Contradictions no longer go to `open-questions.md`, which keeps stale claims only.

### Enforcement (since 1.9)

The memorizer's `memorome_write` refuses a rewrite that would overwrite silently, and the error tells it what to send instead (`memorome.checkRevisions`, `backend/memorome/guard_revisions.go`). It is a word comparison, with no model call.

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

**What the write must then carry.** At least one `revisions:` entry the page did not have (matched on date, from and to; dates compare as days), with `date`, `session`, `from` and `to` filled; `why` stays optional. Entries already on the page are history: a rewrite of a guarded page may not leave fewer of them, whether or not a claim changed (how to compact them later is open, [kodama#181](https://github.com/aenima-labs/kodama/issues/181)).

The rule errs on the side of a revision: rewording a sentence for style is refused until the memorizer keeps the old words or records the change. The memorizer is told so in `SCHEMA.md` (factory `schema_default.md`, `revisions:`) and in the write tool's description, so a presence pinned to an older schema version still learns it from the tool and from the refusal. Detail the donor only added belongs around the old sentences or in `memorome_append`, with no revision.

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
| `listener_miss` | A listener asked; Kodama abstained. Filed by the engine in that listener's own `voids/` only (KDL-08/09) |
| `contradiction` | Two things the donor said cannot both be true; only the donor can settle it. Filed by the memorizer at ingest or by the contradiction pass, in `compiled/voids/` only (since 1.10) |
| `donor_unknown` | Donor said they never knew / never cared — **negative knowledge**. Kept so world knowledge cannot fill the hole (KDL-03; KDL-23) |

### Lifecycle

`open → scheduled → filled | declined | unknown_to_donor`

- `filled_by: [compiled/… paths]`
- `priority: low | medium | high`
- `cues` if the donor named a trigger for "ask me later"
- `covers:` tags aligning with template / L2 modules

`open-questions.md` keeps stale claims. **Coverage gaps and contradictions live in voids**, not in that file.

Ingest: create/close voids on deferrals, "I don't know", and orphan mentions.

### Listener misses (since 1.9)

When a listener-mode reply calls `abstain`, the engine files the question as a void in **that listener's own folder**: `compiled/kodama/listeners/<listener>/voids/asked-<words>.md` (`harness.noteListenerMiss` → `memorome.RecordListenerMiss`). The memorizer does not write these.

- **What the page holds.** `origin: listener_miss`, `lifecycle: open`, `priority: low`, `tags: [void, listener_miss]`, `sources:` the session transcripts, and `asked:` one entry per miss with `date`, `session`, `question` (the last sentence of the listener's turn that ends in `?`, or the whole turn) and `reason` (the abstain tool's, when given). The body says who asked and that Kodama had nothing to answer from. The page is stored, written to disk under the presence's folder, logged in the listener's own `log.md`, and derives its `memorome_voids` row like any other void; the embedding comes from the backfill scanner.
- **One page per question.** The file name is the question's first eight words after dropping fillers ("so", "um", "tell me about", "did", "the", …), so "So, where did Aina go to school?" and "Where did Aina go to school" land on one page. A repeat adds an `asked:` entry (none when the same session asks the same words again, as a retry does) and sets `lifecycle: open` again: Kodama abstaining means whatever was meant to cover it did not.
- **When.** Only from the reply the session keeps, after the turn is stored: a speculative reply that is dropped files nothing, since the abstain tool itself writes nothing. Only for a session whose listener memory is kept: a named listener (an anonymous or eval listener's folder is never read again), a presence without `listener_memory=session` (`SessionOnlyMemory`), a spoken session (text sessions are not compiled either), and not `memorizer_jobs=off` (an evaluation run leaves the memorome as it was).
- **Privacy (KDL-08/09).** Decided 29 Nov 2026: a listener miss is filed, but only in that listener's own folder, so a listener's question never enters the donor subject. Donor search and read never see `compiled/kodama/`; another listener's session filters to its own folder (§1a), so neither a donor session nor another listener can search, read, list or be briefed from the void. The memorizer's write tools refuse `origin: listener_miss` anywhere but a listener's own `voids/` folder, so a donation pass cannot file one under `compiled/voids/` either. The listener's own later sessions may find it with `subject=kodama`.
- **Never offered to the donor.** Nothing turns a listener miss into an interview question for the donor: that would show the donor what a listener asked, and would need its own decision with donor consent ([kodama#187](https://github.com/aenima-labs/kodama/issues/187)).

### Contradictions (since 1.10)

A contradiction is the donor's own queue of things to put right. It is a void, so it is stored, searched, logged and derived like any other (`memorome_voids`), and it has the same lifecycle.

- **The page.** `compiled/voids/conflict-<topic>.md` with `origin: contradiction`, `lifecycle: open`, `priority` (`medium`, or `high` for someone's life events), a one-line `question:` (what to find out) and `claims:`, one entry per thing the donor said: `page:` (the donor page that holds it), `said:` (their words, short), `session:` (the transcript). `memorome.Contradiction`, `backend/memorome/contradiction.go`.
- **What the write tool checks** (no model call). Only under `compiled/voids/`, never in Kodama's memory of listeners. At least two claims, each with a `page:` under `compiled/` but not `compiled/kodama/`, and words in `said:`. No two claims that say the same thing. Each new claim's page and each `filled_by` entry must exist (`CheckClaimPages`, called with the link check). `lifecycle: filled` needs a non-empty `filled_by`. `claims:` is a kept field, so closing a void cannot drop it.
- **Who files them.** At ingest, the memorizer, when a session disagrees with a page and the donor did not say they were correcting it (§4). The **contradiction pass** catches the ones ingest missed. A small memorizer model tends to file a correction as a new page and leave the old claim standing, so the clash sits across two pages and no single session sees it (measured 2026-12-01 with gemma4:e4b on Aina). On an interval (`pipeline.contradiction_interval_ms`, default 6 h, negative turns it off), the pipeline worker gives the memorizer the donor pages changed since the presence's last pass (at most 25; synthesis, voids, implications and Kodama's memory excluded). The memorizer compares each with related pages and may write only `compiled/voids/conflict-*.md`: the pass never changes a donor page. The last pass is a `contradiction_pass` entry in `memorome_log`. A presence with `memorizer.jobs=off` is skipped. `memorome-compile --contradictions` runs the same pass on a laptop, so the local and hosted runtimes behave alike. `backend/internal/app/pipeline/contradiction_pass.go`.
- **How the donor is asked.** Like every donor void, through the engine (below): `DonorVoids` lists it, the `voids` contribution offers it when voids are offered, and it is the growth node `void.conflict-<topic>`. Its line differs from a gap's. In place of a title and an elicitation it says "two things they said that cannot both be true" and gives the `question:`, or the claims when there is no question; the harness reads them from the page (`memorome.ReadContradiction` in `collectVoids`). There are no page paths, and a page that no longer has two claims is left out. How to raise it is in the interviewer's role file (`interviewer.md`), so it can be edited through the platform: once per session at a natural pause after the current step, entering its node and closing it once they have answered. Ask it as wanting to get it right, never as catching them out, and leave room for both claims to have been true at different times. The interviewer writes nothing.
- **How it is settled.** The memorizer compiles the session with the answer. It revises the page that was wrong (or dates both claims), then closes the void: `filled` with `filled_by`, `declined` if the donor would not say, `unknown_to_donor` if they do not remember. A closed contradiction stays as the record and is no longer raised.
- **Not done.** Which contradiction comes first follows the engine's order (priority, `scheduled`, id), mixed with the gaps. While an onboarding step is active, the `voids` block is given about its 300-character floor, and its guidance alone is 557 characters, so a contradiction line rarely fits until onboarding is complete. Once a node is entered, the step's goal is the engine's generic one for a void, with the title only. On a laptop model the pass is too weak to rely on: gemma4:e4b read all 25 pages in one call and filed nothing for two planted clashes (2026-12-01); batching a few pages with their nearest neighbours per call is the next step, and no hosted memorizer has run it yet. Nothing ages a void the donor has been asked about and did not answer, and nothing marks one `scheduled`.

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
- **Elicitation** comes from the template with the same id. A void the memorizer created (deferral, orphan) has none and is offered by title, with its cues. A contradiction is offered by its question (see Contradictions above).
- **Entering** is a digression frame on the onboarding call stack. A void entered after onboarding is complete leaves onboarding complete for the donor app. A void the memorizer fills or removes while it is entered still resolves as the current step until the interviewer closes it.
- **Only donor voids** (`compiled/voids/`) are offered; a listener's `compiled/kodama/voids/` never are.

---

## 6. Derived tables

The page index, these tables and the search over them are `backend/memorome/store` (schema in its `schema.sql`), a package that imports nothing else from Kodama. Rebuildable from frontmatter, same contract as `memorome_pages` / FTS / embeddings: every page write (indexer import, memorizer write, bulk import) rebuilds them from the page's metadata, keyed by the page row id, and the page's delete takes them with it. `derived_v` on the row is the version of the derivation; opening a store re-derives older rows.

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
    → fuse (search legs by score; the search's order, cues and expansion in level 1 by rank)
    → typed pack (episodic / semantic / implied / associative / voids) into WM slots
```

Built in `backend/memorome/search` as three levels behind one function, `Recall(presence, tail of the conversation, level)`, which loads 4 pages by default:

| Level | What it does |
|-------|--------------|
| 0 | The reply path's fused search (`recall.Fused`: FTS5 BM25 + cosine, fused by score, §2) on the newest three utterances; superseded pages left out as in `memorome_search`, no time filter. |
| 1 | The same text, with the facet filters below, the search's order and the cue-match leg fused by rank, and a one-link expansion of the best 8 of 20 seeds. |
| 2 | Level 1's best 12, then a reader keeps what the reply needs, at most 4, most needed first: one model call (`search.ModelReader`). |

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
- **Seeds.** Level 1 counts the search's order as two rank legs, against the cue leg's one: its n-th hit scores 2/(n + 1) (`search.SearchWeight`, `search.FusionK`), so its first hit scores 1, its second 2/3 and its fifth 1/3. The k of 1, not the usual 60, keeps the search's order: with 60 its first twenty hits scored within 0.008 of each other, and any cue or link outranked its best page (kodama#264, [`research/recall-expansion/`](../research/recall-expansion/README.md)).
- **Cue match.** A cue fires when every word of three letters or more in it is in the query (a word with up to three more letters counts, "waltzes" for "waltz"), so "a waltz" does not fire on "a radio". The target of the n-th firing cue gains 1/(n + 1), as much as the search's hit at rank 2n + 1.
- **Expansion.** From the best 8 seeds after fusion, every link in either direction offers its neighbour 0.25 × the seed's score × the link's weight (`search.ExpandWeight`): high 1, medium 2/3, low 1/3, and the neighbour page's own importance when the link states none (low when neither does). A page reached several ways takes the best offer, not their sum, so a page many seeds link to (the donor's husband, her daughter) gains no more than one link gives. Expansion is added to the fused score, not fused as another rank. A neighbour the search did not find ranks below the seed that brought it, a high-importance neighbour of the first hit level with the search's seventh; a seed that another seed links to can move up. A neighbour's excerpt is the head of its body.
- **Equal scores** break by path, and equal cosine scores keep row order, so one query has one answer.
- **The reader.** Level 2's reader sends the newest 8 utterances and the 12 candidates, each as its index, path, title and the first 600 characters of its excerpt, and asks for `{"keep": [i, …]}`: at most K indexes, most needed first. The answer is also asked for as a JSON response schema where the provider takes one. It is parsed strictly: anything but exactly one such object, an index that is not a candidate, an index kept twice or more than K indexes is `search.ErrReaderAnswer`, and the level fails; it never falls back to level 1's order. An empty list is a valid answer (no candidate bears on the question). The call runs under the caller's context, so a waiting recall is bounded by the reply's deadline. On the reply path each call is a span of its own, `kodama.recall.reader`, under the turn that waits for it or, for a background job, the session; it carries the provider, model, temperature and prompt name, and the call is billed to the session as the usage component `recall_reader`. It is not one of the turn record's model calls. Its model is the presence setting `models.recall_reader` (each provider defaults to its fast model: `gpt-5.6-luna`, `claude-haiku-4-5`, `gemini-3.5-flash-lite`; on Ollama the deployment's `ollama.model`, so the laptop does not load a second model, falling back to `gemma4:e4b`), and `recall_reader.temperature` its sampling temperature (unset: the provider's default; Claude Haiku 4.5 and GPT-5.6 Luna fix their own). Its system prompt is the versioned prompt `recall_reader`, pinned with `prompts.recall_reader` and deployed to `prompts/recall_reader.md` like `friend`; a presence whose deployed settings predate the prompt gets a level-2 error until settings that pin it are deployed (any clone or edit pins the newest version).
- **Legs.** `search.Recaller.Off` switches off the keyword leg, the cosine leg (the query is then not embedded), level 1's time filter, its cue seed or its link expansion. The reply path runs every leg.
- **Every level skips the same pages** as the reply path's level 0 (synthesis pages, which the session brief carries, the catalog and the log), and on the reply path falls back to keywords when embedding fails. `recall-bench` fails instead, so a measured level never silently loses its cosine leg.

`cmd/recall-bench` (`uv run inv memorome.recall-bench`) measures the levels on labelled queries: for each level, the share of queries with a needed page among the 4 loaded and the median and 90th percentile time. `--reader stub` (the default) runs level 2 with a reader that keeps level 1's first 4 after `--reader-ms`; `--reader model` runs the model reader (`--reader-provider`, `--reader-model`, default the deployment's `models.recall_reader` default; `--reader-temperature`; `--reader-prompt factory` or a prompt file), and a bad reader answer counts as that query's error. `--off keyword,vector,when,cues,links` switches legs off (`search.Legs`), for ablations: each leg removes only its own contribution, and with every leg off nothing is found. `--fusion score|score-all|rrf` picks how the search fuses its two legs (`store.Fusion`): the shipped score fusion, score fusion that also counts keyword hits under `KeywordFloor`, or reciprocal rank fusion with k = 60, the rule before 1.14; `--window N` sets how many of the newest utterances form the search text (default 3). The reply path always uses the shipped rule and window.

`cmd/bench-import` loads a public conversational-memory benchmark into a database for `recall-bench` (`internal/benchimport`): LoCoMo (`--dataset locomo`, `locomo10.json`; one eval presence per conversation) or LongMemEval (`--dataset longmemeval`, `longmemeval_s.json`; one per question). Each session becomes the page `compiled/sessions/<id>.md`, its date as `valid_to` (a session can tell of anything up to the day it took place, so the time filter keeps it for an earlier period), and each question a `recall-bench` query whose needed pages are the sessions holding its evidence (the benchmark's own labels). Questions with no evidence (LongMemEval's abstention questions) go to `<slug>.abstain.jsonl`; `manifest.json` lists every presence with its split (`--split dev|test`: LoCoMo's first three conversations, and the 100 LongMemEval questions whose id hashes lowest, are dev). The configured embedding model embeds the pages, each distinct chunk text once, or `--embed none` stores them for keywords only. The benchmarks are read from files the operator downloads, never stored in the repository (LoCoMo is CC BY-NC 4.0).

Backthoughts (`recall.semantic`, `recall.episodic`, `topics`) feed this pipeline with the current conversation's **ambience** instead of a user query. That is how dark matter is reached. The fast path still never waits ([`12-cognition.md`](12-cognition.md) §4).

---

## 8. Planned work and open decisions

Not kept here: what is planned or open is on the [Ænima Labs board](https://github.com/orgs/aenima-labs/projects/1). The open decisions on this contract are link kinds beyond the core ([kodama#137](https://github.com/aenima-labs/kodama/issues/137)), importance assignment and decay ([kodama#180](https://github.com/aenima-labs/kodama/issues/180)) and revision compaction ([kodama#181](https://github.com/aenima-labs/kodama/issues/181)).

---

## 9. What is not this document

- Fast path, blackboard, memorizer pass *runtime*: [`12-cognition.md`](12-cognition.md).
- L0 / KDL prose: `docs/reference/l0-guardrail-spec.md`.
- Chunking: pages are embedded in chunks and retrieved whole, §2 "Chunks" ([kodama#128](https://github.com/aenima-labs/kodama/issues/128)); the measurements behind the chunk sizes are in [`research/page-chunking/`](../research/page-chunking/README.md).
- Embedding-model mixing: one model per environment, recorded on every vector (§6; [kodama#136](https://github.com/aenima-labs/kodama/issues/136)).
