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
  }

  # Remote state: GCS bucket created by the bootstrap script (infra/terraform/bootstrap.sh).
  backend "gcs" {
    bucket = "kodama-500509-tfstate"
    prefix = "kodama/dev"
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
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

variable "livekit_domain" {
  description = "Domain for the self-hosted LiveKit server (e.g. livekit.kodama.house)"
  default     = "livekit.kodama.house"
}

variable "livekit_api_key" {
  description = "LiveKit API key identifier written into the server config"
  default     = "kodama"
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
  ])
  service            = each.key
  disable_on_destroy = false
}

# ---------------------------------------------------------------------------
# VPC (retained for LiveKit VM; NAT removed since LiveKit has a public IP)
# ---------------------------------------------------------------------------

resource "google_compute_network" "vpc" {
  name                    = "kodama-${var.env}"
  auto_create_subnetworks = false
  depends_on              = [google_project_service.apis]
}

resource "google_compute_subnetwork" "subnet" {
  name          = "kodama-${var.env}"
  region        = var.region
  network       = google_compute_network.vpc.id
  ip_cidr_range = "10.10.0.0/24"

  private_ip_google_access = true
}

# ---------------------------------------------------------------------------
# Artifact Registry
# ---------------------------------------------------------------------------

resource "google_artifact_registry_repository" "kodama" {
  repository_id = "kodama"
  location      = var.region
  format        = "DOCKER"
  description   = "Kodama container images"
  depends_on    = [google_project_service.apis]
}

# ---------------------------------------------------------------------------
# GCS buckets
# ---------------------------------------------------------------------------

# App-data bucket: holds the Litestream SQLite replica (db/) and any
# overflow media that doesn't fit in the wiki FUSE volume.
resource "google_storage_bucket" "appdata" {
  name          = "${var.project_id}-appdata-${var.env}"
  location      = var.region
  force_destroy = false

  uniform_bucket_level_access = true

  lifecycle_rule {
    condition { age = 365 }
    action { type = "Delete" }
  }
}

# Legacy media bucket (kept for backward compatibility; new uploads go to /wikis).
resource "google_storage_bucket" "media" {
  name          = "${var.project_id}-media-${var.env}"
  location      = var.region
  force_destroy = false

  uniform_bucket_level_access = true

  lifecycle_rule {
    condition { age = 365 }
    action { type = "Delete" }
  }
}

# ---------------------------------------------------------------------------
# Secret Manager — secrets populated manually / via CI
# ---------------------------------------------------------------------------

locals {
  secrets = {
    "kodama-livekit-secret" = "placeholder-replaced-by-ci"
    "kodama-donor-token"    = "placeholder-replaced-by-ci"
    "kodama-listener-token" = "placeholder-replaced-by-ci"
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

# ---------------------------------------------------------------------------
# Service accounts
# ---------------------------------------------------------------------------

resource "google_service_account" "cloud_run" {
  account_id   = "kodama-run-${var.env}"
  display_name = "Kodama Cloud Run SA (${var.env})"
}

# Allow Cloud Run SA to read secrets.
resource "google_project_iam_member" "run_secret_accessor" {
  project = var.project_id
  role    = "roles/secretmanager.secretAccessor"
  member  = "serviceAccount:${google_service_account.cloud_run.email}"
}

# Allow Cloud Run SA to read+write to the app-data bucket (Litestream + wiki FUSE).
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
    "google.subject"       = "assertion.sub"
    "attribute.actor"      = "assertion.actor"
    "attribute.repository" = "assertion.repository"
  }

  attribute_condition = "assertion.repository == 'chernov-consulting/kodama'"
}

resource "google_service_account" "github_actions" {
  account_id   = "kodama-github-actions"
  display_name = "Kodama GitHub Actions deployer"
}

resource "google_service_account_iam_member" "wif_binding" {
  service_account_id = google_service_account.github_actions.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/attribute.repository/chernov-consulting/kodama"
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

# Grant GitHub Actions SA access to the Terraform remote state bucket.
# NOTE: this is a bootstrap dependency — if the state bucket doesn't exist
# yet, run 'uv run inv deploy.bootstrap' first which grants this via gcloud.
resource "google_storage_bucket_iam_member" "ga_tfstate_admin" {
  bucket = "kodama-500509-tfstate"
  role   = "roles/storage.admin"
  member = "serviceAccount:${google_service_account.github_actions.email}"
}

# ---------------------------------------------------------------------------
# LiveKit GCE VM
# ---------------------------------------------------------------------------

resource "google_compute_address" "livekit" {
  name         = "kodama-${var.env}-livekit"
  region       = var.region
  address_type = "EXTERNAL"
  depends_on   = [google_project_service.apis]
}

resource "google_service_account" "livekit" {
  account_id   = "kodama-livekit-${var.env}"
  display_name = "Kodama LiveKit VM SA (${var.env})"
}

# Grant the LiveKit VM SA access to the livekit API secret.
resource "google_secret_manager_secret_iam_member" "livekit_secret_access" {
  secret_id = google_secret_manager_secret.secrets["kodama-livekit-secret"].secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.livekit.email}"
}

# TCP 80 + 443 for WebSocket signalling and ACME HTTP-01 challenge.
resource "google_compute_firewall" "livekit_signaling" {
  name    = "kodama-${var.env}-livekit-signaling"
  network = google_compute_network.vpc.name

  allow {
    protocol = "tcp"
    ports    = ["80", "443"]
  }

  source_ranges = ["0.0.0.0/0"]
  target_tags   = ["kodama-livekit"]
}

# UDP 50000-50200 for WebRTC media — must go direct to the VM (no LB).
resource "google_compute_firewall" "livekit_media" {
  name    = "kodama-${var.env}-livekit-media"
  network = google_compute_network.vpc.name

  allow {
    protocol = "udp"
    ports    = ["50000-50200"]
  }

  source_ranges = ["0.0.0.0/0"]
  target_tags   = ["kodama-livekit"]
}

resource "google_compute_instance" "livekit" {
  name         = "kodama-${var.env}-livekit"
  machine_type = "e2-standard-2"
  zone         = "${var.region}-b"

  tags = ["kodama-livekit"]

  boot_disk {
    initialize_params {
      image = "cos-cloud/cos-stable"
      size  = 20
    }
  }

  network_interface {
    network    = google_compute_network.vpc.id
    subnetwork = google_compute_subnetwork.subnet.id
    access_config {
      nat_ip = google_compute_address.livekit.address
    }
  }

  # startup-script runs as root on COS. Uses curl + awk to fetch the LiveKit
  # API secret from Secret Manager at boot time, then launches the server.
  metadata = {
    startup-script = <<-STARTUP
      #!/bin/bash
      set -euo pipefail

      # Obtain service-account OAuth token from the GCE metadata server.
      TOKEN=$(curl -sf \
        -H "Metadata-Flavor: Google" \
        "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token" \
        | awk -F'"' '/"access_token"/{print $4}')

      # Fetch the LiveKit API secret from Secret Manager (base64-encoded payload).
      API_SECRET=$(curl -sf \
        -H "Authorization: Bearer $TOKEN" \
        "https://secretmanager.googleapis.com/v1/projects/${var.project_id}/secrets/kodama-livekit-secret/versions/latest:access" \
        | awk -F'"' '/"data"/{print $4}' \
        | base64 -d)

      mkdir -p /etc/livekit/certs

      # Write the LiveKit config. The heredoc delimiter is unquoted so bash
      # expands $API_SECRET; Terraform has already rendered the other values.
      cat > /etc/livekit/config.yaml << LKEOF
      port: 7880
      rtc:
        port_range_start: 50000
        port_range_end: 50200
        use_external_ip: true
      keys:
        ${var.livekit_api_key}: $API_SECRET
      domain: ${var.livekit_domain}
      cert_cache: /etc/livekit/certs
      room:
        empty_timeout: 300
        max_participants: 10
        enable_remote_unmute: true
      logging:
        level: info
      LKEOF

      docker run -d --name livekit --restart always --network host \
        -v /etc/livekit:/etc/livekit \
        livekit/livekit-server:latest \
        --config /etc/livekit/config.yaml
      STARTUP
  }

  service_account {
    email  = google_service_account.livekit.email
    scopes = ["cloud-platform"]
  }

  allow_stopping_for_update = true
  depends_on                = [google_project_service.apis, google_secret_manager_secret_version.initial]
}

# ---------------------------------------------------------------------------
# Cloud Run — kodama Go binary
# ---------------------------------------------------------------------------

resource "google_cloud_run_v2_service" "kodama" {
  name                = "${var.service_name_prefix}-${var.env}"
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
            secret  = google_secret_manager_secret.secrets["kodama-donor-token"].secret_id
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

      # Non-secret config via plain env vars.
      env {
        name  = "KODAMA_ENV"
        value = "gcp"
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
        value = "wss://${var.livekit_domain}"
      }
      env {
        name  = "KODAMA_LIVEKIT__PUBLIC_URL"
        value = "wss://${var.livekit_domain}"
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
        name  = "KODAMA_WIKI_ROOT"
        value = "/wikis"
      }

      # GCS FUSE volume mount for the wiki/media filesystem.
      volume_mounts {
        name       = "wikis"
        mount_path = "/wikis"
      }

      resources {
        limits = {
          cpu    = "2"
          memory = "2Gi"
        }
      }

      startup_probe {
        http_get {
          path = "/healthz"
        }
        initial_delay_seconds = 5
        failure_threshold     = 12
        period_seconds        = 5
      }

      liveness_probe {
        http_get {
          path = "/healthz"
        }
        period_seconds = 30
      }
    }

    # GCS FUSE volume — wiki markdown + media files.
    volumes {
      name = "wikis"
      gcs {
        bucket    = google_storage_bucket.appdata.name
        read_only = false
      }
    }

    # Single instance: SQLite is a single-writer database.
    scaling {
      min_instance_count = 1
      max_instance_count = 1
    }
  }

  # Terraform owns the service shell (scaling, env, volumes, SA).
  # CI owns the image via deploy-cloudrun; this prevents fights between the two.
  lifecycle {
    ignore_changes = [template[0].containers[0].image]
  }

  depends_on = [
    google_project_service.apis,
    google_secret_manager_secret_version.initial,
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
  name     = var.backend_domain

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

# LiveKit: A record pointing to the static GCE IP.
resource "aws_route53_record" "livekit" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = var.livekit_domain
  type    = "A"
  ttl     = 60
  records = [google_compute_address.livekit.address]
}

# Backend: CNAME to the GCP Cloud Run domain mapping endpoint.
resource "aws_route53_record" "api" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = var.backend_domain
  type    = "CNAME"
  ttl     = 300
  records = ["ghs.googlehosted.com"]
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
  value       = "https://${var.backend_domain}"
}

output "livekit_ip" {
  description = "Static external IP of the LiveKit GCE VM"
  value       = google_compute_address.livekit.address
}

output "livekit_url" {
  description = "Self-hosted LiveKit WebSocket URL"
  value       = "wss://${var.livekit_domain}"
}

output "appdata_bucket" {
  description = "GCS bucket for SQLite Litestream replica + wiki FUSE volume"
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
