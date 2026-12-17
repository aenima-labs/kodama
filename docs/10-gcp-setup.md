# Kodama — GCP Hosted Setup

> GCP project: **`kodama-500509`**
> Region: `europe-west1`
> Last updated: 2026-12-01

There is no ParadeDB VM. The hosted backend is Cloud Run running the same `kodama` binary as local, with SQLite on the container disk replicated by Litestream to GCS, and memorome markdown on a GCS FUSE volume.

---

## Architecture

```
GitHub Actions
  └─ ci.yml (lint + unit tests on every push/PR)
  └─ deploy.yml (build image → push to Artifact Registry → Cloud Run)
  └─ integration.yml (nightly + manual)

Cloud Run (kodama-api-dev / kodama-api-prod)
  └─ single Go binary (API + agent + pipeline + embedded NATS + SQLite)
  └─ at most one instance, none when idle (see "Scaling to zero")
  └─ ephemeral disk: /data/kodama.db  (Litestream → GCS)
  └─ GCS FUSE: /memoromes                 (markdown memorome + media)
  └─ Cloud SQL socket: /cloudsql          (presence catalog, read + mirror)
  └─ Secret Manager for all secrets
  └─ no VPC connector — nothing private to reach

Cloud Run (kodama-platform-dev / kodama-platform-prod)   platform.kodama.house
  └─ one image, two processes; the public port is 3000
  └─ Next frontend (platform/frontend) on :3000; proxies /v1 /auth /health /ready to the Go process
  └─ platform API + Google OAuth + eval launcher (cmd/platform) on :8090 inside the container
  └─ Cloud SQL socket: /cloudsql  (owns the catalog)
  └─ GCS FUSE: /memoromes          (scaffolds new presences)
  └─ starts Cloud Run Job circumstances-run-{env} per eval run
  └─ reads pack indexes and case definitions from Cloud Run service circumstances-catalog-{env}

Cloud SQL Postgres (kodama-catalog-{env})
  └─ presences, operators, invites, nfc_keys, device_tokens, eval_runs

Artifact Registry (europe-west1-docker.pkg.dev/kodama-500509/kodama)
  └─ backend (kodama-api), platform (frontend + catalog API) + :<sha> tags

GCS
  └─ app-data bucket — Litestream replica + memorome FUSE
  └─ media bucket (legacy; new uploads go under /memoromes)

LiveKit Cloud (external SaaS)
  └─ WebRTC SFU — configure separately at livekit.io
```

Presences on GCP dev are runtime state (`POST /v1/presences`), not git fixtures. Arnold lives here; Elias only exists on a given environment if someone bootstrapped `data/memorome-starter/donor-elias/` onto that volume.

---

## First-time setup

### 1. Prerequisites

```bash
brew install terraform gcloud
gcloud auth login
gcloud auth application-default login
gcloud auth application-default set-quota-project kodama-500509
gcloud config set project kodama-500509
```

### 2. Bootstrap Terraform state

```bash
cd infra/terraform
./bootstrap.sh
```

This creates `gs://kodama-500509-tfstate` and enables the required APIs.

### 3. Provision infrastructure

```bash
cp infra/terraform/example.tfvars infra/terraform/terraform.tfvars
# Edit terraform.tfvars: set livekit_url to your LiveKit Cloud WSS URL

uv run inv deploy.plan   # review the plan
uv run inv deploy.apply  # provision everything
```

After apply, note the outputs:

```bash
uv run inv deploy.tf-outputs
```

Copy `wif_provider` and `wif_service_account` — you'll need them as GitHub secrets.

### 4. Set GitHub secrets

Go to: `github.com/aenima-labs/kodama` → Settings → Secrets and variables → Actions

| Secret name | Value |
|---|---|
| `WIF_PROVIDER` | value of `wif_provider` terraform output |
| `WIF_SERVICE_ACCOUNT` | value of `wif_service_account` terraform output |

### 5. Set application secrets in Secret Manager

```bash
# LiveKit API secret (from livekit.io dashboard):
uv run inv deploy.set-secret --name=kodama-livekit-secret --value='<your_livekit_api_secret>'

# App bearer tokens (choose your own):
uv run inv deploy.set-secret --name=kodama-donor-token    --value='<choose_a_secret>'
uv run inv deploy.set-secret --name=kodama-listener-token --value='<choose_a_secret>'

# Provider keys (declared as Secret Manager entries + Cloud Run env {} in main.tf):
uv run inv deploy.set-secret --name=kodama-openai-api-key     --value='sk-...'
uv run inv deploy.set-secret --name=kodama-elevenlabs-api-key --value='...'
uv run inv deploy.set-secret --name=kodama-anthropic-api-key  --value='sk-ant-...'
```

Gemini is Vertex on project `kodama-500509` (`models.gemini_project` in `config/base.yaml`), not a Developer API key and not AI Studio Prepay. Cloud Run calls it as `kodama-run-{env}` (`roles/aiplatform.user`). A laptop stack uses the same project with the developer's Application Default Credentials. `terraform apply` removes the old `kodama-gemini` key, service account, and `kodama-gemini-api-key` secret.

There is no `kodama-db-url-*` secret. SQLite is a file at `KODAMA_DATABASE__PATH=/data/kodama.db`; Litestream replicates it to `LITESTREAM_GCS_BUCKET`. Schema is applied by the binary on open (`internal/data/schema.sql`, `memorome/store/schema.sql` + `migrateAddColumns`).

A deploy starts the new instance while the old one still runs, so the database is handed over (`internal/handoff`, record `db/handoff.json` in the app-data bucket):
- **New instance:** before restoring, `entrypoint.sh` claims the database and waits until the old instance has stopped writing, at most 40 s.
- **Old instance:** sees the claim within 0.5 s and from then on answers 503 with `Retry-After`, `/healthz` still 200. It keeps its port open: Cloud Run stops an instance whose port refuses a request, and requests then hang on restarted copies of the old revision. It stops its sessions and workers, waits up to 10 s for open requests, closes the database, waits 3 s for Litestream's last sync and marks itself released.
- **Cost:** the API answers 503 from the claim until the new instance's first passing startup probe (probed every second): the sync wait, the restore and the boot. The boot does not wait for the active settings' prompt files; they are rewritten in the background, unchanged ones skipped. Live sessions on the old instance end at the handoff.
- **Revisions:** an older revision never claims from a newer one.
- **Stopping:** on SIGTERM kodama gets 7 s to stop before `entrypoint.sh` kills it. Litestream then syncs and the entrypoint marks the database released, all inside Cloud Run's 10 s. A fenced instance exits as soon as the instance that took over releases or goes 30 s without a heartbeat, and its restart claims again. This matters when Cloud Run starts a replacement instance of the same revision and then stops the replacement, not the fenced one.
- **Failed restore:** the container exits rather than start on an empty database.
- **Reading the record:** `gcloud storage cat gs://<app-data bucket>/db/handoff.json` shows who owns the database.

No `deploy.yml` changes are needed to overlay existing secrets — that workflow only overlays the LiveKit secret and the donor/listener bearer tokens; every other secret's Cloud Run wiring lives in Terraform's `env {}` blocks and persists across deploys (`lifecycle.ignore_changes` on the image only). Adding a brand-new *pasted* provider key (OpenAI, Anthropic, ElevenLabs) requires a `terraform apply` followed by exactly one `deploy.set-secret` call. Gemini has no secret: grant `roles/aiplatform.user` with `deploy.apply`, then deploy the image that calls Vertex.

### 6. Initial deployment

Push to `main` — CI runs, then `kodama-api-dev` deploys. `kodama-platform-dev` and the donor and listener web bundles deploy in the same workflow only when the running revision is missing a change that belongs to that artifact. For `kodama-platform-dev` there is one artifact, so a change to either input deploys it: the Go closure of `./cmd/platform` plus `config/`, or `platform/frontend` (and the Dockerfile and entrypoint that package them). The web bundles are the app plus its shared packages. A manual dev run uses the same check; the `force` input rebuilds them anyway. Prod stays a manual workflow run and always builds. Or:

```bash
uv run inv deploy.build      # build + push :latest image
uv run inv deploy.run --env=dev
```

Check it's live:

```bash
curl https://$(gcloud run services describe kodama-api-dev --region europe-west1 --format 'value(status.url)')/health
# → {"status":"ok"}
# NOTE: /health, not /healthz — Cloud Run's Google Front End reserves and
# intercepts paths ending in "z" for its own internal use.
```

Custom domain for the Terraform `env=dev` service: `https://dev.api.kodama.house` (Cloud Run domain mapping). `api.kodama.house` is reserved for a prod environment and has no DNS — do not document it as live.

---

## Kodama platform

`kodama-platform-{env}` is the one operator service: the frontend and the catalog API in a single container and a single image (`backend/Dockerfile.platform`, Artifact Registry image `platform`), at `platform.kodama.house` / `dev.platform.kodama.house`. Cloud Run exposes port 3000, where Next (`platform/frontend`) serves the platform and proxies `/v1`, `/auth`, `/health`, `/ready` to the Go process (`cmd/platform`) listening on `:8090` inside the same container (`BACKEND_URL=http://127.0.0.1:8090`). Only Go holds the secrets; `backend/platform-entrypoint.sh` starts Next as an unprivileged user with a scrubbed environment, and the container exits if either process does. `/health` through Next reaches Go, so the Cloud Run probes pass only when both are up. The Go process owns the **Postgres catalog** (Cloud SQL `kodama-catalog-{env}`, db-f1-micro) that both kodama-api and the platform use; kodama-api stays its own service and keeps sessions and the memorome index in SQLite. There is no separate platform-UI service (`kodama-admin-*` is retired). Terraform: `infra/terraform/platform.tf`.

Terraform creates and fills: `kodama-catalog-url-{env}` (DSN over the Cloud SQL Unix socket), `kodama-platform-session-secret-{env}`, `kodama-platform-job-token-{env}`, `kodama-eval-token-{env}` (kodama-api now requires it; the old `dev-eval-token` fallback is gone on GCP). Two secrets are **pasted once** per project:

```bash
# Google OAuth web client: GCP console → APIs & Services → Credentials →
# OAuth client ID (Web). Authorized redirect URIs:
#   https://platform.kodama.house/auth/google/callback
#   https://dev.platform.kodama.house/auth/google/callback
#   http://localhost:3000/auth/google/callback          (Next frontend)
#   http://localhost:8090/auth/google/callback          (direct API)
uv run inv deploy.set-secret --name=kodama-platform-oauth-client-id     --value='....apps.googleusercontent.com'
uv run inv deploy.set-secret --name=kodama-platform-oauth-client-secret --value='GOCSPX-...'
```

Until they are set, `/auth/google` answers 501 and the platform shows the sign-in card without a working button; `/ready` (catalog ping) still passes. Operators auto-register on first sign-in from `@kodama.house` or `@aenimalabs.com` (`platform.allowed_domains`), or from an explicit Google primary on `platform.allowed_emails` (currently `anton@chernov.io`). Sign in with the Google primary, not a Gmail send-as alias. The static `auth.admin_token` is empty on GCP (`config/gcp.yaml`).

Evals: the platform starts Cloud Run Job `circumstances-run-{env}` and hands it the run in `CIRCUMSTANCES_PROVIDER_REQUEST`. The image is `circumstances-kodama`, built from `evals/` by `deploy.yml`: the open-source [Circumstances](https://github.com/aenima-labs/circumstances) runner (pinned release) plus Kodama's private subject plugin (`evals/src/circumstances_kodama`) and packs (`evals/packs`). The job runs the pack against `dev.api.kodama.house` (the live Cloud Run domain) and posts its events back to `/v1/eval-provider/runs/{id}/events` with the per-run callback capability from the request. Pack indexes and case definitions come from Cloud Run service `circumstances-catalog-{env}`, the same image (`kodama-circumstances-catalog`). Terraform sets `KODAMA_PLATFORM__EVAL_JOB_URL` to that service and `KODAMA_PLATFORM__EVAL_JOB_NAME` to the job. The job template sets the default judge and simulator models (`CIRCUMSTANCES_JUDGE_MODEL`, `CIRCUMSTANCES_SIMULATOR_MODEL`); a run that names its own models overrides them per execution. The job itself exits when the run finishes, so it cannot answer those GETs.

```bash
uv run inv deploy.build-platform   # platform = frontend + catalog API
uv run inv deploy.run-platform --env=dev
# The Circumstances job and catalogue are rolled by deploy.yml (build-circumstances).
```

### Invite email

The platform can email an enrollment link as `Kodama <invites@kodama.house>` (**Email link** on an open link, or `kdctl invites mint --email`). It sends through the **Google Workspace SMTP relay**, `smtp-relay.gmail.com:587` with STARTTLS, logging in as a Workspace user with an app password. GCP has no email service of its own and blocks outbound port 25, so the relay is the Google way to send. It costs nothing at invite volume (the relay allows 10,000 recipients a day per user). Cloud Run has no fixed outbound IP, so the relay authenticates by password, not by IP.

**How it is set up (since 15 Nov 2026).** In the Workspace (`chernov.io`), `kodama.house` is a secondary domain. Gmail signs its mail with DKIM (selector `google`, 2048-bit). An SMTP relay rule, *Kodama platform invite email*, allows only addresses in our domains and requires SMTP authentication and TLS, with no IP allowlist. The platform logs in to the relay as `anton@chernov.io` with an app password and sends as `invites@kodama.house`. That address is the Google Group *Kodama invites*: anyone outside can post to it, so replies and bounces reach its owner, while only members read it. Terraform (`infra/terraform/mail.tf`) publishes SPF (in the apex TXT set), DMARC at `p=none`, Google's MX and the DKIM key. It also sets the platform's SMTP settings: `invite_smtp_username` holds the login, and an empty value turns email off.

**Rotating the app password.** Create a new one at myaccount.google.com/apppasswords while signed in as `anton@chernov.io`. Google shows it as four groups of four lowercase letters; store the 16 letters **without the spaces**, letting the task prompt for the value so it stays out of shell history. Cloud Run reads the secret when an instance starts, so roll a new revision afterwards. Terraform ignores labels, so a label change does it without drift:

```bash
uv run inv deploy.set-secret --name=kodama-platform-smtp-password
gcloud run services update kodama-platform-dev --region europe-west1 --project kodama-500509 --update-labels smtp-secret-reload=$(date +%s)
```

A `535 5.7.8 Username and Password not accepted` from the relay means the stored value is not that account's app password. Check it is 16 lowercase letters, made on `anton@chernov.io`.

Locally, Compose runs Mailpit instead (`http://localhost:8025`).

---

## Day-to-day operations

| Task | Command |
|---|---|
| Tail logs | `uv run inv deploy.logs --env=dev` |
| Deploy a specific SHA | `uv run inv deploy.run --env=dev --image=.../backend:<sha>` |
| Deploy the platform | `uv run inv deploy.run-platform --env=dev` |
| Inspect the catalog | `gcloud sql connect kodama-catalog-dev --user=kodama --database=kodama` (password: `kodama-catalog-url-dev` secret) |
| Promote to prod | GitHub Actions → Deploy → Run workflow → env=prod |
| Terraform diff | `uv run inv deploy.plan` |
| Update a secret | `uv run inv deploy.set-secret --name=... --value=...` |

| Keep kodama-api up for a demo | `uv run inv deploy.warm`, then `uv run inv deploy.cold` |

There is no DB VM to SSH into. To inspect SQLite, copy the Litestream replica out of the app-data bucket, or exec into a Cloud Run revision that still has the file.

---

## Scaling to zero

kodama-api runs at most one instance (SQLite has a single writer) and none
when idle. The first request after an idle spell starts one: it restores
the database from the Litestream replica, then answers once `/healthz`
passes, checked every second. The hosted web apps ask for `/health` as they load, so that start
overlaps the lock screen.

Cloud Run stops an instance that has had no request in flight for up to
15 minutes, even with CPU always allocated. A voice session is not a
request, and neither are the memorizer and embed jobs after it. While such
work runs, and for a minute after, `internal/busy` keeps one request open
to the instance's own run.app URL (`/internal/hold`, refused without a
per-process secret). Its log lines start with `busy:`.

kodama-platform and the Circumstances catalogue bill CPU only while a
request runs; the Circumstances job bills per run.

Before a demo, `uv run inv deploy.warm` sets the service-level minimum to
one instance (about $0.16 an hour); `uv run inv deploy.cold` sets it back.
Terraform ignores the service-level minimum.

---

## Debug GCP-dev from a laptop

This is not `inv dev.up` and not a "local hosted stack." Compose, Ollama, the whisper/piper sidecars, and a local Go binary stay down. The Flutter app on your laptop or phone talks to Cloud Run the same way TestFlight does (**laptop client against GCP-dev**).

Needs `auth.gcp_dev_donor_token` / `auth.gcp_dev_listener_token` in gitignored `config/secrets.yaml` (see `secrets.example.yaml`).

```bash
# Health + LiveKit TLS (no Flutter):
uv run inv deploy.check

# Donor / listener against https://dev.api.kodama.house:
uv run inv donor.run --hosted
uv run inv donor.run --hosted --device=macos
uv run inv listener.run --hosted

# Seed Elias (eval fixture) onto GCP-dev:
export KODAMA_EVAL_TOKEN=$(gcloud secrets versions access latest --secret=kodama-eval-token-dev --project=kodama-500509)
uv run inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house

# Tail the hosted binary while you talk:
uv run inv deploy.logs
```

`--hosted` pins the `gcp-dev` profile for that process (SharedPreferences still remembering "Here" from the laptop stack cannot win). Switch back to the laptop stack with plain `uv run inv donor.run` after `inv dev.up`.

### Smoke test

The same loop as the laptop stack ([`00-overview.md`](00-overview.md) "Quick start"), against hosted dev:

- `GET https://dev.api.kodama.house/v1/version` shows which commit dev serves; `uv run inv deploy.check` checks health and LiveKit TLS.
- **Listener:** on a presence seeded from a starter (`donor-elias` above, or `donor-aina`), hold the mic and ask where Elias worked. Expect a spoken answer from the railway page, cited. Ask what Elias thought about spaceflight: expect an abstention, not a guess.
- **Donor:** start a session; Kodama greets from the onboarding graph (introduction), not from a blank interviewer.
- Presences created at runtime with `POST /v1/presences` (Arnold, for example) start empty: they are not the eval fixture.
- The automated version is `uv run --group demo inv demo.e2e` (`--level=smoke`, `text` or `full`), which signs in with a saved test passkey; run the full level after any change to the voice path.

TestFlight donor builds bake the hosted URL and bearer token at build time. Manual config-gen for a release IPA:

```bash
uv run inv donor.config-gen --default-backend=gcp-dev
uv run inv listener.config-gen --host=dev.api.kodama.house
```

---

## Troubleshooting

- **Cloud Run fails to start**: check logs via `uv run inv deploy.logs`. Common causes: secret not populated, Dockerfile build error, Litestream/FUSE misconfig.
- **Empty memorome / unknown presence**: GCP-dev presences are created at runtime. Seed Elias with `uv run inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house` (eval token from Secret Manager). `POST /v1/presences` alone leaves an empty scaffold (Arnold).
- **Memorome rename ([kodama#74](https://github.com/aenima-labs/kodama/issues/74)):** deploy the Terraform mount-path change (`/memoromes`, volume name `memoromes`, bucket unchanged) and the new image together. After deploy, `GET /v1/memoromes/arnold/tree` should list `compiled/` (migrated from `wiki/` on first indexer start). `/v1/wikis/...` aliases remain until the next TestFlight.
- **LiveKit connection fails**: verify `KODAMA_LIVEKIT__URL` is the LiveKit Cloud WSS URL (not `ws://`).
- **Hosted search is FTS-only / embed jobs NAK**: since the Sep 2026 embedder change ([kodama#77](https://github.com/aenima-labs/kodama/issues/77)) the image must select `embed_provider=openai` (`config/gcp.yaml` plus Terraform `KODAMA_MODELS__EMBED_PROVIDER`). Apply terraform, deploy the new image, then confirm logs are not `memorome_search: embedding failed, using BM25 only`. The pipeline backfill scanner republishes rows with `embedding IS NULL`.
- **Google sign-in “Couldn’t find this account” for `@aenimalabs.com` / `@kodama.house`**: that address is a Gmail send-as alias, not a Google identity. Google never calls `/auth/google/callback`. Sign in as the primary (`anton@chernov.io`); Kodama accepts it via `platform.allowed_emails`. Workspace directory aliases still pass after a successful primary login via the `hd` claim.
