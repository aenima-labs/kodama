# Kodama — Cognition

> **Status:** Active contract
> **Last updated:** 2026-12-01

This is the architecture for how Kodama thinks, remembers, and what it puts in front of the realtime model. Each section says what is built; parts marked planned link the issue that tracks them. Do not treat planned kinds as shipped.

Related: assembler code in `backend/internal/harness/context/`, hot path in `backend/internal/harness/voice_session.go`, memorizer run in `backend/memorome/compile/` (queued and claimed by `backend/internal/app/pipeline/pipeline.go`). Memorome data contract (associations, revisions, voids): [`14-memorome.md`](14-memorome.md).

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
          compiled/kodama/listeners/<listener>/ (Kodama subject, one folder per listener)
    SQLite index (rebuildable)
```

| Layer | What it is | Latency rule |
|-------|------------|--------------|
| **Control** | Onboarding frontier, later guardrail directives | Reserved floor; never starved by richness |
| **Working memory** | Named slots assembled every turn from snapshots | Cheap, no LLM |
| **Short-term** | Live ADK session history, later compacted ([kodama#219](https://github.com/aenima-labs/kodama/issues/219)) | Drop-oldest today; must not store WM copies |
| **Long-term** | Memorome (`raw/` + `compiled/`) + SQLite FTS5/embedding indexes | Written only by the memorizer |

The fast path **reads**. It never waits on a background LLM and never writes compiled pages.

A listener turn's reply may start before the turn is dispatched: a **speculation** runs the same fast path on a fork of the ADK session while the addressing and end-of-turn gates decide, and is adopted only if exactly that text is dispatched ([`09-latency.md`](09-latency.md) "Filling the silence"). It is still the fast path, not a backthought: same tools, same working memory, one reply, history written only on adoption.

---

## 2. Working memory (shipped shape)

Working memory is a **per-turn snapshot**, not a string frozen into ADK history.

1. Collectors fill structured views (session brief, onboarding frontier, offered voids). They do not format prompt sentences.
2. `promptctx` renders those views from embedded `text/template` files on every model call: the user message at the start of the turn, and the system instruction plus the working-memory document inside the before-model callback.
3. The working-memory document is YAML (sentinel `# kodama-working-memory`) with named slots (`control`, `brief`, later `now` / `episodic` / `semantic` / `implied` / `topics`). The assembler budgets the rendered slot text (`Reserved` floors, then equal share of leftover) and truncates from the end of a slot.
4. A later model call in the same turn, including a tool loop, renders the role file and the working-memory document again. Neither string is stored in the ADK session. The next turn collects views again.
5. Session start checks the role file and records whether an onboarding frontier is active. It does not render a document just to log it.

`Assemble` receives a `Request` (role, turn text, conversation/presence/listener ids, delivered onboarding node) so future recall contributions can be conversation-conditioned. Today's collectors (session brief, onboarding) still ignore most of that.

**Today's slots:** `brief` (deterministic `compiled/synthesis/current.md` + recent turns), `control` (donor role only: the onboarding state, then the `voids` contribution below) and `semantic` (recalled pages, listener turns of a presence whose recall placement is not `tool`; §4). `recall.episodic`, `topics`, `guardrail` are not built.

**The `control` slot.** Two contributions, in this order, both donor-only; a listener session's `control` slot is empty and its floors return to the pool.

- `onboarding_state` (priority 90, floor `OnboardingReservedBudget` 1200): the frontier's one current step — node id, the tool line, known profile facts, goal, `must_cover`, skippable, the graph's `on_request` digressions. Truncated from the end, so node id and the tool line survive.
- `voids` (priority 85, floor `VoidsReservedBudget` 300, capped at `VoidsBudget` 1000 characters ≈ 250 tokens and `VoidsMaxItems` 5): the donor's open and scheduled voids ([`14-memorome.md`](14-memorome.md) §5), highest priority first, scheduled before open at equal priority, each with its node id `void.<id>`, any cue, and the template's elicitation as a way in, under one guidance line. Whole lines are packed into the budget; a void that does not fit is left out, never cut. Declined, `unknown_to_donor` and filled voids are never listed. The block is offered in the sections `onboarding/voids.yaml` names under `offer_in` (today `interview`) and always once onboarding is complete; it is left out while the donor is busy with an on-screen form or media, or while the step is an L1 instrument. Collector: `collectVoids` in `harness/context_contributions.go`, from `onboarding.Engine.OfferedVoids`; template `templates/voids.tmpl`.

Each offered void is also an `on_request` growth node. When the donor asks for one, the interviewer calls `onboarding_enter_node` (`Engine.EnterOnRequest`): the engine pushes `void.<id>` as a digression frame, the onboarding state then shows it as the current step (type `void`, goal from the title and elicitation, `must_cover` from `covers`), and `onboarding_complete_node` or `onboarding_skip_node` pops back to where the conversation was. A void entered after onboarding is complete does not reopen it (`Frontier.JourneyComplete`, `Status.Complete`). Entering and closing a void record node visits only: the void page changes through the memorizer's ordinary page writes, never from the engine.

System templates `friend`, `interviewer`, and `schema_default` are versioned in the Postgres catalog (`prompt_versions`). Operators read and add versions on the platform's Prompts page or with `kdctl prompts` (`list`, `show`, `diff`, `add`). A presence settings document cites three version numbers; deploy writes `{slug}/prompts/friend.md`, `{slug}/prompts/interviewer.md`, and `{slug}/SCHEMA.md` (`schema_default` fills `{{.DonorName}}` at write). Session start reads the role file from disk and records the settings id plus the cited prompt version. A missing pin fails session start. A `BeforeModelCallback` copies the loaded file onto `SystemInstruction` on every model call, replacing the ADK identity sentence, because the shared runners cannot bake a per-presence Instruction. `PromptRef.Version` is that catalog integer. In-flight sessions keep the body they loaded; a deploy is visible on the next session. Turn blobs cite name + version only (no prompt bodies).

Tool registry (not built, [kodama#192](https://github.com/aenima-labs/kodama/issues/192)): tools are `functiontool.New` registrations in `session.go` with schemas inferred from Go input structs in `harness/tools` (plus a one-line Description). Assembler sources are memorome path + content hash. Reconstruction cannot replay a tool schema after the Go struct changes.

---

## 3. Memory taxonomy

| System | Question | Store | How it reaches WM |
|--------|----------|-------|-------------------|
| Short-term | What are we talking about *right now*? | Compacted session history + `now` slot | Deterministic; compaction ([kodama#219](https://github.com/aenima-labs/kodama/issues/219)) would fill the hole left by drop-oldest |
| Episodic LTM | What *happened*? (dated, situated) | `compiled/events/`, `raw/transcripts/` | `recall.episodic` backthought ([kodama#202](https://github.com/aenima-labs/kodama/issues/202)) |
| Semantic LTM | What *is true*? (people, roles, values) | `compiled/entities/`, `themes/`, `voice/` | `recall.semantic` backthought (built in process: recall placement, §4.1) |
| Associative | What *brings what else to mind*? (no shared words required) | `links:` + `cues` on pages | Graph expansion inside `recall.*` (recall level 1, [`14-memorome.md`](14-memorome.md) §7) |
| Implications | What *follows* if we believe these facts/events? | `compiled/implications/` | Memorizer `ruminate` pass writes; `recall` selects for this turn |
| Voids | What is *missing or unknown*? | `compiled/voids/` | `control` slot (interviewer elicitation); cite-or-abstain for listeners |
| Procedural | How to interview / speak / stay safe | Prompts, onboarding graph, later L0 | `control` slot |

Retrieval engine stays hybrid FTS5 + cosine, fused by score ([`14-memorome.md`](14-memorome.md) §2). Typing is a **filter and packing policy** over the compiled memorome, not a second database. Planned extra legs (cue match, metadata filter, 1-hop graph expansion) are in [`14-memorome.md`](14-memorome.md); they do not add a second store.

Implications are durable compiled pages (`status: inferred`, `sources`, `links`, optional `confidence`). They are not conversation-scoped blackboard entries. Cite-or-abstain must treat them as inference, never as stated fact.

---

## 4. Recall placement and backthoughts

### 4.1 Recall placement (built 2026-11-26)

A presence chooses where memorome recall sits on a **listener's** reply path: `models.recall.mode` in its settings document (`kdctl settings set --presence <slug> recall=<mode>`). Donor sessions have no placement; the interviewer keeps its tools.

| Mode | What runs | Does the reply wait? |
|------|-----------|----------------------|
| `tool` (default) | The reply model may call `memorome_search`. Nothing is recalled for it. The shipped behaviour. | Only for the model's own tool calls |
| `wait` | Recall on the conversation up to the listener's latest words, before the model is called | Yes, for that recall |
| `background` | A recall job starts when Kodama's own reply exists as text (after the output gates, before it is stored or spoken). The next reply reads the newest finished result | Never |
| `both` | The waiting recall of `wait`, plus the newest finished background result | Only for the waiting recall |

- `recall.tool=on|off` offers or withholds `memorome_search`, `memorome_read` and `memorome_list`. Unset, they are offered in `tool` and withheld in the other modes. `cite` and `abstain` are always offered. Withholding edits each model request; the shared agent keeps its tools. The Live engine ([`21-gemini-live.md`](21-gemini-live.md)) leaves the withheld tools out of its connect-time declarations. It runs no recall placement, so a Live session without the lookup tools can ground only in the working memory it got at connect.
- `recall.neighbors=on|off` offers `memorome_neighbors`, the walk along a page's links ([`14-memorome.md`](14-memorome.md) §6), to the friend. Unset is `off`: the friend agent carries the tool and every request withholds it, so a presence that has not turned it on is offered the same tools as before. It goes with the lookup tools, because a walk returns paths and links but no page body: settings with `neighbors=on` and the lookup tools withheld are refused. The interviewer does not get it: donor sessions have no recall placement, and nothing has asked to change the interviewer's replies. The Live engine offers no walk.
- The factory friend role file follows the switches (`{{.Recall}}`, `{{.NoMemoromeTools}}`, `{{.Neighbors}}`; `prompts.RoleData`). With the defaults it renders byte for byte as before; with `neighbors=on` it lists `memorome_neighbors` among the tools. A presence pinned to an older friend version keeps telling the model to search; session start logs a warning when the tools are withheld from such a version. With `neighbors=on`, such a version does not name the walk, and the model has only the tool's description: pin the latest version to get the line.
- Recalled pages fill the `semantic` slot (`RecallReservedBudget` 1000 characters, priority below `brief` and `control`). They count as evidence for the uncited-claim gate, as a search hit does. A citation the model writes as text (`cite(path)` on its own line) binds a page only if the slot carried it or the model read it.
- Background jobs run in the agent process, one goroutine each, on a board the session keeps in memory (`harness/recall_placement.go`). A job never blocks a reply. When an older job ends after a newer one, the newer result stays the one read. `recall.max_turn_lag=N` drops a result more than N utterances old; unset, the newest finished result is read however old it is. Jobs end with the session.
- A scripted exchange (an eval's lead-in) counts as two utterances and its reply starts a job, like a spoken reply.

**Recall interface** (`internal/recall`). `Recaller.Recall(ctx, Query{PresenceID, Tail, Level, K, Slug, Reader})` returns pages (`ID`, `Path`, `Title`, `Score`, `Excerpt`). `Tail` is the end of the conversation, oldest first, each utterance marked listener or agent. Level 0 is `recall.Fused`: the FTS5 + cosine search `memorome_search` runs, over donor compiled pages, with the newest three utterances as the query, synthesis, catalog and log pages left out. Deeper levels are registered at start-up through `harness.Deps.RecallLevels`. `recall.wait_level` and `recall.background_level` pick one each. A level nothing registered gives the turn no pages and an error in its record; no other level is used in its place.

**Levels on the reply path** (`internal/app/agent/recall_levels.go`, from `memorome/search`; [`14-memorome.md`](14-memorome.md) §7). Level 1 adds the facet filters, the cue-match leg and a one-link expansion to level 0. Level 2 takes level 1's best 12 and asks the **recall reader**, one model call, which of them the reply needs: it answers `{"keep": [i, …]}`, at most K, most needed first, and any other answer fails the level (the turn records `recall reader answer: …` and gets no pages, not level 1's). The reader's model is the presence's `models.recall_reader` slot (`kdctl … recall_reader.provider=… recall_reader.model=… recall_reader.temperature=…`; each provider defaults to its fast model, Ollama to the deployment's `ollama.model`), carried on the query as `Reader`; its system prompt is the presence's deployed `recall_reader` prompt (`prompts/recall_reader.md` under `Slug`), pinned with `prompts.recall_reader` like `friend`. A waiting recall at level 2 spends the reply's time on that call, under the reply's context; a background job at level 2 has the job's 60 s and runs under the session's context. Each reader call is traced as its own span, `kodama.recall.reader`, and billed as `recall_reader`. Settings deployed before the prompt existed have no pin, and level 2 fails on them until settings that pin it are deployed (a clone pins the newest version).

**Record of every listener turn.** On the turn document (`recall`, `timing`) and, complete, on the turn's trace as the output of span `kodama.turn.record` (`GET /v1/sessions/{id}/traces`):

- `recall.mode`, `tool`; `wait`: level, `based_on_seq`, `started_at`, `finished_at`, `ms`, pages, error; `background`: `read_at`, `seq`, `used` (the job whose pages the reply got: id, level, `based_on_seq`, start, end, pages), `age_utterances` (`seq` − its `based_on_seq`; the job of the previous reply is 1 old), `still_running`, `running`, `finished` (every job that ended since the previous read); `started`: the job this reply started.
- `returned`: pages recall gave the reply; `loaded`: those working memory carried; `dropped`: those the slot budget cut. A page is named by its path.
- `timing`: `started_at` (when the VAD handed the last speech chunk over: end of speech plus the end-silence wait), `stt_ms`, `gates_ms`, `dispatch_ms`, `collect_ms`, `recall_wait_ms`, `reply_ms`, `llm_ttft_ms`, `llm_total_ms`, `output_gates_ms`, `path_ms`, speculation adopted and its head start. On the trace record only, because the turn document is stored before the reply is spoken: `first_audio_ms` (a filler included), `reply_audio_ms`, `speak_ms`, `fillers`, `interrupted`.
- An adopted speculation carries the record of its own assembly: recall ran once, when the speculation started.

**Memorizer switch.** `memorizer_jobs=off` (`kdctl … memorizer.jobs=off`) keeps a presence's sessions from the memorizer: none is published when a session ends, and the pipeline closes one the scanner finds without compiling it, then or later. For evaluation runs.

### 4.2 Backthoughts (planned)

A backthought is a background process that reviews live conversation state and writes a **thought record** a contribution can read without waiting. The recall jobs of §4.1 are the first instance, kept in process memory; what follows is the durable shape the other kinds need.

**Runtime (Go workers, not ADK workflow graphs).** Same shape as memorizer ingest: event-driven JetStream consumer + optional scanner, atomic claim, bounded timeout. A kind that needs an LLM constructs a runner internally. Backthoughts do not wait on rewriting anything as an ADK `workflowagent`.

**Blackboard.** SQLite `thoughts` keyed `(conversation_id, kind)` with `generation`, `based_on_turn_seq`, `expires_at`, `priority`, `body`, `status`. Single writer per key. Body is YAML. Not built ([kodama#201](https://github.com/aenima-labs/kodama/issues/201)): while every job runs in the agent process that holds the session, the in-memory board of §4.1 is that single writer.

**Read adapter.** A missing or stale record renders `""`. Staleness is read-side: drop when `current_seq - based_on_turn_seq > max_turn_lag`; the limit per kind is open ([kodama#194](https://github.com/aenima-labs/kodama/issues/194)).

**Kinds (isolation, independent lag and budget):**

| Kind | Scope | First consumer |
|------|-------|----------------|
| `recall.semantic` | conversation | Built in process as recall placement `background` (§4.1) |
| `recall.episodic` | conversation | After semantic, same runtime ([kodama#202](https://github.com/aenima-labs/kodama/issues/202)) |
| `topics` | listener conversation | Planned ([kodama#203](https://github.com/aenima-labs/kodama/issues/203)) |
| `guardrail` | conversation | Planned ([kodama#176](https://github.com/aenima-labs/kodama/issues/176)); also has a **control** interface (interrupt TTS, close session, arm/disarm sync safety hook) |

Do not collapse typed recall into one untyped `recall` blob. If the snapshot is not `ready`, the slot is empty. Never stall TTS.

**Control vs output.** Most kinds only write thought records. Guardrail may also invoke harness controls. The interface stays generic.

**The asynchronous guardrail window (accepted risk).** The L0 guardrail is a backthought, not a synchronous gate on every turn, so that safety checks add no latency to ordinary turns. The cost is a window: an S0 reply (crisis, child safety) could be generated, and spoken, before the monitor reacts, at least on the first flagged turn of a conversation. That is the trade-off, not a bug. The design bounds it four ways:

1. Keep monitor lag (event to flag) small and measure it; `guardrail`'s `max_turn_lag` is 0, so a stale warning is dropped, never spoken as current.
2. A hybrid synchronous hook: once a conversation's severity crosses a threshold, a light synchronous check is armed on that conversation's hot path only, so only conversations already escalating pay for it.
3. On S0, in-flight TTS and streaming output stop at once instead of finishing the utterance.
4. Every flag, false negative and near miss goes to a flag-event log for Ethics Council audit.

Today's synchronous parts are the input and output guardrails (KDL-04 crisis keywords, the KDL-01 advice classifier with warn-then-flag, the uncited-claim and greeting classifiers).

`recall.*` and `topics` exist in part to surface **dark matter of memory** — compiled or raw content that no explicit `memorome_search` would find, recalled from the current conversation's **ambience** (proactive recall). See [`13-glossary.md`](13-glossary.md).

---

## 5. Memorizer (sole LLM writer of the compiled memorome)

The memorizer is the only **LLM** process that writes `compiled/` (and `raw/transcripts/` as the immutable ingest input). Backthoughts do not.

**Mechanical exception:** deterministic renders of structured stores are written by the onboarding engine, not the memorizer, and the memorizer must not overwrite their typed fields:

- `compiled/voice/persona-spec.md` — L1 instrument scores (`WritePersonaSpecFile`)
- `compiled/voice/identity.md` — `profile: true` onboarding facts (`WriteIdentityFile`)

| Pass | Status | Job |
|------|--------|-----|
| `ingest` | Shipped | Transcript → the matching compiled subject (donation → donor compiled; interaction → that listener's `compiled/kodama/listeners/<listener>/` only); rewrite that subject's `synthesis/current.md`; engine refreshes that subject's `index.md` |
| `ruminate` | Not started | When enough evidence exists, write `compiled/implications/` (inferred, sourced). Presence-scoped; may run after ingest and on a slow periodic scanner |
| `synthesize` | Not started | Narrative coherence (`life-overview.md`), recency/importance tags |
| `lint` | Not started ([kodama#223](https://github.com/aenima-labs/kodama/issues/223)) | Contradictions (revision candidates), orphans → voids, frontmatter (`links` / `revisions` / `status`); `open-questions.md` |
| `exemplars` | Not started | Verbatim quotes |
| `index` | Shipped | Deterministic catalog hygiene (`memorome.RefreshCatalog`) after ingest |

Rumination is **not** a backthought. It is presence-scoped, durable, and slow. The conversation-scoped piece is whichever recall kind selects implication pages for *this* turn.

Ingest remains dual-path: `memorome.maintain.session` JetStream consumer + scanner backstop, claimed on `sessions.maintained_at`. Future passes serialize per presence.

---

## 6. Synchronization

- Fast path never awaits a backthought or memorizer pass. Recall placement `wait` and `both` make the reply wait for one recall on the reply path, by the presence's choice; a background job is never awaited.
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
- Thought-record bodies (when the blackboard lands)
- Onboarding graph / instruments (already YAML)

Keep JSON only where a foreign contract requires it:

- HTTP REST (OpenAPI + Flutter clients)
- LiveKit data-channel events (Flutter already parses JSON)
- Third-party APIs (OpenAI, Anthropic, Ollama, ElevenLabs)
- LLM tool/function-call schemas (JSON Schema)

Do not introduce a second JSON document format for new internal state.

---

## 8. Budget

Operational floors (`control`, later `guardrail`) outrank optional richness (`brief`, recall excerpts, topics). Guardrail at high severity may shrink retrieval slots rather than compete as an equal peer.

Floors today: `brief` 600, `control` onboarding state 1200, `control` voids 300, `semantic` recall 1000 — 3100 of `TurnAssemblerBudget` 3200. Numeric split among `recall.*` / `topics` / `guardrail` is still open ([kodama#182](https://github.com/aenima-labs/kodama/issues/182)); do not add a floor that cannot fit in the 3200 without revisiting this table.

---

## 9. What is not this document

- L0 severity decay, cadence, 24h override scope: open decisions [kodama#184](https://github.com/aenima-labs/kodama/issues/184), [kodama#183](https://github.com/aenima-labs/kodama/issues/183), [kodama#185](https://github.com/aenima-labs/kodama/issues/185).
- Per-kind `max_turn_lag`: [kodama#194](https://github.com/aenima-labs/kodama/issues/194).
- Embedding-model mixing: one model per environment, recorded per vector ([`14-memorome.md`](14-memorome.md) §6).
- ADK compaction / isolation scopes: [kodama#219](https://github.com/aenima-labs/kodama/issues/219), [kodama#214](https://github.com/aenima-labs/kodama/issues/214) (STM quality, not the blackboard).
- Associations, revisions, voids (data contract): [`14-memorome.md`](14-memorome.md); its open decisions are [kodama#137](https://github.com/aenima-labs/kodama/issues/137), [kodama#180](https://github.com/aenima-labs/kodama/issues/180), [kodama#181](https://github.com/aenima-labs/kodama/issues/181).
