# Kodama — Architecture

> **Last updated:** 2026-12-01

Cognition (fast path, backthoughts, memorizer, synchronization): see [`docs/12-cognition.md`](12-cognition.md).

---

## Component map

![Kodama components](img/kodama-components.svg)

Generated: `uv run inv docs.architecture` renders `docs/img/kodama-components.{dot,svg,png}` from the component model in `tasks/_architecture.py`; `--check` fails CI when the committed `.dot` is stale. Two Cloud Run services: `kodama-api` (family apps, voice, memorome) and `kodama-platform` (the operator service at `platform.kodama.house`: one image where the Next frontend proxies to the catalog API, OAuth, and the Circumstances eval launcher in the same container). Operators do the same platform work from `kdctl` (`backend/cmd/kdctl`): `kdctl login` finishes Google's existing web sign-in on a loopback, then sends a 24-hour bearer signed with `platform.session_secret`. `currentOperator` loads that operator row, the same one a browser cookie would, so the audit actor stays the operator's email. The bearer is not `auth.admin_token`, which stays empty on GCP. The presence catalog is Postgres; sessions and the memorome index stay in SQLite. Vocabulary: [`13-glossary.md`](13-glossary.md) "Apps and services".

## Layer map (kodama-api process)

```mermaid
flowchart TB
    subgraph apps [Flutter apps]
        Donor[apps/donor]
        Listener[apps/listener]
        LKClient[LiveKit client-sdk-flutter]
    end
    subgraph bin [Single Go binary: kodama]
        API[api goroutine\nREST + session token]
        AW[agent-worker goroutine\nadk-go + harness]
        PW[pipeline-worker goroutine\nembedding + memorizer ingest]
        DISC[discovery goroutine\nmDNS beacon]
        NATS_EMB[embedded NATS JetStream]
        SQLITE[embedded SQLite\nFTS5 + embedding BLOB]
    end
    subgraph audio [Python audio sidecar]
        STT[POST /v1/audio/transcriptions]
        TTS[POST /v1/tts]
    end
    subgraph infra [External services]
        LKServer[LiveKit SFU]
    end
    OLL[Ollama on Mac host\ngemma4:e4b + nomic-embed-text]

    Donor --> LKClient
    Listener --> LKClient
    LKClient <--> LKServer
    Donor --> API
    Listener --> API
    LKServer <--> AW
    API --> SQLITE
    API --> NATS_EMB
    AW --> audio
    AW --> OLL
    AW --> SQLITE
    AW --> NATS_EMB
    PW --> OLL
    PW --> SQLITE
    NATS_EMB --> PW
```

Local compose runs three containers (`livekit`, `audio`, `kodama`). Ollama stays on the Mac host for Metal. Cloud (GCP dev) is the same Go binary on Cloud Run, SQLite replicated with Litestream to GCS, memorome markdown on a GCS FUSE volume, LiveKit Cloud, and cloud STT/LLM/TTS providers. See [`docs/10-gcp-setup.md`](10-gcp-setup.md) and [`docs/04-stack.md`](04-stack.md).

---

## 1. Mobile apps (Flutter)

- **Two apps:** `apps/donor/` (story donation / onboarding) and `apps/listener/` (companion conversation). Shared session, login and UI live in `packages/kodama_core`; the design tokens live in `packages/aenima_brand`.
- **LiveKit** carries audio both ways as WebRTC Opus tracks: the microphone in, and Kodama's voice out on the agent's `kodama-voice` track ([`22-cascade-voice-track.md`](22-cascade-voice-track.md)). Events and, with `voice.audio: clips`, speech clips (`tts.audio`) go over the data channel.
- **Config generated** at build time by `uv run inv donor.config-gen` / `listener.config-gen`. Donor and listener TestFlight builds default to hosted `dev.api.kodama.house` (the only hosted environment; `api.kodama.house` has no DNS).
- Donor app discovers a local backend via **Bonjour/mDNS** (`_kodama._tcp`). The mDNS beacon runs inside the `kodama` binary.
- Native and loopback builds use a static bearer token (`auth.donor_token` / `auth.listener_token`) baked into generated config. Hosted web (`donor.kodama.house`, `listener.kodama.house`, and a build served from a laptop at `local.kodama.house`) bakes none. It signs in one of two ways:
  - **Passkey** (the stand-in for the NFC unlock: the pads in the catalog bind a presence, not a person, so a passkey says who is holding the device; a later NFC pad maps to the same listener record). A WebAuthn passkey on `kodama.house`, kept by the browser or a password manager such as LastPass, opens one presence in one role, for the donor or a **named listener**. The app goes straight to that presence; with no passkey the presence chooser stays. A platform enrollment link (`<app url>/l/enroll/<code>`; the web apps still accept the older `?enroll=<code>`) creates the passkey. On iOS and macOS the apps use AuthenticationServices through `packages/kodama_passkeys`: they carry `webcredentials:kodama.house`, and `https://kodama.house/.well-known/apple-app-site-association` in the `aenima-labs/kodama-website` repository lists them. The iOS apps also claim `/l/*` on their own hosts (`applinks:`), so on an iPhone with the app installed the enrollment link opens in the app, which enrolls there; elsewhere it opens the web app. Either way the passkey works in both. Android keeps the presence chooser and does not claim enrollment links.
  - **QR handoff.** The browser shows a QR, the matching phone app approves it, and the browser gets a device token of that role. It opens what the phone's own token opens: a phone signed in with a passkey passes on its presence, listener and passkey, so revoking the passkey signs the browser out too. Only a phone on a deployment token pairs a browser that opens every presence.

---

## 2. Realtime transport (LiveKit)

- Local: `livekit-server --dev` in Docker. Fixed API key `devkey` / secret from `config/secrets.yaml`.
- Cloud: LiveKit Cloud; URL and keys from Secret Manager.
- The agent worker joins the session room as a backend participant via `server-sdk-go`.
- Inbound: WebRTC / Opus 48 kHz. `internal/livekit/room.go` decodes RTP, resamples to 16 kHz PCM, and runs energy-based VAD with barge-in. Decoding the room's track on the server, rather than having the app record and upload WAV (the Flutter `record` package), was chosen in Aug 2026 and keeps audio encoding out of the apps. The VAD counts silence in RTP time (`rtpClock`), because clients publish with Opus DTX and send few packets once the speaker stops.
- Outbound: the agent publishes an Opus track, `kodama-voice`, and sends one 20 ms frame every 20 ms; the cascade decodes each TTS clip onto it and Gemini Live streams onto it ([`22-cascade-voice-track.md`](22-cascade-voice-track.md), [`21-gemini-live.md`](21-gemini-live.md)). `voice.audio: clips` (or a build without cgo, which has no Opus encoder) falls back to `tts.audio` clips on the data channel, at most 800 bytes a message (`harness/data_limit.go`).

---

## 3. Single Go binary (`kodama`)

The previous binaries (`cmd/api`, `cmd/agent-worker`, `cmd/pipeline-worker`, `cmd/discoveryd`) live as goroutines in `cmd/kodama`, sharing one config load, one SQLite DB, one NATS connection, and one slog logger. `cmd/agent-worker` and its Dockerfile are gone; the other standalone `cmd/*` entrypoints still exist for running a subsystem in isolation. `cmd/kdctl` is not one of those goroutines: it is the operator CLI for the platform API.

### API goroutine (`internal/app/api`)

- `POST /v1/sessions` → creates a session row, issues a LiveKit join token, publishes `sessions.start`. Returns immediately (`status: starting`); the worker has not joined yet.
- `POST /v1/sessions/{id}/join` → blocks until the worker has subscribed to `sessions.{id}.turn` (HTTP equivalent of LiveKit `JoinRoom`), or 409 if the session ended first, or 504 if it never becomes ready.
- `POST /v1/sessions/{id}/turns` → typed text turn: the eval token on an eval presence, or a named listener on their own text-mode session (`inv demo.api`). 409 unless the session is ready.
- Passkeys (`passkey_api.go`, `go-webauthn`): `POST /v1/passkeys/register/{begin,finish}` enrolls from an invite code; `POST /v1/passkeys/login/{begin,finish}` signs in with a discoverable credential. Both mint a catalog device token carrying the presence, the role, the listener and the passkey. Relying party `auth.webauthn_rp_id` (`kodama.house` on GCP) and exact origins `auth.webauthn_origins`. A session started with such a token takes its listener from the token and may open only the token's presence, unless the passkey is an admin passkey (`passkeys.admin`, set on the platform): its tokens see every presence in `GET /v1/presences` and may open any of them, joining unnamed on a presence other than their own. Every route about one presence or session checks the token against it (`auth.go`: `donorPresence`, `opensPresence`, `opensSession`). Memorome files and the media list need a donor token for that presence or the platform's admin token; listeners never read files. `GET /v1/presences` needs a token.
- `GET /v1/sessions/{id}` → session document (`status` `starting` | `ready` | `ended`, plus turns).
- Presence CRUD: `GET/POST /v1/presences`, `DELETE /v1/presences/{slug}`, `GET/PUT /v1/presences/{slug}/settings`. Creating a presence scaffolds its memorome from `harness.DefaultSchemaMD`.
- `GET /v1/model-options` — catalog for the donor app's model-settings screen.
- `GET /health`, `GET /ready` (not `/healthz`/`/readyz` — those paths are reserved and intercepted by Cloud Run's Google Front End).

### Agent-worker goroutine (`internal/app/agent`)

- Subscribes to NATS `sessions.start`. Voice sessions join the LiveKit room; `text_mode` eval sessions skip LiveKit and mark ready after subscribing to `sessions.{id}.turn`. `DELETE /v1/eval/trials/{slug}` publishes `sessions.{id}.stop` so that worker exits.
- Per-session goroutine runs an adk-go runner (`google.golang.org/adk/v2` v2.8.0) with the harness layers in `internal/harness/`.
- Hot path per turn: RTP decode + VAD → audio sidecar STT → addressed/end-of-turn gates → working-memory assemble → adk runner (WM injected by `BeforeModelCallback`, not stored in session history) → TTS → the `kodama-voice` track in the LiveKit room. See [`docs/12-cognition.md`](12-cognition.md).
- Also runs `memorome.Indexer` (`backend/memorome`): startup sweep + fsnotify watch keeping the `memorome_pages` SQLite table in sync with on-disk markdown.

### Pipeline-worker goroutine (`internal/app/pipeline`)

- Pulls from NATS JetStream consumers for embeddings (conversations + compiled pages) and memorizer ingest.
- **Memorizer ingest** (`memorizerIngest`): a post-session LLM agent that reads a transcript and updates the compiled memorome, following the conventions in the presence's `SCHEMA.md` (used verbatim as the system prompt). The write tools enforce part of it and refuse damaging writes (`memorome/guard.go`): `index.md` and `log.md`, new names that are not slugs, empty bodies, broken or doubled frontmatter, link kinds outside `SCHEMA.md`, new links to pages that do not exist, the engine-rendered `voice/identity.md` and `voice/persona-spec.md`, rewrites that drop history fields or more than half a page, and a changed donor claim without a new `revisions:` entry. A failed LLM run releases `sessions.maintained_at` so the scanner retries, and so does a donation pass that wrote no page or still lost tool calls (three passes per worker process, then the session stays unmaintained until a restart). On Ollama, tool calls its parser dropped are counted from the reply's tokens and asked for again, twice at most, within the pass. Page upserts publish an embed job. Two paths both call the same function, guarded by an atomic claim on `sessions.maintained_at`:
  - **Fast path** — event-triggered. `VoiceSession.maybePublishMaintainJob` publishes a `memorome.maintain.session` NATS message when a session ends; a serial JetStream consumer (`MaxAckPending: 1`) picks it up.
  - **Scanner path** — `runMemorizerScanner` runs on a fixed interval (`pipeline.maintain_interval_ms`, default 60s). It looks for sessions whose turns have gone quiet for at least `pipeline.maintain_settle_ms` (default 30s) but were never ingested — process restart, dropped NATS message, unclean disconnect.
- Kodama does not wait for the memorizer at conversation time. Continuity is a fast, deterministic read (`harness.BuildSessionBrief`) plus, for the donor role, the onboarding-state contribution.
- Turns are first-class SQLite rows (`conversations`), not a JSON blob on the session. Continuity across sessions is that session-start brief (`compiled/synthesis/current.md` plus recent turns), not a replayed history; within a session the history is the ADK in-memory session, trimmed drop-oldest by `history_trim.go`. Settled Aug 2026.

### Working memory (`internal/harness/brief.go` + `context_contributions.go` + `context/assembler.go`)

- Rebuilt every turn (including speak-first) — no LLM call. `promptctx.Request` carries role, turn text, and ids so later recall contributions can be conversation-conditioned.
- Contributions go through `promptctx.Assembler`: `briefContribution` (`compiled/synthesis/current.md` + recent turns) and, for the donor role, `onboardingContribution` (current frontier node). Two-pass `Reserved` / `Priority` budgeting; output is a YAML document keyed by slot.
- A `BeforeModelCallback` injects that document into the outgoing LLM request after history trim. It is not written into the adk in-memory session, so previous assemblies cannot accumulate or go stale. Turn blobs store template name+version and contribution path hashes, not prompt text; see the prompt/tool registry TODO in [`docs/12-cognition.md`](12-cognition.md) §2.
- Donor sessions: `compiled/synthesis/current.md` (falling back to `life-overview.md`) plus the donor's most recent donation-mode turns, plus onboarding state.
- Listener sessions: donor `compiled/synthesis/current.md` (what claims can be grounded in), the listener's own conversation briefing `compiled/kodama/listeners/<listener>/synthesis/current.md`, and recent turns with that listener. A named listener (passkey sign-in) is introduced by name and relationship: "You are talking with Anton Chernov (Kodama representative). Address them by name."

### Onboarding graph (`internal/onboarding`, `kodama/onboarding/`)

The donor's journey (introduction → L1 questionnaire → L2 interview, plus void digressions) is a declarative graph in versioned YAML under `kodama/onboarding/`, embedded and run by the engine in `backend/internal/onboarding/`. Why it has this shape:

- **Data, not code.** Node scripts, branching and instrument content are YAML, never closures in code: the lesson from social-pro's onboarding (PHP arrays of closures) that could only fail at runtime.
- **Validated before it runs.** `Validate` checks every invariant the engine relies on (`inv onboarding.validate`, CI), so a malformed graph fails at build time, not mid-conversation with a donor.
- **Pinned per presence.** `onboarding_state.graph_version` is set when onboarding starts and never auto-advanced, so an edit to the YAML cannot invalidate a donor's journey in flight.
- **A real constraint on the model.** The interviewer reaches the graph only through the `onboarding_*` tools, and every call is checked against the presence's current frontier: the model cannot skip, advance or invent progress on a node that is not eligible.
- **Traversal is data.** Node visits, time per section and recorded facts are first-class SQLite rows (`onboarding_node_visits`, `onboarding_state`, `onboarding_facts`, `questionnaire_responses`), not reconstructed from logs; section durations are derived from the visits.
- **Fed through the context assembler.** The engine's current step reaches the model as the `onboarding_state` contribution in the `control` slot ([`12-cognition.md`](12-cognition.md) §2). The assembler was built generic for onboarding first, ahead of the guardrail monitor that was planned as its first consumer: onboarding needed "you are at step X, ask about Y" every turn, and two real contributions (the session brief and onboarding) tested the interface before a monitor with its own severity state would.

### Discovery goroutine (`internal/app/discovery`)

- Registers `_kodama._tcp.local.` via `grandcat/zeroconf`. In-process — no separate `discoveryd` binary required for the local stack.

### Embedded NATS JetStream

- `nats-server/v2` embedded via Go library when `nats.embed: true` (default).
- JetStream file store at `$TMPDIR/kodama-nats` (or `nats.store_dir` in config). Local compose puts it at `/data/nats`.
- Streams: `KODAMA_EMBEDDINGS` (`embeddings.pending.conversation`, `embeddings.pending.memorome_page`) and `KODAMA_MEMOROME_MAINTAIN` (`memorome.maintain.session`).

---

## 4. Audio sidecar (Python, `infra/audio/`)

One FastAPI service:

| Route | Purpose |
|-------|---------|
| `POST /v1/audio/transcriptions` | STT — `faster-whisper` (`base.en`, CPU int8). OpenAI-compatible shape. |
| `POST /v1/tts` | TTS — Piper (default) or Higgs Audio v2 (`TTS_ENGINE=higgs`). Returns WAV. |
| `GET /health` | Health check. |

Cloud deployments swap this sidecar for OpenAI Whisper / ElevenLabs via `SttClient` / `TtsClient` (see `config/gcp.yaml`).

---

## 5. Model layer

All model access goes through narrow Go interfaces in `backend/internal/model/`. Per-presence overrides live in `provider.ProfileSettings` (four independently-selectable slots: STT, Realtime, TTS, Memorizer) persisted on the `presences` row and editable from the donor app.

| Interface | Local prototype | Cloud (GCP dev) |
|-----------|-----------------|-----------------|
| `SttClient` | audio sidecar `/v1/audio/transcriptions` | OpenAI Whisper |
| `LlmClient` | Ollama `http://localhost:11434/v1` | OpenAI / Anthropic |
| `TtsClient` | audio sidecar `/v1/tts` | ElevenLabs |
| `Embedder` | Ollama `/api/embed` | same interface; provider-swappable |

The Memorizer slot is a separate LLM setting from Realtime so ingest can use a larger/slower model. Anthropic thinking-mode knobs (`thinking_mode` / `thinking_effort` / `thinking_budget`) are LLM-request parameters, not a cognition-architecture concept.

---

## 6. Data layer

Markdown on disk is the canonical memorome. SQLite carries every derived index. Postgres holds only the presence catalog (presences, operators, invites, named listeners, passkeys and the device tokens they mint, prompt versions, presence settings, eval runs) for `kodama-platform`; kodama-api mirrors catalog rows into SQLite. There is no pgvector, no pg_search, no MinIO in the running stack.

| Interface | Impl | Notes |
|-----------|------|-------|
| `ConversationStore` | SQLite + FTS5 + embedding BLOB | Hybrid FTS5 + cosine RRF; `recall_listener` uses the same pattern |
| `MemoromePageStore` | SQLite + FTS5 + embedding BLOB | Content kept in sync by `memorome.Indexer`; embeddings filled by the pipeline embed consumers |
| `MemoromeLogStore` | SQLite | Append-only changelog, mirrored to `compiled/log.md` |
| `PresenceStore` | SQLite mirror of the Postgres catalog (`CatalogPresenceStore`); SQLite alone without `database.url` | Slug → UUID; runtime settings are versioned `presence_settings` rows in the catalog |
| `MediaStore` | Filesystem (local); GCS FUSE (cloud) | Memorome + media live under `KODAMA_MEMOROME_ROOT` |

Memorome layout (per presence slug, under the memorome root):

```
<slug>/
  SCHEMA.md
  compiled/          donor subject: entities/ events/ themes/ voice/ voids/ synthesis/
  compiled/kodama/listeners/<listener>/   Kodama subject, one folder per listener: same inner taxonomy, from that listener's transcripts
  raw/               transcripts/ (both roles)  media/ (donor uploads only)
```

Starter content ships for `data/memorome-starter/donor-elias/` and the demo presence `donor-aina/`. New presences (including Arnold on GCP dev) are scaffolded at `POST /v1/presences` time from `harness.DefaultSchemaMD`.

Retrieval tools on the live agents: `memorome_search` (optional `subject=donor|kodama`; default and interviewer always donor; `kodama` means the session's own listener folder only), `memorome_read`, `memorome_list`. A listener session can read no other listener's folder, and a donor session no listener folder at all (KDL-08). The memorizer's interaction ingest may write only the listener's folder. Listener/friend additionally has `cite` / `abstain` with token-level provenance enforcement (`enforceProvenance = vs.role != "donor"`). `cite` rejects `compiled/kodama/` paths. There is no `retrieve_evidence` tool.

---

## 7. Configuration

See [`docs/04-stack.md`](04-stack.md) §Configuration.

---

## 8. Latency budget (target)

| Stage | Target P50 |
|-------|-----------|
| Audio upstream (WebRTC) | <50 ms |
| Whisper STT (local, base.en) | 200–400 ms |
| SQLite hybrid retrieval | inside the LLM-tool budget |
| Ollama TTFT (gemma4:e4b, M-series) | 300–600 ms |
| Piper TTS TTFA | 100–200 ms |
| Audio downstream (Opus voice track) | <50 ms |
| **End-to-end perceived (warm cache)** | **~1.5–2.5 s** |

See [`docs/09-latency.md`](09-latency.md) for instrumentation. The backthought runtime ([`12-cognition.md`](12-cognition.md) §4) is designed so none of this budget is spent waiting on a background LLM.

---

## 9. Cognition: backthoughts and the memorizer

The dual-path memorizer ingest above (event-triggered JetStream consumer + scanner backstop, both funneling into one idempotent operation guarded by an atomic claim column) is the template for a general **backthought** runtime: many asynchronous processes that review live conversation state and write thought records a synchronous assembler can read without waiting.

That design — typed recall (`episodic` / `semantic`), rumination as a memorizer pass into `compiled/implications/`, the thought blackboard, and the remaining memorizer passes — lives in [`docs/12-cognition.md`](12-cognition.md). Built so far: ingest and the contradiction pass, ephemeral working-memory injection, the deterministic contributions (brief, onboarding state, voids), and recall placement with background recall jobs inside the agent process.

The L0 guardrail monitor is a backthought with an extra **control** interface (interrupt TTS, close a session, arm/disarm a synchronous safety hook). It is not built ([kodama#176](https://github.com/aenima-labs/kodama/issues/176)); its severity decay, cadence and override scope are open decisions ([kodama#184](https://github.com/aenima-labs/kodama/issues/184), [kodama#183](https://github.com/aenima-labs/kodama/issues/183), [kodama#185](https://github.com/aenima-labs/kodama/issues/185)).
