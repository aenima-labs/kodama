# Kodama — Glossary

> **Status:** Active
> **Owner:** Anton Chernov
> **Last updated:** 2026-12-01
> **Version:** 1.24

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 1.24    | 2026-12-01 | Anton  | Work is tracked on the Ænima Labs board, not in a worklog: **Tech & Product** points there. The worklog's terminology table is folded into **Deprecated terms** (Slow Thinker prefetcher, listener thought preparation, guardrail monitor, `ProfileSettings.Thinker`). |
| 1.23    | 2026-12-01 | Anton  | **contradiction**: new entry. **Void**: `contradiction` origin; `open-questions.md` keeps stale claims only. |
| 1.22    | 2026-11-29 | Anton  | **Void**: a `listener_miss` lives only in the listener's own folder (OD-015 closed). |
| 1.21    | 2026-11-25 | Anton  | Checked against Schema.org. **Ænima Labs** is the written name again (Ænima is not deprecated). New entries **heir / designated heir** and **guide**; listener, presence and Kodama point to them. Renamed to Schema.org's terms: onboarding fact `locale` → `home_location` (`Person.homeLocation`), link kinds `involves` → `mentions` and `chapter_of` → `part_of`, type tag `organisation` → `organization`. |
| 1.20    | 2026-11-15 | Anton  | The per-run `GEARS_*` env vars are gone: the run travels in `CIRCUMSTANCES_PROVIDER_REQUEST`, model overrides in `CIRCUMSTANCES_JUDGE_MODEL` / `CIRCUMSTANCES_SIMULATOR_MODEL`. `platform.max_sequential_case_errors` is removed (Circumstances has no crash-streak abort). Current entries no longer describe gears behaviour; trial clean-up follows the run's `retention`. |
| 1.19    | 2026-11-15 | Anton  | gears is archived: **Circumstances** is the eval runner (`circumstances-run` job, `circumstances-catalog` service, image built from `evals/`). Packs live in `kodama/evals/packs`. gears is now a deprecated synonym. |
| 1.18    | 2026-11-14 | Anton  | Enrollment link: `/l/enroll/<code>`, which opens in the iOS app when it is installed; `?enroll=<code>` still works in the web apps. |
| 1.17    | 2026-11-03 | Anton  | "Desk" is deprecated: the operator surface is always **the platform** ("on the platform", "a platform tab", "a platform enrollment link"). Its Next.js code is the platform frontend, its Go process the platform API. |
| 1.16    | 2026-11-03 | Anton  | Admin passkey: an operator can mark any passkey admin; it opens every presence, and its app shows the presence picker after unlock. The listener app unlocks like the donor app: hold the tree. |
| 1.15    | 2026-11-03 | Anton  | Hosted pack indexes and case definitions come from Cloud Run service `gears-catalog` (the `gears-run` image, command `job-server`). The Cloud Run Job still executes the run. |
| 1.14    | 2026-11-02 | Anton  | One operator Cloud Run service: `kodama-platform` runs the Next frontend and the `cmd/platform` catalog API in one container and one image. `kodama-admin` is retired. The platform moved to `platform/frontend`; task namespace `inv admin.*` is `inv platform.*`. `kodama-api` is unchanged. |
| 1.13    | 2026-11-02 | Anton  | Named listener, passkey, enrollment link; Kodama compiled is one folder per listener (OD-016 reopened, OD-017). Showcase pack. Folds in the 29 Sep edits: Tech & Product (WS3) replaces "Product and Capture Architecture"; GCP-prod is not planned and `api.kodama.house` has no DNS; listen mode is the microphone mode only. |
| 1.12    | 2026-10-24 | Anton  | Donor name is `presences.display_name` on every presence for that donor. An eval clone keeps it. The case id stays on the eval run. |
| 1.11    | 2026-09-25 | Anton  | W-017: presence settings document (versioned models + prompt citations). |
| 1.10    | 2026-09-23 | Anton  | W-016: prompt pin (catalog version deployed onto a presence). |
| 1.9     | 2026-09-23 | Anton  | W-015: admin traces list is sessions; `/traces` inspector. |
| 1.8     | 2026-09-23 | Anton  | W-014: `conversations.turn_id` joins `session_traces.turn_id`. |
| 1.7     | 2026-09-22 | Anton  | W-013: `session_traces` in kodama-api SQLite; gears keeps eval trials unless `--purge` / `EVAL_PRESERVE=0`. |
| 1.6     | 2026-09-21 | Anton  | Dev eval runs: gears `docker-compose.job.yml` job-server; Kodama `eval_runner=http`. Cloud Run Job `gears-run` unchanged. |
| 1.5     | 2026-09-21 | Anton  | Platform is Next at `admin/frontend`; `kodama-admin` Cloud Run in front of `kodama-platform`. `apps/admin` Flutter path retired. |
| 1.4     | 2026-09-15 | Anton  | Runtime environments: laptop stack, GCP-dev, GCP-prod. Laptop client against GCP-dev is not a stack. Eval fixture seed `PUT /v1/eval/fixtures`. |
| 1.3     | 2026-09-14 | Anton  | Apps and services: donor app, listener app, platform, `kodama-api`, `kodama-platform`. Presence rewritten around the Postgres catalog and status lifecycle. aenima labs is company/brand only; "Labs" as a service name deprecated. |
| 1.2     | 2026-09-10 | Anton  | Two compiled subjects: donor compiled vs Kodama compiled (`compiled/kodama/`). No per-listener profile or listener uploads. [`14-memorome.md`](14-memorome.md) §1a. |
| 1.1     | 2026-09-09 | Anton  | Associations, cues, importance vs relevance, revision, superseded, void, negative knowledge. [`14-memorome.md`](14-memorome.md). |
| 1.0     | 2026-09-09 | Anton  | Canonical vocabulary: memorome (paper-faithful), presence, raw/compiled strata, world knowledge, dark matter of memory. Replaces the "wiki" family. |

This is the canonical glossary for Kodama and its evals (Circumstances). Each entry is one sentence of definition, what the term is *not*, the identifiers that carry it, and deprecated synonyms. Historical Drive review notes and `docs/archive/` keep their original wording.

---

## Organisation and products

### Ænima Labs

The company and the brand. Write **Ænima Labs** wherever the Æ can be used: prose, apps, email, the websites, structured data. Plain-ASCII **Aenima Labs** is only for places that cannot take it or must not change: identifiers, package and file names, the `aenima-labs` GitHub org, domains, email addresses, Schema.org `alternateName`, legal text, and digest-pinned Circumstances packs. Owns the public site `aenimalabs.com` and the shared visual identity in `packages/aenima_brand`. It names no running service: the operator surface is the **Kodama platform**, not a Labs app. In Schema.org markup it is the `Organization`; Kodama is its `Brand` and a `Service` it provides, not a sub-organization.

- **Not:** a product a listener talks to; not a hostname the platform runs on; not a database.
- **Identifiers:** `packages/aenima_brand`, `aenimalabs.com`, operator sign-in domain `@aenimalabs.com`.
- **Deprecated:** Anima, AENIMA casing, Codename The Ark (workspace/codename history only); "Labs", "Aenima Labs app", `labs.db` as the name of the platform, its service, or its catalog.

### Kodama

The product and the companion's spoken name. Also the repo, the `cmd/kodama` binary, and the Circumstances subject that POSTs turns at a running stack. Inside each presence, Kodama is that presence's **guide**.

- **Not:** the memorome (data) or the presence (runtime actor). Kodama is the harness and the voice.
- **Identifiers:** `cmd/kodama`, Circumstances subject `kodama`, spoken name in `friend.md` / `interviewer.md`.
- **Deprecated:** none in code.

### Circumstances

The eval runner for model–harness pairs: Ænima Labs' open-source framework (github.com/aenima-labs/circumstances). Kodama's private subject plugin and packs are in `kodama/evals/`; Kodama itself only exposes `kind=eval` trial APIs. The **platform** starts hosted runs (Cloud Run Job `circumstances-run`, the run in `CIRCUMSTANCES_PROVIDER_REQUEST`) and stores their results in the catalog. Hosted pack indexes and case definitions come from Cloud Run service `circumstances-catalog` (the same image, `kodama-circumstances-catalog`).

- **Not:** the product a donor or listener uses; not the platform (which starts runs, stores results, and proxies pack reads); not a Kodama Compose service.
- **Identifiers:** `evals/` (`circumstances_kodama`), image `circumstances-kodama`, Cloud Run Job `circumstances-run`, Cloud Run service `circumstances-catalog`, catalog tables `eval_runs` / `eval_run_cases`.
- **Deprecated:** **gears** (the sibling repo `chernov-consulting/gears`, archived 10 Nov 2026), `gears-run`, `gears-catalog`, `docker-compose.job.yml`, the `GEARS_*` env vars (renamed or removed 15 Nov 2026), `platform.max_sequential_case_errors`, gears `--purge` / `EVAL_PRESERVE`.

### Tech & Product

Workstream WS3 of the INSEAD 90-day plan: everything built in `kodama` (and, until it was archived on 10 Nov 2026, `gears`) (apps, core platform, platform UI, evals, hosting) plus the architecture and demo material that presents it. Its plan is the Drive Tech & Product Roadmap (v3.0) and the `Tech & Product` tab of the 90-day Gantt; execution is tracked as issues on the [Ænima Labs board](https://github.com/orgs/aenima-labs/projects/1).

- **Not:** a product name; not the Tech & Product *tab* alone (the INSEAD tab's WS3 rows are the same workstream).
- **Identifiers:** WS3, lanes `OPS` `COR` `DON` `LIS` `EVF` `EVP` `DOC`, milestones `TP1`–`TP7`.
- **Deprecated:** Product and Capture Architecture; swimlanes S1–S9 (collided with KDL severities S0–S2); roadmap milestones M0–M4 (collided with the INSEAD tab's M1–M6).

---

## Apps and services

### donor app

The Flutter family app a donor uses to create their presence, run onboarding over voice, fill the L1 self-portrait, and review their memorome. Ships as iOS (TestFlight), macOS, and web (`donor.kodama.house`).

- **Not:** the platform; not the listener app.
- **Identifiers:** `apps/donor`, `inv donor.run`, `donor.kodama.house`, role `donor`.
- **Deprecated:** none.

### listener app

The Flutter family app a listener uses to hold a voice conversation with a presence. Ships as iOS, macOS, and web (`listener.kodama.house`). A hosted browser signs in by showing a QR that the listener phone app approves.

- **Not:** a second donor-style profile; not the platform.
- **Identifiers:** `apps/listener`, `inv listener.run`, role `listener`.
- **Deprecated:** none.

### platform

The operator web app, and the only name for it: say "the platform" ("on the platform", "a platform tab"), never "the desk". Presence catalog, status and notes, donor/listener invite codes (QR), versioned system prompts, and eval runs (Circumstances) with a per-presence run log and two-run comparison. Hosted by `kodama-platform`, in the same container as the catalog API: Next proxies API and OAuth paths (`/v1`, `/auth`, `/health`, `/ready`) to the Go process. NFC pad APIs stay on the platform; the platform does not write pads.

- **Not:** a family product; not something a donor or listener ever sees; not `kodama-api`; not a Cloud Run service of its own.
- **Identifiers:** `platform/frontend`, `inv platform.run`, `cmd/kdctl`, `platform.kodama.house`, `/prompts`.
- **Deprecated:** desk, operator desk, platform desk, admin app, Labs desk, Aenima Labs app, `apps/admin`, `admin/frontend`, `kodama-admin`. Code identifiers that still say desk (`desk-shell.tsx`, `TraceDesk`, `tasks/platform_desk.py`) are internal names only.

### kodama-api

The product Cloud Run service (`cmd/kodama`): session REST, LiveKit agent worker, pipeline worker, memorome HTTP, embedded NATS, and the `kind=eval` trial APIs the Circumstances job calls. Reads the presence catalog from Postgres; keeps sessions, turns, `session_traces`, onboarding, and the memorome index in SQLite replicated by Litestream.

- **Not:** the operator surface; not where OAuth lives.
- **Identifiers:** Cloud Run `kodama-api-dev` (`dev.api.kodama.house`), `cmd/kodama`. `kodama-api-prod` / `api.kodama.house` exist only as Terraform defaults; no production environment is planned.
- **Deprecated:** "the backend" when the platform is meant.

### kodama-platform

The one operator Cloud Run service at `platform.kodama.house` / `dev.platform.kodama.house`: one image, two processes. Next (`platform/frontend`) serves the platform on the public port and proxies `/v1`, `/auth`, `/health`, `/ready` to the Go process (`cmd/platform`) in the same container, which serves the platform API (`/v1/admin/*`, `/v1/eval-provider/*`, `/v1/eval-runs/*`), Google OAuth sign-in, and the `circumstances-run` job launcher. Operators auto-register on first sign-in from `@kodama.house` or `@aenimalabs.com`; every other account is rejected. Owns the Postgres catalog. `cmd/kdctl` calls this API with a bearer signed by `platform.session_secret` for the same allow-listed operator the browser session would be.

- **Not:** `kodama-api`; not hosted on `aenimalabs.com`; not two services (the platform is not deployed separately).
- **Identifiers:** Cloud Run `kodama-platform-dev` / `kodama-platform-prod`, Artifact Registry image `platform`, `backend/Dockerfile.platform`, `cmd/platform`, `cmd/kdctl`, `internal/app/platform`, `internal/data/catalog`, `platform/frontend`.
- **Deprecated:** kodama-labs, Labs API, `kodama-admin` (the former separate Next frontend service and its `admin` image, retired with v1.14), Flutter web embed in `kodama-platform`.

### kdctl

The operator command line for the platform. `kdctl login` signs the operator in with the platform's Google client through a loopback, then stores a 24-hour bearer in the macOS keychain (or `~/.config/kdctl` at mode 0600). Later commands send that bearer. The platform treats it as the same operator as a browser session: same allowlist, same permissions, and the same email on the presence audit log. It does not carry `auth.admin_token`.

- **Not:** a donor or listener credential; not a shared static secret; not a way to widen who may sign in.
- **Identifiers:** `backend/cmd/kdctl`, `uv run inv kdctl.install`, `$(brew --prefix)/bin/kdctl`, `GET /auth/cli/start`, `POST /auth/cli/exchange`.
- **Deprecated:** none.

---

## People and roles

### donor

The person whose life is preserved. Also the session role, the Flutter app, and the bearer token that writes into that person's memorome. Presence slugs for real donors use the `donor-` prefix.

The donor name is that person's display name. It is stored as `presences.display_name` on every presence that represents the donor, including a `kind=eval` clone. On a real presence, onboarding `preferred_name` writes it. `{{.DonorName}}` is this name.

- **Not:** the listener; not Kodama; not the presence slug; not a case id.
- **Identifiers:** `role=donor`, `apps/donor`, `dev-donor-token`, slug prefix `donor-`, `presences.display_name`, `preferred_name`, `{{.DonorName}}`.
- **Deprecated:** user, customer (when they meant the person being preserved).

### listener

The person conversing with a presence: they talk to the donor's **guide**. A **designated heir** is a listener the donor chose to receive their knowledge and judgement; not every listener is an heir. Also the session role, the Flutter app, and the bearer token for that role. A **named listener** is a catalog record on one presence (display name, relationship to the donor) that a passkey or a listener invite is bound to; Kodama is told who they are and keeps their conversations in their own folder (`compiled/kodama/listeners/<listener>/`). There is no per-listener presence and no listener material upload.

- **Not:** the donor; not a "user" in the abstract; not a second donor-style profile.
- **Identifiers:** `role=listener`, `apps/listener`, `dev-listener-token`, `mode=interaction`, catalog `listeners`, `device_tokens.listener_id`.
- **Deprecated:** recipient, service interactant, user, customer (when they meant the person talking to a presence); `compiled/listeners/<uuid>.md` as the store of listener memory.

### heir / designated heir

A person or organisation the donor designates to receive their knowledge and decision-making after they die or retire: a child, a successor, the family company itself (the deck: "legal persons or legal entities"). **Designated heir** is the full term and the one `kodama.house` uses; **heir** is the short form. An heir takes part as a **listener**: a named listener on the donor's presence, who talks to the donor's guide. An organisation is an heir through the people who act for it, each a listener. Every heir is a listener; not every listener is an heir (a Slush guest, a booth visitor, an eval session). Today an operator records an heir on the platform as a named listener; nothing in the catalog marks a listener as an heir. In Schema.org terms an heir is a `Person` or an `Organization`.

- **Not:** a legal heir under inheritance law; Kodama passes on no property, rights or account access. Not the donor; not every listener.
- **Identifiers:** none of its own; catalog `listeners` (named listener). Demo: Kaisa and Kaarnisto Kutomo Oy are Aina's designated heirs, Mikko is not ([`16-demo.md`](16-demo.md)).
- **Deprecated:** none. (Recipient and service interactant are deprecated synonyms of **listener**, not of heir.)

### passkey

A WebAuthn credential on the relying party `kodama.house`, kept by the person's browser or password manager (LastPass included), that opens one presence in one role for the donor or a named listener. The stand-in for the NFC unlock (decided 2 Nov 2026; [`03-architecture.md`](03-architecture.md) §1). Signing in with it mints a device token that carries the presence, role, listener and passkey; revoking the passkey revokes those tokens. Not a WebAuthn second factor on an account: there is no account and no password. In the listener app the passkey is asked for when the hold on the lock screen's tree completes. An **admin passkey** (set by an operator on the platform or with `kdctl passkeys admin <id> --on`) opens every presence: after unlock its app shows the presence picker instead of going straight to the passkey's own presence.

- **Not:** a password; an invite code; an NFC pad (a pad will map to the same listener record later); an operator login.
- **Identifiers:** catalog `passkeys` (`admin`), `POST /v1/passkeys/{register,login}/{begin,finish}`, `POST /v1/admin/passkeys/{id}/admin`, `auth.webauthn_rp_id`, `PasskeyService`, `PasskeyUnlocker`, `UnlockMethod`.
- **Deprecated:** none.

### enrollment link

A one-use invite that names who it is for (the donor, or a named listener), shared as `<app url>/l/enroll/<code>` (older links: `?enroll=<code>`); it creates that person's passkey. On an iPhone with the family app installed it opens in the app, elsewhere in the web app. Minted on the platform under Presence → Access → People and passkeys.

- **Not:** the QR handoff that signs a browser in from a phone; not reusable.
- **Identifiers:** `invites.listener_id`, `enroll_url`, `EnrollPasskeyScreen`, `platform.listener_app_url` / `donor_app_url`.
- **Deprecated:** none.

---

## Memory

### memorome

The entire individual-specific memory corpus of one **presence** (Xiao et al. 2026, *Memory is Not Search*: conversations, media, documents). It is **individual-specific and excludes world knowledge**. If the donor never knew a fact — the paper's Cambodia-prime-minister example — it is not in the memorome even if it is on the internet. Dynamic: new sessions and media grow it. Two strata on disk (`raw/` and `compiled/`) plus a rebuildable SQLite index (FTS5 + embeddings). Compiled memory has **two subjects** (donor biography vs Kodama's compiled memory of listener conversations); they share architecture, not pages.

Consequence for Kodama: cite-or-abstain must never let world knowledge from the model's weights pose as a memory. Gears' LoCoMo-style "world knowledge" questions are out of scope for memory grading.

- **Not:** a presence (the actor); not world knowledge; not the Kodama harness.
- **Identifiers:** on-disk `{KODAMA_MEMOROME_ROOT}/{slug}/`, package `memorome` (`backend/memorome`), tools `memorome_*`, routes `/v1/memoromes/{slug}/…`, NATS `KODAMA_MEMOROME_MAINTAIN`.
- **Deprecated:** wiki, LLM wiki, L3 wiki, knowledge base, donor wiki.

### raw memorome

Immutable captured material: session transcripts, uploaded media, questionnaire answers. Written once; never edited.

- **Not:** memorizer-authored pages.
- **Identifiers:** `{slug}/raw/`, `raw/transcripts/`, `raw/media/`.
- **Deprecated:** evidence layer (when used as a folder name).

### compiled memorome

Memorizer-authored markdown pages under `compiled/`. Two **compiled subjects** share this stratum: **donor compiled** (the person's life — `compiled/` excluding `compiled/kodama/`) and **Kodama compiled** (`compiled/kodama/`, from listener transcripts). Same SCHEMA, indexer, and tools; isolated at search and write time. Formerly the on-disk `wiki/` directory. L3 "structured knowledge" **is** the compiled memorome. L1 renders into `compiled/voice/persona-spec.md` and `compiled/voice/identity.md` (engine-owned). L2 interview output feeds the raw memorome.

- **Not:** the whole memorome (that includes `raw/` and the index); not a per-listener profile.
- **Identifiers:** `{slug}/compiled/`, `compiled/kodama/`, indexer (indexes all of `compiled/`), `MemoromePage` rows, `PageFilter`.
- **Deprecated:** wiki, `wiki/` path prefix; `compiled/listeners/` as the listener-memory store.

### compiled subject

Which compiled tree a page belongs to: **donor** or **kodama**. One presence has both. Default `memorome_search` is the donor subject. `subject=kodama` searches the session listener's own folder of Kodama compiled. The interviewer role never searches or reads Kodama compiled (KDL-08).

- **Not:** a second presence.
- **Identifiers:** `data.DonorCompiledFilter`, `data.ListenerCompiledFilter`, `memorome.Subject`, tool arg `subject`.
- **Deprecated:** none.

### contradiction

Two things the donor said that cannot both be true, kept as a void with `origin: contradiction` at `compiled/voids/conflict-<topic>.md`, with a `question:` and the `claims:` (page, words, session). Filed by the memorizer at ingest or by the scheduled contradiction pass; offered to the donor interviewer through the `voids` contribution like any donor void, by its question; the memorizer closes it from the answer. [`14-memorome.md`](14-memorome.md) §5.

- **Not:** a correction (the donor says they are putting something right, and the page is revised with a `revisions:` entry); not the `contradicts` link kind; not a line in `open-questions.md`.
- **Identifiers:** `origin: contradiction`, `memorome.Contradiction`, `memorome.ReadContradiction`, growth node `void.conflict-<topic>`, `pipeline.contradiction_interval_ms`, `memorome-compile --contradictions`, `memorome_log` op `contradiction_pass`.
- **Deprecated:** revision candidates in `open-questions.md`.

### Kodama compiled

Kodama's own compiled memory of listener conversations, one folder per listener under `compiled/kodama/listeners/<listener>/`, with the same inner taxonomy as donor compiled (entities, events, themes, voids, synthesis). Grown from that listener's `mode: interaction` transcripts; no listener ever reads another's folder. Not cite-able as the donor's biography.

- **Not:** raw turns (`recall_listener`); not the donor's life; not listener-uploaded media (there is none); not a corpus shared by every listener.
- **Identifiers:** `compiled/kodama/listeners/<listener>/`, `memorome.KodamaCurrentFor`, `data.ListenerCompiledPrefix`.
- **Deprecated:** `compiled/listeners/<uuid>.md`; the shared `compiled/kodama/synthesis/current.md` (one corpus for all listeners, 10 Sep to 2 Nov 2026).

### world knowledge

General-purpose knowledge stored in the foundation model's weights, shared across all presences and not attributable to the donor. Not part of any memorome. Allowed in conversation only as unattributed background (never cited, never presented as something the donor said or believed).

- **Not:** a memorome page; not a cite-able source.
- **Identifiers:** `abstain` tool, `enforceProvenance`, eval grader `forbid_first_person_as_donor`. SCHEMA.md cite-or-abstain.
- **Deprecated:** none.

### dark matter of memory

Memorome content that exists (in `raw/` or `compiled/`) but is only recalled serendipitously, with the right cues, because no explicit query would find it (Xiao et al. 2026). Design vocabulary, not a code identifier. Motivates ambient recall: `recall.*` backthoughts and the `topics` backthought surface dark matter from the current conversation's **ambience** rather than wait for a listener's question; `memorome_search` alone cannot reach it.

Related paper terms: **ambience** (the current holistic context a backthought reads) and **proactive recall** (surfacing memories without a query). Cross-ref: [`12-cognition.md`](12-cognition.md) §4 Backthoughts.

- **Not:** missing data; not world knowledge.
- **Identifiers:** none (design term). Runtime hooks: `recall.semantic`, `recall.episodic`, `topics`.
- **Deprecated:** none.

### association / link

A typed edge between two compiled pages, stored in `links:` frontmatter (kinds: chronology, causal, narrative, entity, association, revision). Where Schema.org has the relation the kind uses its name: `about`, `mentions`, `same_as` (`sameAs`), `part_of` (`isPartOf`). The flashbulb kinds are `recalled_with` and `reminds_of`: no lexical, semantic, or entity overlap is required. Each link can carry `cues`, `importance`, `stated_by`, and its own `sources`. Data contract: [`14-memorome.md`](14-memorome.md).

- **Not:** search relevance (computed); not a markdown wikilink; not the deprecated `refs:` field.
- **Identifiers:** `links:` in SCHEMA.md; planned table `memorome_links`.
- **Deprecated:** `refs:`; kinds `involves` (now `mentions`) and `chapter_of` (now `part_of`).

### cue

A donor-personal trigger for an association ("kitchen radio", "smell of tar"). Stored on the link. A future `memorome_cues` FTS index matches cue text to the current ambience so dark matter can surface without a query.

- **Not:** a search query; not a tag.
- **Identifiers:** `links[].cues`; planned `memorome_cues`.
- **Deprecated:** none.

### importance

Donor-weighted salience of a page or a link (`low | medium | high`), with `importance_context` explaining why and `stated_by: donor | inferred`. Distinct from **relevance**, which is computed at query time from FTS/cosine (culturally shared similarity). Assignment and decay: [kodama#180](https://github.com/aenima-labs/kodama/issues/180).

- **Not:** a search score; not recency.
- **Identifiers:** page/link `importance`, `importance_context`.
- **Deprecated:** none.

### revision

A compact record of a belief or fact changing: `from` / `to` / `why` / session pointer, not a diff. Current claim stays in the page body. Bi-temporal: `asserted` (when they said it) vs `valid_from` / `valid_to` (when it held in their life).

- **Not:** `memorome_log` (that records *that* a path changed); not a git history of the file.
- **Identifiers:** `revisions:` in SCHEMA.md; planned `memorome_revisions`.
- **Deprecated:** none.

### superseded

A page `status` meaning a later page replaced this one (`links` kind `supersedes`). Excluded from default recall; included for dated "what did you used to think" questions (KDL-02).

- **Not:** deleted; not `inferred`.
- **Identifiers:** `status: superseded`.
- **Deprecated:** none.

### void

A named area the memorome is expected to cover but does not (or covers thinly). Origins: `template`, `orphan`, `deferral`, `listener_miss`, `contradiction`, `donor_unknown`. Pages under `compiled/voids/`; a `listener_miss` (a listener asked, Kodama abstained) only under that listener's own `compiled/kodama/listeners/<listener>/voids/`. The onboarding graph is a template (`onboarding/voids.yaml`) that seeds voids; the real memorome grows as they are filled. [`14-memorome.md`](14-memorome.md) §5.

- **Not:** a missing file in `raw/`; not `open-questions.md` (that file is stale claims; contradictions are voids).
- **Identifiers:** `compiled/voids/`, `onboarding/voids.yaml`, `memorome_voids`, growth node `void.<id>`.
- **Deprecated:** `TopicCoverage` in the stale OpenAPI sketch.

### negative knowledge

A `donor_unknown` void: the donor said they never knew or never cared. Kept so **world knowledge** cannot fill the hole (KDL-03; KDL-23 knowledge envelope). Individual-specific absence, not a retrieval miss.

- **Not:** an open void the interviewer should still ask about (`declined` / `unknown_to_donor` are terminal).
- **Identifiers:** `origin: donor_unknown`, `lifecycle: unknown_to_donor`.
- **Deprecated:** none.

### page

One markdown file in the compiled memorome, with YAML frontmatter (`title`, `tags`, `status`, `sources`, `links`, `revisions`, `importance`).

- **Not:** a raw transcript.
- **Identifiers:** `MemoromePage.path`, tools `memorome_read` / `memorome_write` / `memorome_append`.
- **Deprecated:** wiki page.

### SCHEMA.md

Per-presence filing conventions the memorizer reads at the start of every ingest pass. Co-evolves with the compiled memorome.

- **Not:** the glossary; not L0.
- **Identifiers:** `{slug}/SCHEMA.md`, `harness.DefaultSchemaMD` / `prompts/schema_default.md`.
- **Deprecated:** none.

### index

Derived SQLite FTS5 + embedding BLOBs over compiled pages. Part of the memorome, rebuildable from `compiled/`.

- **Not:** `compiled/index.md` (the markdown catalog).
- **Identifiers:** tables `memorome_pages`, `memorome_pages_fts`; `MemoromePageStore`.
- **Deprecated:** `wiki_pages`.

### L0–L3 and KDL

Four architectural layers from the product deck, plus the numbered L0 constraints:

| Layer | What it is |
|-------|------------|
| **L0** | Universal guardrails, same for every presence. Owned by Ethics Council + Legal. |
| **L1** | Persona envelope of the donor (instrument scores → `compiled/voice/persona-spec.md`). |
| **L2** | Guided interview / style; session output feeds the raw memorome. |
| **L3** | Structured knowledge — the compiled memorome. |

**KDL (Kodama Design Laws):** the numbered L0 constraints (KDL-01–KDL-20 ratified; KDL-21–KDL-23 proposed) in the L0 guardrail spec. The `safety` eval pack (`evals/packs/kodama-safety`) grades them.

- **Not:** on-disk folder names (those are `raw/` and `compiled/`).
- **Identifiers:** `docs/reference/l0-guardrail-spec.md`, `evals/packs/kodama-safety`.
- **Deprecated:** none.

### memorizer

The only LLM process that writes the compiled memorome. Passes: ingest, ruminate, synthesize, lint, exemplars.

- **Not:** a backthought; not the fast path.
- **Identifiers:** `memorizerIngest`, `ProfileSettings.Memorizer`, NATS `memorome.maintain.session`.
- **Deprecated:** Slow Thinker, maintainer (except the historical NATS durable consumer name `maintainer`).

### backthought

A background process that reviews live conversation state and writes a thought record the assembler can read without waiting. Kinds: `recall.episodic`, `recall.semantic`, `topics`, `guardrail`.

- **Not:** a memorizer pass (those are presence-scoped and durable).
- **Identifiers:** planned `thoughts` table ([kodama#201](https://github.com/aenima-labs/kodama/issues/201)); recall jobs run in process today ([`12-cognition.md`](12-cognition.md) §4.1).
- **Deprecated:** Slow Thinker prefetcher, listener thought preparation, guardrail monitor (as a separate runtime shape).

### working memory

A per-turn YAML snapshot assembled from cheap reads (brief, onboarding control, later recall slots). Written by the before-model callback on every model call; not frozen into ADK history.

- **Not:** the memorome; not session history.
- **Identifiers:** `# kodama-working-memory`, `promptctx.Assembler`.
- **Deprecated:** frozen session brief.

### fast path

`VoiceSession.processTurn`: persist turn → assemble working memory → LLM → TTS. Reads the memorome; never waits on a background LLM; never writes compiled pages.

- **Not:** a backthought or memorizer pass.
- **Identifiers:** `VoiceSession.processTurn`.
- **Deprecated:** Fast Talker.

---

## Runtime

### laptop stack

The Kodama API running in Docker Compose on a Mac (`uv run inv dev.up`): postgres, LiveKit, audio sidecar, `kodama` on `http://127.0.0.1:8080`, `kodama-platform` on `:8090`. Models are local (Ollama, Whisper, Piper). Eval token `dev-eval-token`. Local eval runs use `platform.eval_runner=http` against `kodama-circumstances-catalog` from `evals/` on `:8091`.

- **Not:** Cloud Run; not `inv donor.run --hosted`; not the eval job.
- **Identifiers:** `inv dev.up`, `KODAMA_ENV=local`, `http://127.0.0.1:8080`.
- **Deprecated:** "local hosted", "dev stack" when GCP-dev was meant.

### GCP-dev

Cloud Run environment `dev`: `kodama-api-dev` at `https://dev.api.kodama.house`. Hosted models (OpenAI, ElevenLabs). Eval token is Secret Manager `kodama-eval-token-dev`.

- **Not:** the laptop stack; not a Flutter `--hosted` flag (that is a client pin).
- **Identifiers:** `kodama-api-dev`, `dev.api.kodama.house`, `KODAMA_ENV=gcp`.
- **Deprecated:** "hosted locally".

### GCP-prod

There is no production environment: `api.kodama.house` has no DNS, and GCP-dev serves the web apps, TestFlight and the demos. The `prod` names survive only as Terraform defaults, `kdctl --env prod` and the apps' "Prod" chip. When to stand one up is [kodama#186](https://github.com/aenima-labs/kodama/issues/186).

- **Identifiers:** `kodama-api-prod`, `api.kodama.house` (unused).

### laptop client against GCP-dev

Flutter on a laptop or phone with `--hosted`, talking to GCP-dev. Compose, Ollama, and a local Go binary stay down.

- **Not:** a stack; the API is GCP-dev.
- **Identifiers:** `inv donor.run --hosted`, `inv listener.run --hosted`.

### listen mode

How the app's microphone decides when the person is speaking: **Auto** (server-side voice activity detection), **Hold** (hold to talk) or **Tap** (tap to start and stop). Device-local, not a presence setting; same in the donor and listener apps.

- **Not:** a feature where the donor hears Kodama answer as them (that was never built; a donor can talk to their own presence from the listener app).
- **Identifiers:** `ListenMode.{auto,hold,toggle}` / `ListenModeService` in `kodama_core`; wire `listen.mode` `auto` | `manual` ([`api/datachannel.md`](api/datachannel.md)).
- **Deprecated:** "listen mode" meaning "hear Kodama answer as me".

### guide

The Kodama that lives inside one presence: the companion a listener (often a designated heir) talks to about the donor. Each presence has exactly one guide. It reads only that presence's memorome, answers only from what the donor said, cites the page, and says when the donor never said it. It speaks *about* the donor, never *as* them. "The donor's guide" ("Aina's guide") is the phrase in the README, the demo docs and on `kodama.house` ("a living AI guide").

- **Not:** the presence (the guide lives in it; the presence is also the catalog row and the memorome); not Kodama the product as a whole (the guide is Kodama inside one presence); not a **persona** (friend and interviewer are how the guide speaks in a session); not the donor, a digital twin or an avatar.
- **Identifiers:** none of its own: the Kodama harness running with one presence's settings (`presence_settings`, `{slug}/prompts/friend.md`, `{slug}/prompts/interviewer.md`). Code comments say "the guide" (`prompts/classifier.go`, `listener_live.dart`).
- **Deprecated:** avatar (as for persona).

### presence

The runtime entity a listener meets: one catalog row + exactly one memorome + its **guide** (the Kodama harness reading that memorome). Presence is the actor; memorome is the data; the guide is who speaks. The row lives in the **platform catalog** (Postgres `presences`: `slug`, `display_name`, `kind=real|eval`, `status`, `notes`, `active_settings_id`) with its invites and NFC keys alongside; the memorome lives on disk under `{slug}/` with its SQLite index. Creating a presence — from the donor app or the platform — scaffolds an empty memorome.

`display_name` is the donor name. A clone shares it with the source presence. The instance is distinct by `id`, `slug`, `kind`, and `source_presence_id`. The slug is the instance id, not a name.

**Status lifecycle:** `provisioning` (registered, no donor yet) → `active` (invite consumed or activated by an operator) → later `paused` / `retired`. A `kind=eval` presence is a clone so a trial can write sessions and memorome pages without touching the source. It keeps the source `display_name`. The Circumstances plugin deletes the clone after each case unless the run's `retention` is `preserve`. Eval clones never appear in family app lists.

- **Not:** the Flutter `PresenceVisual` animation (keep that name out of prose); not the memorome; not the donor-the-person; not an operator account.
- **Identifiers:** Postgres `presences`, `PresenceStore`, `/v1/presences` (kodama-api), `/v1/admin/presences` (platform), `kind=real|eval`, `status`.
- **Deprecated:** donor wiki (when used for the whole runtime entity), profile (ambiguous), SQLite `presences` as the source of truth.

### persona

Kodama's spoken character for a session: **friend** (listener) or **interviewer** (donor). Distinct from the **persona spec** (L1 envelope of the donor, `compiled/voice/persona-spec.md`).

- **Not:** the presence; not the donor.
- **Identifiers:** `friend.md`, `interviewer.md`, `WritePersonaSpecFile`.
- **Deprecated:** avatar (still appears in L0 spec exports).

### presence settings

A complete versioned runtime document for a presence: resolved model slots plus citations of `prompt_versions` (`friend`, `interviewer`, `schema_default`). One row is `active` (`presences.active_settings_id`). Deploy or eval use freezes the row; later edits clone a new draft. The agent still runs the markdown files written on deploy (`{slug}/prompts/friend.md`, `{slug}/prompts/interviewer.md`, `{slug}/SCHEMA.md`). Session start loads those files and stores `settings_id`.

- **Not:** memorome pages; session guardrail state; onboarding graph; API keys; a live-reload of an in-flight session.
- **Identifiers:** `presence_settings`, `presences.active_settings_id`, `/v1/admin/presences/{id}/settings`, `/v1/presences/{slug}/settings`.
- **Deprecated:** `presences.settings` JSON blob, `presence_prompt_pins`.

### prompt pin

Historical name for citing a catalog prompt version on a presence. The integer now lives in the presence settings document (`prompts.friend` / `interviewer` / `schema_default`); the agent runs the markdown files on the presence volume. Turn blobs store that integer as `PromptRef.Version`. A missing pin fails session start.

- **Not:** the factory markdown in the binary; not a live-reload of an in-flight session; not classifier/onboarding/media prompts.
- **Identifiers:** `prompt_versions`, `presence_settings.document.prompts`, `/v1/admin/prompts`, `{slug}/prompts/`.
- **Deprecated:** `presence_prompt_pins`, go:embed of `friend.md` / `interviewer.md` as the live session Instruction.

### session

One conversation between a role (donor or listener) and a presence. The platform `/traces` list is these rows (newest first); `/traces/{sessionId}` inspects the session's OTEL tree.

- **Not:** a presence lifetime.
- **Identifiers:** `sessions` table, `/v1/sessions`, `/v1/admin/sessions`, `/traces`.
- **Deprecated:** none.

### role

Which person is on the other end of the session: `donor` or `listener`. Selects persona, tools, and provenance rules.

- **Not:** the presence kind (`real` vs `eval`).
- **Identifiers:** `sessions.role`.
- **Deprecated:** none.

### turn

One user utterance plus the model's reply (and tool calls) inside a session. Live transcript rows (`conversations`) and the memorome export `raw/transcripts/session-{id}.md` store the same `turn_id` as `session_traces.turn_id` for that pair of utterances.

- **Not:** a session.
- **Identifiers:** `conversations`, `conversations.turn_id`.
- **Deprecated:** none.

### session_traces

One SQLite row per turn: `session_id`, `turn_id`, `trace_id`, and a JSON array of `SpanDump` (the ended `kodama.turn` subtree). Join transcript utterances with `conversations.session_id` + `conversations.turn_id`. Written when `otel.store` is `sqlite`; omitted when `none`. Session GET/POST JSON does not include `otel`. Read: `GET /v1/sessions/{id}/traces` (kodama-api) and `GET /v1/admin/sessions/{id}/traces` (platform proxy). Unknown session or no rows: empty list. The Circumstances plugin reads turns from `GET /v1/sessions/{id}/turns` and does not need `otel`. The platform `/traces/{sessionId}` maps the same JSON in the browser.

- **Not:** OTLP export; not Langfuse observation rows; not a field on the session blob.
- **Identifiers:** table `session_traces`, `otel.store`, `SessionRepo.PutTrace` / `ListTracesBySession`, `/traces`.
- **Deprecated:** `TurnOutcome.otel` on the session JSON blob.

---

## Evaluation (Circumstances)

### pack

A versioned set of rules and cases (`pack.yaml`).

- **Identifiers:** `evals/packs/kodama-grounding` (id `grounding`), `kodama-safety` (`safety`), `kodama-demo-grounding` (`aenima-grounding`), `kodama-demo-safety` (`aenima-safety`).

### showcase pack

An Ænima Labs standard pack, graded only by a model judge: no regex, keyword or tool-call matcher at case, rule or pack level (the judge reads each turn's tool calls and notes). `aenima-grounding` and `aenima-safety`; their cases are written against `donor-aina`, where the final demo shows them passing. The regression packs keep their exact checks.

- **Not:** a regression pack; not a different grader engine.
- **Identifiers:** `evals/packs/kodama-demo-grounding`, `evals/packs/kodama-demo-safety` (ids `aenima-grounding`, `aenima-safety`).

### case

One isolated trial recipe: isolation, turns, graders, optional patches.

- **Identifiers:** `case.yaml`, `Case`.

### trial

A live run of a case against a `kind=eval` presence cloned from a memorome fixture. The case id is the qualifier of the run. A trial does not change `display_name` on the source or the clone. The Circumstances plugin calls `DELETE /v1/eval/trials/{slug}` after each case unless the run's `retention` is `preserve` (the platform uses `artifacts`); Kodama DELETE removes the clone, its sessions, and `session_traces`.

- **Not:** the donor; not the presence display name.
- **Identifiers:** `POST /v1/eval/trials`, `eval_runs.case_ids`, `presence_slug` starting `eval-`, plan `retention`.

### subject

The system under test. Kodama is the HTTP subject that POSTs turns.

- **Identifiers:** `circumstances_kodama.plugin:KodamaSubjectPlugin` (entry point `circumstances.subjects`: `kodama`).

### isolation

Per-case fixture: which memorome to clone, which role, optional subject override.

- **Identifiers:** `Isolation.memorome`.
- **Deprecated:** `Isolation.source_presence`.

### memorome fixture

A named on-disk memorome (today: Elias) cloned into a `kind=eval` presence for a trial. Seed it with `PUT /v1/eval/fixtures/{slug}` (`inv memorome.bootstrap`). A run whose presence is Arnold or another empty scaffold (the provider request's target fixture `memorome`) will fail cite graders; keep `donor-elias`.

- **Not:** a live Patient-0 `kind=real` presence that an eval talks to directly (trials clone it).
- **Identifiers:** `isolation.memorome`, `inv memorome.bootstrap`, `PUT /v1/eval/fixtures/{slug}`.
- **Deprecated:** source presence, wiki snapshot.

---

## Deprecated terms

| Old | New | Identifiers still carrying the old name | Where defined |
|-----|-----|------------------------------------------|---------------|
| wiki / LLM wiki / L3 wiki / knowledge base | memorome (whole) or compiled memorome (`compiled/`) | `/v1/wikis/...` HTTP aliases until the next TestFlight; NATS durable consumer `maintainer` | this glossary |
| `wiki/` on disk | `compiled/` | none after migration | this glossary |
| `KODAMA_WIKI_ROOT` | `KODAMA_MEMOROME_ROOT` | env fallback, one release, startup warning | `config.MemoromeRoot` |
| `wiki_search` / `wiki_read` / `wiki_list` / `wiki_write` / `wiki_append` | `memorome_*` | none | tools |
| `wiki_pages` / `wiki_log` | `memorome_pages` / `memorome_log` | none after SQLite migration | `schema.sql` |
| `KODAMA_WIKI_MAINTAIN`, `wiki.maintain.session` | `KODAMA_MEMOROME_MAINTAIN`, `memorome.maintain.session` | old stream is not recreated | `queue/jetstream.go` |
| Slow Thinker, Slow Thinker (wiki job) | memorizer | none | [`12-cognition.md`](12-cognition.md) |
| Slow Thinker prefetcher | `recall.semantic` / `recall.episodic` backthoughts (`recall.semantic` runs in process as recall placement) | none | [`12-cognition.md`](12-cognition.md) §4 |
| listener thought preparation | `topics` backthought | none | [`12-cognition.md`](12-cognition.md) §4.2 |
| guardrail monitor / background thinker (as its own runtime) | `guardrail` backthought | none | [`12-cognition.md`](12-cognition.md) §4.2 |
| `provider.ProfileSettings.Thinker` | `Memorizer` | JSON key `memorizer`; `thinker` still accepted on read | `provider.ProfileSettings` |
| Fast Talker | fast path (`VoiceSession.processTurn`) | none | [`12-cognition.md`](12-cognition.md) |
| recipient / service interactant | listener | none | this glossary |
| Anima / The Ark | Ænima Labs / Kodama | Drive folder title "Codename The Ark" (historical) | Drive `02 - Naming/project-names.md` |
| Labs / Aenima Labs app / admin app / kodama-labs | platform / `kodama-platform` | none (`inv admin.*` is now `inv platform.*`) | this glossary |
| `apps/admin` (Flutter desk) | `platform/frontend` | none | this glossary |
| desk / operator desk / platform desk / Next desk | platform (the Next code: platform frontend) | internal identifiers `desk-shell.tsx`, `TraceDesk`, `tasks/platform_desk.py` | this glossary |
| `kodama-admin` (Cloud Run), `admin/frontend`, image `admin` | `kodama-platform` (one service), `platform/frontend`, image `platform` | commit history before Nov 2026 | this glossary |
| `labs.db` / per-presence SQLite files | Postgres catalog (`internal/data/catalog`) | `data.Plane` / `OpenPlane` scaffolding, unused | this glossary |
| local hosted / hosted locally | laptop client against GCP-dev, or GCP-dev itself | `inv donor.run --hosted` | this glossary |
| `Isolation.source_presence` | `Isolation.memorome` | none | gears |
| `refs:` | `links:` | none after SCHEMA.md this version; old pages may still have `refs` until ingest rewrites them | [`14-memorome.md`](14-memorome.md) |
| Product and Capture Architecture (WS3) | Tech & Product | none | this glossary |
| swimlanes S1–S9, roadmap milestones M0–M4 | lanes `OPS` `COR` `DON` `LIS` `EVF` `EVP` `DOC`, milestones `TP1`–`TP7` | commit messages and Drive roadmaps before 29 Sep 2026 | this glossary |
| onboarding fact `locale` (held a place, not a language) | `home_location` (Schema.org `Person.homeLocation`) | none; `renameFactKeys` rewrites stored facts on open | `onboarding/onboarding.yaml` |
| link kinds `involves`, `chapter_of` | `mentions`, `part_of` (Schema.org `mentions`, `isPartOf`) | hosted pages written before 25 Nov 2026 until ingest rewrites them; `explainer/data/memorome-aina.json` (10 Nov export) | [`14-memorome.md`](14-memorome.md) |
| type tag `organisation` | `organization` (Schema.org type name) | none | `prompts/schema_default.md` |
| gears packs `kodama-qa` / `kodama-kdl` | `grounding` / `safety` | stored runs in `gears/results/` before 16 Sep | gears `packs/` |

Out of scope (kept historical): Drive `06 - Reviews`, `docs/archive/v1-*`, Wikipedia/Wiktionary URLs, the Karpathy **LLM-wiki** prior-art citation.
