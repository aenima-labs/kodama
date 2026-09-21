# kodama-admin: Next operator desk. Public origin (platform.kodama.house)
# maps here; this service proxies /v1 /auth /health /ready to kodama-platform.

resource "google_cloud_run_v2_service" "admin" {
  name                = "${var.service_name_prefix}-admin-${var.env}"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    containers {
      image = "${var.region}-docker.pkg.dev/${var.project_id}/kodama/admin:latest"

      ports {
        container_port = 3000
      }

      env {
        name  = "BACKEND_URL"
        value = google_cloud_run_v2_service.platform.uri
      }
      env {
        name  = "NODE_ENV"
        value = "production"
      }

      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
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

  depends_on = [google_cloud_run_v2_service.platform]
}

resource "google_cloud_run_v2_service_iam_member" "admin_public" {
  name     = google_cloud_run_v2_service.admin.name
  location = var.region
  role     = "roles/run.invoker"
  member   = "allUsers"
}

output "admin_service_url" {
  description = "kodama-admin Cloud Run URL (rewrites to kodama-platform)"
  value       = google_cloud_run_v2_service.admin.uri
}
