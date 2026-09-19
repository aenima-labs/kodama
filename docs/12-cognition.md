# Kodama — Cognition

> **Status:** Active contract
> **Last updated:** 2026-09-19

This is the architecture for how Kodama thinks, remembers, and what it puts in front of the realtime model. Implementation status is called out per section; do not treat planned kinds as shipped.

Related: assembler code in `backend/internal/harness/context/`, hot path in `backend/internal/harness/voice_session.go`, memorizer ingest in `backend/internal/app/pipeline/pipeline.go`, workstreams in [`11-worklog.md`](11-worklog.md). Memorome data contract (associations, revisions, voids): [`14-memorome.md`](14-memorome.md).

---

## 1. Layers

```
fast path (VoiceSession.processTurn)
  persist turn → assemble working memory (cheap reads) → LLM → TTS
  publish turn event
        │
        ▼
  backthoughts (parallel, never awaited)
    recall.episodic / recall.semantic / topics / guardrail
        │ snapshots
        ▼
  thought blackboard  ──read──►  assembler → ephemeral WM block
        ▲
        │
  rumination (memorizer pass, presence-scoped)
        │ writes
        ▼
  L3 compiled memorome (sole writer: memorizer)
    raw/  compiled/ (donor: entities events themes voice implications voids synthesis)
          compiled/kodama/ (Kodama subject: same inner taxonomy, from listener transcripts)
    SQLite index (rebuildable)
```

| Layer | What it is | Latency rule |
|-------|------------|--------------|
| **Control** | Onboarding frontier, later guardrail directives | Reserved floor; never starved by richness |
| **Working memory** | Named slots assembled every turn from snapshots | Cheap, no LLM |
| **Short-term** | Live ADK session history, later compacted (W-002) | Drop-oldest today; must not store WM copies |
| **Long-term** | Memorome (`raw/` + `compiled/`) + SQLite FTS5/embedding indexes | Written only by the memorizer |

The fast path **reads**. It never waits on a background LLM and never writes compiled pages.

---

## 2. Working memory (shipped shape)

Working memory is a **per-turn snapshot**, not a string frozen into ADK history.

1. `promptctx.Assembler` merges independent `Contribution`s under a character budget (`Reserved` floors, then equal share of leftover).
2. Each contribution declares a **slot** (`control`, `brief`, later `now` / `episodic` / `semantic` / `implied` / `topics`).
3. The assembler emits a YAML document (sentinel `# kodama-working-memory`) so slots stay named as more recall kinds appear.
4. A `BeforeModelCallback` injects that document into the *outgoing* LLM request (after history trim) and does **not** append it to the ADK session. User text stored in history stays the user's text.
5. Session start is the same path with empty `TurnText`. There is no second, frozen brief.

`Contribution.Render` must stay cheap and non-blocking. An LLM-driven process is a **backthought** (or a memorizer pass), never a contribution.

`Assemble` receives a `Request` (role, turn text, conversation/presence/listener ids, delivered onboarding node) so future recall contributions can be conversation-conditioned. Today's contributions (session brief, onboarding) still ignore most of that.

**Today's slots:** `brief` (deterministic `compiled/synthesis/current.md` + recent turns) and `control` (onboarding state, donor role only). `recall.*`, `topics`, `guardrail` are not built.

Prompt registry: SQLite `prompts` is the source of truth (name + integer version, PK `(name, version)`). `OpenSQLite` seeds factory v1 with `INSERT OR IGNORE` from the go:embed of `internal/data/prompts/{friend,interviewer,schema_default}.md`. Existing DBs keep operator versions `>= 2`; embed edits after v1 exists do not insert a new row. `SessionHandler` loads `Latest("interviewer")` / `Latest("friend")` at init; `llm.request` pins `{name, version:"1", part:"system"}` (decimal string of the integer). Bodies never enter `session_turns`. `GET /v1/prompts` (eval or admin token) lists versions or returns a body; `POST /v1/admin/prompts` inserts `MAX(version)+1` (same body returns the current latest). `prompts.file_sync: true` dumps latest `{name}.md` into `<dir(database.path)>/prompts/` at startup for review; the files are not read back. Tool schemas stay inferred from Go structs in `harness/tools` — not in this table.

TODO: Tool registry. Turn blobs cite tool **names** only; they must not store JSON Schema. Assembler sources are memorome path + content hash. That cannot replay a tool schema after the Go struct changes. A registry of immutable named tool declarations would let reconstruction resolve `memorome_search@<version>`.

---

## 3. Memory taxonomy

| System | Question | Store | How it reaches WM |
|--------|----------|-------|-------------------|
| Short-term | What are we talking about *right now*? | Compacted session history + `now` slot | Deterministic; W-002 compaction fills the hole left by drop-oldest |
| Episodic LTM | What *happened*? (dated, situated) | `compiled/events/`, `raw/transcripts/` | `recall.episodic` backthought (W-003) |
| Semantic LTM | What *is true*? (people, roles, values) | `compiled/entities/`, `themes/`, `voice/` | `recall.semantic` backthought (W-003) |
| Associative | What *brings what else to mind*? (no shared words required) | `links:` + `cues` on pages | Graph expansion inside `recall.*` (W-009) |
| Implications | What *follows* if we believe these facts/events? | `compiled/implications/` | Memorizer `ruminate` pass writes; `recall` selects for this turn |
| Voids | What is *missing or unknown*? | `compiled/voids/` | `control` slot (interviewer elicitation); cite-or-abstain for listeners |
| Procedural | How to interview / speak / stay safe | Prompts, onboarding graph, later L0 | `control` slot |

Retrieval engine stays hybrid FTS5 + cosine RRF. Typing is a **filter and packing policy** over the compiled memorome, not a second database. Planned extra legs (cue match, metadata filter, 1-hop graph expansion) are in [`14-memorome.md`](14-memorome.md); they do not add a second store.

Implications are durable compiled pages (`status: inferred`, `sources`, `links`, optional `confidence`). They are not conversation-scoped blackboard entries. Cite-or-abstain must treat them as inference, never as stated fact.

---

## 4. Backthoughts (planned — W-003)

A backthought is a background process that reviews live conversation state and writes a **thought record** a contribution can read without waiting.

**Runtime (Go workers, not ADK workflow graphs).** Same shape as memorizer ingest: event-driven JetStream consumer + optional scanner, atomic claim, bounded timeout. A kind that needs an LLM constructs a runner internally. W-003 is **not** blocked on rewriting anything as `workflowagent`.

**Blackboard.** SQLite `thoughts` keyed `(conversation_id, kind)` with `generation`, `based_on_turn_seq`, `expires_at`, `priority`, `body`, `status`. Single writer per key. Body is YAML.

**Read adapter.** `thoughtContribution` reads the latest ready record. Missing or stale → `""`. Staleness is read-side: drop when `current_seq - based_on_turn_seq > max_turn_lag` (OD-008).

**Kinds (isolation, independent lag and budget):**

| Kind | Scope | First consumer |
|------|-------|----------------|
| `recall.semantic` | conversation | W-003 — ranked entity/theme excerpts |
| `recall.episodic` | conversation | After semantic, same runtime |
| `topics` | listener conversation | Phase 7 |
| `guardrail` | conversation | Phase 4, after 4.6; also has a **control** interface (interrupt TTS, close session, arm/disarm sync safety hook) |

Do not collapse typed recall into one untyped `recall` blob. Prefetch during the user's speaking turn when possible; if the snapshot is not `ready`, the slot is empty. Never stall TTS.

**Control vs output.** Most kinds only write thought records. Guardrail may also invoke harness controls. The interface stays generic.

`recall.*` and `topics` exist in part to surface **dark matter of memory** — compiled or raw content that no explicit `memorome_search` would find, recalled from the current conversation's **ambience** (proactive recall). See [`13-glossary.md`](13-glossary.md).

---

## 5. Memorizer (sole LLM writer of the compiled memorome)

The memorizer is the only **LLM** process that writes `compiled/` (and `raw/transcripts/` as the immutable ingest input). Backthoughts do not.

**Mechanical exception:** deterministic renders of structured stores are written by the onboarding engine, not the memorizer, and the memorizer must not overwrite their typed fields:

- `compiled/voice/persona-spec.md` — L1 instrument scores (`WritePersonaSpecFile`)
- `compiled/voice/identity.md` — `profile: true` onboarding facts (`WriteIdentityFile`)

| Pass | Status | Job |
|------|--------|-----|
| `ingest` | Shipped | Transcript → the matching compiled subject (donation → donor compiled; interaction → `compiled/kodama/` only); rewrite that subject's `synthesis/current.md` |
| `ruminate` | Not started | When enough evidence exists, write `compiled/implications/` (inferred, sourced). Presence-scoped; may run after ingest and on a slow periodic scanner |
| `synthesize` | Not started | Narrative coherence (`life-overview.md`), recency/importance tags |
| `lint` | Not started (W-004) | Contradictions (revision candidates), orphans → voids, frontmatter (`links` / `revisions` / `status`); `open-questions.md` |
| `exemplars` / `index` | Not started | Verbatim quotes; index hygiene |

Rumination is **not** a backthought. It is presence-scoped, durable, and slow. The conversation-scoped piece is whichever recall kind selects implication pages for *this* turn.

Ingest remains dual-path: `memorome.maintain.session` JetStream consumer + scanner backstop, claimed on `sessions.maintained_at`. Future passes serialize per presence.

---

## 6. Synchronization

- Fast path never awaits a backthought or memorizer pass.
- Single writer per `(conversation_id, kind)` on the blackboard.
- Only the memorizer writes LLM-authored compiled markdown. Mechanical identity / persona-spec renders are engine-owned.
- Cancellation of in-flight rumination/recall is best-effort; the next snapshot replaces the last.
- Prompt-cache discipline: stable system instruction; churning WM tail injected per request; history is conversation, not accumulated briefs.

---

## 7. Serialization (YAML)

When Kodama serializes **its own** documents, prefer YAML:

- Compiled page frontmatter (already YAML; `links:` / `revisions:` — [`14-memorome.md`](14-memorome.md))
- Config (`config/*.yaml`)
- Working-memory snapshot presented to the model
- Thought-record bodies (when W-003 lands)
- Onboarding graph / instruments (already YAML)

Keep JSON only where a foreign contract requires it:

- HTTP REST (OpenAPI + Flutter clients)
- LiveKit data-channel events (Flutter already parses JSON)
- Third-party APIs (OpenAI, Anthropic, Ollama, ElevenLabs)
- LLM tool/function-call schemas (JSON Schema)

Do not introduce a second JSON document format for new internal state.

---

## 8. Budget (OD-009)

Operational floors (`control`, later `guardrail`) outrank optional richness (`brief`, recall excerpts, topics). Guardrail at high severity may shrink retrieval slots rather than compete as an equal peer.

Numeric split among `recall.*` / `topics` / `guardrail` is still open. Defaults land with the first extra contribution; do not add a third reserved floor that cannot fit in `turnAssemblerBudget` (3200) without revisiting the table.

---

## 9. What is not this document

- L0 severity decay, cadence, 24h override scope: OD-005, OD-006, OD-007.
- Per-kind `max_turn_lag`: OD-008.
- Embedding-model mixing: OD-004.
- ADK compaction / isolation scopes: W-002 (STM quality, not the blackboard).
- Associations, revisions, voids (data contract): [`14-memorome.md`](14-memorome.md); OD-012–015.
