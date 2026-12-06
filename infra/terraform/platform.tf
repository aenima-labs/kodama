# kodama-platform: Postgres catalog (Cloud SQL), the one operator Cloud Run
# service, and the private Circumstances provider Cloud Run Job. The service runs one image with
# two processes: Next (the platform) on the public port 3000, and the Go catalog
# API (cmd/platform) on :8090 inside the container. Next proxies /v1 /auth
# /health /ready to Go, so the public origin (platform.kodama.house) maps
# straight to this service. kodama-api is a separate service (main.tf).

locals {
  platform_domain  = var.env == "prod" ? "platform.kodama.house" : "dev.platform.kodama.house"
  listener_web_url = var.env == "prod" ? "https://listener.kodama.house" : "https://dev.listener.kodama.house"
  donor_web_url    = var.env == "prod" ? "https://donor.kodama.house" : "https://dev.donor.kodama.house"
  catalog_instance = "kodama-catalog-${var.env}"
}

resource "google_project_service" "platform_apis" {
  for_each = toset([
    "sqladmin.googleapis.com",
    "sql-component.googleapis.com",
  ])
  service            = each.key
  disable_on_destroy = false
}

# ---------------------------------------------------------------------------
# Cloud SQL Postgres — the platform catalog
# ---------------------------------------------------------------------------
# Catalog-sized: presences, operators, invites, NFC keys, eval runs. Sessions
# and the memorome index stay in kodama-api's SQLite. Public IP with no
# authorized networks: Cloud Run connects through the built-in Cloud SQL
# proxy (Unix socket under /cloudsql), authorised by IAM, so nothing else
# can reach it.

resource "google_sql_database_instance" "catalog" {
  name             = local.catalog_instance
  database_version = "POSTGRES_16"
  region           = var.region

  settings {
    # Shared-core tiers only exist in the Enterprise edition; the default
    # (Enterprise Plus) rejects db-f1-micro.
    edition           = "ENTERPRISE"
    tier              = "db-f1-micro"
    availability_type = "ZONAL"
    disk_size         = 10
    disk_autoresize   = true

    ip_configuration {
      ipv4_enabled = true
    }

    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
      start_time                     = "03:00"
    }

    insights_config {
      query_insights_enabled = false
    }
  }

  deletion_protection = var.env == "prod"

  depends_on = [google_project_service.platform_apis]
}

resource "google_sql_database" "catalog" {
  name     = "kodama"
  instance = google_sql_database_instance.catalog.name
}

resource "random_password" "catalog_db" {
  length  = 32
  special = false
}

resource "google_sql_user" "catalog" {
  name     = "kodama"
  instance = google_sql_database_instance.catalog.name
  password = random_password.catalog_db.result
}

# DSN both services read as KODAMA_DATABASE__URL. pgx understands the
# `host=/cloudsql/<connection>` Unix-socket form.
locals {
  catalog_url = "postgres://${google_sql_user.catalog.name}:${random_password.catalog_db.result}@/${google_sql_database.catalog.name}?host=/cloudsql/${google_sql_database_instance.catalog.connection_name}&sslmode=disable"
}

resource "google_secret_manager_secret" "catalog_url" {
  secret_id = "kodama-catalog-url-${var.env}"
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "catalog_url" {
  secret      = google_secret_manager_secret.catalog_url.id
  secret_data = local.catalog_url
}

# ---------------------------------------------------------------------------
# Platform secrets
# ---------------------------------------------------------------------------
# OAuth client id/secret are pasted once per project with
#   uv run inv deploy.set-secret --name=kodama-platform-oauth-client-id --value=...
#   uv run inv deploy.set-secret --name=kodama-platform-oauth-client-secret --value=...
#   uv run inv deploy.set-secret --name=kodama-platform-smtp-password
# Session secret, job token, and eval token are generated here.

locals {
  platform_pasted_secrets = {
    "kodama-platform-oauth-client-id"     = "placeholder-set-via-deploy.set-secret"
    "kodama-platform-oauth-client-secret" = "placeholder-set-via-deploy.set-secret"
    # App password for the Workspace SMTP relay (mail.tf).
    "kodama-platform-smtp-password" = "placeholder-set-via-deploy.set-secret"
  }
}

resource "google_secret_manager_secret" "platform_pasted" {
  for_each  = local.platform_pasted_secrets
  secret_id = each.key
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "platform_pasted" {
  for_each    = local.platform_pasted_secrets
  secret      = google_secret_manager_secret.platform_pasted[each.key].id
  secret_data = each.value
  lifecycle {
    ignore_changes = [secret_data]
  }
}

resource "random_password" "platform_session" {
  length  = 48
  special = false
}

resource "random_password" "platform_job_token" {
  length  = 48
  special = false
}

# Eval token shared by kodama-api (accepts it) and the Circumstances job (presents it).
# Previously kodama-api on GCP fell back to base.yaml's dev-eval-token.
resource "random_password" "eval_token" {
  length  = 48
  special = false
}

# Service token the platform presents to kodama-api (settings deploy, trace
# and eval proxies). kodama-api takes it as its admin bearer; the platform
# never accepts it for platform sign-in, which stays Google only.
resource "random_password" "platform_api_token" {
  length  = 48
  special = false
}

locals {
  platform_generated_secrets = {
    "kodama-platform-session-secret-${var.env}" = random_password.platform_session.result
    "kodama-platform-job-token-${var.env}"      = random_password.platform_job_token.result
    "kodama-eval-token-${var.env}"              = random_password.eval_token.result
    "kodama-platform-api-token-${var.env}"      = random_password.platform_api_token.result
  }
}

resource "google_secret_manager_secret" "platform_generated" {
  for_each  = local.platform_generated_secrets
  secret_id = each.key
  replication {
    auto {}
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "platform_generated" {
  for_each    = local.platform_generated_secrets
  secret      = google_secret_manager_secret.platform_generated[each.key].id
  secret_data = each.value
}

# ---------------------------------------------------------------------------
# Service account
# ---------------------------------------------------------------------------

resource "google_service_account" "platform" {
  account_id   = "kodama-platform-${var.env}"
  display_name = "Kodama platform Cloud Run SA (${var.env})"
}

resource "google_project_iam_member" "platform_secret_accessor" {
  project = var.project_id
  role    = "roles/secretmanager.secretAccessor"
  member  = "serviceAccount:${google_service_account.platform.email}"
}

resource "google_project_iam_member" "platform_cloudsql_client" {
  project = var.project_id
  role    = "roles/cloudsql.client"
  member  = "serviceAccount:${google_service_account.platform.email}"
}

# kodama-api's SA also needs the socket to read the catalog.
resource "google_project_iam_member" "run_cloudsql_client" {
  project = var.project_id
  role    = "roles/cloudsql.client"
  member  = "serviceAccount:${google_service_account.cloud_run.email}"
}

# The GMP sidecar on kodama-api writes metrics; the platform queries them.
resource "google_project_iam_member" "run_metric_writer" {
  project = var.project_id
  role    = "roles/monitoring.metricWriter"
  member  = "serviceAccount:${google_service_account.cloud_run.email}"
}

resource "google_project_iam_member" "platform_metric_reader" {
  project = var.project_id
  role    = "roles/monitoring.viewer"
  member  = "serviceAccount:${google_service_account.platform.email}"
}

# Scaffolding a memorome writes to the shared appdata bucket (GCS FUSE).
resource "google_storage_bucket_iam_member" "platform_appdata_rw" {
  bucket = google_storage_bucket.appdata.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.platform.email}"
}

# Starting the Circumstances provider job (jobs.run).
resource "google_project_iam_member" "platform_run_developer" {
  project = var.project_id
  role    = "roles/run.developer"
  member  = "serviceAccount:${google_service_account.platform.email}"
}

resource "google_service_account_iam_member" "platform_acts_as_eval_runner" {
  service_account_id = google_service_account.circumstances_runner.name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.platform.email}"
}

# GitHub Actions applies this file, so it needs Cloud SQL admin.
resource "google_project_iam_member" "ga_cloudsql_admin" {
  project = var.project_id
  role    = "roles/cloudsql.admin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

# ---------------------------------------------------------------------------
# Cloud Run — kodama-platform
# ---------------------------------------------------------------------------

resource "google_cloud_run_v2_service" "platform" {
  name                = "${var.service_name_prefix}-platform-${var.env}"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    service_account = google_service_account.platform.email

    containers {
      image = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/platform:latest"

      # Next. The Go process listens on :8090 inside the container and is not
      # exposed; /health here goes Next -> Go, so it passes only when both run.
      ports {
        container_port = 3000
      }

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
        name = "KODAMA_PLATFORM__OAUTH_CLIENT_ID"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_pasted["kodama-platform-oauth-client-id"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_PLATFORM__OAUTH_CLIENT_SECRET"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_pasted["kodama-platform-oauth-client-secret"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_PLATFORM__SESSION_SECRET"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_generated["kodama-platform-session-secret-${var.env}"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "KODAMA_PLATFORM__JOB_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_generated["kodama-platform-job-token-${var.env}"].secret_id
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
      env {
        name = "KODAMA_PLATFORM__API_TOKEN"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_generated["kodama-platform-api-token-${var.env}"].secret_id
            version = "latest"
          }
        }
      }
      # The platform builds /v1/admin/model-options from this process's config.
      # The same Secret Manager keys kodama-api uses, or every cloud provider
      # except Vertex Gemini shows as unavailable.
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

      env {
        name  = "KODAMA_ENV"
        value = "gcp"
      }
      env {
        name  = "KODAMA_SENTRY__DSN"
        value = local.sentry_dsn_platform
      }
      env {
        name  = "KODAMA_SENTRY__ENVIRONMENT"
        value = var.env
      }
      env {
        name  = "KODAMA_PLATFORM__PUBLIC_URL"
        value = "https://${local.platform_domain}"
      }
      env {
        name  = "KODAMA_PLATFORM__API_BASE_URL"
        value = "https://${local.backend_domain}"
      }
      env {
        name  = "KODAMA_PLATFORM__LISTENER_APP_URL"
        value = local.listener_web_url
      }
      env {
        name  = "KODAMA_PLATFORM__DONOR_APP_URL"
        value = local.donor_web_url
      }
      # Invite email through the Workspace SMTP relay (mail.tf). An empty
      # host keeps it off.
      env {
        name  = "KODAMA_PLATFORM__SMTP_HOST"
        value = var.invite_smtp_username == "" ? "" : "smtp-relay.gmail.com"
      }
      env {
        name  = "KODAMA_PLATFORM__SMTP_PORT"
        value = "587"
      }
      env {
        name  = "KODAMA_PLATFORM__SMTP_USERNAME"
        value = var.invite_smtp_username
      }
      env {
        name = "KODAMA_PLATFORM__SMTP_PASSWORD"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.platform_pasted["kodama-platform-smtp-password"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name  = "KODAMA_PLATFORM__MAIL_FROM"
        value = "Kodama <invites@kodama.house>"
      }
      env {
        name  = "KODAMA_PLATFORM__PROMETHEUS_URL"
        value = "https://monitoring.googleapis.com/v1/projects/${var.project_id}/location/global/prometheus"
      }
      env {
        name  = "KODAMA_PLATFORM__EVAL_JOB_NAME"
        value = google_cloud_run_v2_job.circumstances_run.name
      }
      # Pack index and case definitions from the same private release as the runner.
      env {
        name  = "KODAMA_PLATFORM__EVAL_JOB_URL"
        value = google_cloud_run_v2_service.circumstances_catalog.uri
      }
      env {
        name  = "KODAMA_MEMOROME_ROOT"
        value = "/memoromes"
      }

      volume_mounts {
        name       = "cloudsql"
        mount_path = "/cloudsql"
      }
      volume_mounts {
        name       = "memoromes"
        mount_path = "/memoromes"
      }

      # Next and Go share the instance. CPU only while a request runs
      # (request-based billing): nothing here works between requests.
      resources {
        limits = {
          cpu    = "1"
          memory = "1Gi"
        }
        cpu_idle = true
      }

      startup_probe {
        http_get {
          path = "/health"
        }
        initial_delay_seconds = 3
        failure_threshold     = 12
        period_seconds        = 5
      }
      liveness_probe {
        http_get {
          path = "/health"
        }
        period_seconds = 30
      }
    }

    volumes {
      name = "cloudsql"
      cloud_sql_instance {
        instances = [google_sql_database_instance.catalog.connection_name]
      }
    }
    volumes {
      name = "memoromes"
      gcs {
        bucket    = google_storage_bucket.appdata.name
        read_only = false
      }
    }

    scaling {
      min_instance_count = 0
      max_instance_count = 2
    }
  }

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
    google_secret_manager_secret_version.catalog_url,
    google_secret_manager_secret_version.platform_pasted,
    google_secret_manager_secret_version.platform_generated,
    google_secret_manager_secret_version.initial,
  ]
}

resource "google_cloud_run_v2_service_iam_member" "platform_public" {
  name     = google_cloud_run_v2_service.platform.name
  location = var.region
  role     = "roles/run.invoker"
  member   = "allUsers"
}

resource "google_cloud_run_domain_mapping" "platform" {
  location = var.region
  name     = local.platform_domain

  metadata {
    namespace = var.project_id
  }
  spec {
    route_name = google_cloud_run_v2_service.platform.name
  }

  depends_on = [google_cloud_run_v2_service_iam_member.platform_public]
}

resource "aws_route53_record" "platform" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = local.platform_domain
  type    = "CNAME"
  ttl     = 300
  records = ["ghs.googlehosted.com"]
}

# ---------------------------------------------------------------------------
# Cloud Run Job — private Circumstances provider
# ---------------------------------------------------------------------------
# One execution per eval run. A single versioned provider request carries
# short-lived target and callback capabilities; the worker has no platform,
# database, bucket, Cloud Run administration, or broad Secret Manager role.

resource "google_service_account" "circumstances_runner" {
  account_id   = "circumstances-${var.env}"
  display_name = "Kodama Circumstances runner (${var.env})"
}

resource "google_secret_manager_secret_iam_member" "circumstances_openai" {
  secret_id = google_secret_manager_secret.secrets["kodama-openai-api-key"].secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.circumstances_runner.email}"
}

resource "google_cloud_run_v2_job" "circumstances_run" {
  name                = "circumstances-run-${var.env}"
  location            = var.region
  deletion_protection = false

  template {
    task_count = 1
    template {
      service_account = google_service_account.circumstances_runner.email
      max_retries     = 0
      timeout         = "3600s"

      containers {
        image = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/circumstances-kodama:latest"

        # The private packs' calibrated judge and simulated users.
        env {
          name = "OPENAI_API_KEY"
          value_source {
            secret_key_ref {
              secret  = google_secret_manager_secret.secrets["kodama-openai-api-key"].secret_id
              version = "latest"
            }
          }
        }
        env {
          name  = "CIRCUMSTANCES_JUDGE_MODEL"
          value = "gpt-4.1-mini"
        }
        env {
          name  = "CIRCUMSTANCES_SIMULATOR_MODEL"
          value = "gpt-4.1-mini"
        }
        # Overridden per execution by the platform.
        env {
          name  = "CIRCUMSTANCES_PROVIDER_REQUEST"
          value = ""
        }

        resources {
          limits = {
            cpu    = "1"
            memory = "1Gi"
          }
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [
      client,
      client_version,
      labels,
      template[0].template[0].containers[0].image,
      template[0].labels,
    ]
  }

  depends_on = [google_secret_manager_secret_iam_member.circumstances_openai]
}

# ---------------------------------------------------------------------------
# Cloud Run — private Circumstances catalogue
# ---------------------------------------------------------------------------
# The platform reads immutable private pack indexes and case definitions over
# an IAM-authenticated internal service. The executor uses the same image and
# exact pack release.

resource "google_service_account" "circumstances_catalog" {
  account_id   = "circumstances-cat-${var.env}"
  display_name = "Circumstances private pack catalogue (${var.env})"
}

resource "google_cloud_run_v2_service" "circumstances_catalog" {
  name     = "circumstances-catalog-${var.env}"
  location = var.region
  # The platform has no VPC egress, so internal-only ingress rejects its calls.
  # Access stays restricted by IAM: only the platform SA holds run.invoker.
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    service_account = google_service_account.circumstances_catalog.email

    containers {
      image   = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/circumstances-kodama:latest"
      command = ["kodama-circumstances-catalog"]

      ports {
        container_port = 8091
      }

      # CPU only while a request runs (request-based billing).
      resources {
        limits = {
          cpu    = "1"
          memory = "1Gi"
        }
        cpu_idle = true
      }

      startup_probe {
        http_get {
          path = "/health"
        }
        initial_delay_seconds = 2
        failure_threshold     = 24
        period_seconds        = 5
      }
      liveness_probe {
        http_get {
          path = "/health"
        }
        period_seconds = 30
      }
    }

    scaling {
      min_instance_count = 0
      max_instance_count = 2
    }
  }

  lifecycle {
    ignore_changes = [
      client,
      client_version,
      labels,
      template[0].containers[0].image,
      template[0].labels,
    ]
  }

  depends_on = [
    google_project_service.apis,
  ]
}

resource "google_cloud_run_v2_service_iam_member" "circumstances_catalog_platform" {
  name     = google_cloud_run_v2_service.circumstances_catalog.name
  location = var.region
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.platform.email}"
}

output "platform_url" {
  description = "Kodama platform"
  value       = "https://${local.platform_domain}"
}

output "platform_service_url" {
  description = "kodama-platform Cloud Run URL (frontend + catalog API)"
  value       = google_cloud_run_v2_service.platform.uri
}

output "catalog_connection_name" {
  description = "Cloud SQL connection name for the platform catalog"
  value       = google_sql_database_instance.catalog.connection_name
}
