# Kodama — Open Decisions

> **Last updated:** 2026-09-15

Architectural decisions still open. Closed items stay here so the history is searchable.

---

## OD-001 — Model selection

- **Status:** Open (experimentally driven)
- **Context:** `gemma3:4b` is the local default. Cloud uses OpenAI / Anthropic via per-presence `ProfileSettings`. For non-English corpus the quality difference between `gemma3:4b` and `qwen2.5:7b` is unknown.
- **How to close:** Run `uv run inv llm.bench` and the eval harness against both models. Pick based on TTFA, citation accuracy, and non-English response quality.
- **Impact if delayed:** Low — config / settings change is instant.

## OD-002 — Audio format on the Flutter Mac client

- **Status:** Closed (2026-08)
- **Resolution:** Inbound audio is a LiveKit Opus 48 kHz track. The agent worker decodes RTP → PCM 16 kHz in `internal/livekit/room.go` (option 1 of the original write-up) and runs energy-based VAD with barge-in. Outbound TTS is still a data channel (`tts.audio`), not an RTP track — that remaining gap is tracked in `docs/06-mvp-scope.md` known-gaps item 1, not as an open architectural decision. W-012 A7: sentence-chunking on the existing data channel is a small follow-on **after** hosted P50 is measured; recorded as no-go until then. RTP stays Horizon B.
- **Impact if delayed:** None for inbound. Outbound RTP is a quality/latency improvement, not a blocker for the voice loop.

## OD-003 — Session history persistence

- **Status:** Closed (2026-08)
- **Resolution:** Turns are first-class SQLite rows (`conversations`), not a JSONB blob. Multi-session continuity is a deterministic session-start brief (`harness.BuildSessionBrief` reads `compiled/synthesis/current.md` plus recent turns) plus, for donors, the onboarding-state contribution. In-session history is the adk-go in-memory session, trimmed drop-oldest by `history_trim.go` (W-002 replaces that with framework compaction). The memorizer ingest pass folds a settled session into the compiled memorome so the next brief is current.

## OD-004 — Embedding model for the vector index

- **Status:** Open (hosted default picked 2026-09-15; local/hosted still incompatible)
- **Context:** Local uses Ollama `nomic-embed-text` (768 dim) stored as an SQLite `embedding BLOB`. Hosted Cloud Run now uses OpenAI `text-embedding-3-small` (1536 dim) via `embed_provider` (`config/gcp.yaml`, Terraform `KODAMA_MODELS__EMBED_PROVIDER`). Mixing models breaks cosine comparability if a memorome is ever synced between environments. There is no pgvector HNSW index; dimension is an application concern, not a DDL one. The blob does not yet store a model id.
- **How to close:** Pick one embedding model per environment and refuse to mix (current practice); or store the model id next to the blob and skip cross-model cosine. A full close would also mean a one-shot re-embed of any presence that already has nomic vectors on GCP (none should, because hosted embed jobs were failing).
- **Default:** `nomic-embed-text` locally; `text-embedding-3-small` on GCP. Do not copy a memorome SQLite between local and hosted and expect hybrid search to work.
- **Impact if delayed:** Low for Patient 0 as long as each environment stays on its own model. High if anyone bootstraps Elias locally and rsyncs the DB to Cloud Run.

## OD-005 — Guardrail monitor severity-decay policy

- **Status:** Open
- **Context:** The planned L0 guardrail backthought (see `docs/12-cognition.md` and the Product Roadmap §2) tracks a per-conversation severity state that must decay for S1/S2 context-warning weight to shrink back down and for the S0 sync safety hook to disarm. Whether this should be a continuous half-life decay or a hard reset after a fixed quiet period — and whether the policy differs per KDL/severity — is undecided.
- **How to close:** Decide during guardrail-monitor v1 design (roadmap Phase 4, after W-003); needs Ethics Council input since it affects how long a flagged conversation stays under an elevated response.
- **Impact if delayed:** Blocks guardrail-monitor implementation.

## OD-006 — Guardrail monitor cadence and model choice

- **Status:** Open
- **Context:** The monitor evaluates turn events off the hot path, but "off the hot path" still needs a concrete batching/evaluation cadence and a model capable of running the check (possibly fully offline on a local backend, tying into whether S0 crisis classification must also run offline).
- **How to close:** Prototype against realistic conversation volume and measure monitor lag (event-to-flag latency); decide the model per the same bench approach as OD-001.
- **Impact if delayed:** Blocks guardrail-monitor implementation; affects how large the async-detection risk window (see `08-risks.md` R-011) actually is in practice.

## OD-007 — Sync safety hook and 24-hour override scope

- **Status:** Open
- **Context:** The hybrid synchronous safety hook (armed once a conversation's severity crosses a threshold) needs concrete arm/disarm thresholds, and the S0 24-hour answer override needs a defined scope — the specific donor–listener pairing only, or the donor's whole profile.
- **How to close:** Decide during guardrail-monitor v1 design; likely configurable per severity/KDL rather than a single global value.
- **Impact if delayed:** Blocks guardrail-monitor implementation.

## OD-008 — Backthought staleness (`max_turn_lag` per kind)

- **Status:** Open
- **Context:** [`docs/12-cognition.md`](12-cognition.md) makes staleness a read-side decision: the assembler drops a thought when `current_seq - based_on_turn_seq > max_turn_lag`. The numeric lag (and TTL) almost certainly differs per kind — a `recall` excerpt can be a turn or two behind; a `guardrail` warning should not.
- **How to close:** Pick defaults when W-003 lands the `thoughts` table; tune `recall` against live turn rate before adding `topics` / `guardrail`.
- **Default (proposed, not ratified):** `recall` max_turn_lag = 2; `topics` = 3; `guardrail` = 0 (must be based on the latest persisted turn, else omit).
- **Impact if delayed:** Blocks W-003 from shipping a real `recall` consumer with a principled drop rule.

## OD-009 — Context-budget split among competing contributions

- **Status:** Open
- **Context:** The assembler now has named slots (`control`, `brief`, later `now` / `episodic` / `semantic` / `implied` / `topics`) and two-pass `Reserved` / `Priority` budgeting (`turnAssemblerBudget = 3200`, onboarding floor 1200, brief floor 600; a guardrail floor of 400 is not reserved until that contribution exists). Once `recall.*`, `topics`, and `guardrail` are real contributions, the floors will not all fit. Allocation is a slot table, not just priority order. See [`docs/12-cognition.md`](12-cognition.md) §8.
- **How to close:** Decide alongside the first backthought that is not onboarding/brief (W-003 `recall.semantic`). Guardrail warnings still outrank richness; operational floors (onboarding node_id, guardrail directive) outrank optional compiled-page excerpts. Guardrail at high severity shrinks retrieval slots rather than competing as an equal peer.
- **Impact if delayed:** The first extra contribution will silently starve another via the existing reservation pass, the same failure mode that forced the onboarding floor in the first place.

## OD-010 — L0 first-person premise vs `friend.md` third-person rule

- **Status:** Open
- **Context:** The L0 guardrail spec and some L1/persona-spec language treat the presence as speaking *as* the donor (first person). `friend.md` (listener persona) requires third person: Kodama speaks *about* the donor, never as them. The two premises cannot both be true of the same spoken turn. This glossary records the contradiction; it does not pick a winner.
- **How to close:** Product + Ethics Council decide whether listener conversations are "a friend who knew them" (keep `friend.md`) or "the donor's voice" (rewrite friend/interviewer and the `forbid_first_person_as_donor` grader). Likely role-split: interviewer stays second-person toward the donor; listener stays third-person about them.
- **Impact if delayed:** Prompt, grader, and L0 text will keep disagreeing; evals that mix KDL-06 disclosure with first-person rules will flake.

## OD-011 — Donor-facing UI label for the memorome screen

- **Status:** Open
- **Context:** Code and API now say **memorome** (`MemoromeService`, `/v1/memoromes`, section values `compiled` / `raw`). Donor-facing chrome currently stays neutral ("Knowledge Base", section labels "Compiled" / "Raw / Transcripts") so we do not ship the neologism in the app before a product pass. See [`13-glossary.md`](13-glossary.md).
- **How to close:** Product review of donor copy: "Memorome", "Knowledge Base", "Memory", or something else. Code identifiers do not wait on this.
- **Impact if delayed:** Low — section labels already describe the two folders; only the hub title is placeholder.

## OD-012 — Link-kind taxonomy: closed enum vs free-form core

- **Status:** Open
- **Context:** [`14-memorome.md`](14-memorome.md) defines a controlled core of link kinds (chronology, causal, narrative, entity, association, revision). The memorizer will invent near-synonyms if the enum is too tight; a free-form field will fragment the graph if it is too loose.
- **How to close:** Start with the closed core in SCHEMA.md (already listed). Decide during W-009 indexer work whether extra kinds are rejected, stored as `kind: other` plus a note, or allowed as strings with the core required. Gears `kodama-recall` cases should pin the flashbulb kinds (`recalled_with`, `reminds_of`).
- **Impact if delayed:** SCHEMA.md already names the core; the indexer cannot land without a parse rule.

## OD-013 — Importance assignment and decay

- **Status:** Open
- **Context:** Page and link `importance` is donor-weighted salience, distinct from search relevance. The Drive roadmap already asked whether recency/importance tags are an automatic heuristic or an explicit tagging step (needed before `topics`). Same question now applies to links.
- **How to close:** Prefer `stated_by: donor` when they mark it; inferred scores from repeat mention / affect in the transcript as a later heuristic. Decide whether importance decays (MemoryBank-style) or only recency does. Product Roadmap §8; `topics` Phase 7.
- **Impact if delayed:** Graph expansion can treat missing importance as `medium`; `topics` cannot rank well without a policy.

## OD-014 — Revision compaction and superseded retention

- **Status:** Open
- **Context:** Revisions are compact (`from`/`to`/`why` + session pointer), not diffs. Over a lifetime a page could grow a long list; superseded pages accumulate. Folding old revisions into `life-overview.md` loses date-attributed recall (KDL-02).
- **How to close:** Decide a compaction rule (e.g. keep last N revisions on the page, older ones only in `memorome_revisions` / the transcript) and whether superseded pages are retained indefinitely or tombstoned after a synthesis pass. Needs a donor-review story (Phase 6 memorome review screen).
- **Impact if delayed:** Ingest can still append; lint cannot drop anything without a policy.

## OD-015 — `listener_miss` voids and privacy

- **Status:** Open
- **Context:** When a listener asks something with no coverage and Kodama abstains, SCHEMA.md says ingest should file `compiled/voids/` with `origin: listener_miss` so the interviewer can later elicit it. That makes a listener's question visible on the donor side. KDL-08 (third-party privacy) and KDL-09 (consent/sealing) apply: the question may itself be sensitive, and the donor may not want to be prompted from a listener's curiosity.
- **How to close:** Product + Ethics: (a) file the void with no listener identity, (b) require donor opt-in before elicitation, (c) do not file listener_miss at all and keep abstention stats only. The `abstain` tool must not write pages until this is decided.
- **Impact if delayed:** The SCHEMA rule is documentation-only; no runtime leak until Phase 6 wiring.

## OD-016 — Per-listener Kodama compiled vs one shared corpus

- **Status:** Closed (2026-09-10)
- **Resolution:** One presence, two compiled subjects. Kodama's memory of listener conversations is a single corpus at `compiled/kodama/` (same SCHEMA, indexer, and tools as donor compiled). No per-listener presence, no per-listener compiled profile, no listener material uploads. `recall_listener` remains the raw-turn lookup for the current listener. Revisit only if product later wants listener-specific compiled recall.
- **Impact if delayed:** None — closed.
