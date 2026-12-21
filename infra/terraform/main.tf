terraform {
  required_version = ">= 1.7"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
    }
  }

  # Remote state: GCS bucket created by the bootstrap script (infra/terraform/bootstrap.sh).
  backend "gcs" {
    bucket = "kodama-500509-tfstate"
    prefix = "kodama/dev"
  }
}

provider "google" {
  project               = var.project_id
  region                = var.region
  user_project_override = true
  billing_project       = var.project_id
}

# AWS provider uses a dedicated long-lived IAM key scoped to Route53 only.
# Set aws_access_key_id + aws_secret_access_key in terraform.tfvars or as
# GitHub Actions secrets; they never expire like SSO session tokens.
# If the vars are empty the provider falls back to the usual chain (env vars, etc.).
provider "aws" {
  region     = var.aws_region
  access_key = var.aws_access_key_id != "" ? var.aws_access_key_id : null
  secret_key = var.aws_secret_access_key != "" ? var.aws_secret_access_key : null
}

# ---------------------------------------------------------------------------
# Variables
# ---------------------------------------------------------------------------

variable "project_id" {
  description = "GCP project ID"
  default     = "kodama-500509"
}

variable "region" {
  description = "GCP region"
  default     = "europe-west1"
}

variable "env" {
  description = "Environment label (dev / prod)"
  default     = "dev"
}

variable "livekit_url" {
  description = "LiveKit Cloud WebSocket URL (e.g. wss://your-project.livekit.cloud)"
  type        = string
  default     = "wss://kodama-ts7p7ah6.livekit.cloud"
}

variable "livekit_api_key" {
  description = "LiveKit Cloud API key ID (non-secret identifier; the secret itself lives in kodama-livekit-secret)"
  type        = string
  default     = "API6dP3Ug8LNiet"
}

variable "backend_domain" {
  description = "Custom domain for the Cloud Run backend (e.g. api.kodama.house)"
  default     = "api.kodama.house"
}

variable "aws_region" {
  description = "AWS region for the Route53 provider (Route53 is global; any region works)"
  default     = "us-east-1"
}

variable "aws_access_key_id" {
  description = "AWS access key for the dedicated Route53 IAM user (long-lived)"
  default     = ""
  sensitive   = true
}

variable "aws_secret_access_key" {
  description = "AWS secret access key for the dedicated Route53 IAM user"
  default     = ""
  sensitive   = true
}

variable "service_name_prefix" {
  description = "Cloud Run service name prefix"
  default     = "kodama"
}

locals {
  # Dev gets its own subdomain (dev.api.kodama.house); prod keeps the bare
  # apex-style backend domain (api.kodama.house).
  backend_domain = var.env == "prod" ? var.backend_domain : "dev.${var.backend_domain}"
}

variable "site_verification_tokens" {
  description = "Google site-verification TXT record values for the kodama.house apex (one per verified Google account/property)"
  type        = list(string)
  default = [
    "google-site-verification=7_UoG9MTu5gu9wJs7bLPEvQkuutzV3k-UQd4MeYJdfM",
    "google-site-verification=zsY5mPvHZgqab7e_qMwmIRZW3gnPxBHKG_-tjDK3ttU",
    "google-site-verification=S6gzB6Iazm7NKA-h4K-gBkrBuiWMRqVxXvRZDsNu01w",
  ]
}

# ---------------------------------------------------------------------------
# APIs
# ---------------------------------------------------------------------------

resource "google_project_service" "apis" {
  for_each = toset([
    "run.googleapis.com",
    "compute.googleapis.com",
    "artifactregistry.googleapis.com",
    "secretmanager.googleapis.com",
    "iam.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "storage.googleapis.com",
    "apikeys.googleapis.com",
    "aiplatform.googleapis.com",
    "monitoring.googleapis.com",
  ])
  service            = each.key
  disable_on_destroy = false
}

# ---------------------------------------------------------------------------
# Artifact Registry
# ---------------------------------------------------------------------------

resource "google_artifact_registry_repository" "kodama" {
  repository_id = "kodama"
  location      = var.region
  format        = "DOCKER"
  description   = "Kodama container images"

  # Every push to main adds a backend image (and often platform and
  # Circumstances ones); by 1 Dec 2026 that was 860 images, 12.8 GB. Keep
  # the newest 10 of each image, enough to roll back, and delete the rest
  # once a day old. A serving revision's image is always among the newest.
  cleanup_policy_dry_run = false
  cleanup_policies {
    id     = "keep-newest-10"
    action = "KEEP"
    most_recent_versions {
      keep_count = 10
    }
  }
  cleanup_policies {
    id     = "delete-the-rest"
    action = "DELETE"
    condition {
      tag_state  = "ANY"
      older_than = "86400s"
    }
  }

  depends_on = [google_project_service.apis]
}

# ---------------------------------------------------------------------------
# GCS buckets
# ---------------------------------------------------------------------------

# App-data bucket: the memorome files (markdown + media, mounted at
# /memoromes by GCS FUSE) and the Litestream SQLite replica (db/).
# No age-based lifecycle rule: it would delete memorome files nobody has
# rewritten for that long. Litestream prunes its own old snapshots and WAL.
resource "google_storage_bucket" "appdata" {
  name          = "${var.project_id}-appdata-${var.env}"
  location      = var.region
  force_destroy = false

  uniform_bucket_level_access = true

  # Deleted and overwritten objects stay recoverable for 7 days: the only
  # undo for a memorome file overwritten through the FUSE mount. This is the
  # GCS default for new buckets; stated here so it cannot drift.
  soft_delete_policy {
    retention_duration_seconds = 604800
  }
}

# Legacy media bucket (kept for backward compatibility; new uploads go to /memoromes).
# No code reads it today (storage.bucket_media is config only). No age-based
# delete: whatever is left in it stays until someone decides to remove it.
resource "google_storage_bucket" "media" {
  name          = "${var.project_id}-media-${var.env}"
  location      = var.region
  force_destroy = false

  uniform_bucket_level_access = true
}

# ---------------------------------------------------------------------------
# Per-environment value sets.
#
# NOTE: these are placeholder secret values only — see the "Secret Manager"
# section below for why the *actual* secret value is never set by Terraform.
#
# Deliberately an explicit lookup table (env -> its own set of values) rather
# than deriving names by string-suffixing a shared key with var.env
# (e.g. "kodama-donor-token-${var.env}"). Suffix interpolation silently
# assumes every per-env value follows the same naming convention forever; a
# table makes each environment's value set independent and explicit, so dev
# and prod can diverge in naming, structure, or contents without having to
# touch every call site that computes a suffix. Extend this map (not string
# interpolation elsewhere) whenever a new per-env value is needed.
# ---------------------------------------------------------------------------

locals {
  environments = {
    dev = {
      donor_token_secret_id = "kodama-donor-token-dev"
    }
    prod = {
      donor_token_secret_id = "kodama-donor-token-prod"
    }
  }

  # The active environment's value set, resolved once from var.env.
  env = local.environments[var.env]
}

# ---------------------------------------------------------------------------
# Secret Manager
#
# IMPORTANT: despite the placeholder text below, CI never rotates these
# secret *values* — Terraform only creates the secret resource + one
# placeholder version, then (via ignore_changes below) never touches
# secret_data again. A human must set the real value exactly once per
# secret with:
#   uv run inv deploy.set-secret --name=<secret-id> --value='...'
# Forgetting this step is why kodama-donor-token sat at the literal string
# "placeholder-replaced-by-ci" in production for weeks — nothing was ever
# going to replace it automatically.
# ---------------------------------------------------------------------------

locals {
  secrets = {
    "kodama-livekit-secret" = "placeholder-set-via-deploy.set-secret"
    # Donor token is split per-environment (dev/prod use distinct values, see
    # local.environments above) so a leaked/rotated dev token can never be
    # replayed against prod and vice versa. Both entries always exist
    # regardless of which env this config is applied for — only
    # google_cloud_run_v2_service.kodama below picks the one for var.env.
    "kodama-donor-token-dev"    = "placeholder-set-via-deploy.set-secret"
    "kodama-donor-token-prod"   = "placeholder-set-via-deploy.set-secret"
    "kodama-listener-token"     = "placeholder-set-via-deploy.set-secret"
    "kodama-openai-api-key"     = "placeholder-set-via-deploy.set-secret"
    "kodama-elevenlabs-api-key" = "placeholder-set-via-deploy.set-secret"
    "kodama-anthropic-api-key"  = "placeholder-set-via-deploy.set-secret"
    # bge-m3 embeddings on OpenRouter (the laptop runs the same model locally).
    "kodama-openrouter-api-key" = "placeholder-set-via-deploy.set-secret"
    # Sentry organization token (org:ci) for deploy.yml's sentry-release job,
    # read through WIF. While it holds this placeholder, that job skips.
    "kodama-sentry-auth-token" = "placeholder-set-via-deploy.set-secret"
  }
}

resource "google_secret_manager_secret" "secrets" {
  for_each  = local.secrets
  secret_id = each.key

  replication {
    auto {}
  }

  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "initial" {
  for_each    = local.secrets
  secret      = google_secret_manager_secret.secrets[each.key].id
  secret_data = each.value

  lifecycle {
    # Don't overwrite secret values that CI/operators have updated.
    ignore_changes = [secret_data]
  }
}

# kodama-openrouter-api-key was created by hand (deploy.set-secret) on 1 Dec
# 2026, before #58 added it here, so creating it failed with a 409. Adopt the
# secret and its version 1, which holds the real key; without the version
# import, Terraform would add the placeholder as a newer version.
import {
  to = google_secret_manager_secret.secrets["kodama-openrouter-api-key"]
  id = "projects/${var.project_id}/secrets/kodama-openrouter-api-key"
}

import {
  to = google_secret_manager_secret_version.initial["kodama-openrouter-api-key"]
  id = "projects/${var.project_id}/secrets/kodama-openrouter-api-key/versions/1"
}

# ---------------------------------------------------------------------------
# Service accounts
# ---------------------------------------------------------------------------

resource "google_service_account" "cloud_run" {
  account_id   = "kodama-run-${var.env}"
  display_name = "Kodama Cloud Run SA (${var.env})"
}

# Vertex Gemini bills the Cloud Run runtime identity. Laptop calls use the
# developer's own IAM on the same project, not this binding.
resource "google_project_iam_member" "run_vertex_user" {
  project = var.project_id
  role    = "roles/aiplatform.user"
  member  = "serviceAccount:${google_service_account.cloud_run.email}"
}

# Allow Cloud Run SA to read secrets.
resource "google_project_iam_member" "run_secret_accessor" {
  project = var.project_id
  role    = "roles/secretmanager.secretAccessor"
  member  = "serviceAccount:${google_service_account.cloud_run.email}"
}

# Allow Cloud Run SA to read+write to the app-data bucket (Litestream + memorome FUSE).
resource "google_storage_bucket_iam_member" "run_appdata_rw" {
  bucket = google_storage_bucket.appdata.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.cloud_run.email}"
}

# Allow Cloud Run SA to write to the media bucket.
resource "google_storage_bucket_iam_member" "run_media_rw" {
  bucket = google_storage_bucket.media.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.cloud_run.email}"
}

# ---------------------------------------------------------------------------
# Workload Identity Federation for GitHub Actions (keyless auth)
# ---------------------------------------------------------------------------

# Sentry DSNs, org aenima-labs (EU), projects from kodama#230. A DSN only lets
# a client send events, so it is plain config, not a secret. dev and prod are
# Sentry environments (KODAMA_SENTRY__ENVIRONMENT) within each project.
locals {
  sentry_dsn_api      = "https://1b123f18d84e3c100581f162d81dc56e@o4512531531104256.ingest.de.sentry.io/4512531538640976"
  sentry_dsn_platform = "https://7c774ae7a11d8996e3e32e9011d0060c@o4512531531104256.ingest.de.sentry.io/4512531538706512"
}

locals {
  # aenima-labs/kodama: `gh api repos/aenima-labs/kodama --jq .id`
  github_repository_id = "1219216298"
}

resource "google_iam_workload_identity_pool" "github" {
  workload_identity_pool_id = "github-actions"
  display_name              = "GitHub Actions"
  depends_on                = [google_project_service.apis]
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "github-provider"
  display_name                       = "GitHub OIDC"

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }

  attribute_mapping = {
    "google.subject"          = "assertion.sub"
    "attribute.actor"         = "assertion.actor"
    "attribute.repository"    = "assertion.repository"
    "attribute.repository_id" = "assertion.repository_id"
  }

  # Trust the repository by its numeric id, which survives transfers and renames
  # (it moved from chernov-consulting to aenima-labs on 1 Dec 2026), and only
  # for runs on main: a run on any other branch, tag or pull request gets no
  # Google Cloud credentials, so it cannot deploy.
  attribute_condition = "assertion.repository_id == '${local.github_repository_id}' && assertion.ref == 'refs/heads/main'"
}

resource "google_service_account" "github_actions" {
  account_id   = "kodama-github-actions"
  display_name = "Kodama GitHub Actions deployer"
}

resource "google_service_account_iam_member" "wif_binding" {
  service_account_id = google_service_account.github_actions.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/attribute.repository_id/${local.github_repository_id}"
}

# Permissions needed for GitHub Actions deployer:
resource "google_project_iam_member" "ga_run_admin" {
  project = var.project_id
  role    = "roles/run.admin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_project_iam_member" "ga_ar_writer" {
  project = var.project_id
  role    = "roles/artifactregistry.writer"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_project_iam_member" "ga_sa_user" {
  project = var.project_id
  role    = "roles/iam.serviceAccountUser"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

# GitHub Actions also needs to apply Terraform (read/write resources) so we
# grant scoped permissions.
resource "google_project_iam_member" "ga_compute_viewer" {
  project = var.project_id
  role    = "roles/compute.viewer"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_project_iam_member" "ga_storage_admin" {
  project = var.project_id
  role    = "roles/storage.admin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

# Lets deploy.yml's on-failure diagnostic step (`gcloud logging read`) pull
# Cloud Run container logs straight into the Actions log, instead of every
# startup-probe failure needing an interactively-authenticated local gcloud
# session just to see why.
resource "google_project_iam_member" "ga_logs_viewer" {
  project = var.project_id
  role    = "roles/logging.viewer"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

# Needed so CI terraform apply can create/rotate the Gemini auth key.
resource "google_project_iam_member" "ga_apikeys_admin" {
  project = var.project_id
  role    = "roles/serviceusage.apiKeysAdmin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

# Grant GitHub Actions SA access to the Terraform remote state bucket.
# NOTE: this is a bootstrap dependency — if the state bucket doesn't exist
# yet, run 'uv run inv deploy.bootstrap' first which grants this via gcloud.
resource "google_storage_bucket_iam_member" "ga_tfstate_admin" {
  bucket = "kodama-500509-tfstate"
  role   = "roles/storage.admin"
  member = "serviceAccount:${google_service_account.github_actions.email}"
}

# ---------------------------------------------------------------------------
# Cloud Run — kodama Go binary
# ---------------------------------------------------------------------------

resource "google_cloud_run_v2_service" "kodama" {
  # Renamed from "${var.service_name_prefix}-${var.env}" (kodama-dev) after that
  # service's URL got stuck returning 404 from Google's edge (GFE) indefinitely
  # following a delete+recreate that reused the same URL hash. A fresh name
  # guarantees a brand-new, never-before-seen URL hash.
  name                = "${var.service_name_prefix}-api-${var.env}"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    service_account = google_service_account.cloud_run.email

    # No vpc_access block — Cloud Run no longer needs to reach a private DB VM.

    containers {
      image = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/backend:latest"

      ports {
        container_port = 8080
      }

      # Secrets from Secret Manager.
      env {
        name = "KODAMA_LIVEKIT__API_SECRET"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-livekit-secret"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_AUTH__DONOR_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets[local.env.donor_token_secret_id].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_AUTH__LISTENER_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-listener-token"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_MODELS__OPENAI_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-openai-api-key"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_MODELS__ELEVENLABS_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-elevenlabs-api-key"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_MODELS__ANTHROPIC_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-anthropic-api-key"].secret_id
            version = "latest"
          }
        }
      }
      # Read once embed_provider is openrouter; until then the backend ignores it.
      env {
        name = "KODAMA_MODELS__OPENROUTER_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-openrouter-api-key"].secret_id
            version = "latest"
          }
        }
      }
      # Platform catalog (Postgres): presences and invite-minted device tokens.
      env {
        name = "KODAMA_DATABASE__URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.catalog_url.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_AUTH__EVAL_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_generated["kodama-eval-token-${var.env}"].secret_id
            version = "latest"
          }
        }
      }
      # The platform's service token (platform.tf); kodama-api's admin bearer.
      env {
        name = "KODAMA_AUTH__ADMIN_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_generated["kodama-platform-api-token-${var.env}"].secret_id
            version = "latest"
          }
        }
      }

      # Non-secret config via plain env vars.
      env {
        name  = "KODAMA_ENV"
        value = "gcp"
      }
      env {
        name  = "KODAMA_SENTRY__DSN"
        value = local.sentry_dsn_api
      }
      env {
        name  = "KODAMA_SENTRY__ENVIRONMENT"
        value = var.env
      }
      env {
        name  = "KODAMA_DATABASE__PATH"
        value = "/data/kodama.db"
      }
      env {
        name  = "LITESTREAM_GCS_BUCKET"
        value = google_storage_bucket.appdata.name
      }
      env {
        name  = "KODAMA_LIVEKIT__URL"
        value = var.livekit_url
      }
      env {
        name  = "KODAMA_LIVEKIT__PUBLIC_URL"
        value = var.livekit_url
      }
      env {
        name  = "KODAMA_LIVEKIT__API_KEY"
        value = var.livekit_api_key
      }
      env {
        name  = "KODAMA_MODELS__STT_PROVIDER"
        value = "openai"
      }
      env {
        name  = "KODAMA_MODELS__TTS_PROVIDER"
        value = "elevenlabs"
      }
      env {
        name  = "KODAMA_MODELS__LLM_PROVIDER"
        value = "openai"
      }
      env {
        name  = "KODAMA_MODELS__EMBED_PROVIDER"
        value = "openai"
      }
      env {
        name  = "KODAMA_MODELS__OPENAI_EMBED_MODEL"
        value = "text-embedding-3-small"
      }
      env {
        name  = "KODAMA_STORAGE__ENDPOINT"
        value = ""
      }
      env {
        name  = "KODAMA_STORAGE__BUCKET_MEDIA"
        value = google_storage_bucket.media.name
      }
      env {
        name  = "KODAMA_NATS__EMBED"
        value = "true"
      }
      env {
        name  = "KODAMA_MEMOROME_ROOT"
        value = "/memoromes"
      }

      # GCS FUSE volume mount for the memorome/media filesystem.
      volume_mounts {
        name       = "memoromes"
        mount_path = "/memoromes"
      }
      # Cloud SQL Unix socket for the platform catalog.
      volume_mounts {
        name       = "cloudsql"
        mount_path = "/cloudsql"
      }

      # Two vCPUs for voice headroom (the busiest minute in Nov 2026 used
      # 0.76). Memory peaked at 205 MiB, the database file included.
      # CPU stays allocated while the instance lives (instance-based
      # billing): voice sessions and the memorizer run outside requests.
      resources {
        limits = {
          cpu    = "2"
          memory = "1Gi"
        }
        cpu_idle          = false
        startup_cpu_boost = true
      }

      # NOTE: Cloud Run's own startup/liveness probes are internal-only and
      # never routed through the Google Front End, so /healthz is fine (and
      # safer for zero-downtime deploys: it works with both old and new
      # image revisions, avoiding a chicken-and-egg problem where changing
      # this path would fail against whatever image is currently running).
      # /health (not /healthz) is used for all *external* checks, since GFE
      # reserves and intercepts paths ending in "z" for public traffic.
      # About two minutes: the entrypoint may wait up to 40 s for the old
      # instance to hand the database over (internal/handoff), then restore.
      # kodama-api scales to zero, so a request that wakes it waits for this
      # probe too.
      startup_probe {
        http_get {
          path = "/healthz"
        }
        # Polled every second from container start: a deploy's downtime
        # ends at the first passing probe (kodama#245). 120 × 1 s keeps the
        # two minutes the database handoff may need.
        initial_delay_seconds = 0
        failure_threshold     = 120
        period_seconds        = 1
        timeout_seconds       = 1
      }

      liveness_probe {
        http_get {
          path = "/healthz"
        }
        period_seconds = 30
      }
    }

    # Managed Prometheus sidecar. Scrapes the app's /metrics on localhost.
    # It defaulted to a whole vCPU, a third of the instance's bill; scraping
    # one target a minute needs a fraction of that.
    containers {
      name  = "collector"
      image = "us-docker.pkg.dev/cloud-ops-agents-artifacts/cloud-run-gmp-sidecar/cloud-run-gmp-sidecar:1.2.0"
      resources {
        limits = {
          cpu    = "250m"
          memory = "256Mi"
        }
        cpu_idle = false
      }
    }

    # GCS FUSE volume — memorome markdown + media files.
    volumes {
      name = "memoromes"
      gcs {
        bucket    = google_storage_bucket.appdata.name
        read_only = false
      }
    }
    volumes {
      name = "cloudsql"
      cloud_sql_instance {
        instances = [google_sql_database_instance.catalog.connection_name]
      }
    }

    # At most one instance: SQLite is a single-writer database.
    # None when idle: Cloud Run starts one on the first request. Work
    # outside requests (voice sessions, memorizer) keeps it running through
    # internal/busy, which holds a request open to the instance itself.
    # Before a demo, `uv run inv deploy.warm` keeps one instance up
    # (service-level minimum, which this file ignores; see lifecycle).
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }
  }

  # Terraform owns the service shell (scaling, env, volumes, SA).
  # CI owns the image + revision labels via deploy-cloudrun's --update-labels
  # (commit-sha, managed-by) and the provider stamps its own
  # (goog-terraform-provisioned, secret-refresh); none of those are declared
  # here, so without ignoring them Terraform fights CI over the label set on
  # every single apply — each side's write on top of the other's forces a
  # brand-new revision even when nothing about the deployed code changed.
  # That's normally harmless churn, but it turned a real startup-probe
  # regression (see backend/Dockerfile's onboarding/ COPY) into a deploy
  # pipeline deadlock: `terraform apply` runs before the fixed image is even
  # built, so its drift-only "fix" kept re-deploying the still-broken image
  # and failing before CI's own (already-fixed) image ever got a chance to
  # go out. There's also a top-level `scaling` block (manual_instance_count/
  # min_instance_count) that shows up as live-state-only drift the same
  # way — never declared here, always populated by the API on read — which
  # forced the exact same kind of spurious revision. Ignoring all of it
  # keeps Terraform out of CI's way entirely for routine deploys.
  lifecycle {
    ignore_changes = [
      client,
      client_version,
      labels,
      scaling,
      template[0].containers[0].image,
      template[0].labels,
    ]
  }

  depends_on = [
    google_project_service.apis,
    google_secret_manager_secret_version.initial,
    google_project_iam_member.run_vertex_user,
    google_storage_bucket.appdata,
  ]
}

# Allow unauthenticated invocations (the app handles auth via bearer tokens).
resource "google_cloud_run_v2_service_iam_member" "public" {
  name     = google_cloud_run_v2_service.kodama.name
  location = var.region
  role     = "roles/run.invoker"
  member   = "allUsers"
}

# Custom domain mapping for the Cloud Run backend. GCP auto-provisions a
# managed TLS cert. After apply, add the CNAME to Route53 (done below).
resource "google_cloud_run_domain_mapping" "api" {
  location = var.region
  name     = local.backend_domain

  metadata {
    namespace = var.project_id
  }

  spec {
    route_name = google_cloud_run_v2_service.kodama.name
  }

  depends_on = [google_cloud_run_v2_service_iam_member.public]
}

# ---------------------------------------------------------------------------
# Route53 DNS records (AWS)
# ---------------------------------------------------------------------------

data "aws_route53_zone" "kodama_house" {
  name = "kodama.house."
}

# Backend: CNAME to the GCP Cloud Run domain mapping endpoint.
resource "aws_route53_record" "api" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = local.backend_domain
  type    = "CNAME"
  ttl     = 300
  records = ["ghs.googlehosted.com"]
}

# Google site-verification TXT records at the domain apex, plus SPF
# (mail.tf): Route53 holds one TXT record set per name.
# Verifying ownership of the apex (kodama.house) — rather than the api.*
# subdomain — is required because api.kodama.house already has a CNAME
# (DNS forbids TXT + CNAME coexisting at the same name), and apex
# verification automatically extends to all subdomains, including the
# Cloud Run domain mapping's ownership check for api.kodama.house.
resource "aws_route53_record" "site_verification" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = "kodama.house"
  type    = "TXT"
  ttl     = 300
  records = concat(var.site_verification_tokens, [local.kodama_spf])
}

# ---------------------------------------------------------------------------
# Outputs
# ---------------------------------------------------------------------------

output "cloud_run_url" {
  description = "Cloud Run service URL (*.run.app)"
  value       = google_cloud_run_v2_service.kodama.uri
}

output "backend_url" {
  description = "Custom backend URL served via Cloud Run domain mapping"
  value       = "https://${local.backend_domain}"
}

output "livekit_url" {
  description = "LiveKit Cloud WebSocket URL"
  value       = var.livekit_url
}

output "appdata_bucket" {
  description = "GCS bucket for SQLite Litestream replica + memorome FUSE volume"
  value       = google_storage_bucket.appdata.name
}

output "artifact_registry" {
  description = "Artifact Registry repository path"
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/kodama"
}

output "wif_provider" {
  description = "Workload Identity Federation provider (set as WIF_PROVIDER secret in GitHub)"
  value       = "projects/${data.google_project.current.number}/locations/global/workloadIdentityPools/${google_iam_workload_identity_pool.github.workload_identity_pool_id}/providers/${google_iam_workload_identity_pool_provider.github.workload_identity_pool_provider_id}"
}

output "wif_service_account" {
  description = "GitHub Actions service account email (set as WIF_SERVICE_ACCOUNT secret)"
  value       = google_service_account.github_actions.email
}

data "google_project" "current" {}
