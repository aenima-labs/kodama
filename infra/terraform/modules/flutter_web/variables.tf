variable "app" {
  description = "Family app this site serves: donor or listener."
  type        = string
}

variable "domain" {
  description = "Public host, for example dev.donor.kodama.house."
  type        = string
}

variable "project_id" {
  type = string
}

variable "region" {
  type = string
}

variable "env" {
  type = string
}

variable "service_name_prefix" {
  type = string
}

variable "github_actions_email" {
  description = "Service account that uploads the built site."
  type        = string
}

variable "zone_id" {
  description = "Route53 zone id for the public host."
  type        = string
}
