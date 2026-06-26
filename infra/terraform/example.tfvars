# Copy to terraform.tfvars and fill in real values.
# terraform.tfvars is gitignored.

project_id          = "kodama-500509"
region              = "europe-west1"
env                 = "dev"
db_tier             = "e2-medium"
db_disk_size_gb     = 20
livekit_domain      = "livekit.kodama.house"
livekit_api_key     = "kodama"
backend_domain      = "api.kodama.house"
aws_region          = "us-east-1"
service_name_prefix = "kodama"
