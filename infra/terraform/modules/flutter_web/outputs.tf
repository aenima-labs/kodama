output "url" {
  description = "Hosted Flutter web origin."
  value       = "https://${var.domain}"
}

output "bucket" {
  description = "GCS bucket that holds flutter build web output."
  value       = google_storage_bucket.web.name
}
