# Kodama — Open Decisions

> **Last updated:** 2026-08-31

Architectural decisions still open. Closed items stay here so the history is searchable.

---

## OD-001 — Model selection

- **Status:** Open (experimentally driven)
- **Context:** `gemma3:4b` is the local default. Cloud uses OpenAI / Anthropic via per-presence `ProfileSettings`. For non-English corpus the quality difference between `gemma3:4b` and `qwen2.5:7b` is unknown.
- **How to close:** Run `uv run inv llm.bench` and the eval harness against both models. Pick based on TTFA, citation accuracy, and non-English response quality.
- **Impact if delayed:** Low — config / settings change is instant.

## OD-002 — Audio format on the Flutter Mac client

- **Status:** Closed (2026-08)
- **Resolution:** Inbound audio is a LiveKit Opus 48 kHz track. The agent worker decodes RTP → PCM 16 kHz in `internal/livekit/room.go` (option 1 of the original write-up) and runs energy-based VAD with barge-in. Outbound TTS is still a data channel (`tts.audio`), not an RTP track — that remaining gap is tracked in `docs/06-mvp-scope.md` known-gaps item 1, not as an open architectural decision.
- **Impact if delayed:** None for inbound. Outbound RTP is a quality/latency improvement, not a blocker for the voice loop.

## OD-003 — Session history persistence

- **Status:** Closed (2026-08)
- **Resolution:** Turns are first-class SQLite rows (`conversations`), not a JSONB blob. Multi-session continuity is a deterministic session-start brief (`harness.BuildSessionBrief` reads `wiki/synthesis/current.md` plus recent turns) plus, for donors, the onboarding-state contribution. In-session history is the adk-go in-memory session, trimmed drop-oldest by `history_trim.go` (W-002 replaces that with framework compaction). The memorizer ingest pass folds a settled session into the wiki so the next brief is current.

## OD-004 — Embedding model for the vector index

- **Status:** Open
- **Context:** Local uses Ollama `nomic-embed-text` (768 dim) stored as an SQLite `embedding BLOB`. Cloud may use a different embedder. Mixing models breaks cosine comparability if a wiki is ever synced between environments. There is no pgvector HNSW index; dimension is an application concern, not a DDL one.
- **How to close:** Pick one embedding model per environment and refuse to mix; or store the model id next to the blob and skip cross-model cosine.
- **Default:** `nomic-embed-text` locally.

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
- **Context:** The assembler now has named slots (`control`, `brief`, later `now` / `episodic` / `semantic` / `implied` / `topics`) and two-pass `Reserved` / `Priority` budgeting (`turnAssemblerBudget = 3200`, onboarding floor 1200, brief floor 600, unused `guardrailReservedBudget = 400`). Once `recall.*`, `topics`, and `guardrail` are real contributions, the floors will not all fit. Allocation is a slot table, not just priority order. See [`docs/12-cognition.md`](12-cognition.md) §8.
- **How to close:** Decide alongside the first backthought that is not onboarding/brief (W-003 `recall.semantic`). Guardrail warnings still outrank richness; operational floors (onboarding node_id, guardrail directive) outrank optional wiki excerpts. Guardrail at high severity shrinks retrieval slots rather than competing as an equal peer.
- **Impact if delayed:** The first extra contribution will silently starve another via the existing reservation pass, the same failure mode that forced the onboarding floor in the first place.
