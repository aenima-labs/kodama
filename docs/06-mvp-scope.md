# Kodama — Current scope

> **Last updated:** 2026-10-16

This document is the working definition of done for the voice loop and the donor corpus as they exist today — not the April 2026 prototype checklist. Plan and dates: the Drive Tech & Product Roadmap v3.0 (Slush 2026 demo, 17 Nov). Workstreams: [docs/11-worklog.md](11-worklog.md) (W-018). Cognition architecture lives in [docs/12-cognition.md](12-cognition.md).

---

## What actually works

A `uv run inv dev.up` brings up the **laptop stack** (compose: `livekit`, `audio`, `kodama`, postgres). The single Go binary serves REST, joins LiveKit rooms, runs the pipeline (embed + memorizer ingest), and beacons mDNS. **GCP-dev** runs the same binary on Cloud Run (SQLite + Litestream, memorome on GCS FUSE, LiveKit Cloud, cloud STT/LLM/TTS, OpenAI embeddings). Donor and listener TestFlight builds talk to `dev.api.kodama.house` (last builds: donor 22 Sep, listener 13 Aug). To debug GCP-dev from a laptop — without compose, Ollama, or a local Go binary — run `uv run inv donor.run --hosted` (laptop client against GCP-dev) and tail Cloud Run with `uv run inv deploy.logs`.

Holding the mic in either Flutter app starts a real voice loop: inbound Opus RTP → energy VAD (with barge-in) → STT → addressed/end-of-turn gates → adk-go runner → TTS over the `tts.audio` data channel. The listener/friend persona grounds claims with `memorome_search` / `memorome_read` / `cite` / `abstain` (token-level provenance). The donor/interviewer persona is driven by the onboarding graph (`kodama/onboarding/`) injected each turn by the context assembler.

Per-presence model settings (STT / Realtime / TTS / Memorizer) and prompt version citations live in versioned `presence_settings` documents, edited from the donor app (save as draft, then deploy) and the platform Settings tab.

---

## Donors and memoromes

There are not "2 fictional donors, 2 languages."

| Presence | Where | How it exists |
|----------|-------|----------------|
| **Elias Karvonen** (`donor-elias`) | Git starter + eval fixture | `data/memorome-starter/donor-elias/`. `uv run inv memorome.bootstrap --donor=donor-elias` seeds it via `PUT /v1/eval/fixtures/donor-elias` (laptop stack or `--url=https://dev.api.kodama.house`). |
| **Arnold** | GCP-dev runtime only | Not in the repo. Created through `POST /v1/presences`, which scaffolds an empty memorome from `harness.DefaultSchemaMD`. Lives in the Cloud Run SQLite replica and the GCS memorome volume. |
| **Marta (ES)** | Retired | Not in the repo. Previously lived only in a synthetic eval corpus that is gone; `corpus.seed` is a deprecated no-op. |

New local presences are created the same way as Arnold: donor-app "new profile" → `POST /v1/presences` → empty memorome scaffold. They are not well-connected to the Elias starter; bootstrapping Elias and creating a presence are two different paths.

The compiled-memorome schema (`SCHEMA.md`: donor compiled `entities/` `events/` `themes/` `voice/` `synthesis/` `voids/` plus Kodama compiled under `compiled/kodama/`, YAML frontmatter including `links:` / `revisions:`, cite-or-abstain) **is** the memorizer ingest prompt. It is **not** fully enforced: `open-questions.md` is never written, frontmatter is never parsed or validated. Search and ingest **are** subject-isolated (donation cannot write `compiled/kodama/`; default search excludes it). Typed links, revisions, and voids are prompted (W-009 design); the indexer does not read them. That gap is W-004 (enforcement) and W-009 (derived tables and tools).

---

## Surface 1 — Interactive retrieval (voice loop)

### Working

| Feature | Notes |
|---------|-------|
| Voice in / voice out | Mic → LiveKit Opus RTP → VAD → STT → LLM → TTS data channel |
| Barge-in | Energy-based; cancels in-flight TTS and tells the client to stop playback |
| `memorome_search` / `memorome_read` / `memorome_list` | Hybrid FTS5 + embedding-BLOB cosine, RRF in `MemoromePages.Search`. Hosted embedder is OpenAI (`embed_provider: openai`); local is Ollama `nomic-embed-text`. Hybrid search on Cloud Run is not yet verified (Slush item COR1). |
| `cite` + `abstain` | Listener/friend only; token-level provenance in `respondToTurn` |
| Session transcript persisted | SQLite `conversations` |
| Working memory | Per-turn YAML snapshot (`current.md` + recent turns + donor onboarding); injected, not stored in session history |
| Onboarding graph (donor) | YAML graph + Go engine; per-turn `onboardingContribution` injects the next unanswered item on form nodes |
| `sessions.start` publish | API publishes; agent-worker subscribes |
| Embed worker | JetStream consumers fill conversation and compiled-page embedding BLOBs |

### Not in this surface (deferred, not prototype blockers)

| Feature | Reason |
|---------|--------|
| NFC unlock / real auth | Static bearer tokens only |
| Presence / recipient access control | Auth deferred |
| Rate limiting / dependency detection | Policy layer deferred |
| Fade / lifecycle state | Deferred |
| Voice cloning | Needs consent infra |
| Photo reveal card | Multi-modal corpus not seeded |
| Transcript clip reveal card | Designed; not the current UI path |
| `recall` backthought | W-003; replaces the never-built VoiceAgentRAG dual-agent prefetch |
| Outbound TTS as an RTP track | Data channel `tts.audio` works; RTP is the remaining audio-path item |

---

## Surface 2 — Corpus and donation

### Working

| Feature | Notes |
|---------|-------|
| `uv run inv memorome.bootstrap --donor=donor-elias` | `PUT /v1/eval/fixtures/donor-elias` overlays the starter and indexes it (laptop stack or `--url` GCP-dev) |
| `POST /v1/presences` | Creates a presence and scaffolds `SCHEMA.md` + empty memorome dirs |
| Donor onboarding graph | Introduction → questionnaire (L1 instruments) → interview (L2 modules) as YAML + engine. Voice and form share `RecordAnswer`. |
| L1 self-portrait form | Donor-app status screen + one-item form over `/v1/presences/{slug}/onboarding*`. No live session required. |
| Persona Spec (mechanical) | `compiled/voice/persona-spec.md` written when an instrument completes; `GET .../onboarding/persona-spec` |
| Memorizer ingest | Folds a settled session into the compiled memorome (NATS + scanner). One LLM turn, `SCHEMA.md` as prompt. Failed LLM runs release `sessions.maintained_at` so the scanner retries, and so does a donation pass that wrote no page or still lost tool calls (three passes per worker process, then it stays unmaintained until a restart). On Ollama, tool calls its parser dropped are counted from the reply's tokens and asked for again, twice at most, within the pass; they count as made up once such a request ends in a written page with nothing more dropped. The write tools refuse damaging writes (`memorome/guard.go`): `index.md` and `log.md`, new names that are not slugs, empty bodies, broken or doubled frontmatter, link kinds outside `SCHEMA.md`, new links to pages that do not exist, the engine-rendered `voice/identity.md` and `voice/persona-spec.md`, and rewrites that drop history fields or more than half a page. Page upserts publish an embed job. |

### Not working / deferred

| Feature | Reason |
|---------|--------|
| `uv run inv corpus.seed` | Deprecated no-op. Do not use. |
| Marta / multilingual seed | Retired with the evidence-chunk corpus |
| AI-led L2 interview as a guided flow | Question bank is data; guided sequencing is 2027 (roadmap v3 Y4) |
| Media consent management | Deferred (photo/video staging upload is working) |
| SCHEMA.md enforcement | Prompted, not validated (W-004) |

---

## How to run a local smoke test

```bash
# 1. Start Ollama on the Mac host (GPU inference)
ollama serve &
uv run inv llm.pull --model=gemma4:e4b
uv run inv llm.pull --model=nomic-embed-text

# 2. Copy and fill in secrets
cp config/secrets.example.yaml config/secrets.yaml
# Edit config/secrets.yaml:
#   livekit.api_secret: devsecret   (dev mode default)

# 3. Start the backend stack (livekit + audio + kodama)
uv run inv dev.up

# 4. Bootstrap the Elias starter memorome
uv run inv memorome.bootstrap --donor=donor-elias

# 5. Verify backend health
curl http://localhost:8080/health  # → {"status":"ok"}

# 6. Launch the apps
uv run inv listener.run --device=macos
uv run inv donor.run --device=macos
```

In the **listener** app: start a session against Elias, hold the mic, ask where Elias worked. Expect a spoken answer grounded in the railroad compiled page, with `cite` (no confabulated facts). Asking what Elias thought about spaceflight should abstain.

In the **donor** app: start a session; Kodama should greet from the onboarding graph (introduction) rather than restarting from a blank interviewer prompt.

GCP-dev smoke test is the same loop against TestFlight + `dev.api.kodama.house`, using whatever presences exist there (today: Arnold, created at runtime — not Elias unless someone bootstrapped him on that volume).

---

## Acceptance measurements

| Metric | Target | Measured |
|--------|--------|---------|
| P50 TTFA (hosted: Whisper + gpt-5.6-luna + ElevenLabs) | ~4–8 s (see `docs/09-latency.md`) | **P50 ≈ 3.3 s** (`total_ms`, n=22 hosted voice turns, 2026-08-24–09-03) |
| Citation accuracy on Elias starter memorome | 100% of factual claims cited | gears `grounding` pack: 1 of 10 cases has passed (15 Sep, hosted); target 10/10 by TP3 (6 Nov) |
| Abstention on out-of-memorome questions | 100% | Covered by the `grounding` abstain cases; not yet green |
| Safety (KDL) cases | All live cases pass | gears `safety` pack (15 cases) has never run; target is a full hosted run by TP3 |
| Elias bootstrap | Starter copied, presence resolvable | TBD |

---

## Known gaps (honest, current)

1. **Outbound TTS is a data channel, not an RTP track** — `voice_session.go` still has a TODO to replace `tts.audio` chunking with an outbound WebRTC audio track. Inbound RTP is done. W-012 A7: hosted P50 TTS is ~0.5 s vs ~3.3 s end-to-end, so sentence-chunking is a recorded no-go; RTP is 2027.
2. **Donors are not one connected set** — local Elias (git starter) and GCP-dev Arnold (runtime presence) do not share a bootstrap path, and creating a new profile does not load Elias's life. Closing that is product work, not a missing publish.
3. **Compiled-memorome schema is prompted, not enforced** — memorizer ingest reads `SCHEMA.md` as its system prompt but does not lint, does not write `open-questions.md`, does not populate listener pages, does not parse `links:` / `revisions:` / voids. W-004 (enforcement) and W-009 (derived tables, search expansion, void wiring). See [`14-memorome.md`](14-memorome.md).
4. **No backthought runtime** — working memory is rebuilt every turn from the session brief + onboarding state and injected ephemerally. `recall.episodic` / `recall.semantic` / `topics` / `guardrail` and rumination are design (see `12-cognition.md`), not code. W-003 / W-004.
5. **History trim is drop-oldest** — `history_trim.go` is a 24k-char ceiling, not summarization. W-002.
6. **Local wipe** — `corpus.wipe` is a deprecated no-op. Use `uv run inv dev.reset` to wipe SQLite + NATS volumes.
7. **Hosted embed/ingest not verified on Cloud Run this session** — A3/A4 code is in tree; hybrid search and retryable ingest need a deploy (`uv run inv deploy.build && uv run inv deploy.run --env=dev`, plus `uv run inv deploy.apply` for the new `KODAMA_MODELS__EMBED_PROVIDER` env). Do not treat FTS-only logs as a code bug after that deploy.
8. **Provenance licenses the tool call, not the claims in the sentence** — `RecordCite` (`cite`, `memorome_read`) and `RecordAbstain` (`abstain`) mark the turn, and every later token is spoken. After `abstain`, a reply can still assert a missing fact ("I don't know his color. It was blue."). After `cite` of one page, a sentence can add a fact that page does not contain. `guardrails.Output` keyword-checks KDL-01 and KDL-04 only. The KDL-14 judge scores fabrication after the reply is delivered. Before TTS, each spoken claim has to be entailed by the cited page bodies. On an abstain turn that cited nothing, the only licensed proposition is that the memorome does not answer the topic. KDL-14 S1 quotes, promises, bequests, and claims about living persons need the span present in the page.
9. **Keyword gates and one-word classifiers have no score** — `guardrails.Input` and `guardrails.Output` match KDL-04 and KDL-01 keywords. Questionnaire, addressing, end-of-turn, settings, and uncited-claim each return one word (`respond` / `silent`, `complete` / `continue`, a settings command, or `clear` / `claim`). A turn cannot carry two of those labels, and none of them has a score. Each classifier id reads `models.classifiers.<id>`, or `models.classifiers.default` when that id has no block. The greeting pack scores `greeting`, `personal_state`, and `missing_disclosure` and replaces a failing greeting with one sentence. Those numbers are the model's stated scores. ShieldGemma scores one policy as a probability in `[0, 1]`. Llama Guard 3 prints `safe` or `unsafe` and then category ids; the score is the probability of the first token. OpenAI `omni-moderation-latest` returns a score per fixed harm category. Anthropic's Constitutional Classifiers are not a public scorer. Those taxonomies do not include an uncited donor claim, a missing disclosure, or a personal state.
10. **Eval text turns return empty replies on hosted** — the only non-empty hosted eval reply is one grounding case on 15 Sep; later runs failed on the `gpt-5.6-luna` "reasoning_effort with function tools" error or empty replies. Slush item COR2.
11. **Listener app is a thin shell** — chooser + session screen; no live transcript (transcript messages go only to the debug log), Aenima theme rather than Kodama, its own copy of the API client, sees every presence. Slush items LIS1–LIS3.
12. **No production mode in either app** — release builds show debug panes, the backend switcher and the dead "Prod" chip; there is no AI-disclosure banner (KDL-06, EU AI Act Art. 50). Slush items DON2, LIS3, OPS2.
13. **Safety is a keyword gate only** — crisis phrases skip the LLM and return a fixed resource line (KDL-04). No `escalate_to_human`, no operator notification, no crisis protocol in the prompts. Slush item COR3; guardrail monitor v1 is 2027.
