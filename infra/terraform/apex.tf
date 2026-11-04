# kodama.house itself: the website and the passkey relying party. Native
# apps may use a kodama.house passkey only when https://kodama.house/
# .well-known/apple-app-site-association lists them under webcredentials.
#
# Both the site and that file are served by GitHub Pages from
# chernov-consulting/kodama-website; keep its app IDs in step with the
# apps' entitlements there. Terraform owns only the DNS: the apex points at
# GitHub Pages, and www is a CNAME that GitHub redirects to the apex.
#
# The apex is one name for every environment. One environment owns it:
# dev until prod exists, then set apex_env = "prod".

variable "apex_env" {
  description = "Environment whose Terraform owns the kodama.house DNS records."
  type        = string
  default     = "dev"
}

locals {
  owns_apex = var.env == var.apex_env

  # https://docs.github.com/en/pages/configuring-a-custom-domain-for-your-github-pages-site/managing-a-custom-domain-for-your-github-pages-site#configuring-an-apex-domain
  github_pages_ipv4 = ["185.199.108.153", "185.199.109.153", "185.199.110.153", "185.199.111.153"]
  github_pages_ipv6 = ["2606:50c0:8000::153", "2606:50c0:8001::153", "2606:50c0:8002::153", "2606:50c0:8003::153"]
}

resource "aws_route53_record" "apex_a" {
  count   = local.owns_apex ? 1 : 0
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = "kodama.house"
  type    = "A"
  ttl     = 300
  records = local.github_pages_ipv4
}

# AAAA and www were first created by hand during the move; overwrite adopts them.
resource "aws_route53_record" "apex_aaaa" {
  count           = local.owns_apex ? 1 : 0
  zone_id         = data.aws_route53_zone.kodama_house.zone_id
  name            = "kodama.house"
  type            = "AAAA"
  ttl             = 300
  records         = local.github_pages_ipv6
  allow_overwrite = true
}

resource "aws_route53_record" "apex_www" {
  count           = local.owns_apex ? 1 : 0
  zone_id         = data.aws_route53_zone.kodama_house.zone_id
  name            = "www.kodama.house"
  type            = "CNAME"
  ttl             = 300
  records         = ["chernov-consulting.github.io"]
  allow_overwrite = true
}

# The apex used to be a GCS site behind a global HTTPS load balancer
# (module "apex_web"). Its A record is kept and repointed in place; the
# bucket, its objects, the certificate and the load balancer are destroyed.
moved {
  from = module.apex_web[0].aws_route53_record.web
  to   = aws_route53_record.apex_a[0]
}
