# Static Flutter web site: GCS bucket behind a global HTTPS load balancer.
# A 404 is rewritten to index.html so go_router path routes (/login,
# /l/handoff/:code) reach the app.

resource "google_storage_bucket" "web" {
  name          = "${var.project_id}-${var.app}-web-${var.env}"
  location      = var.region
  force_destroy = true

  uniform_bucket_level_access = true

  website {
    main_page_suffix = "index.html"
    not_found_page   = "index.html"
  }
}

resource "google_storage_bucket_iam_member" "public" {
  bucket = google_storage_bucket.web.name
  role   = "roles/storage.objectViewer"
  member = "allUsers"
}

resource "google_storage_bucket_iam_member" "writer" {
  bucket = google_storage_bucket.web.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${var.github_actions_email}"
}

resource "google_compute_global_address" "web" {
  name = "${var.service_name_prefix}-${var.app}-web-ip-${var.env}"
}

resource "google_compute_backend_bucket" "web" {
  name        = "${var.service_name_prefix}-${var.app}-web-be-${var.env}"
  bucket_name = google_storage_bucket.web.name
  enable_cdn  = true
}

resource "google_compute_url_map" "https" {
  name            = "${var.service_name_prefix}-${var.app}-web-map-${var.env}"
  default_service = google_compute_backend_bucket.web.id

  default_custom_error_response_policy {
    error_service = google_compute_backend_bucket.web.id
    error_response_rule {
      match_response_codes   = ["404"]
      path                   = "/index.html"
      override_response_code = 200
    }
  }
}

resource "google_compute_managed_ssl_certificate" "web" {
  name = "${var.service_name_prefix}-${var.app}-web-cert-${var.env}"
  managed {
    domains = [var.domain]
  }
}

resource "google_compute_target_https_proxy" "web" {
  name             = "${var.service_name_prefix}-${var.app}-web-https-${var.env}"
  url_map          = google_compute_url_map.https.id
  ssl_certificates = [google_compute_managed_ssl_certificate.web.id]
}

resource "google_compute_global_forwarding_rule" "https" {
  name                  = "${var.service_name_prefix}-${var.app}-web-https-fr-${var.env}"
  ip_address            = google_compute_global_address.web.address
  ip_protocol           = "TCP"
  port_range            = "443"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  target                = google_compute_target_https_proxy.web.id
}

resource "google_compute_url_map" "http" {
  name = "${var.service_name_prefix}-${var.app}-web-http-map-${var.env}"
  default_url_redirect {
    https_redirect         = true
    redirect_response_code = "MOVED_PERMANENTLY_DEFAULT"
    strip_query            = false
  }
}

resource "google_compute_target_http_proxy" "web" {
  name    = "${var.service_name_prefix}-${var.app}-web-http-${var.env}"
  url_map = google_compute_url_map.http.id
}

resource "google_compute_global_forwarding_rule" "http" {
  name                  = "${var.service_name_prefix}-${var.app}-web-http-fr-${var.env}"
  ip_address            = google_compute_global_address.web.address
  ip_protocol           = "TCP"
  port_range            = "80"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  target                = google_compute_target_http_proxy.web.id
}

resource "aws_route53_record" "web" {
  zone_id = var.zone_id
  name    = var.domain
  type    = "A"
  ttl     = 300
  records = [google_compute_global_address.web.address]
}
