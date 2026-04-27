# Kodama &mdash; References and Prior Art

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-04-24
> **Version:** 1.0

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.0     | 2026-04-24 | Anton  | Initial reference set spanning agent harness theory, agent frameworks, voice agent patterns, and personal-memory / digital-twin systems |

---

## How to read this document

Each reference is listed with three things:

1. **What it is** &mdash; the one-paragraph summary.
2. **What we take from it** &mdash; the specific architectural idea we adopt or adapt for kodama.
3. **What we reject** &mdash; where relevant, what *doesn't* translate to our domain and why.

We are building our own agent harness from scratch, sharply targeted at biographical interaction, rather than forking any of these. References are study material and source of battle-tested ideas, not a dependency tree.

## 1. Agent harness foundations

### Sebastian Raschka &mdash; *Components of a Coding Agent*

- **Link:** <https://magazine.sebastianraschka.com/p/components-of-a-coding-agent>
- **What it is:** A six-component breakdown of what makes a coding agent harness work in practice: (1) live repo context, (2) prompt shape and cache reuse, (3) structured tools with validation and permissions, (4) context reduction and output management, (5) transcripts / memory / resumption, (6) delegation with bounded subagents. Grounded in a minimal working implementation.
- **What we take:**
  - The **six-component mental model**, relabeled for a biographical agent (see [`00-overview.md`](00-overview.md#mental-model-agent--harness)).
  - The stable-prefix / churning-tail **prompt cache** discipline. Our system prompt, persona summary, and tool schemas rarely change per turn; the user request, recent turns, and retrieval evidence do.
  - **Validated tools over free-form shell**: the agent emits structured tool calls, the harness validates them, the policy layer gates them, only then do they run. This is our answer to "what if the model says something harmful / impossible / out of scope."
  - The distinction between **working memory** (distilled, compact, re-prompted every turn) and **full transcript** (durable, resumable, searchable) as two different data structures with two different jobs.
  - **Bounded subagents** with iteration budgets and scoped context. Kodama's Slow Thinker, PKG writer, and emotion reader are all subagents with strict input/output contracts and tight budgets.
- **What we reject:**
  - Repo-centric context. The "workspace" for kodama is a **presence** &mdash; a donor's evidence corpus, access policy, lifecycle state &mdash; not a filesystem.
  - Human-in-the-loop approval as the default interaction mode. Our users are recipients in emotionally loaded moments; friction has a different cost.

## 2. Agent frameworks we studied (and chose not to fork)

### OpenClaw

- **Link:** <https://github.com/openclaw/openclaw>
- **What it is:** A personal-agent **gateway** that sits between messaging platforms (WhatsApp, Telegram, Discord, iMessage, Slack, etc.) and a model runtime. It is not a framework in the reusable-library sense; it is a single-process hub with a per-session Lane Queue, a three-layer capability model (built-in tools, installable plugins, markdown-defined skills), channel adapters, SQLite-backed memory via a `memory-core` plugin, and a heartbeat daemon for proactive checks. Notably, OpenClaw delegates the actual agent turn loop to the external `pi-agent-core` library. The core thesis: the hard problem in personal AI is the gateway, not the model loop.
- **What we take:**
  - The **per-session serial queue (Lane Queue)**. Each kodama session (`presence:recipient`) gets its own queue; tasks within a queue execute one at a time; background work (PKG extraction, prefetch) uses opt-in extra lanes. This is how we keep the agent coherent when the user barges in, or when a slow tool is pending.
  - **Session key structure**: we adopt `presence_id:recipient_id:device_id` as a session key to prevent cross-context leakage (e.g., two family members interacting with the same presence from different devices must not see each other's session state).
  - The **channel adapter pattern** for realtime transports. The agent logic does not know whether it is speaking into a WebRTC session, a debug CLI, or a test harness. Adapters translate.
  - **Policy-driven tool sandboxing** as a first-class architectural layer, not a bolt-on.
- **What we reject:**
  - The hub-and-spoke **local gateway** deployment model. Kodama is cloud-first for MVP; we do not need a localhost WebSocket control plane.
  - The "one agent serves many channels" framing. Kodama's channels are narrow (the app, and eventually a provenance admin surface).
  - Delegating the agent turn loop. We want this loop explicit and owned, because it is where the provenance-binding and policy enforcement live.

### Hermes Agent (Nous Research)

- **Link:** <https://github.com/NousResearch/hermes-agent>
- **What it is:** A self-improving personal AI agent with a built-in learning loop: it creates skills from experience, improves them during use, nudges itself to persist knowledge, and searches its own past conversations. Concrete implementation notes: the core is a synchronous `AIAgent` class that handles provider selection, prompt construction, tool execution, retries, fallback, compression, and persistence. Session state lives in SQLite with FTS5 full-text search, with lineage tracking across compressions. It supports three API modes (OpenAI chat completions, OpenAI Codex / Responses, Anthropic Messages) unified behind a single internal message format. Memory providers and context engines are **pluggable single-select** plugins.
- **What we take:**
  - **Plugin-based memory providers and context engines** as a shape for pluggability. Our `VectorIndex`, `Graph`, and `EvidenceStore` interfaces are cousins of this pattern.
  - **Iteration budgets shared across parent and subagents**. A presence conversation can spawn a Slow Thinker prefetch, a PKG writer, and an emotion reader &mdash; the *total* LLM calls across that tree must stay bounded.
  - **Provider abstraction** that unifies chat-completions-style, Responses-style, and Anthropic-messages-style tool calling behind one internal format. Our `LlmClient` does this.
  - **Session DB with FTS5** as the baseline design for the evidence and transcript stores. Lightweight, auditable, resumable, works locally or in the cloud with near-zero friction.
- **What we reject:**
  - Terminal TUI as the primary surface. Kodama's primary surface is voice + a mobile app.
  - "Run it on a $5 VPS or GPU cluster" as a deployment axiom. Our MVP runs in a specific region, co-located with our primary LLM provider, because voice-latency budgets demand it.
  - Autonomous skill creation from experience at MVP. The long-term ambition is interesting, but uncontrolled self-modification conflicts with the provenance-binding constraint.

## 3. Voice agent patterns

### LiveKit &mdash; *Voice Agent Architecture: STT, LLM, and TTS Pipelines Explained*

- **Link:** <https://livekit.com/blog/voice-agent-architecture-stt-llm-tts-pipelines-explained>
- **What it is:** A production-oriented description of the cascaded STT &rarr; LLM &rarr; TTS architecture that almost every deployed voice agent uses today, with concrete latency targets per stage. Also covers realtime speech-to-speech (OpenAI Realtime API, Gemini Live) as an alternative that trades control for prosody.
- **What we take:**
  - The **streaming + pipelining** discipline: STT streams partials to the LLM, the LLM streams tokens to TTS, TTS streams audio back. Nothing waits for the stage before it to finish.
  - The **per-stage latency budget** (transport &lt;50ms, STT first partial 100&ndash;200ms, LLM TTFT 200&ndash;400ms, TTS TTFA 100&ndash;300ms, total &lt;1s). These numbers appear directly in [`00-overview.md`](00-overview.md#latency-retrieval-loop).
  - The **region colocation** rule: orchestrator, STT endpoint, LLM endpoint, and TTS endpoint should all be within ~10ms of each other. A single 80ms mis-routed hop blows the budget.

### Building Enterprise Realtime Voice Agents from Scratch (arXiv 2603.05413)

- **Link:** <https://arxiv.org/abs/2603.05413>
- **What it is:** A technical tutorial that benchmarks native speech-to-speech models (Qwen3-Omni) against cascaded streaming pipelines (Deepgram STT + vLLM-served LLM + ElevenLabs TTS). Finding: native S2S currently runs at ~2&times; realtime with ~13s TTFA, lacks function calling, and has no incremental audio output. Cascaded pipelines hit P50 TTFA under 1 second *and* support tool calling.
- **What we take:**
  - **Cascaded streaming is the right architecture today.** We do not make native S2S a load-bearing assumption for MVP. We leave it as a future upgrade path once tool calling and streaming audio output are production-ready.
  - **Sentence buffer** as the orchestration primitive between LLM tokens and the TTS stream. We do not wait for a full response; we send the first complete sentence to TTS as soon as it's ready.
  - **Function calling is non-negotiable.** Our retrieval, citation, and show-on-screen behaviors are all tool calls. Any model that can't stream-with-tools is out.

### VoiceAgentRAG &mdash; *Solving the RAG Latency Bottleneck in Real-Time Voice Agents* (arXiv 2603.02206)

- **Link:** <https://arxiv.org/abs/2603.02206>
- **What it is:** A dual-agent architecture inspired by Kahneman's System 1 / System 2. A background **Slow Thinker** monitors the conversation stream, predicts likely follow-up topics with an LLM, and pre-fetches relevant chunks into a FAISS semantic cache. A foreground **Fast Talker** reads only from this sub-millisecond cache on the hot path and falls back to the vector DB only on cache miss. Reported results: 75% cache hit rate, 316&times; retrieval speedup on hits, 16.5s of cumulative latency saved over 150 hits.
- **What we take:**
  - The **dual-agent split is the centerpiece of our retrieval loop.** Fast Talker is on the voice hot path; Slow Thinker runs in parallel during the user's speaking turn and during the previous agent utterance.
  - **Semantic cache in-process** (FAISS or pgvector in-memory) as the sub-millisecond layer that insulates the voice loop from cloud vector-DB variance.
  - **Priority signals from cache misses.** When the Fast Talker misses, the Slow Thinker gets a priority event to fill in that area on the next round.

## 4. Personal memory and digital-twin systems

### M2A &mdash; *Multimodal Memory Agent with Dual-Layer Hybrid Memory* (arXiv 2602.07624)

- **Link:** <https://arxiv.org/html/2602.07624v1>
- **What it is:** Two cooperating agents (ChatAgent for dialogue, MemoryManager for storage operations) over a **two-tier memory**: a raw message store (immutable conversation log) and a semantic memory store (high-level observations). The two tiers are linked by `evidence_ids`, enabling progressive narrowing from coarse semantic search to fine-grained raw context. Retrieval is **tri-path**: dense text vectors + BM25 sparse + cross-modal image embeddings, fused via Reciprocal Rank Fusion.
- **What we take:**
  - The **evidence-linked two-tier memory** is almost exactly our evidence-store + PKG design. Every generative assertion cites an `evidence_id`; the evidence store points back to the raw media segment (audio timestamp, video frame range, document chunk) so recipients can verify for themselves.
  - **Tri-path retrieval (dense + BM25 + cross-modal) with RRF** as our default retrieval strategy. Dense for "vibe" matching, BM25 for exact names and places, cross-modal for "show me the photo with Dad's guitar."
  - **Iterative reasoning-driven retrieval** inside a single agent turn: first pass on semantic memory, then drill into raw evidence, possibly another round, until confidence threshold met or budget exhausted.

### PersonalAI / AriGraph &mdash; *Towards digital twins in the graph form* (arXiv 2506.17001)

- **Link:** <https://arxiv.org/html/2506.17001v1>
- **What it is:** An architecture that builds and maintains a **knowledge graph as the LLM's external memory**, extending AriGraph with both standard edges and two types of hyperedges. The graph is updated by the LLM itself; retrieval uses graph connections plus embedding proximity. Extensions add temporal qualifiers to handle contradictions-over-time ("what Dad thought in 1995 vs. 2015").
- **What we take:**
  - **A Personal Knowledge Graph as the structural complement to the vector index.** Vectors are great for "what does this remind me of"; graphs are great for "who is Ana, and what is her relationship to this story, and when did they stop speaking." We need both.
  - **Temporal qualifiers** on edges. A donor's views, relationships, and opinions evolve. We annotate edges with time ranges so the agent can surface the appropriate era.
  - **LLM-constructed hyperedges** as the extraction pattern from raw interviews into the graph.

### EpisTwin &mdash; *Epistemic Twin, neuro-symbolic personal graph RAG* (arXiv 2603.06290)

- **Link:** <https://arxiv.org/pdf/2603.06290v1>
- **What it is:** A neuro-symbolic framework that constructs a Personal Knowledge Graph from multimodal user data and serves queries via a "cooperative neuro-symbolic orchestrator" &mdash; a dynamic state machine that transitions between symbolic graph traversal and neural visual refinement based on the epistemic confidence of the current state. Introduces the PersonalQA-71-100 benchmark for fragmented personal data.
- **What we take:**
  - **On-demand deep visual refinement.** When the agent's graph walk surfaces a photo as evidence, we pass that photo through a VLM at retrieval time to re-ground the symbolic entity in its raw pixel context. We don't pre-caption every photo; we refine only what is about to be cited.
  - **Confidence-driven mode switching** between "traverse the graph" and "look at the raw evidence." The harness owns this state machine; the LLM just proposes the next step.
  - **Structural decoupling of reasoning from storage.** Graph stores facts; LLM reasons; orchestrator arbitrates.

### Crafting Personalized Agents &mdash; Editable Memory Graphs

- **Link:** <https://www.promptlayer.com/research-papers/crafting-personalized-agents-through-retrieval-augmented-generation-on-editable-memory-graphs>
- **What it is:** A research framing of RAG over an editable memory graph &mdash; memory as a dynamic, user-editable structure rather than a frozen vector store. Emphasizes add / edit / delete as first-class operations, not retraining events.
- **What we take:**
  - Memory mutability as a design principle. Recipients can correct the presence ("Mom's accent was different"), and donors can revise during their lifetime. Corrections are first-class events with provenance, not silent overwrites. This directly supports `product-principles-questions.md` &sect;4.6 (the Ship-of-Theseus concern &mdash; our answer is "corrections are audited, and the unedited original stays in the evidence store").

### Mnemosyne (manohar6317/mnemosyne)

- **Link:** <https://github.com/manohar6317/mnemosyneManohar>
- **What it is:** The closest prior art to kodama as a *product*: a multimodal AI memory archive that preserves a person's voice, personality, and stories using hybrid RAG (Gemini + Llama 3 via Groq) and vector embeddings (Pinecone). The UI talks to the departed person in first person ("I"). Stack: React + FastAPI + Gemini Flash (vision) + Groq-hosted Llama 3 (chat + Whisper STT) + Pinecone (vectors) + Postgres (accounts). Planned features include ElevenLabs voice cloning.
- **What we take:**
  - **Confirmation that the overall stack shape works.** A hosted LLM + hosted STT + hosted TTS + hosted vector DB + relational DB is the baseline for this product category. We are not inventing new infrastructure categories.
  - The idea of a **Creator Mode** and a **Visitor Mode**. In our vocabulary: donation is one app flow, retrieval is another; a single app with two deeply different modes and different permission sets.
- **Where we differentiate:**
  - **The harness.** Mnemosyne is a chat-with-RAG wrapper. Kodama is an agent with a harness, with provenance binding, tool-calling, subagents, and a policy layer. This is the core engineering bet.
  - **The physical ritual.** A bonsai and an NFC key change the product's emotional contract in ways a pure app cannot.
  - **Ethics layer.** Consent architecture, dependency detection, retirement lifecycle, and calibrated abstention are product features, not afterthoughts. Most of the 2025&ndash;2026 cohort of "talk to the deceased" products treats this as a legal disclaimer problem; we treat it as a design problem.

## 5. Why we build from scratch

Given all of the above, why not fork OpenClaw or Hermes and customize?

1. **None of them has provenance binding as a load-bearing constraint.** In our agent, "no citation, no output" is enforced at the harness boundary. Retrofitting that into an existing loop means rewriting the loop.
2. **None of them is voice-first with sub-second latency as a hard budget.** Hermes is TUI-first; OpenClaw is message-platform-first. Adding WebRTC, Fast/Slow decoupling, and streaming-with-tools to either is a larger project than writing a focused harness from scratch.
3. **Our policy layer is unusual.** Dependency detection, calibrated abstention, retirement/fade lifecycle, consent-aware retrieval &mdash; these are not afterthoughts, they sit between the model and every response.
4. **Our surface is narrow.** We have one conversational surface (the app) plus an admin/processing surface. We do not need 18 channel adapters, TUI, slash commands, cron scheduler, or distributed runtime.
5. **We keep the learnings, not the code.** The patterns in this document &mdash; lane queues, dual-agent fast/slow, evidence-linked memory, bounded subagents, iteration budgets, provider abstraction, tri-path retrieval &mdash; are portable. The code is not.

The cost is real: we write the harness. The benefit is a smaller surface to secure, audit, and evolve, tightly fitted to a product we believe nobody else is trying to build.

## 6. Additional reading (background, not adopted patterns)

These informed the thinking without contributing a concrete pattern we adopt verbatim:

- Hollanek &amp; Nowaczyk-Basinska (2024), *Griefbot ethics &mdash; MaNana / Paren't / Stay scenarios.* Already referenced from `product-principles-questions.md`; informs our policy layer.
- Lindemann (2022), *Deathbots and pseudo-relationships.* Informs the dependency-detection and rate-limiting requirements.
- Pipecat, LiveKit Agents, HuggingFace Speech-to-Speech &mdash; open-source voice agent orchestration frameworks we may adopt as the *transport* layer (see [`04-tech-stack-options.md`](04-tech-stack-options.md)) without adopting them as the agent framework.
- Model Context Protocol (MCP) &mdash; a candidate for how we expose tools to our own and externally hosted agents in the future, if we ever want to let, for example, a cloud agent call into a local DGX Spark via a standard tool interface.
