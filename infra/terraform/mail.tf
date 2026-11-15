# ---------------------------------------------------------------------------
# Mail from kodama.house
# ---------------------------------------------------------------------------
# The platform emails invite links as invites@kodama.house through the Google
# Workspace SMTP relay (smtp-relay.gmail.com:587, STARTTLS, SMTP AUTH as a
# Workspace user with an app password). kodama.house must be a domain of the
# Workspace (chernov.io) for the relay to accept it as a sender.
#
# SPF lives in the apex TXT record set with the site-verification tokens
# (main.tf): Route53 allows one TXT set per name.
#
# Turning email on: docs/10-gcp-setup.md, "Invite email". CI applies this
# file with its defaults (terraform.tfvars is local only), so the values below
# are set by editing the defaults and pushing.

variable "google_dkim_txt" {
  description = "DKIM TXT value for google._domainkey.kodama.house (\"v=DKIM1; k=rsa; p=...\") from the Workspace Admin console. Empty = no DKIM record yet."
  type        = string
  default     = ""
}

variable "invite_smtp_username" {
  description = "Workspace account the platform authenticates to smtp-relay.gmail.com as. Empty = invite email off."
  type        = string
  default     = ""
}

locals {
  kodama_spf = "v=spf1 include:_spf.google.com ~all"
  # Route53 takes a TXT value over 255 characters as quoted 255-character
  # strings; the provider writes "\"\"" between them.
  google_dkim_chunks = join("\"\"", regexall(".{1,255}", var.google_dkim_txt))
}

# DMARC starts at p=none: receivers report nothing back and enforce nothing,
# but Gmail and Yahoo want a record from every sender.
resource "aws_route53_record" "dmarc" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = "_dmarc.kodama.house"
  type    = "TXT"
  ttl     = 300
  records = ["v=DMARC1; p=none"]
}

resource "aws_route53_record" "google_dkim" {
  count   = var.google_dkim_txt == "" ? 0 : 1
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = "google._domainkey.kodama.house"
  type    = "TXT"
  ttl     = 300
  records = [local.google_dkim_chunks]
}
