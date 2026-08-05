# Kodama — GCP Hosted Setup

> GCP project: **`kodama-500509`**
> Region: `europe-west1`
> Last updated: 2026-06-25

---

## Architecture

```
GitHub Actions
  └─ ci.yml (lint + unit tests on every push/PR)
  └─ deploy.yml (build image → push to Artifact Registry → Cloud Run)
  └─ integration.yml (nightly + manual)

Cloud Run (kodama-dev / kodama-prod)
  └─ single Go binary (API + agent + pipeline + discovery + embedded NATS)
  └─ VPC connector → ParadeDB VM
  └─ Secret Manager for all secrets

Artifact Registry (europe-west1-docker.pkg.dev/kodama-500509/kodama)
  └─ backend:latest + backend:<sha> tags

GCE VM (e2-medium, europe-west1-b)
  └─ Container-Optimized OS
  └─ paradedb/paradedb container
  └─ Persistent disk (20 GB) at /mnt/db-data
  └─ Daily snapshots (14 day retention)
  └─ Private IP only (reachable via VPC connector + IAP SSH)

GCS bucket (kodama-500509-media-dev)
  └─ raw media uploads

LiveKit Cloud (external SaaS)
  └─ WebRTC SFU — configure separately at livekit.io
```

---

## First-time setup

### 1. Prerequisites

```bash
brew install terraform gcloud
gcloud auth login
gcloud auth application-default login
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

Go to: `github.com/chernov-consulting/kodama` → Settings → Secrets and variables → Actions

| Secret name | Value |
|---|---|
| `WIF_PROVIDER` | value of `wif_provider` terraform output |
| `WIF_SERVICE_ACCOUNT` | value of `wif_service_account` terraform output |

### 5. Set application secrets in Secret Manager

```bash
# Database connection string (from the ParadeDB VM's internal IP):
uv run inv deploy.set-secret \
  --name=kodama-db-url-dev \
  --value='postgres://kodama:<password>@<db_internal_ip>:5432/kodama?sslmode=disable'

# LiveKit API secret (from livekit.io dashboard):
uv run inv deploy.set-secret --name=kodama-livekit-secret --value='<your_livekit_api_secret>'

# App bearer tokens (choose your own):
uv run inv deploy.set-secret --name=kodama-donor-token    --value='<choose_a_secret>'
uv run inv deploy.set-secret --name=kodama-listener-token --value='<choose_a_secret>'
```

The OpenAI, ElevenLabs, and Anthropic keys are already declared as Secret Manager
entries and Cloud Run `env {}` blocks in `infra/terraform/main.tf` (created as
empty placeholders by `terraform apply`) — just populate the real values:

```bash
uv run inv deploy.set-secret --name=kodama-openai-api-key     --value='sk-...'
uv run inv deploy.set-secret --name=kodama-elevenlabs-api-key --value='...'
uv run inv deploy.set-secret --name=kodama-anthropic-api-key  --value='sk-ant-...'
```

No `deploy.yml` changes are needed — that workflow only overlays the LiveKit
secret and the donor/listener bearer tokens; every other secret's Cloud Run
wiring lives in Terraform's `env {}` blocks and persists across deploys
(`lifecycle.ignore_changes` on the image only). Adding a brand-new provider
key requires a `terraform apply` (to create the Secret Manager secret +
Cloud Run env var) followed by exactly one `deploy.set-secret` call.

### 6. Run DB migrations on the VM

```bash
# SSH into the VM via IAP:
gcloud compute ssh kodama-dev-db --tunnel-through-iap --zone=europe-west1-b

# Inside the VM, apply schema migrations:
for f in /db/schema/*.sql; do
  docker exec paradedb psql -U kodama -d kodama -f /dev/stdin < "$f"
done
```

(You'll need to copy the SQL files to the VM or fetch them from the image.)

### 7. Initial deployment

Push to `main` — the CI workflow runs lint + unit tests then deploys to `kodama-dev` automatically. Or:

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

---

## Day-to-day operations

| Task | Command |
|---|---|
| Tail logs | `uv run inv deploy.logs --env=dev` |
| Deploy a specific SHA | `uv run inv deploy.run --env=dev --image=.../backend:<sha>` |
| Promote to prod | GitHub Actions → Deploy → Run workflow → env=prod |
| Terraform diff | `uv run inv deploy.plan` |
| Update a secret | `uv run inv deploy.set-secret --name=... --value=...` |
| SSH to DB VM | `gcloud compute ssh kodama-dev-db --tunnel-through-iap --zone=europe-west1-b` |

---

## Flutter app config for cloud

Generate the app config pointing at the Cloud Run URL:

```bash
# Get Cloud Run URL:
CLOUD_URL=$(gcloud run services describe kodama-dev --region europe-west1 --format 'value(status.url)')

# Generate donor app config:
uv run inv donor.config-gen --host="${CLOUD_URL#https://}" --bearer-token="<your_donor_token>"

# Generate listener app config:
uv run inv listener.config-gen
# (edit apps/listener/lib/generated/config.dart manually to set apiUrl)
```

---

## Troubleshooting

- **Cloud Run fails to start**: check logs via `uv run inv deploy.logs`. Common causes: DB connection string wrong, secret not populated, Dockerfile build error.
- **Postgres connection refused**: the DB VM must be running. Check `gcloud compute instances describe kodama-dev-db --zone=europe-west1-b`.
- **LiveKit connection fails**: verify `KODAMA_LIVEKIT__URL` is the LiveKit Cloud WSS URL (not ws://).
