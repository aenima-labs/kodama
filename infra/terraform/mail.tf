# ---------------------------------------------------------------------------
# Mail from kodama.house
# ---------------------------------------------------------------------------
# The platform emails invite links as invites@kodama.house through the Google
# Workspace SMTP relay (smtp-relay.gmail.com:587, STARTTLS, SMTP AUTH as a
# Workspace user with an app password). kodama.house is a secondary domain of
# the Workspace (chernov.io), added 2026-11-15, so the relay accepts it as a
# sender.
#
# SPF lives in the apex TXT record set with the site-verification tokens
# (main.tf): Route53 allows one TXT set per name.
#
# Turning email on: docs/10-gcp-setup.md, "Invite email". CI applies this
# file with its defaults (terraform.tfvars is local only), so the values below
# are set by editing the defaults and pushing.

variable "google_dkim_txt" {
  description = "DKIM TXT value for google._domainkey.kodama.house (\"v=DKIM1; k=rsa; p=...\") from the Workspace Admin console. Empty = no DKIM record."
  type        = string
  # Generated 2026-11-15 (2048-bit, selector google). A public key.
  default = "v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAyn7psLHVLo0dFxdivJFzwhIZUEY/YuwsvR6t+AcAm/jhI4Z97zY7OV906VQ0M0ePJkdxfXdI1qREudDeKpD47WeCYJkj3cuJnmYUC6qmKP/m8sjT7Kbz1jWaLvhBLuCbRiyIrt3NFYwR6FLNrd8/RRziSRKOKWXGN6zhe8oWbe6+H7bf60HgIZMEWYRnhP161mpZdcx2EfxVlWBiEqRIGv7wXhTRG59BBz7L9z+sH+Pyrm0M6N5em8iGrmfDaTV075Abb1khxCXVhp0qtCGvWr8XyGdsdNHfUHx1Ym+sErJsgaI5SOcngKQ8v1rFkuG1/SQJLagUzPJ8mxAbDtw4RQIDAQAB"
}

variable "invite_smtp_username" {
  description = "Workspace account the platform authenticates to smtp-relay.gmail.com as. Empty = invite email off."
  type        = string
  # Its app password is kodama-platform-smtp-password. Replies to
  # invites@kodama.house reach the Kodama invites group, which it owns.
  default = "anton@chernov.io"
}

locals {
  kodama_spf = "v=spf1 include:_spf.google.com ~all"
  # Route53 takes a TXT value over 255 characters as quoted 255-character
  # strings; the provider writes "\"\"" between them.
  google_dkim_chunks = join("\"\"", regexall(".{1,255}", var.google_dkim_txt))
}

# Mail to kodama.house goes to Google, as Workspace expects of its domains.
# An address there needs a user, group or alias to receive anything.
resource "aws_route53_record" "mx" {
  zone_id = data.aws_route53_zone.kodama_house.zone_id
  name    = "kodama.house"
  type    = "MX"
  ttl     = 300
  records = ["1 smtp.google.com"]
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
