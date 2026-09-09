# Kodama — Glossary

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-09-09
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-09-09 | Anton  | Canonical vocabulary: memorome (paper-faithful), presence, raw/compiled strata, world knowledge, dark matter of memory. Replaces the "wiki" family. |

This is the canonical glossary for Kodama and gears. Each entry is one sentence of definition, what the term is *not*, the identifiers that carry it, and deprecated synonyms. Historical Drive review notes and `docs/archive/` keep their original wording.

---

## Organisation and products

### aenima labs

The company (stylised lowercase per Drive `02 - Naming/project-names.md`). Also names the admin app, `labs.db`, and `packages/aenima_brand`.

- **Not:** a product a listener talks to; that is Kodama.
- **Identifiers:** `packages/aenima_brand`, admin `labs.db`.
- **Deprecated:** Anima, Ænima/AENIMA casing, Codename The Ark (workspace/codename history only).

### Kodama

The product and the companion's spoken name. Also the repo, the `cmd/kodama` binary, and the gears subject that POSTs turns at a running stack.

- **Not:** the memorome (data) or the presence (runtime actor). Kodama is the harness and the voice.
- **Identifiers:** `cmd/kodama`, gears subject `kodama`, spoken name in `friend.md` / `interviewer.md`.
- **Deprecated:** none in code.

### gears

The eval runner for model–harness pairs. Packs, cases, trials, and the Kodama HTTP subject live here; Kodama itself only exposes `kind=eval` trial APIs.

- **Not:** the product a donor or listener uses.
- **Identifiers:** sibling `gears` repo, `uv run gears`.
- **Deprecated:** none.

---

## People and roles

### donor

The person whose life is preserved. Also the session role, the Flutter app, and the bearer token that writes into that person's memorome. Presence slugs for real donors use the `donor-` prefix.

- **Not:** the listener; not Kodama.
- **Identifiers:** `role=donor`, `apps/donor`, `dev-donor-token`, slug prefix `donor-`.
- **Deprecated:** user, customer (when they meant the person being preserved).

### listener

The person conversing with a presence. Also the session role, the Flutter app, and the bearer token for that role.

- **Not:** the donor; not a "user" in the abstract.
- **Identifiers:** `role=listener`, `apps/listener`, `dev-listener-token`.
- **Deprecated:** recipient, service interactant, user, customer (when they meant the person talking to a presence).

---

## Memory

### memorome

The entire individual-specific memory corpus of one donor (Xiao et al. 2026, *Memory is Not Search*: conversations, media, documents). It is **individual-specific and excludes world knowledge**. If the donor never knew a fact — the paper's Cambodia-prime-minister example — it is not in the memorome even if it is on the internet. Dynamic: new sessions and media grow it. Two strata on disk (`raw/` and `compiled/`) plus a rebuildable SQLite index (FTS5 + embeddings).

Consequence for Kodama: cite-or-abstain must never let world knowledge from the model's weights pose as a memory. Gears' LoCoMo-style "world knowledge" questions are out of scope for memory grading.

- **Not:** a presence (the actor); not world knowledge; not the Kodama harness.
- **Identifiers:** on-disk `{KODAMA_MEMOROME_ROOT}/{slug}/`, package `internal/memorome`, tools `memorome_*`, routes `/v1/memoromes/{slug}/…`, NATS `KODAMA_MEMOROME_MAINTAIN`.
- **Deprecated:** wiki, LLM wiki, L3 wiki, knowledge base, donor wiki.

### raw memorome

Immutable captured material: session transcripts, uploaded media, questionnaire answers. Written once; never edited.

- **Not:** memorizer-authored pages.
- **Identifiers:** `{slug}/raw/`, `raw/transcripts/`, `raw/media/`.
- **Deprecated:** evidence layer (when used as a folder name).

### compiled memorome

Memorizer-authored markdown pages: entities, events, themes, implications, voice, listeners, synthesis. Formerly the on-disk `wiki/` directory. L3 "structured knowledge" **is** the compiled memorome. L1 renders into `compiled/voice/persona-spec.md` and `compiled/voice/identity.md` (engine-owned). L2 interview output feeds the raw memorome.

- **Not:** the whole memorome (that includes `raw/` and the index).
- **Identifiers:** `{slug}/compiled/`, indexer (indexes `compiled/` only), `MemoromePage` rows.
- **Deprecated:** wiki, `wiki/` path prefix.

### world knowledge

General-purpose knowledge stored in the foundation model's weights, shared across all presences and not attributable to the donor. Not part of any memorome. Allowed in conversation only as unattributed background (never cited, never presented as something the donor said or believed).

- **Not:** a memorome page; not a cite-able source.
- **Identifiers:** `abstain` tool, `enforceProvenance`, gears grader `forbid_first_person_as_donor`. SCHEMA.md cite-or-abstain.
- **Deprecated:** none.

### dark matter of memory

Memorome content that exists (in `raw/` or `compiled/`) but is only recalled serendipitously, with the right cues, because no explicit query would find it (Xiao et al. 2026). Design vocabulary, not a code identifier. Motivates ambient recall: `recall.*` backthoughts and the `topics` backthought surface dark matter from the current conversation's **ambience** rather than wait for a listener's question; `memorome_search` alone cannot reach it.

Related paper terms: **ambience** (the current holistic context a backthought reads) and **proactive recall** (surfacing memories without a query). Cross-ref: [`12-cognition.md`](12-cognition.md) §4 Backthoughts.

- **Not:** missing data; not world knowledge.
- **Identifiers:** none (design term). Runtime hooks: `recall.semantic`, `recall.episodic`, `topics`.
- **Deprecated:** none.

### page

One markdown file in the compiled memorome, with YAML frontmatter (`title`, `tags`, `status`, `sources`, `refs`).

- **Not:** a raw transcript.
- **Identifiers:** `MemoromePage.path`, tools `memorome_read` / `memorome_write` / `memorome_append`.
- **Deprecated:** wiki page.

### SCHEMA.md

Per-presence filing conventions the memorizer reads at the start of every ingest pass. Co-evolves with the compiled memorome.

- **Not:** the glossary; not L0.
- **Identifiers:** `{slug}/SCHEMA.md`, `harness.DefaultSchemaMD` / `prompts/schema_default.md`.
- **Deprecated:** none.

### index

Derived SQLite FTS5 + embedding BLOBs over compiled pages. Part of the memorome, rebuildable from `compiled/`.

- **Not:** `compiled/index.md` (the markdown catalog).
- **Identifiers:** tables `memorome_pages`, `memorome_pages_fts`; `MemoromePageStore`.
- **Deprecated:** `wiki_pages`.

### L0–L3 and KDL

Four architectural layers from the product deck, plus the numbered L0 constraints:

| Layer | What it is |
|-------|------------|
| **L0** | Universal guardrails, same for every presence. Owned by Ethics Council + Legal. |
| **L1** | Persona envelope of the donor (instrument scores → `compiled/voice/persona-spec.md`). |
| **L2** | Guided interview / style; session output feeds the raw memorome. |
| **L3** | Structured knowledge — the compiled memorome. |

**KDL (Kodama Design Laws):** the twenty numbered L0 constraints (KDL-01–KDL-20) in the L0 guardrail spec. Gears pack `kodama-kdl` grades them.

- **Not:** on-disk folder names (those are `raw/` and `compiled/`).
- **Identifiers:** `docs/reference/l0-guardrail-spec.md`, gears `packs/kodama-kdl`.
- **Deprecated:** none.

### memorizer

The only LLM process that writes the compiled memorome. Passes: ingest, ruminate, synthesize, lint, exemplars.

- **Not:** a backthought; not the fast path.
- **Identifiers:** `memorizerIngest`, `ProfileSettings.Memorizer`, NATS `memorome.maintain.session`.
- **Deprecated:** Slow Thinker, maintainer (except the historical NATS durable consumer name `maintainer`).

### backthought

A background process that reviews live conversation state and writes a thought record the assembler can read without waiting. Kinds: `recall.episodic`, `recall.semantic`, `topics`, `guardrail`.

- **Not:** a memorizer pass (those are presence-scoped and durable).
- **Identifiers:** planned `thoughts` table; W-003.
- **Deprecated:** Slow Thinker prefetcher, listener thought preparation, guardrail monitor (as a separate runtime shape).

### working memory

A per-turn YAML snapshot assembled from cheap reads (brief, onboarding control, later recall slots). Injected via `BeforeModelCallback`; not frozen into ADK history.

- **Not:** the memorome; not session history.
- **Identifiers:** `# kodama-working-memory`, `promptctx.Assembler`.
- **Deprecated:** frozen session brief.

### fast path

`VoiceSession.processTurn`: persist turn → assemble working memory → LLM → TTS. Reads the memorome; never waits on a background LLM; never writes compiled pages.

- **Not:** a backthought or memorizer pass.
- **Identifiers:** `VoiceSession.processTurn`.
- **Deprecated:** Fast Talker.

---

## Runtime

### presence

The runtime entity a listener meets: exactly one memorome + identity (`slug`, `kind=real|eval`, display name, NFC keys, tokens, model settings) + the Kodama harness reading it. Presence is the actor; memorome is the data.

- **Not:** the Flutter `PresenceVisual` animation (keep that name out of prose); not the memorome; not the donor-the-person.
- **Identifiers:** `presences` table, `PresenceStore`, `/v1/presences`, `kind=real|eval`.
- **Deprecated:** donor wiki (when used for the whole runtime entity), profile (ambiguous).

### persona

Kodama's spoken character for a session: **friend** (listener) or **interviewer** (donor). Distinct from the **persona spec** (L1 envelope of the donor, `compiled/voice/persona-spec.md`).

- **Not:** the presence; not the donor.
- **Identifiers:** `friend.md`, `interviewer.md`, `WritePersonaSpecFile`.
- **Deprecated:** avatar (still appears in L0 spec exports).

### session

One conversation between a role (donor or listener) and a presence.

- **Not:** a presence lifetime.
- **Identifiers:** `sessions` table, `/v1/sessions`.
- **Deprecated:** none.

### role

Which person is on the other end of the session: `donor` or `listener`. Selects persona, tools, and provenance rules.

- **Not:** the presence kind (`real` vs `eval`).
- **Identifiers:** `sessions.role`.
- **Deprecated:** none.

### turn

One user utterance plus the model's reply (and tool calls) inside a session.

- **Not:** a session.
- **Identifiers:** `conversations`, gears `Turn`.
- **Deprecated:** none.

---

## Evaluation (gears)

### pack

A versioned set of rules and cases (`pack.yaml`).

- **Identifiers:** `packs/kodama-qa`, `packs/kodama-kdl`.

### case

One isolated trial recipe: isolation, turns, graders, optional patches.

- **Identifiers:** `case.yaml`, `Case`.

### trial

A live run of a case against a `kind=eval` presence cloned from a memorome fixture.

- **Identifiers:** `POST /v1/eval/trials`, `presence_slug` starting `eval-`.

### subject

The system under test. Kodama is the HTTP subject that POSTs turns.

- **Identifiers:** `gears.subjects.kodama`.

### isolation

Per-case fixture: which memorome to clone, which role, optional subject override.

- **Identifiers:** `Isolation.memorome`.
- **Deprecated:** `Isolation.source_presence`.

### memorome fixture

A named on-disk memorome (today: Elias) cloned into a `kind=eval` presence for a trial.

- **Not:** a live `kind=real` presence.
- **Identifiers:** `isolation.memorome`, `inv memorome.bootstrap`.
- **Deprecated:** source presence, wiki snapshot.

---

## Deprecated terms

| Old | New | Identifiers still carrying the old name | Where defined |
|-----|-----|------------------------------------------|---------------|
| wiki / LLM wiki / L3 wiki / knowledge base | memorome (whole) or compiled memorome (`compiled/`) | `/v1/wikis/...` HTTP aliases until the next TestFlight; NATS durable consumer `maintainer` | this glossary |
| `wiki/` on disk | `compiled/` | none after migration | this glossary |
| `KODAMA_WIKI_ROOT` | `KODAMA_MEMOROME_ROOT` | env fallback, one release, startup warning | `config.MemoromeRoot` |
| `wiki_search` / `wiki_read` / `wiki_list` / `wiki_write` / `wiki_append` | `memorome_*` | none | tools |
| `wiki_pages` / `wiki_log` | `memorome_pages` / `memorome_log` | none after SQLite migration | `schema.sql` |
| `KODAMA_WIKI_MAINTAIN`, `wiki.maintain.session` | `KODAMA_MEMOROME_MAINTAIN`, `memorome.maintain.session` | old stream is not recreated | `queue/jetstream.go` |
| Slow Thinker | memorizer | none | [`12-cognition.md`](12-cognition.md) |
| Fast Talker | fast path | none | [`12-cognition.md`](12-cognition.md) |
| recipient / service interactant | listener | none | this glossary |
| Anima / The Ark | aenima labs / Kodama | Drive folder title "Codename The Ark" (historical) | Drive `02 - Naming/project-names.md` |
| `Isolation.source_presence` | `Isolation.memorome` | none | gears |
| `WikiPatch` / `PatchView.wiki_path` | `MemoromePatch` / `PatchView.path` | none | gears |

Out of scope (kept historical): Drive `06 - Reviews`, `docs/archive/v1-*`, Wikipedia/Wiktionary URLs, the Karpathy **LLM-wiki** prior-art citation.
