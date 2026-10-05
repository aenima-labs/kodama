# Donor and listener Flutter web sites. The load-balancer IAM below is
# shared; each site is one module. `moved` blocks keep the donor resources
# that used to live in this directory, so applying does not recreate them.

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

module "donor_web" {
  source = "./modules/flutter_web"

  app                  = "donor"
  domain               = var.env == "prod" ? "donor.kodama.house" : "dev.donor.kodama.house"
  project_id           = var.project_id
  region               = var.region
  env                  = var.env
  service_name_prefix  = var.service_name_prefix
  github_actions_email = google_service_account.github_actions.email
  zone_id              = data.aws_route53_zone.kodama_house.zone_id
}

module "listener_web" {
  source = "./modules/flutter_web"

  app                  = "listener"
  domain               = var.env == "prod" ? "listener.kodama.house" : "dev.listener.kodama.house"
  project_id           = var.project_id
  region               = var.region
  env                  = var.env
  service_name_prefix  = var.service_name_prefix
  github_actions_email = google_service_account.github_actions.email
  zone_id              = data.aws_route53_zone.kodama_house.zone_id
}

moved {
  from = google_storage_bucket.donor_web
  to   = module.donor_web.google_storage_bucket.web
}

moved {
  from = google_storage_bucket_iam_member.donor_web_public
  to   = module.donor_web.google_storage_bucket_iam_member.public
}

moved {
  from = google_storage_bucket_iam_member.ga_donor_web_rw
  to   = module.donor_web.google_storage_bucket_iam_member.writer
}

moved {
  from = google_compute_global_address.donor_web
  to   = module.donor_web.google_compute_global_address.web
}

moved {
  from = google_compute_backend_bucket.donor_web
  to   = module.donor_web.google_compute_backend_bucket.web
}

moved {
  from = google_compute_url_map.donor_web
  to   = module.donor_web.google_compute_url_map.https
}

moved {
  from = google_compute_managed_ssl_certificate.donor_web
  to   = module.donor_web.google_compute_managed_ssl_certificate.web
}

moved {
  from = google_compute_target_https_proxy.donor_web
  to   = module.donor_web.google_compute_target_https_proxy.web
}

moved {
  from = google_compute_global_forwarding_rule.donor_web
  to   = module.donor_web.google_compute_global_forwarding_rule.https
}

moved {
  from = google_compute_url_map.donor_web_http
  to   = module.donor_web.google_compute_url_map.http
}

moved {
  from = google_compute_target_http_proxy.donor_web
  to   = module.donor_web.google_compute_target_http_proxy.web
}

moved {
  from = google_compute_global_forwarding_rule.donor_web_http
  to   = module.donor_web.google_compute_global_forwarding_rule.http
}

moved {
  from = aws_route53_record.donor_web
  to   = module.donor_web.aws_route53_record.web
}

output "donor_web_url" {
  description = "Hosted donor Flutter web origin"
  value       = module.donor_web.url
}

output "donor_web_bucket" {
  description = "GCS bucket that holds the donor flutter build web output"
  value       = module.donor_web.bucket
}

output "listener_web_url" {
  description = "Hosted listener Flutter web origin"
  value       = module.listener_web.url
}

output "listener_web_bucket" {
  description = "GCS bucket that holds the listener flutter build web output"
  value       = module.listener_web.bucket
}
