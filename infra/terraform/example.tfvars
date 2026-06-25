# Copy to terraform.tfvars and fill in real values.
# terraform.tfvars is gitignored.

project_id          = "kodama-500509"
region              = "europe-west1"
env                 = "dev"
db_tier             = "e2-medium"
db_disk_size_gb     = 20
livekit_url         = "wss://your-app.livekit.cloud"   # replace with LiveKit Cloud URL
service_name_prefix = "kodama"
