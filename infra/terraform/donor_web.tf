# Donor Flutter web static hosting at donor.kodama.house (prod) /
# dev.donor.kodama.house (dev): GCS website bucket + global HTTPS LB.

locals {
  donor_web_domain = var.env == "prod" ? "donor.kodama.house" : "dev.donor.kodama.house"
}

resource "google_storage_bucket" "donor_web" {
  name          = "${var.project_id}-donor-web-${var.env}"
  location      = var.region
  force_destroy = true

  uniform_bucket_level_access = true

  website {
    main_page_suffix = "index.html"
    not_found_page   = "index.html"
  }
}

resource "google_storage_bucket_iam_member" "donor_web_public" {
  bucket = google_storage_bucket.donor_web.name
  role   = "roles/storage.objectViewer"
  member = "allUsers"
}

resource "google_storage_bucket_iam_member" "ga_donor_web_rw" {
  bucket = google_storage_bucket.donor_web.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.github_actions.email}"
}

# Creating a global HTTPS load balancer requires more than compute.viewer.
resource "google_project_iam_member" "ga_lb_admin" {
  project = var.project_id
  role    = "roles/compute.loadBalancerAdmin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_project_iam_member" "ga_public_ip" {
  project = var.project_id
  role    = "roles/compute.publicIpAdmin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_project_iam_member" "ga_compute_security" {
  project = var.project_id
  role    = "roles/compute.securityAdmin"
  member  = "serviceAccount:${google_service_account.github_actions.email}"
}

resource "google_compute_global_address" "donor_web" {
  name = "${var.service_name_prefix}-donor-web-ip-${var.env}"
}

resource "google_compute_backend_bucket" "donor_web" {
  name        = "${var.service_name_prefix}-donor-web-be-${var.env}"
  bucket_name = google_storage_bucket.donor_web.name
  enable_cdn  = true
}

resource "google_compute_url_map" "donor_web" {
  name            = "${var.service_name_prefix}-donor-web-map-${var.env}"
  default_service = google_compute_backend_bucket.donor_web.id

  # Backend buckets ignore the GCS website 404→index.html setting. Flutter
  # path routes (/login, /l/handoff/:code, /settings) must still serve the
  # SPA shell so go_router can take over.
  default_custom_error_response_policy {
    error_service = google_compute_backend_bucket.donor_web.id
    error_response_rule {
      match_response_codes   = ["404"]
      path                   = "/index.html"
      override_response_code = 200
    }
  }
}

resource "google_compute_managed_ssl_certificate" "donor_web" {
  name = "${var.service_name_prefix}-donor-web-cert-${var.env}"
  managed {
    domains = [local.donor_web_domain]
  }
}

resource "google_compute_target_https_proxy" "donor_web" {
  name             = "${var.service_name_prefix}-donor-web-https-${var.env}"
  url_map          = google_compute_url_map.donor_web.id
  ssl_certificates = [google_compute_managed_ssl_certificate.donor_web.id]
}

resource "google_compute_global_forwarding_rule" "donor_web" {
  name                  = "${var.service_name_prefix}-donor-web-https-fr-${var.env}"
  ip_address            = google_compute_global_address.donor_web.address
  ip_protocol           = "TCP"
  port_range            = "443"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  target                = google_compute_target_https_proxy.donor_web.id
}

resource "google_compute_url_map" "donor_web_http" {
  name = "${var.service_name_prefix}-donor-web-http-map-${var.env}"
  default_url_redirect {
    https_redirect         = true
    redirect_response_code = "MOVED_PERMANENTLY_DEFAULT"
    strip_query            = false
  }
}

resource "google_compute_target_http_proxy" "donor_web" {
  name    = "${var.service_name_prefix}-donor-web-http-${var.env}"
  url_map = google_compute_url_map.donor_web_http.id
}

resource "google_compute_global_forwarding_rule" "donor_web_http" {
  name                  = "${var.service_name_prefix}-donor-web-http-fr-${var.env}"
  ip_address            = google_compute_global_address.donor_web.address
  ip_protocol           = "TCP"
  port_range            = "80"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  target                = google_compute_target_http_proxy.donor_web.id
}

resource "aws_route53_record" "donor_web" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = local.donor_web_domain
  type    = "A"
  ttl     = 300
  records = [google_compute_global_address.donor_web.address]
}

output "donor_web_url" {
  description = "Hosted donor Flutter web origin"
  value       = "https://${local.donor_web_domain}"
}

output "donor_web_bucket" {
  description = "GCS bucket that holds flutter build web output"
  value       = google_storage_bucket.donor_web.name
}
