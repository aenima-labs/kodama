# Kodama — References and Prior Art

> **Last updated:** 2026-09-06

This document lists the prior art we lean on, what we adopt, and what we deliberately do not adopt.

The peer-reviewed literature (Engramme / Kreiman-lab memory neuroscience, AI agent memory, grief psychology, digital-afterlife ethics, companion HCI) lives in [`research/`](../research/README.md): `papers.yaml` is the manifest, `bibliography.bib` is generated from it, and `uv run inv research.fetch` downloads the open-access PDFs.

---

## 1. Agent harness foundations

### google/adk-go

- **Link:** <https://github.com/google/adk-go>
- **What it is:** An open-source, code-first Go toolkit for building AI agents. Ships `agent`, `model`, `tool`, `session`, `memory`, `runner` packages. Optimised for Gemini but model-agnostic. Apache-2.0.
- **What we adopt:** Direct module dependency `google.golang.org/adk/v2` (currently v2.4.0). We use `agent`, `model` (with Ollama-compatible OpenAI and Anthropic adapters), `tool` (for memorome/onboarding/`cite`/`abstain`), `runner`, and `session`.
- **What we add on top:** Kodama-specific harness layers in `backend/internal/harness/`:
  - `provenance/` — streaming validator that rejects uncited tokens (listener/friend role)
  - `context/` (`promptctx`) — budgeted, slotted merge of contributions into a YAML working-memory document, injected per turn (not stored in session history)
  - `history_trim.go` — drop-oldest backstop (to be replaced by adk-go compaction, [kodama#219](https://github.com/aenima-labs/kodama/issues/219))
- **What we do not yet use from adk-go v2:** `workflowagent`, framework compaction, `IsolationScope` ([kodama#219](https://github.com/aenima-labs/kodama/issues/219), [kodama#214](https://github.com/aenima-labs/kodama/issues/214), [kodama#206](https://github.com/aenima-labs/kodama/issues/206)).
- **Contribution policy:** If we improve adk-go (e.g. streaming tool-call grammar gate), we open a PR upstream rather than fork.

### pi.dev

- **Link:** <https://pi.dev>
- **What it is:** A minimal terminal coding harness. Key primitives: per-session lane queues, prompt-cache discipline, extensions, AGENTS.md context loading.
- **What we adopt:** The prompt-cache discipline (stable prefix / churning tail) informs how we assemble adk-go messages. The lane-queue idea (each session gets a serial turn queue; background work uses extra lanes) informs the *design* of backthoughts — they must not sit on the per-turn hot path — but there is no `harness/lanes/` package.
- **What we do not adopt:** Pi as a runtime, its TUI, its extension system, its provider abstractions.

### Sebastian Raschka — *Components of a Coding Agent*

- **Link:** <https://magazine.sebastianraschka.com/p/components-of-a-coding-agent>
- **What we adopt:** The six-component mental model (live context, prompt shape + cache, structured tools, context reduction, session memory, bounded subagents). We add a seventh: **provenance-bound generation** (no token without `cite()`). This maps onto our harness layers on top of adk-go.

---

## 2. Voice agent patterns

### VoiceAgentRAG (arXiv 2603.02206)

- **Link:** <https://arxiv.org/abs/2603.02206>
- **What it is:** A dual-agent Fast Talker / Slow Thinker split. Fast Talker on the hot path reads from an in-process semantic cache. Slow Thinker prefetches during the user's speaking turn. Reported 75% cache hit rate, 316× retrieval speedup on hits.
- **What we adopt:** The *idea* that retrieval for the live turn should be prepared off the hot path. In Kodama that is the planned `recall` **backthought**, which writes a thought record the context assembler reads without waiting. See [`docs/12-cognition.md`](12-cognition.md).
- **What we do not adopt:** A dual-agent architecture inside one live turn, or an in-process semantic cache the Fast Talker blocks on. There is no `backend/internal/harness/dualagent/` package.

### LiveKit

- **Link:** <https://github.com/livekit/livekit>
- **What we adopt:** LiveKit SFU as the WebRTC transport layer (self-hosted in docker locally; LiveKit Cloud on GCP). `server-sdk-go` for room creation and join-token issuance. `client-sdk-flutter` in the mobile apps. Apache-2.0.
- **What we do not adopt:** LiveKit Agents (Python-based agent framework) — it would conflict with our adk-go harness.

---

## 3. Personal memory systems

### M2A (arXiv 2602.07624)

- **Link:** <https://arxiv.org/html/2602.07624v1>
- **What we adopt:** Evidence-linked two-tier memory (raw evidence store + semantic memory); tri-path retrieval (dense + BM25-class + fusion) with Reciprocal Rank Fusion. Implemented as compiled memorome + SQLite FTS5 + embedding BLOB, fused in `MemoromePages.Search`.

### AriGraph / PersonalAI (arXiv 2506.17001)

- **Link:** <https://arxiv.org/html/2506.17001v1>
- **What we adopt (post-prototype):** The Personal Knowledge Graph as the structural complement to the vector index. Not populated yet.

### Karpathy LLM-wiki

- **Link:** <https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f>
- **What we adopt:** Markdown as the canonical store, a `SCHEMA.md` convention layer, ingest-then-lint passes. We call the compiled output the **compiled memorome** ([`13-glossary.md`](13-glossary.md)). The schema is the memorizer's system prompt today; enforcement beyond the write-tool guard (lint pass, frontmatter) is planned ([kodama#223](https://github.com/aenima-labs/kodama/issues/223), [kodama#226](https://github.com/aenima-labs/kodama/issues/226)).

---

## 4. Harness references (studied, not forked)

### OpenClaw

- **Link:** <https://github.com/openclaw/openclaw>
- **What we adopt:** The per-session serial-turn shape, the `presence_id:recipient_id:device_id` session-key structure, the policy-driven tool sandboxing as a first-class layer.

### Hermes Agent (Nous Research)

- **Link:** <https://github.com/NousResearch/hermes-agent>
- **What we adopt:** Plugin-based memory providers as a pluggability shape, shared iteration budgets across parent + subagents, provider abstraction that unifies chat-completions / Anthropic / Responses APIs behind one interface.
