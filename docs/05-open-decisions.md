# Kodama — Open Decisions

> **Last updated:** 2026-12-01

Architectural decisions still open. Closed items stay here so the history is searchable.

**On the Slush 2026 path** (Drive Tech & Product Roadmap v3.0 §8): OD-001 (closed by EVP3), OD-004 (COR1), OD-007 (interim answer in COR3), OD-011 (DON1). Everything else waits for the post-Slush go/no-go.

---

## OD-001 — Model selection

- **Status:** Open (experimentally driven) — **Slush path**
- **Context:** Hosted default is `gpt-5.6-luna`; it has never been compared against an alternative, and eval text turns with function tools currently fail on it (`reasoning_effort` error, Slush item COR2). Local default is a small Ollama model. Models are per-presence `presence_settings`.
- **How to close:** Slush item EVP3: run the `grounding` and `safety` packs on two hosted models from the platform and compare. Keep TTFA (`docs/09-latency.md`) as the tie-breaker.
- **Impact if delayed:** Medium before Slush — every demo turn uses this model. The switch itself is a settings change.

## OD-002 — Audio format on the Flutter Mac client

- **Status:** Closed (2026-08)
- **Resolution:** Inbound audio is a LiveKit Opus 48 kHz track. The agent worker decodes RTP → PCM 16 kHz in `internal/livekit/room.go` (option 1 of the original write-up) and runs energy-based VAD with barge-in. Outbound TTS is still a data channel (`tts.audio`), not an RTP track — that remaining gap is tracked in `docs/06-mvp-scope.md` known-gaps item 1, not as an open architectural decision. W-012 A7 measured hosted P50 (TTS ≈ 0.5 s of ≈ 3.3 s end to end) and recorded sentence-chunking as a no-go. RTP is 2027 (roadmap v3 Y5).
- **Impact if delayed:** None for inbound. Outbound RTP is a quality/latency improvement, not a blocker for the voice loop.

## OD-003 — Session history persistence

- **Status:** Closed (2026-08)
- **Resolution:** Turns are first-class SQLite rows (`conversations`), not a JSONB blob. Multi-session continuity is a deterministic session-start brief (`harness.BuildSessionBrief` reads `compiled/synthesis/current.md` plus recent turns) plus, for donors, the onboarding-state contribution. In-session history is the adk-go in-memory session, trimmed drop-oldest by `history_trim.go` (W-002 replaces that with framework compaction). The memorizer ingest pass folds a settled session into the compiled memorome so the next brief is current.

## OD-004 — Embedding model for the vector index

- **Status:** Open (hosted default picked 2026-09-15; local/hosted still incompatible) — **Slush path** (COR1 verifies the hosted embedder; the demo presence must be indexed on hosted, not copied from a laptop)
- **Context:** Local uses Ollama `nomic-embed-text` (768 dim) stored as an SQLite `embedding BLOB`. Hosted Cloud Run now uses OpenAI `text-embedding-3-small` (1536 dim) via `embed_provider` (`config/gcp.yaml`, Terraform `KODAMA_MODELS__EMBED_PROVIDER`). Mixing models breaks cosine comparability if a memorome is ever synced between environments. There is no pgvector HNSW index; dimension is an application concern, not a DDL one. The blob does not yet store a model id.
- **How to close:** Pick one embedding model per environment and refuse to mix (current practice); or store the model id next to the blob and skip cross-model cosine. A full close would also mean a one-shot re-embed of any presence that already has nomic vectors on GCP (none should, because hosted embed jobs were failing).
- **Default:** `nomic-embed-text` locally; `text-embedding-3-small` on GCP. Do not copy a memorome SQLite between local and hosted and expect hybrid search to work.
- **Impact if delayed:** Low for the Slush demo as long as each environment stays on its own model. High if anyone bootstraps Elias locally and rsyncs the DB to Cloud Run.

## OD-005 — Guardrail monitor severity-decay policy

- **Status:** Open
- **Context:** The planned L0 guardrail backthought (see `docs/12-cognition.md` and the archived Drive Product Roadmap v1.9 §2) tracks a per-conversation severity state that must decay for S1/S2 context-warning weight to shrink back down and for the S0 sync safety hook to disarm. Whether this should be a continuous half-life decay or a hard reset after a fixed quiet period — and whether the policy differs per KDL/severity — is undecided.
- **How to close:** Decide during guardrail-monitor v1 design (2027, roadmap v3 Y1, after W-003); needs Ethics Council input since it affects how long a flagged conversation stays under an elevated response.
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
- **Slush path:** the minimal safety path (COR3: crisis protocol in prompts, `escalate_to_human`, resource card) needs an interim answer for what an escalation closes. Record it here when COR3 lands; the full answer stays with guardrail monitor v1.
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

- **Status:** Open — **Slush path** (DON1 design pass)
- **Context:** Code and API now say **memorome** (`MemoromeService`, `/v1/memoromes`, section values `compiled` / `raw`). Donor-facing chrome currently stays neutral ("Knowledge Base", section labels "Compiled" / "Raw / Transcripts") so we do not ship the neologism in the app before a product pass. See [`13-glossary.md`](13-glossary.md).
- **How to close:** Product review of donor copy: "Memorome", "Knowledge Base", "Memory", or something else. Code identifiers do not wait on this.
- **Impact if delayed:** Medium for Slush — the donor rail says "Knowledge Base" while the browser title says "Memorome"; investors will see both.

## OD-012 — Link-kind taxonomy: closed enum vs free-form core

- **Status:** Open
- **Context:** [`14-memorome.md`](14-memorome.md) defines a controlled core of link kinds (chronology, causal, narrative, entity, association, revision). The memorizer will invent near-synonyms if the enum is too tight; a free-form field will fragment the graph if it is too loose.
- **How to close:** Start with the closed core in SCHEMA.md (already listed). Decide during W-009 indexer work whether extra kinds are rejected, stored as `kind: other` plus a note, or allowed as strings with the core required. A future gears recall pack should pin the flashbulb kinds (`recalled_with`, `reminds_of`).
- **Impact if delayed:** SCHEMA.md already names the core; the indexer cannot land without a parse rule.

## OD-013 — Importance assignment and decay

- **Status:** Open
- **Context:** Page and link `importance` is donor-weighted salience, distinct from search relevance. The Drive roadmap already asked whether recency/importance tags are an automatic heuristic or an explicit tagging step (needed before `topics`). Same question now applies to links.
- **How to close:** Prefer `stated_by: donor` when they mark it; inferred scores from repeat mention / affect in the transcript as a later heuristic. Decide whether importance decays (MemoryBank-style) or only recency does. Archived Drive Product Roadmap v1.9 §8; `topics` backthought (2027).
- **Impact if delayed:** Graph expansion can treat missing importance as `medium`; `topics` cannot rank well without a policy.

## OD-014 — Revision compaction and superseded retention

- **Status:** Open
- **Context:** Revisions are compact (`from`/`to`/`why` + session pointer), not diffs. Over a lifetime a page could grow a long list; superseded pages accumulate. Folding old revisions into `life-overview.md` loses date-attributed recall (KDL-02).
- **How to close:** Decide a compaction rule (e.g. keep last N revisions on the page, older ones only in `memorome_revisions` / the transcript) and whether superseded pages are retained indefinitely or tombstoned after a synthesis pass. Needs a donor-review story (memorome review screen, 2027).
- **Impact if delayed:** Ingest can still append; lint cannot drop anything without a policy.

## OD-015 — `listener_miss` voids and privacy

- **Status:** Closed (2026-11-29)
- **Context:** When a listener asks something with no coverage and Kodama abstains, the 2026-09 SCHEMA.md said ingest should file `compiled/voids/` with `origin: listener_miss` so the interviewer could later elicit it. That would make a listener's question visible on the donor side. KDL-08 (third-party privacy) and KDL-09 (consent/sealing) apply: the question may itself be sensitive, and the donor may not want to be prompted from a listener's curiosity.
- **Resolution:** Neither (a) nor (b) below: the void is filed, but only in **that listener's own folder**, `compiled/kodama/listeners/<listener>/voids/`, the one Kodama memory per listener of OD-016. The engine files it when a kept listener reply calls `abstain` (the tool itself still writes nothing); a donor session, the donor's search and every other listener's session filter that folder out, and the memorizer's write tools refuse `origin: listener_miss` anywhere else, so it cannot reach `compiled/voids/`. Nothing is filed for anonymous or eval listeners, `listener_memory=session` presences, text sessions or `memorizer_jobs=off` runs. A listener miss is never turned into a question for the donor: doing that would need its own decision, with donor opt-in (the old option b). Contract: [`14-memorome.md`](14-memorome.md) §5.
- **Options weighed:** (a) file the void on the donor side with no listener identity; (b) require donor opt-in before elicitation; (c) do not file listener_miss at all and keep abstention stats only.
- **Impact if delayed:** None — closed.

## OD-016 — Per-listener Kodama compiled vs one shared corpus

- **Status:** Closed (2026-11-02; reopened from the 2026-09-10 decision)
- **Resolution:** One compiled memory **per listener**: `compiled/kodama/listeners/<listener>/`, same SCHEMA, indexer and tools as donor compiled. A live listener session searches, reads and is briefed from its own folder only; the memorizer's interaction ingest writes only there; a donor session never sees any of it (KDL-08). The 2026-09-10 answer (one corpus for all listeners) let one listener's words surface to another, which a family archive cannot allow; it also left Kodama unable to remember a person across sessions. Listeners are named catalog records (name, relationship) bound to a presence; a passkey (OD-017) says which one is holding the device. Sessions without a named listener (anonymous, eval) get a folder by their session listener id and nothing carries over.
- **Impact if delayed:** None — closed.

## OD-017 — Who is holding the device: the NFC stand-in

- **Status:** Closed (2026-11-02)
- **Context:** The product's unlock is an NFC pad that identifies the donor–presence or listener–presence pair. Pads exist in the catalog (`nfc_keys`) but bind a presence, not a person, and the demo needs a named listener now.
- **Resolution:** WebAuthn passkeys on the relying party `kodama.house` stand in for the pad. A platform enrollment link (a one-use invite that names the listener, or the donor) creates the passkey in the person's browser or password manager; signing in with it mints a device token that carries the presence, role, listener and passkey, so revoking the passkey or the listener revokes its tokens. With no passkey, the app keeps the presence chooser. Web apps first; the iOS apps follow when `kodama.house` serves the `webcredentials` association. A later NFC pad maps to the same listener record.
- **Impact if delayed:** None — closed.

## OD-018 — Where presences run, and what we promise about privacy

- **Status:** Open (2026-12-01)
- **Context:** Today a presence runs hosted, on models and speech from US companies. A stronger privacy promise needs models we run ourselves, or a box in the family's home. [`07-cost-model.md`](07-cost-model.md) §1 prices three setups at 1, 10 and 100 presences:
  - With the platform scaled to zero, every hosted option except an always-on GPU costs $44–220 a month in total at 1–10 presences.
  - A box per family costs ~$170–230 a presence a month. If families buy the boxes, it costs ~$53 a month in all.
- **Options:**
  1. **A box in each family's home**, with no sharing: a Mac Studio M5 Ultra or a DGX Spark-class box such as the ASUS GX10.
  2. **Hosted, with third-party models:** today's setup. Haiku 5.5 with OpenAI TTS is the cheapest.
  3. **Hosted, with only models we run:**
     - open models on Vertex per token (global endpoints, not the EU);
     - our GPU on Cloud Run, scaled to zero;
     - an always-on GPU, from ~$2.5k a month.
- **What decides:**
  - Whether open models pass Kodama's grounding, safety and compile packs. This is untested; the pilot's 4–8B models failed the memorizer.
  - How long a scaled-to-zero GPU takes to wake with the model loaded.
- **Impact if delayed:** Little on cost below ~100 presences once the platform scales to zero. Until then, the privacy promise stays "not used for training, stored in the EU".
