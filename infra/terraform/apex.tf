# kodama.house itself: the passkey relying party. Native apps may use a
# kodama.house passkey only when https://kodama.house/.well-known/
# apple-app-site-association lists them under webcredentials, so the apex
# serves that file (and a placeholder page) from its own small site.
#
# The apex is one name for every environment. One environment owns it:
# dev until prod exists, then set apex_env = "prod".

variable "apex_env" {
  description = "Environment whose Terraform serves https://kodama.house."
  type        = string
  default     = "dev"
}

locals {
  apple_team_id = "H5GUXF2ES5"
  apex_apps     = ["${local.apple_team_id}.app.kodama.listener", "${local.apple_team_id}.app.kodama.donor"]
}

module "apex_web" {
  count  = var.env == var.apex_env ? 1 : 0
  source = "./modules/flutter_web"

  app                  = "apex"
  domain               = "kodama.house"
  project_id           = var.project_id
  region               = var.region
  env                  = var.env
  service_name_prefix  = var.service_name_prefix
  github_actions_email = google_service_account.github_actions.email
  zone_id              = data.aws_route53_zone.kodama_house.zone_id
}

resource "google_storage_bucket_object" "apex_site_association" {
  count         = var.env == var.apex_env ? 1 : 0
  bucket        = module.apex_web[0].bucket
  name          = ".well-known/apple-app-site-association"
  content_type  = "application/json"
  cache_control = "public, max-age=300"
  content = jsonencode({
    webcredentials = { apps = local.apex_apps }
  })
}

resource "google_storage_bucket_object" "apex_index" {
  count         = var.env == var.apex_env ? 1 : 0
  bucket        = module.apex_web[0].bucket
  name          = "index.html"
  content_type  = "text/html; charset=utf-8"
  cache_control = "public, max-age=300"
  content       = <<-HTML
    <!doctype html>
    <html lang="en">
    <head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Kodama</title></head>
    <body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#f4efe6;color:#2f3a2f;font-family:Georgia,serif">
    <p>Kodama, by Aenima Labs.</p>
    </body>
    </html>
  HTML
}
