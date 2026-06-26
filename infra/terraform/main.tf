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

provider "aws" {
  region = var.aws_region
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

variable "db_tier" {
  description = "GCE machine type for the ParadeDB VM"
  default     = "e2-medium"
}

variable "db_disk_size_gb" {
  description = "Persistent disk size for the ParadeDB VM"
  default     = 20
}

variable "livekit_domain" {
  description = "Domain for the self-hosted LiveKit server (e.g. livekit.kodama.house)"
  default     = "livekit.kodama.house"
}

variable "livekit_api_key" {
  description = "LiveKit API key identifier written into the server config (must match the value in kodama-livekit-secret)"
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
    "vpcaccess.googleapis.com",
  ])
  service            = each.key
  disable_on_destroy = false
}

# ---------------------------------------------------------------------------
# VPC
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

# Cloud NAT for outbound internet access from VMs without public IPs.
resource "google_compute_router" "router" {
  name    = "kodama-${var.env}"
  region  = var.region
  network = google_compute_network.vpc.id
}

resource "google_compute_router_nat" "nat" {
  name                               = "kodama-${var.env}"
  router                             = google_compute_router.router.name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}

# Serverless VPC Access connector so Cloud Run can reach the DB VM on the VPC.
resource "google_vpc_access_connector" "connector" {
  name           = "kodama-${var.env}"
  region         = var.region
  network        = google_compute_network.vpc.id
  ip_cidr_range  = "10.10.1.0/28"
  min_throughput = 200
  max_throughput = 300
  depends_on     = [google_project_service.apis]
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
# GCS media bucket
# ---------------------------------------------------------------------------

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
# Secret Manager — placeholders for secrets populated manually / via CI
# ---------------------------------------------------------------------------

locals {
  secrets = {
    "kodama-db-url-${var.env}" = "placeholder-replaced-by-ci"
    "kodama-livekit-secret"    = "placeholder-replaced-by-ci"
    "kodama-donor-token"       = "placeholder-replaced-by-ci"
    "kodama-listener-token"    = "placeholder-replaced-by-ci"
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

# Allow Cloud Run SA to write to the media bucket.
resource "google_storage_bucket_iam_member" "run_media_rw" {
  bucket = google_storage_bucket.media.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.cloud_run.email}"
}

# ---------------------------------------------------------------------------
# Workload Identity Federation for GitHub Actions (keyless auth)
# Adapted from the goclaw.io reference.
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

# ---------------------------------------------------------------------------
# ParadeDB GCE VM
# ---------------------------------------------------------------------------

resource "google_compute_firewall" "allow_ssh_iap" {
  name    = "kodama-${var.env}-allow-iap-ssh"
  network = google_compute_network.vpc.name

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }

  # Allow SSH only from IAP tunnels (35.235.240.0/20).
  source_ranges = ["35.235.240.0/20"]
  target_tags   = ["kodama-db"]
}

resource "google_compute_firewall" "allow_db_from_vpc" {
  name    = "kodama-${var.env}-allow-db-vpc"
  network = google_compute_network.vpc.name

  allow {
    protocol = "tcp"
    ports    = ["5432"]
  }

  # Only allow Postgres connections from within the VPC (Cloud Run + VPC connector).
  source_ranges = ["10.10.0.0/24", "10.10.1.0/28"]
  target_tags   = ["kodama-db"]
}

resource "google_compute_disk" "db_data" {
  name = "kodama-${var.env}-db-data"
  type = "pd-balanced"
  zone = "${var.region}-b"
  size = var.db_disk_size_gb
}

# Daily snapshot schedule for the data disk.
resource "google_compute_resource_policy" "db_snapshot" {
  name   = "kodama-${var.env}-db-snapshots"
  region = var.region

  snapshot_schedule_policy {
    schedule {
      daily_schedule {
        days_in_cycle = 1
        start_time    = "03:00"
      }
    }
    retention_policy {
      max_retention_days    = 14
      on_source_disk_delete = "KEEP_AUTO_SNAPSHOTS"
    }
  }
}

resource "google_compute_disk_resource_policy_attachment" "db_snapshot_attach" {
  name = google_compute_resource_policy.db_snapshot.name
  disk = google_compute_disk.db_data.name
  zone = "${var.region}-b"
}

resource "google_compute_instance" "db" {
  name         = "kodama-${var.env}-db"
  machine_type = var.db_tier
  zone         = "${var.region}-b"

  tags = ["kodama-db"]

  boot_disk {
    initialize_params {
      image = "cos-cloud/cos-stable"
      size  = 20
    }
  }

  # Persistent data disk (Postgres data directory).
  attached_disk {
    source      = google_compute_disk.db_data.id
    device_name = "db-data"
  }

  network_interface {
    network    = google_compute_network.vpc.id
    subnetwork = google_compute_subnetwork.subnet.id
    # No access_config block = no public IP (only reachable via IAP or VPC).
  }

  # Container-Optimized OS runs the ParadeDB container via cloud-init.
  metadata = {
    user-data = <<-EOF
      #cloud-config
      write_files:
        - path: /etc/systemd/system/paradedb.service
          content: |
            [Unit]
            Description=ParadeDB container
            After=docker.service
            Requires=docker.service
            [Service]
            TimeoutStartSec=300
            ExecStartPre=-/usr/bin/docker rm -f paradedb
            ExecStartPre=/usr/bin/docker pull paradedb/paradedb:latest
            ExecStart=/usr/bin/docker run --name paradedb \
              -e POSTGRES_USER=kodama \
              -e POSTGRES_PASSWORD_FILE=/run/secrets/db_password \
              -e POSTGRES_DB=kodama \
              -v /mnt/db-data:/var/lib/postgresql/data \
              -p 5432:5432 \
              paradedb/paradedb:latest
            Restart=always
            RestartSec=10
            [Install]
            WantedBy=multi-user.target
      runcmd:
        - mkfs.ext4 -F /dev/disk/by-id/google-db-data || true
        - mkdir -p /mnt/db-data
        - mount /dev/disk/by-id/google-db-data /mnt/db-data
        - echo "/dev/disk/by-id/google-db-data /mnt/db-data ext4 defaults 0 2" >> /etc/fstab
        - systemctl daemon-reload
        - systemctl enable paradedb
        - systemctl start paradedb
    EOF
  }

  service_account {
    email  = google_service_account.cloud_run.email
    scopes = ["cloud-platform"]
  }

  allow_stopping_for_update = true
  depends_on                = [google_project_service.apis]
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

    vpc_access {
      connector = google_vpc_access_connector.connector.id
      egress    = "PRIVATE_RANGES_ONLY"
    }

    containers {
      image = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/backend:latest"

      ports {
        container_port = 8080
      }

      # All secrets injected as env vars from Secret Manager.
      env {
        name = "KODAMA_DATABASE__URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.secrets["kodama-db-url-${var.env}"].secret_id
            version = "latest"
          }
        }
      }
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
        value = var.env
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
        value = "${var.project_id}-media-${var.env}"
      }
      env {
        name  = "KODAMA_NATS__EMBED"
        value = "true"
      }
      env {
        name  = "KODAMA_WIKI_ROOT"
        value = "/wikis"
      }

      resources {
        limits = {
          cpu    = "2"
          memory = "1Gi"
        }
      }

      startup_probe {
        http_get { path = "/healthz" }
        initial_delay_seconds = 5
        failure_threshold     = 5
        period_seconds        = 10
      }

      liveness_probe {
        http_get { path = "/healthz" }
        period_seconds = 30
      }
    }

    scaling {
      min_instance_count = 0
      max_instance_count = 3
    }
  }

  depends_on = [
    google_vpc_access_connector.connector,
    google_project_service.apis,
    google_secret_manager_secret_version.initial,
  ]
}

variable "service_name_prefix" {
  description = "Cloud Run service name prefix"
  default     = "kodama"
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

output "artifact_registry" {
  description = "Artifact Registry repository path"
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/kodama"
}

output "db_internal_ip" {
  description = "Internal IP of the ParadeDB VM"
  value       = google_compute_instance.db.network_interface[0].network_ip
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
