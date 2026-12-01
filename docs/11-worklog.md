# Kodama — Worklog

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-01
> **Version:** 2.17

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 2.17    | 2026-12-01 | Anton  | W-009: `memorome_neighbors` is registered in the friend's tools, offered per presence with `recall.neighbors=on` (default `off`). `cmd/agent-worker` is deleted (it lagged `cmd/kodama`, and only its own Dockerfile built it); the Live engine withholds the lookup tools the recall settings withhold. |
| 2.16    | 2026-12-01 | Anton  | W-009 contradiction queue: two donor claims that cannot both be true become a `contradiction` void, filed at ingest or by a scheduled contradiction pass, offered to the donor interviewer through the `voids` contribution and closed by the memorizer from the answer. |
| 2.15    | 2026-11-29 | Anton  | W-009 ingest rules enforced: no silent overwrite of a donor page (a changed claim needs a `revisions:` entry, decided on words), and a listener-mode `abstain` files a `listener_miss` void in that listener's own folder. OD-015 closed. |
| 2.14    | 2026-12-01 | Anton  | W-009 phase 6 voids in the engine: template voids scaffolded from `onboarding/voids.yaml` at presence create and fixture seed, a `voids` contribution in the interviewer's `control` slot, `on_request` growth nodes with `onboarding_enter_node`. |
| 2.13    | 2026-11-29 | Anton  | W-009: recall level 2 has a real reader, one model call with its own slot `models.recall_reader` and versioned prompt `recall_reader`; levels 1 and 2 are offered on the reply path; each reader call is traced as its own span and billed as `recall_reader`; `recall_reader.temperature`; `recall-bench --reader model`. |
| 2.12    | 2026-11-26 | Anton  | W-009 phase 2 built: derived tables, cue seed, importance-weighted expansion, `memorome_neighbors`, superseded/validity filters, recall levels 0–2 and their benchmark. The store scales to a few thousand pages: cached cosine matrix, embedding provenance with re-embed, snapshots between stacks, `aina-full`. |
| 2.11    | 2026-11-26 | Anton  | W-003: recall placement per presence (`recall=tool|wait|background|both`), one recall interface with levels, background recall jobs in process, a recall and timing record per listener turn, `memorizer_jobs=off` for evaluation runs, `evals/recall/` on the new setting. Durable blackboard still to do. |
| 2.10    | 2026-11-02 | Anton  | W-019: the final demo's gaps — passkey sign-in with named listeners, one Kodama memory per listener, a KDL-01 classifier with warn-then-flag, the platform in the brand, and the demo scripted against hosted dev. Folds in the 29 Sep re-baseline on Tech & Product Roadmap v3.0 (lanes `OPS` `COR` `DON` `LIS` `EVF` `EVP` `DOC`, milestones `TP1`–`TP7`). |
| 2.9     | 2026-10-05 | Anton  | Shared donor/listener session in `kodama_core`. Hosted listener web signs in with the same QR handoff as donor, minting a listener-role device token. Listener icon tree is gold leaf. |
| 2.8     | 2026-09-25 | Anton  | W-017: versioned presence settings documents (models + prompt citations, one active deploy). |
| 2.7     | 2026-09-23 | Anton  | W-016: presence-scoped prompt registry (Postgres versions, presence pins, on-disk markdown). |
| 2.6     | 2026-09-23 | Anton  | W-015: admin `/traces` session list and 2-pane inspector. |
| 2.5     | 2026-09-23 | Anton  | W-014: Kodama OTEL span names and `kodama.*` attrs; Take by turn subtree; `conversations.turn_id`. |
| 2.4     | 2026-09-22 | Anton  | W-013: SpanDump rows in `session_traces` (same SQLite file); session blob omits `otel`; gears session graders ignore empty traces. |
| 2.3     | 2026-09-15 | Anton  | Restored donor right-edge pane-shell (A1 un-shelved): rail navigation, Cinzel titles, transcript as a main page; donor still uses local UI copies rather than `kodama_core`. |
| 2.2     | 2026-09-15 | Anton  | W-012 A1–A7: shelve pane-shell; one hosted URL (`dev.api.kodama.house`); OpenAI embedder + retryable memorizer ingest; de-Einsteinise L2 text; L1 form-primary voice; hosted latency baseline (sentence-chunk TTS no-go). |
| 2.1     | 2026-09-15 | Anton  | Roadmap v2.0: swimlanes replace the 8-phase table; W-012 Patient-0 sprint is the active workstream. |
| 2.0     | 2026-09-14 | Anton  | W-010: Kodama platform — Postgres catalog, `kodama-platform` Cloud Run (Flutter web desk + Google OAuth), invites/NFC on the catalog, gears eval runs with run log + compare. Glossary v1.3 (apps and services, presence), component diagram (`inv docs.architecture`). |
| 1.10    | 2026-09-10 | Anton  | W-011: turn pipeline traces (OTEL GenAI spans, template name+version on the SQLite blob, system instruction on the Ollama/Anthropic wire). |
| 1.9     | 2026-09-10 | Anton  | Kodama compiled subject (`compiled/kodama/`): listener-conversation memory sharing donor architecture; search/ingest isolation. OD-016 closed. [`14-memorome.md`](14-memorome.md) v1.1. |
| 1.8     | 2026-09-09 | Anton  | W-009: memorome associations, compact revisions, coverage voids (design + SCHEMA.md; no Go). Data contract [`14-memorome.md`](14-memorome.md). OD-012–015. |
| 1.7     | 2026-09-09 | Anton  | W-008: memorome glossary and full rename of the wiki family (on-disk `compiled/`, SQLite, NATS, tools). |
| 1.6     | 2026-09-02 | Anton  | W-005 extension: native ask-node forms + immediate identity persistence (`compiled/voice/identity.md`, display_name, WM `known:`). |
| 1.5     | 2026-08-31 | Anton  | Cognition contract (`docs/12-cognition.md`) restored. Working memory is rebuilt every turn and injected via `BeforeModelCallback` (YAML slots); not frozen into ADK history. W-003 no longer blocked on ADK workflow graphs. YAML is the default for Kodama-owned documents. |
| 1.4     | 2026-08-17 | Anton  | W-005: L1 questionnaire REST + donor status/form UI + Persona Spec write. Phase 5 form path is working; L2 interview remains Phase 6. |
| 1.3     | 2026-08-13 | Anton  | Doc truth-up + cognition architecture (`docs/12-cognition.md`). Fast-Talker/Slow-Thinker replaced by fast path / backthoughts / memorizer. `ProfileSettings.Thinker` renamed to `Memorizer` (old JSON key still accepted). Added W-003 (backthought runtime, Phase 4.6) and W-004 (memorizer passes + SCHEMA.md enforcement). Product Roadmap bumped to v1.6. |
| 1.2     | 2026-08-13 | Anton  | Recorded live `onboarding.progress` (harness data-channel + donor activity-log consumer) against Phase 5; the dedicated status screen remains deferred. Product Roadmap bumped to v1.5 to match. |
| 1.1     | 2026-08-13 | Anton  | Recorded W-002 (Harness on ADK v2 / Phase 4.5) as the next harness workstream after the mechanical `adk-go` v2.2.0 bump: compaction, isolation scopes, then workflow graphs. |
| 1.0     | 2026-08-05 | Anton  | Initial version. Starts tracking the donor onboarding graph + context assembler workstream against the [Product Roadmap](../../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/archive/2026-07-21_Kodama_Product_Roadmap_v1.9.md), records the roadmap re-sequencing decision, and lists the deferred app/web/QR/auth work so it isn't lost between sessions. |

---

## Purpose

`docs/06-mvp-scope.md` tracks the honest working/not-working split; `docs/05-open-decisions.md` tracks unresolved architectural questions; `docs/12-cognition.md` is the cognition architecture; [`14-memorome.md`](14-memorome.md) is the memorome data contract. This document tracks **progress against the Tech & Product Roadmap** over time: one section per active workstream, tagged with lane, status, and files. Update it as work lands — this is a living log, not a spec.

Authoritative plan: [Kodama Tech & Product Roadmap v3.0](../../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/2026-09-29_Kodama_TechProduct_Roadmap_v3.md) (Drive) and the `Tech & Product` tab of the [90-day Gantt](https://docs.google.com/spreadsheets/d/1p8ojVHkb1oZTQP3x6ozWYnZrcgsDPRX3wpt0KH5kmIA/edit?gid=20260915#gid=20260915). Superseded plans (v2.0, v1.9): same Drive folder, `archive/`.

---

## Lane and milestone status

Status as of 2026-09-29. Item refs (OPS1, COR2, …) are the roadmap v3 §6 items.

| Lane | Name | Status |
|------|------|--------|
| `OPS` | Hosting and delivery | Deploys skipped since 28 Sep (CI red: spelling + admin lint). One hosted env, `dev.api.kodama.house`; dead Prod chip still in the apps. Next: OPS1, OPS2. |
| `COR` | Core platform | Voice loop on hosted (P50 ≈ 3.3 s), onboarding graph, WM, cite-or-abstain, memorizer ingest. Hosted hybrid search not verified; eval text turns empty on hosted; safety is a keyword gate. Next: COR1, COR2. |
| `DON` | Donor app | v1.2 on TestFlight (22 Sep): pane shell, onboarding, L1 form, memorome browser, transcript. Two themes, runtime fonts, no production mode. Next: DON1. |
| `LIS` | Listener app | Thin shell; last TestFlight 13 Aug. No live transcript; own API client; Aenima theme. Next: LIS1. |
| `EVF` | Evaluation framework | Runner, Kodama HTTP adapter, `gears-run` job, job server for the platform. Case view is raw JSON. Next: EVF1. |
| `EVP` | Evaluation packs and results | `grounding` 1/10 ever passed (15 Sep, hosted); `safety` never run; no KDL-10 case. Next: EVP1 after COR2. |
| `DOC` | Architecture and demo | Roadmap v3.0 + Gantt + repo docs aligned (DOC1, 29 Sep). Engineering component diagram only. |

| Milestone | Target | Status |
|-----------|--------|--------|
| TP1 Platform green | Fri 9 Oct 2026 (W2) | **Active — W-018** |
| TP2 Apps demo-ready (TestFlight) | Fri 23 Oct 2026 (W4) | Planned |
| TP3 Evals green with results | Fri 6 Nov 2026 (W6) | Planned |
| TP4 Demo freeze | Fri 13 Nov 2026 (W7) | Planned |
| TP5 Slush 2026 | Tue 17 Nov 2026 (W8) | Planned |
| TP6 Go / no-go | Fri 4 Dec 2026 (W10) | Planned |
| TP7 Patient 0 | Wed 16 Dec 2026 (W12) | Only if TP6 is go |

---

## Terminology (recorded 2026-08-13)

| Old | New | Code |
|-----|-----|------|
| Fast Talker | Fast path (realtime reasoning slot) | `VoiceSession.processTurn` |
| Slow Thinker (wiki job) | Memorizer | `memorizerIngest`, `ProfileSettings.Memorizer` |
| Slow Thinker prefetcher | `recall.semantic` / `recall.episodic` backthoughts | `recall.semantic` built in process as recall placement (W-003, 2026-11-26); `recall.episodic` not built |
| Listener thought preparation | `topics` backthought | Not built (Phase 7) |
| Guardrail monitor / background thinker | `guardrail` backthought | Not built (Phase 4, after W-003) |
| `provider.ProfileSettings.Thinker` | `Memorizer` | JSON key `memorizer`; `thinker` still accepted on read |
| wiki / `wiki/` / `wiki_search` | memorome / `compiled/` / `memorome_*` | W-008; glossary [`13-glossary.md`](13-glossary.md) |

**Kept historical (W-008):** NATS durable consumer `maintainer`; HTTP `/v1/wikis/...` aliases until the next TestFlight. `KODAMA_WIKI_ROOT` env fallback with a startup warning for one release.

Architecture: [`docs/12-cognition.md`](12-cognition.md). Memorome data: [`14-memorome.md`](14-memorome.md). Roadmap: Drive Tech & Product Roadmap **v3.0**.

**Planning vocabulary (recorded 2026-09-29).** Entries before W-018 cite the superseded plans: "Phase N" (roadmap v1.x), "Horizon A/B/C", swimlanes S1–S9 and milestones M0–M4 (roadmap v2.0). They stay as written for history. From W-018 on, entries use lanes `OPS` `COR` `DON` `LIS` `EVF` `EVP` `DOC` and milestones `TP1`–`TP7`. "S0/S1/S2" now only ever means a KDL severity.

---

## Active workstreams

### W-018 — Slush 2026 demo

- **Roadmap:** Tech & Product Roadmap v3.0 §6. All lanes. Exit: **TP5** (Tue 17 Nov 2026) — the five-part investor demo at Slush: donor app, listener app, evaluation framework, evaluation packs and results, architecture overview.
- **Status:** Active (started 2026-09-29). DOC1 done.
- **Critical chain:** OPS1 (sync + green CI) → COR1 / COR2 (hosted search, eval replies) → TP1 (9 Oct) → DON / LIS production builds → TP2 (23 Oct) and EVF / EVP green runs → TP3 (6 Nov) → DOC2–DOC4 → TP4 demo freeze (13 Nov) → TP5.
- **Carried over from W-012:** A8 → DON1 · A9 → DON2, LIS3, OPS2 · A10 → LIS1, LIS2 · A11 → DON3 · A12 → LIS3 · A13 → OPS3 (restore drill → PS1) · A14 → DOC4 (non-founder rehearsal → PS1) · A15 → COR2, EVP1 · A16 → COR3 · A17 → OPS4 (session-day runbook → PS1).
- **After Slush, only if TP6 is go:** PS1 Patient-0 preparation and TP7 Patient 0 (16 Dec). 2027 items Y1–Y7 (guardrail monitor v1, invites in the family apps, pilot captures, memorome depth, voice/harness, gears open source, later).
- **Not in this workstream:** everything in roadmap v3 §7.

### W-012 — Patient-0 sprint (Horizon A)

- **Roadmap:** Horizon A of v2.0. Swimlanes S1–S8. Exit: **M0** (6 Oct 2026) — first hosted session with an external donor and a listener.
- **Status:** **Closed 2026-09-29.** A1–A7 landed 2026-09-15 (A3/A4 hosted verification carried into COR1). Patient 0 moved after Slush and made conditional (roadmap v3 TP7); A8–A17 mapped into W-018 above.
- **Week 1 (A1–A7) landed:**
  - **A1 restored** — right-edge pane-shell is wired again (`donor_pane_shell.dart`, `donor_pane.dart`, transcript + listening pages). Cinzel all-caps titles. Overlay auto-opens the matching pane. Hub deleted; donor session UI (lock, presence, listen, activity models) comes from `kodama_core`. Model settings and pair-browser use `KodamaOnboardingScaffold`.
  - **A2** — Patient-0 URL is `https://dev.api.kodama.house` (`api.kodama.house` is NXDOMAIN). Apps keep the debug Prod chip (A9 hides it). Laptop-against-hosted: `uv run inv donor.run --hosted` / `listener.run --hosted` (no `dev.up`). Docs: `10-gcp-setup.md`, `06-mvp-scope.md`.
  - **A3** — `embed_provider` / OpenAI `text-embedding-3-small` on GCP; Ollama local. Factory used by pipeline + agent. OD-004 updated. Backfill scanner republishes `embedding IS NULL`. **Not verified on Cloud Run** — needs image deploy + `terraform apply` for `KODAMA_MODELS__EMBED_PROVIDER`.
  - **A4** — runner/slug failure returns `err` so `releaseSessionClaim` fires; memorizer upsert publishes embed jobs. `TestMemorizerIngest_MissingSlugReleasesClaim`.
  - **A5** — L2 spoken `text` de-Einsteinised (q04, q08, q12, q45, q46); ids/modules kept. Notes may still mention Albert (not injected).
  - **A6** — L1 instrument form is primary: no item inject on speak-first/idle or while `questionnaire.focus`; interviewer prompt yields to the slider.
  - **A7** — hosted P50 `total_ms` ≈ 3.3 s (n=22). Sentence-chunk TTS **no-go** (TTS P50 ≈ 0.5 s). `docs/09-latency.md`.
- **Explicitly deferred:** RTP track, W-002, W-003, W-004 remainder, W-009 engine, invite redeem/NFC, donor web/QR, offline, gears phases 2–6, sibling L0/onboarding repos, hardware, voice cloning, A8–A17.
- **Hosted verify (Anton):** `uv run inv deploy.apply` then `uv run inv deploy.build && uv run inv deploy.run --env=dev` (or GitHub Deploy). Confirm embed jobs Ack and `memorome_search` is not “BM25 only”. One-shot re-embed: the backfill scanner republishes NULL BLOBs; no extra command unless a presence must be forced immediately.

### W-001 — Donor onboarding graph + harness context assembler

- **Roadmap phases:** Pulls the context-assembler half of Phase 4 forward (ahead of the guardrail monitor) and starts Phase 5 (donor onboarding state machine).
- **Status:** Engine and assembler landed. Remaining W-001 deferrals are Flutter web / QR / auth and the L2 guided interview (Phase 6). Mobile questionnaire UI moved to W-005 and shipped.
- **What:** A declarative, statically-validated onboarding graph (`kodama/onboarding/`) driving the donor's `introduction` → `questionnaire` (L1) → `interview` (L2) journey, executed by a new engine (`backend/internal/onboarding/`) and injected into the agent's prompt each turn by a new harness context assembler (`backend/internal/harness/context/`). Traversal (node visits, time per stage, facts recorded) is persisted as first-class SQLite rows, not reconstructed from logs.
- **Re-sequencing decision (recorded here per the roadmap's own change-control convention, since the roadmap doc itself is Drive-hosted and change-controlled separately):** the roadmap's Phase 4 bundles the context assembler together with the guardrail monitor v1, because the monitor's warnings are meant to be the first real consumer of the assembler. We deliberately split that: onboarding needs the assembler as much as the monitor does (to inject "you are at stage X, ask about Y" per turn), and onboarding was already next in line as Phase 5. Building the assembler now, generic from day one, and feeding it from *two* contributions (the existing session brief, migrated in place, plus the new onboarding-state contribution) de-risks the interface before the monitor becomes its third consumer, rather than co-designing the interface and the monitor's severity-state machine at the same time. The guardrail monitor itself (severity decay, sync safety hook, S0 escalation, flag-event log) remains fully deferred to when Phase 4 is picked back up — and now additionally depends on W-003, because it is a backthought, not an inline contribution.
- **Why now:** unblocks a real donor-facing conversation flow (the current interviewer prompt has no notion of stages, consent, or a safety contact) and is a prerequisite for the L1/L2 voice flows in Phase 5/6.
- **Source content landed:** the L0 guardrail spec, L1 instrument overview, L2 Wisdom Protocol (50 questions), and the "Albert" L1 fixture were previously Google-Docs-only. Exported to [docs/reference/](reference/) on 2026-08-05 so they're versioned and diffable; see that folder's per-file headers for source doc ids and the L0-link fix applied to the roadmap itself.
- **Key files:**
  - `kodama/onboarding/` — YAML graph + instrument + module definitions (data, not code).
  - `kodama/backend/internal/onboarding/` — loader, validator, frontier engine.
  - `kodama/backend/internal/harness/context/` — the `Contribution`/`Assembler` interface; [brief.go](../backend/internal/harness/brief.go) migrates onto it.
  - `kodama/backend/internal/data/schema.sql` — new `onboarding_*` and `questionnaire_responses` tables.
  - `kodama/apps/donor/lib/screen/donor_screen.dart` — stores `onboarding.progress` on session state; self-portrait status/form is W-005.
- **Landed on the live-progress path (2026-08-13):** the harness emits `onboarding.progress` after every donor-role turn (`publishOnboardingProgress` in `voice_session.go`); W-005 consumes it on the status screen and still logs section/node in the debug activity view.
- **Explicitly deferred out of this workstream** (see "Deferred / designed-not-built" below): Flutter web target, QR/deep-link handoff, device-pairing auth, the L2 modules as an actual guided voice flow (only the question bank + reference content lands now), and the guardrail monitor.

### W-002 — Harness on ADK v2 (compaction, isolation, workflow graphs)

- **Roadmap phases:** Phase 4.5. Unblocks longer Phase 5/6 sessions and a graph-shaped memorizer. Sequenced before picking the Phase 4 guardrail monitor back up, and before W-003 because item 3 decides whether a backthought is an ADK workflow graph.
- **Status:** Not started; the mechanical `google.golang.org/adk/v2` v2.2.0 bump has landed (no local fork).
- **What, in this order:**
  1. Replace drop-oldest history trim (`backend/internal/harness/history_trim.go`) with adk-go v2 framework compaction/summarization so long L1/L2 sessions keep a usable summary instead of a hole.
  2. Set interviewer/friend `LlmAgent` modes and `IsolationScope` so donor-interview history cannot leak into a listener prompt via adk session replay; memorizer as `Task`/`SingleTurn`.
  3. Rewriting onboarding / memorizer as an adk-go workflow graph. Memorizer ingest first (`backend/internal/app/pipeline/pipeline.go`). Onboarding YAML engine only after W-001 has shipped — keep YAML as the content source, switch the runtime to `workflowagent`.
- **Why next:** the v2 bump is mechanical; these three are why v2 exists for Kodama, and they should land before more Phase 5/6 conversation length and before the guardrail monitor becomes another graph/backthought.
- **Key files (today, to be changed when this workstream starts):**
  - `backend/internal/harness/history_trim.go` — drop-oldest `BeforeModelCallback`.
  - `backend/internal/harness/session.go` — interviewer / friend / memorizer `llmagent.New` + runners.
  - `backend/internal/app/pipeline/pipeline.go` — memorizer ingest.
  - `kodama/onboarding/` + `backend/internal/onboarding/` — custom graph to wrap, not dual-write until W-001 ships.
- **Explicitly deferred from the v2.2.0 bump itself:** native OpenAI provider, HITL tool confirmation.

### W-003 — Backthought runtime and the thought blackboard

- **Roadmap phases:** New Phase 4.6. The runtime the guardrail monitor (Phase 4) and `topics` (Phase 7) will consume. First and only consumer in this workstream: `recall`.
- **Status:** **Recall placement built 2026-11-26** (branch `claude/recall-placement-e49e7d`, not merged). The durable blackboard and the other kinds are not started. **Not** blocked on W-002 item 3 — backthoughts are Go workers (claim + JetStream + scanner), not ADK workflow graphs.
- **Built (recall placement, [`12-cognition.md`](12-cognition.md) §4.1):**
  - Presence setting `models.recall`: `mode` = `tool` (default, shipped behaviour) / `wait` / `background` / `both`, `tool` = on/off, `wait_level`, `background_level`, `top_k`, `max_turn_lag`. kdctl keys `recall`, `recall.tool`, `recall.wait_level`, `recall.background_level`, `recall.top_k`, `recall.max_turn_lag`.
  - `internal/recall`: one `Recaller` interface (presence, conversation tail, level → pages). Level 0 is the fused search; deeper levels plug in through `harness.Deps.RecallLevels`.
  - Background recall jobs in the agent process, started when Kodama's reply exists as text, read by the next reply, never awaited (items 4, 5 and 7 for `recall.semantic`, in process).
  - The `semantic` working-memory slot, tool withholding, the friend role file following the switches, recalled pages as gate evidence, written citations bound to loaded pages.
  - A record of every listener turn (turn document and span `kodama.turn.record`): each recall's level, start, end and pages, pages returned and loaded, the background result's age in utterances, whether a job was still running, step times, time to first audio.
  - Presence setting `memorizer_jobs=off` for evaluation runs (kdctl `memorizer.jobs=off`).
  - `evals/recall/` (pack `kodama-async-recall`, fixture `donor-tessaly`, voice listener bot) ported from `e3-hosted-run`; its five conditions are recall modes.
- **Still to do:**
  1. `thoughts` table keyed `(conversation_id, kind)` with `generation`, `based_on_turn_seq`, `expires_at`, `priority`, `body` (YAML), `status`, once a job runs outside the session's process (a version exists on `w003-backthought-recall`).
  2. `claimThoughtJob` — generalize `claimSessionForMemorizer`'s atomic-claim pattern; JetStream consumer + scanner.
  3. `Backthought` interface (Kind, Trigger, Scope, Priority, Reserved, Freshness) for kinds beyond recall.
  4. Per-presence serialization of memorizer passes (today `MaxAckPending: 1` on `KODAMA_MEMOROME_MAINTAIN` serializes globally).
  5. `recall.episodic`, the second recall kind.
- **Why this shape:** `Contribution.Render` must stay non-blocking (its own doc comment). Backthoughts take seconds, so they cannot be Contributions. They write a snapshot; the fast path only ever reads one. Recall placement `wait` is the one deliberate exception, chosen per presence. Full rules: [`docs/12-cognition.md`](12-cognition.md).
- **Explicitly excluded:** the guardrail monitor (Phase 4, after this), `topics` (Phase 7), rumination / remaining memorizer passes (W-004).
- **Open decisions:** OD-008 (`max_turn_lag` per kind; recall placement leaves it unset by default), OD-009 (budget split; the semantic slot's floor is 1000 characters).

### W-004 — Memorizer: rename, passes, schema enforcement

- **Roadmap phases:** Rename half lands with the 2026-08-13 doc sweep. Pass split and schema enforcement follow W-003 and feed Phase 6.
- **Status:** Rename **landed** (this version). Pass split / enforcement **not started**.
- **Landed:**
  - `provider.ProfileSettings.Thinker` → `Memorizer`, JSON key `memorizer`, old `thinker` key accepted on read (Go + donor app).
  - Go identifiers: `maintainSession` → `memorizerIngest`, `runMaintainerConsumer` → `runMemorizerConsumer`, `runMaintenanceScanner` → `runMemorizerScanner`, `buildMaintainerTools` → `buildMemorizerTools`, `RunnerForMaintainer` → `RunnerForMemorizer`, `claimSessionForMaintenance` → `claimSessionForMemorizer`.
  - Docs: `12-cognition.md`; truth-up of `00`/`02`/`03`/`04`/`05`/`06`/`08`/`10`; Drive roadmap v1.6.
- **Still to do (after W-003):**
  1. Split `ingest` from unimplemented `lint` (and later `synthesize` / `ruminate` / `exemplars`).
  2. Enforce `SCHEMA.md` rather than only prompting it: create and maintain `compiled/open-questions.md`, validate page frontmatter (`status` / `sources` / `links` / `revisions`). Rumination writes `compiled/implications/` only when evidence crosses the SCHEMA threshold. Orphans become voids (W-009 schema; this workstream writes them). Interaction ingest already targets `compiled/kodama/` rather than per-listener pages.
- **Not in this workstream:** renaming `memorome.maintain.session` / `KODAMA_MEMOROME_MAINTAIN` / `sessions.maintained_at` / `pipeline.maintain_*` (see Terminology).

### W-005 — L1 questionnaire (form path + Persona Spec)

- **Roadmap phases:** Finishes Phase 5's L1 sitting: donor can complete HEXACO → PVQ+MFQ → CRT+NFC+ECR on a form without a voice session, and the interviewer can administer the actual next item when a session is up.
- **Status:** Landed (2026-08-17). Extended 2026-09-02: ask-node native form + immediate identity write (`preferred_name` / pronouns / safety contact) so crisp facts do not wait for the memorizer.
- **What:** Donor-token REST over the existing onboarding engine; status screen + one-item Likert/open form in the donor app; voice contribution injects one unanswered item; `ScoreL1` writes mechanical scores to `compiled/voice/persona-spec.md` (Albert golden for ranks / ECR style / CRT classifier). Voice and form both `RecordAnswer` the same SQLite row. Ask-nodes (`ask_preferred_name`, `setup_safety_contact`) now have `GET .../onboarding/ask` + `POST .../onboarding/facts`, auto-`CompleteNode` once the success predicate holds, and a mechanical `compiled/voice/identity.md` plus `presences.display_name` update.
- **Out of scope (already deferred elsewhere):** L2 guided interview (Phase 6), S0 contacts, Flutter web / QR / auth, licensed HEXACO/PVQ item-text swap, qualitative Albert prose generation.
- **Key files:**
  - `backend/internal/onboarding/` — `GetResponses`, Likert/item validation, auto-`CompleteNode`, `Status` / `CurrentForm`, `ScoreL1`, persona-spec compiled-page write.
  - `backend/internal/app/api/onboarding_api.go` — `GET/POST /v1/presences/{slug}/onboarding*`.
  - `backend/internal/harness/context_contributions.go` + `prompts/interviewer.md` — next-item injection.
  - `apps/donor/lib/service/onboarding_service.dart` + `screen/onboarding/` — status + form UI + ask-node identity form.
  - `docs/api/openapi.yaml`, `docs/api/datachannel.md`.

### W-006 — Ephemeral working memory

- **Roadmap phases:** Prerequisite for W-003. Lands the injection model described in [`docs/12-cognition.md`](12-cognition.md) while still only assembling brief + onboarding.
- **Status:** Landed (2026-08-31).
- **What:** `promptctx.Request` + named slots; assembler emits a YAML working-memory document; `BeforeModelCallback` injects it after history trim so it is not stored in the adk session. Session start, idle nudge, and live turns share one `buildWorkingMemory` path.
- **Key files:** `backend/internal/harness/context/assembler.go`, `context_contributions.go`, `working_memory.go`, `history_trim.go` (order: trim then inject), `voice_session.go`, `docs/12-cognition.md`.

### W-007 — Academic research base

- **Roadmap phases:** Cross-cutting. Supplies citations for `docs/12-cognition.md` and the related-work skeleton for anything we publish.
- **Status:** Landed (2026-09-06).
- **What:** `research/papers.yaml` manifest (~100 papers across six areas: `engramme`, `memory-neuro-cogsci`, `ai-memory`, `grief`, `digital-afterlife`, `companion-hci`), `research/README.md` (Engramme people and thesis, per-area reading notes, cross-cutting themes, six publishable research questions), generated `research/bibliography.bib`, and `research.fetch` / `research.bib` invoke tasks. PDFs are git-ignored and re-downloaded from open-access sources by the fetch task.
- **Key files:** `research/papers.yaml`, `research/README.md`, `research/bibliography.bib`, `tasks/research.py`.

### W-008 — Memorome glossary and wiki-family rename

- **Roadmap phases:** Cross-cutting. Aligns Kodama vocabulary with Xiao et al. 2026 (*Memory is Not Search*).
- **Status:** Landed (2026-09-09).
- **What:** Canonical glossary ([`13-glossary.md`](13-glossary.md)). On-disk `wiki/` → `compiled/`; tools `memorome_*`; package `internal/memorome`; SQLite `memorome_pages`; NATS `KODAMA_MEMOROME_MAINTAIN`. Layout + table migration at startup. Gears `Isolation.memorome`. Open decisions OD-010 (L0 first-person vs friend.md third-person) and OD-011 (donor UI label).
- **Key files:** `docs/13-glossary.md`, `backend/internal/memorome/migrate.go`, `backend/internal/data/db.go`, `tasks/memorome.py`, `data/memorome-starter/`, gears packs.

### W-009 — Memorome associations, revisions, voids

- **Roadmap phases:** Phase 2 (derived tables, `memorome_search` expansion, `memorome_neighbors`); Phase 6 (revision ingest, void lifecycle, listener-miss, interviewer elicitation); Phase 7 (graph-aware `recall.*` / `topics`). Depends on W-004 frontmatter enforcement for a real parser, and on W-003 for ambient consumers.
- **Status:** Design + schema **landed** (2026-09-09). Two compiled subjects + search/ingest isolation **landed** (2026-09-10). Phase 2 retrieval **landed** (2026-11-26): derived tables, cue seed, one-link expansion, `memorome_neighbors`, filters, recall levels. Level-2 model reader **built** (2026-11-29), not yet measured. Engine void wiring **built** (2026-11-29). Tag, folder and importance filters, `recall.neighbors`, and ages in time questions **built** (2026-12-01). Ingest enforcement **built** (2026-11-29): no silent overwrite, listener misses. Contradiction queue **built** (2026-12-01).
- **Landed:** Data contract [`14-memorome.md`](14-memorome.md) v1.1 (two subjects). SCHEMA.md (`links:`, `revisions:`, `compiled/kodama/`). Elias fixture includes an empty Kodama compiled tree. `PageFilter` / `memorome.Subject`; default search excludes Kodama compiled; interaction ingest writes only `compiled/kodama/`. Glossary v1.2; OD-012–015 open; OD-016 closed.
- **Landed 2026-11-26 (phase 2):**
  - Every page write derives, from the page's metadata, facet columns on `memorome_pages` (`status`, `valid_from`, `valid_to`, `importance`) and the tables `memorome_links`, `memorome_cues` (with FTS5), `memorome_revisions`, `memorome_voids`, keyed by page row; `derived_v` re-derives older rows at open ([`14-memorome.md`](14-memorome.md) §6).
  - Search leaves superseded pages out by default and filters on validity (`PageFilter.Superseded`, `During`). `memorome_neighbors` walks one link both ways (`tools.MemoromeNeighbors`; registered for the friend on 2026-12-01, below).
  - `internal/deeprecall`: one `Recall(presence, tail, level)` with level 0 (today's fused search), level 1 (filters + cue seed + one-link expansion), level 2 (level 1, then a `Reader` keeps what the reply needs; stub only). `cmd/recall-bench` / `inv memorome.recall-bench` measures them on labelled queries.
  - Store at scale: the cosine leg scores a cached matrix (5,000 pages: 157 → 13 ms median); each embedding records model and dimension and search refuses to mix them; `kdctl memorome status|reembed|export|import`; forced re-seed leaves no stale rows; fixture `aina-full` arrives as a snapshot.
- **Landed 2026-11-29 (level-2 reader):**
  - `deeprecall.ModelReader`: one model call that gets the newest 8 utterances and level 1's best 12 (path, title, excerpt) and answers `{"keep": [i, …]}`, at most K, most needed first. Parsed strictly (`ErrReaderAnswer`: not that one object, an index that is not a candidate, a repeat, more than K); never a silent fallback to level 1. Honours the caller's context. On the reply path each call is its own span `kodama.recall.reader` (`harness.InstrumentSideLLM`) and is billed as usage component `recall_reader`; background jobs run under the session's context.
  - Model slot `models.recall_reader` (`provider.ProfileSettings.RecallReader`, catalog `ModelOptions.RecallReader`): defaults `gpt-5.6-luna`, `claude-haiku-4-5`, `gemini-3.5-flash-lite`, and on Ollama the deployment's `ollama.model` (else `gemma4:e4b`). kdctl `recall_reader.provider`, `recall_reader.model`, `recall_reader.temperature`; the platform's settings editor has a Recall reader card.
  - Versioned prompt `recall_reader` (`internal/prompts/recall_reader.md`), seeded into the Postgres registry, editable on the platform's prompt pages, pinned with `prompts.recall_reader`, deployed to `prompts/recall_reader.md`. Completing a settings document that predates it pins the newest version.
  - Levels 1 and 2 registered on the reply path (`internal/app/agent/recall_levels.go`); `recall.Query` carries the session's slug and reader slot.
  - `recall-bench --reader stub|model` (`--reader-provider`, `--reader-model`, `--reader-temperature`, `--reader-prompt`; `--reader-ms` stays the stub's wait).
- **Landed 2026-12-01 (`memorome_neighbors` on the reply path):**
  - The friend agent carries the tool, and each model request withholds it unless the presence sets `recall.neighbors=on`. Default `off`; refused while the lookup tools are withheld. The latest factory friend role file lists it only when offered. The interviewer and the Live engine do not offer it ([`12-cognition.md`](12-cognition.md) §4.1).
  - `VoiceSessionDeps.SetPresenceSettings` copies the presence's recall, recall-reader, listener-memory, fillers and `memorizer_jobs` settings onto a session's deps. `cmd/agent-worker` was first wired to it, then deleted with `backend/Dockerfile.agent-worker`: it had no voice config, Live engine or settings swap, and nothing but its own Dockerfile built it.
  - The Live engine declares and runs only the lookup tools the recall settings offer.
- **Built 2026-11-29 (phase 6, voids in the engine; [`14-memorome.md`](14-memorome.md) §5, [`12-cognition.md`](12-cognition.md) §2):**
  - `onboarding.yaml` names `voids: voids.yaml`; `Load` reads it into `Definition.Voids` / `VoidsOfferIn` and `Validate` checks ids (file-name safe, unique), title, priority, covers, elicitation, module and `offer_in` sections, and reserves `void.*` node ids. `inv onboarding.validate` counts template voids.
  - `scaffold.TemplateVoids` writes `compiled/voids/<id>.md` (`origin: template`, `lifecycle: open`) at presence create (kodama-api and kodama-platform; the platform image now carries `onboarding/`) and fixture seed, never over an existing page and never again for a path `compiled/log.md` names; logs each page and refreshes the index.
  - `Engine.SetVoidSource` (`data.MemoromePageRepo.DonorVoids`, from `memorome_voids`), `Engine.OfferedVoids`, void growth nodes in the frontier, `Engine.EnterOnRequest` and the interviewer tool `onboarding_enter_node`. A void entered after onboarding keeps onboarding complete (`Frontier.JourneyComplete`).
  - The `voids` contribution to the `control` slot (`collectVoids`, `promptctx.RenderVoids`, `templates/voids.tmpl`), donor only; a `void` step's own lines in `onboarding_state.tmpl`; one bullet in the factory `interviewer.md`.
- **Built 2026-12-01:** `PageFilter.Tags`, `Folder` and `MinImportance` in both search legs and as optional `memorome_search` inputs (`tags` is a derived column); presence setting `recall.neighbors=on|off` (default off) offers `memorome_neighbors` to the friend; recall level 1 reads ages ("in her twenties", "when she was 40") as years from the `birth_year` onboarding fact.
- **Built 2026-11-29 (ingest enforcement):**
  - No silent overwrite: `memorome_write` refuses a rewrite of an existing donor page (not synthesis, voids, implications, `open-questions.md`) that changes a claim without a new `revisions:` entry carrying date, session, from and to, or that drops an entry. A claim changed when a sentence of the old body no longer appears, its words in order, in one sentence of the new body or two neighbouring ones, or gained a negation; formatting, moved paragraphs and added words or sentences are free ([`14-memorome.md`](14-memorome.md) §4; `memorome/guard_revisions.go`). Told to the memorizer in `schema_default.md`, the Aina and Elias starter schemas, and the write tool's description.
  - Listener misses: an abstained listener reply files or updates `compiled/kodama/listeners/<listener>/voids/asked-<words>.md` (`origin: listener_miss`, `lifecycle: open`, an `asked:` entry per miss), one page per question; only for a named listener in a spoken session whose memory is kept (not `listener_memory=session`, not `memorizer_jobs=off`), and only from the reply the session keeps. The write tools refuse `origin: listener_miss` outside a listener's own `voids/` ([`14-memorome.md`](14-memorome.md) §5; `memorome/listener_miss.go`, `harness/listener_miss.go`). OD-015 closed on that basis.
- **Built 2026-12-01 (contradiction queue; [`14-memorome.md`](14-memorome.md) §4–§5):**
  - Two things the donor said that cannot both be true become a void `compiled/voids/conflict-<topic>.md` with `origin: contradiction`, a `question:` and `claims:` (page, words, session). A correction the donor states is still a revision. The write tool checks the void without a model call (`memorome/contradiction.go`).
  - Filed by the memorizer at ingest, and by a scheduled contradiction pass in the pipeline worker (`pipeline.contradiction_interval_ms`, default 6 h) over the donor pages changed since the last pass, which may write only these voids; `memorome-compile --contradictions` runs it locally (`app/pipeline/contradiction_pass.go`).
  - Offered to the interviewer through the `voids` contribution like any donor void: its line gives the question instead of a title and elicitation (`collectVoids` → `memorome.ReadContradiction`, `templates/voids.tmpl`). How to raise it is in `interviewer.md`. The memorizer closes it from the answer.
- **Still to do:**
  1. Measure level 2 with the model reader on `aina-full` (`inv memorome.recall-bench --reader=model`), locally on Ollama and on one hosted provider, and pin the reader prompt version the paper reports.
  2. Back-fill template voids into presences that existed before 2026-11-29 (an explicit operator step, not at boot), and a voice evaluation of void elicitation.
  3. ~~Ingest: no silent overwrites; listener `abstain` → `listener_miss`.~~ Built 2026-11-29. A listener miss is never offered to the donor's interviewer (that needs a new decision with donor consent, OD-015).
  4. Set `birth_year` for presences that should read ages (Aina's fixture has none).
  5. Contradiction queue, left: no pass measured on a hosted memorizer. Locally gemma4:e4b filed a correction as a new page instead of revising (what the pass exists to catch), and in the pass read all 25 pages at once and filed nothing for two planted clashes; a few pages with their nearest neighbours per call is the next step. While an onboarding step is active the `voids` block gets about its 300-character floor and its guidance alone is 557, so a contradiction line rarely shows before onboarding is complete. Nothing ages an unanswered contradiction. Prompt edits reach a presence only through new `prompts.interviewer` and `prompts.schema_default` pins.
- **Open decisions:** OD-012 (kind taxonomy), OD-013 (importance assignment/decay), OD-014 (revision compaction). OD-015 closed (listener misses stay in the listener's own folder). OD-016 closed (one Kodama memory per listener).
- **Key files:** `docs/14-memorome.md`, `backend/internal/deeprecall/reader.go`, `backend/internal/prompts/recall_reader.md`, `backend/internal/app/agent/recall_levels.go`, `backend/internal/memorome/subject.go`, `backend/internal/data/page_filter.go`, `backend/internal/data/{page_facets,page_derived,memorome_graph,memorome_search,embed_cache}.go`, `backend/internal/deeprecall/`, `backend/internal/memorome/{snapshot,reembed}.go`, `backend/cmd/recall-bench/`, `data/memorome-starter/donor-elias/`, `onboarding/voids.yaml`, `backend/internal/onboarding/voids.go`, `backend/internal/memorome/scaffold/voids.go`, `backend/internal/harness/context/templates/voids.tmpl`, `backend/internal/memorome/{guard_revisions,listener_miss,contradiction}.go`, `backend/internal/harness/listener_miss.go`, `backend/internal/app/pipeline/contradiction_pass.go`.

### W-010 — Kodama platform (platform, catalog, evals)

- **Roadmap phases:** Phase 3 (app baseline: operator surface), Phase 8 (production hardening: real identity, catalog off SQLite).
- **Status:** Landed (2026-09-14). Family-app invite redeem / NFC wake and the iOS pad writer are follow-ups.
- **What:** A second Cloud Run service, `kodama-platform` (`cmd/platform`, `internal/app/platform`), serves the Flutter web desk (`apps/admin`) and the platform API behind Google sign-in; operators auto-register from `@kodama.house` / `@aenimalabs.com`. The **presence catalog moves to Postgres** (`internal/data/catalog`, Cloud SQL): presences with `status`/`notes`, operators, invites, NFC keys, invite-minted device tokens, eval runs. kodama-api reads the same catalog through `data.CatalogPresenceStore`, which mirrors rows into SQLite so `REFERENCES presences(id)` and the session JOINs are untouched; without `database.url` it falls back to SQLite alone (tests, bare local dev). Evals: the platform configures a gears pack run per presence, starts Cloud Run Job `gears-run` (`gears platform-run`, results posted back), keeps a run log, and compares two runs by `case_id`.
- **Decisions:** the unused per-presence SQLite split (`OpenPlane`, `labs.db`) is dropped; the service is named Kodama platform, not Labs; hosted only on `kodama.house`. Memorome FTS stays in SQLite.
- **Key files:** `backend/internal/data/catalog/`, `backend/internal/data/catalog_presence_store.go`, `backend/internal/app/platform/`, `backend/cmd/platform`, `backend/Dockerfile.platform`, `apps/admin/`, `infra/terraform/platform.tf`, `tasks/admin.py`, `tasks/docs.py`, gears `src/gears/platform_run.py` + `Dockerfile`. Docs: [`02-product-surfaces.md`](02-product-surfaces.md) Surface 3, [`10-gcp-setup.md`](10-gcp-setup.md), [`13-glossary.md`](13-glossary.md) v1.3, [`03-architecture.md`](03-architecture.md) component map.

### W-011 — Turn pipeline traces

- **Roadmap phases:** Cross-cutting eval/debug. Makes one inner-loop turn reconstructable from the SQLite blob without storing prompt bodies.
- **Status:** Landed (2026-09-10).
- **What:** Process `TracerProvider`/`LoggerProvider` plus an in-process turn sink. Kodama spans (`session`/`turn`/`assemble`/`guardrail`/`provenance`) nest with ADK `generate_content` / `execute_tool`. `Assemble` returns contribution records (budgets, memorome path+hash). `InstrumentLLM` writes `llm.request` with template name+SHA-256 of the embed, tool names from the ADK request, and message shape (chars, working-memory flag). Ollama/Anthropic copy `Config.SystemInstruction` onto the wire and fill `UsageMetadata` from provider `usage`. Gears maps `trace_id` / `otel` / `llm_*_ms` / `payload.prompts` and renders `friend@sha256:…`. Prompt/tool registry is documented only ([`docs/12-cognition.md`](12-cognition.md) §2).
- **Key files:** `backend/internal/telemetry/`, `backend/cmd/kodama/main.go`, `backend/internal/harness/{instrument_llm.go,turn_recorder.go,context/assembler.go}`, `backend/internal/model/{ollama,anthropic}/model.go`, gears `core/models.py` + `subjects/kodama/document.py`.

### W-013 — Independent session traces

- **Roadmap phases:** Cross-cutting eval/debug. Follows W-011: keep SpanDump, stop storing it on the session JSON blob.
- **Status:** Landed (2026-09-22).
- **What:** `session_traces` on kodama-api SQLite (`session_id`, `turn_id`, `trace_id`, spans JSON). `otel.store` is `sqlite` or `none`. `finishTurnTrace` writes through `SessionRepo.PutTrace`; `TurnOutcome.OTEL` is omitted from persist and HTTP (`json:"-"`). `GET /v1/sessions/{id}/traces` returns rows oldest-first (empty list if none). Platform `GET /v1/admin/sessions/{id}/traces` proxies with `auth.admin_token`. PurgeEval deletes traces with the trial. Gears keeps `kind=eval` trials after a run (`--purge` / `EVAL_PRESERVE=0` to delete). Session graders parse missing, empty, or malformed `otel` as no dump; TraceInspector stays on the gears report UI and can be empty.
- **Later (comments only):** persist remaining OTLP span fields; map stored spans to Langfuse observation rows for an admin view.
- **Key files:** `backend/internal/data/{schema.sql,session_store.go}`, `backend/internal/harness/trace_store.go`, `backend/internal/app/api/session_api.go`, `backend/internal/app/platform/session_traces.go`, gears `subjects/kodama/{document.py,factory.py}`, gears `frontend` TraceInspector.

### W-014 — Kodama OTEL schema pins

- **Roadmap phases:** Cross-cutting eval/debug. Follows W-013.
- **Status:** Landed (2026-09-23).
- **What:** One OTEL trace per session (`kodama.session`). Each persisted `session_traces` row is one `kodama.turn` subtree (`Take` by `parent_span_id`). `turn_id` is set on `kodama.turn` and on `conversations.turn_id` (also transcript JSON and `raw/transcripts/session-{id}.md` lines). Kodama spans use `kodama.{stage}` names and `kodama.operation`; ADK GenAI span names stay as spec display names. Times are unix nano; `SpanDump` has no `duration_ms`. First ADK text stamps `kodama.llm.first_token_unix_nano` on `generate_content`. Voice: STT/TTS are children of `kodama.turn`; `Take` runs after TTS. Leftover ended spans drop when the session span ends. No `langfuse.*` keys.
- **Key files:** `backend/internal/telemetry/{sink.go,attrs.go}`, `backend/internal/harness/{voice_session.go,turn_recorder.go,instrument_llm.go}`, `backend/internal/data/{schema.sql,db.go,sqlite.go}`, `backend/internal/app/api/transcript_api.go`, `backend/internal/app/pipeline/pipeline.go`.

### W-015 — Admin trace view

- **Roadmap phases:** Cross-cutting eval/debug. Follows W-014.
- **Status:** Landed (2026-09-23).
- **What:** Platform `/traces` lists recent sessions (newest `created_at` first). `/traces/{sessionId}` is a 2-pane inspector (tree or timeline, span I/O + attributes). Kodama-api `GET /v1/sessions` is admin-token only; platform proxies `GET /v1/admin/sessions` and `GET /v1/admin/sessions/{id}` (traces proxy already existed). The client quotes `*unix_nano` fields before `JSON.parse`, classifies by `gen_ai.operation.name` / `kodama.operation`, builds a forest from `parent_span_id` (missing session span is a local root, wrapped by a synthetic session node), and merges turn `events` plus user/reply onto spans. `SpanDump` is unchanged. Graph, scores, cost, and cursor pagination are out.
- **Key files:** `backend/internal/data/{interfaces.go,session_store.go}`, `backend/internal/app/api/session_api.go`, `backend/internal/app/platform/{admin_api.go,session_traces.go}`, `admin/frontend/src/{app/traces,lib/trace,components/custom/trace-*.tsx,lib/api.ts}`.

### W-016 — Presence-scoped prompt registry

- **Roadmap phases:** Cross-cutting platform + harness. Follows W-010 (catalog) and W-011 (prompt name+version on turn blobs).
- **Status:** Landed (2026-09-23).
- **What:** Operators version `friend` / `interviewer` / `schema_default` in Postgres (`prompt_versions`), pin versions onto a presence (`presence_prompt_pins`), and kodama-api writes `{slug}/prompts/{friend,interviewer}.md` and `{slug}/SCHEMA.md`. Shared ADK runners have an empty Instruction; session start reads the role file and a `BeforeModelCallback` copies it onto `SystemInstruction`. Pin version is an integer string when known, else SHA-256 of the loaded bytes. Register auto-deploys latest and does not overwrite an existing `SCHEMA.md`; explicit deploy may. Kodama-api rematerialize on boot also leaves an existing `SCHEMA.md` in place (recovers missing files, including a wiped volume). Missing live files fail session start and memorizer ingest. Platform: `/prompts` editor and presence **Prompts** tab. Classifier/onboarding/media prompts and new template names are out.
- **Key files:** `backend/internal/data/catalog/{schema.sql,prompts.go}`, `backend/internal/prompts/`, `backend/internal/app/platform/admin_prompts.go`, `backend/internal/app/api/prompt_files.go`, `backend/internal/harness/{session.go,voice_session.go,system_prompt.go}`, `admin/frontend/src/{app/prompts,components/custom/prompt*.tsx,lib/api.ts}`.

### W-017 — Versioned presence settings

- **Roadmap phases:** Cross-cutting platform + harness. Follows W-016.
- **Status:** Landed (2026-09-25).
- **What:** Each presence has versioned `presence_settings` rows: a complete runtime document (`models` filled from deployment defaults, `prompts` citing `prompt_versions`). `presences.active_settings_id` is the single deployed row. Create/patch validate; deploy and eval load a stored id. Deploy freezes the row, writes `{slug}/prompts/{friend,interviewer}.md` and `{slug}/SCHEMA.md`, and publishes `sessions.settings`. Eval use freezes without changing the active row. Donor PUT writes a draft; deploy is a separate action. Platform Settings tab lists draft/frozen/active. `presences.settings` and `presence_prompt_pins` are dropped after backfill.
- **Key files:** `backend/internal/data/catalog/{schema.sql,settings.go,migrate.go}`, `backend/internal/data/presence_settings.go`, `backend/internal/model/provider/document.go`, `backend/internal/app/{api/presence_api.go,api/session_api.go,platform/admin_settings.go}`, `admin/frontend/src/components/custom/presence-settings.tsx`, `apps/donor/lib/{service/model_settings_service.dart,screen/model_settings_screen.dart}`.

### W-019 — Final demo: named listeners, passkeys, scripted walkthrough

- **Roadmap lanes:** `LIS` `COR` `EVP` `DOC` (the final demo, INSEAD and Slush 17 Nov). Follows W-018; design in [`16-demo.md`](16-demo.md).
- **Status:** In progress (from 2026-11-02).
- **What:**
  - **Passkeys** (OD-017): WebAuthn on `kodama.house` stands in for the NFC unlock. Platform enrollment links create a passkey for the donor or a named listener; signing in opens that presence with no chooser. Web apps first; iOS needs the `webcredentials` association on `kodama.house`.
  - **Named listeners** (OD-016 reopened): catalog `listeners`; the session takes its listener from the token, Kodama is told the name and relationship, and each listener's conversations compile into their own `compiled/kodama/listeners/<listener>/`.
  - **KDL-01**: warn-then-flag escalation per topic (30 Oct); a model classifier replaces the keyword lists (PR #36).
  - **Platform** in the aenima brand (PR #37); People and passkeys panel; guardrail strip on traces.
  - **Scripted demo**: `demo/script.yaml` and `inv demo.{seed,token,api,web,evals}` against hosted dev; judge-only Aenima Labs packs `aenima-grounding`, `aenima-safety` in gears (renamed from `aino-*`).
  - **Rehearsal fixes (2 Nov):**
    - Hosted LLM calls had Ollama's 30 s budget, which Vertex received as `x-server-timeout` (504 on long Gemini turns); `models.llm_timeout_ms` 90 s and `models.llm_retries` 2 (Gemini retries 429 and 5xx).
    - The Anthropic adapter dropped `input_schema` for ADK tools; Aino's guide now runs on `claude-sonnet-5`.
    - The platform had no bearer for kodama-api on GCP (traces, settings deploy, eval links); a generated service token, `platform.api_token`.
    - CORS allowed no `X-Kodama-Client`, so the hosted web apps could not reach the API.
    - The KDL-01 signpost was spoken twice; an advice ask no longer gets the uncited limit sentence.
    - `kdctl` accepts global flags after the command.
  - **Presentation**: Anton's part of the final deck is "Technology and the product" (explainer v1.3, pages 14–22, addendum A16–A21), with a timed presenter script (`demo/presenter-script.md`) and `inv demo.deck`, which splices it into the final deck PDF on Drive.
- **Key files:** `backend/internal/app/api/passkey_api.go`, `backend/internal/data/catalog/passkeys.go`, `backend/internal/memorome/subject.go`, `backend/internal/data/page_filter.go`, `packages/kodama_core/lib/src/client/auth/passkey_service.dart`, `platform/frontend/src/components/custom/presence-people.tsx`, `tasks/demo.py`, `demo/script.yaml`, `demo/presenter-script.md`, `explainer/packages/figures/src/`.

---

## Deferred / designed-not-built

Design intent for each of these is captured in [`14-memorome.md`](14-memorome.md), the onboarding-graph plan, or [`12-cognition.md`](12-cognition.md); none of the rows below are implemented yet. Listed here so they aren't lost between sessions:

| Item | Depends on | Notes |
|------|------------|-------|
| Flutter web target for the donor app | — | `flutter create --platforms web .`; gate mDNS discovery (`nsd` has no web impl) behind `kIsWeb`. |
| Routing + deep links (`go_router`, `app_links`) | Flutter web target | No router exists today — only imperative `Navigator.push`. |
| QR handoff + device-pairing auth (passkeys landed in W-019; QR handoff shipped 5 Oct) | Routing + deep links | Retires the static `auth.donor_token`/`listener_token` in `config/base.yaml`. Platform invites already mint presence-scoped device tokens (W-010); the family apps still need the redeem screen and `NfcWakeBinder` wiring. |
| L2 interview flow as a guided voice conversation | W-001 | The 50-question bank lands as reference/data now; sequencing them as an actual guided flow (relational/letters/projection last, per the Wisdom Protocol's own rapport ordering) is Phase 6. |
| Guardrail monitor v1 (L0) | W-001 assembler + W-002 + **W-003** | Severity state + decay, sync safety hook, S0 escalation path, flag-event log. The first backthought with a control interface. Roadmap Phase 4, after 4.6. |
| `topics` backthought (listener thought preparation) | W-003 + Phase 2 recency/importance tags | Roadmap Phase 7. Writes thought records; fast path never waits. |
| Readiness signal gating listener conversations | L2 interview flow | Roadmap Phase 6. |
| Framework compaction instead of drop-oldest history trim | adk-go v2.2.0 bump (landed) | W-002 item 1; `history_trim.go` is the current backstop. |
| Interviewer/friend agent modes + isolation scopes | adk-go v2.2.0 bump (landed) | W-002 item 2. |
| Memorizer ingest as an ADK workflow graph | adk-go v2.2.0 bump (landed) | W-002 item 3a; feeds W-004 / Phase 6. |
| Onboarding engine as an ADK workflow graph | W-001 shipped | W-002 item 3b; keep YAML as content source. |
| NATS durable consumer name `maintainer` | none (historical) | Stream subjects renamed in W-008; durable name kept. |
| Connecting local Elias starter and GCP-dev runtime presences (Arnold) | product | Two bootstrap paths today (`memorome.bootstrap` vs `POST /v1/presences`). See `06-mvp-scope.md`. |
| Frontmatter parser + `memorome_links` / `memorome_cues` / `memorome_revisions` / `memorome_voids` | W-004 parser, W-009 | Rebuildable indexes from `links:` / `revisions:` / `compiled/voids/`. Phase 2. [`14-memorome.md`](14-memorome.md). |
| Metadata filters + graph expansion in `memorome_search`; `memorome_neighbors` | W-009 tables | Phase 2. Skip `status: superseded` in default recall. |
| Void scaffold + `voids` control contribution + `on_request` growth | W-009, Phase 6 | Engine does not load `onboarding/voids.yaml` yet. |
| `listener_miss` from `abstain` | W-009; OD-015 closed | **Built** 2026-11-29: the listener's own `voids/`, never the donor's. |
| Graph-aware `recall.*` / `topics` | W-003 + W-009 | Phase 7. Ambience → cue match + 1-hop expansion. |

---

## How to update this document

Add a new `W-NNN` entry when starting a workstream that spans more than one session; update its status in place as it progresses; move it to a short "Shipped" list (add one below when the first workstream completes) once done, rather than deleting it, so the history of what shipped and when survives.
