# Copy to terraform.tfvars and fill in real values.
# terraform.tfvars is gitignored.

project_id          = "kodama-500509"
region              = "europe-west1"
env                 = "dev"
backend_domain      = "api.kodama.house"
aws_region          = "us-east-1"
service_name_prefix = "kodama"

# LiveKit Cloud project (https://cloud.livekit.io). Non-secret identifiers —
# the API secret goes into GCP Secret Manager as kodama-livekit-secret,
# never into this file. Get these from the dashboard's "Connect" tab.
livekit_url     = "wss://your-project.livekit.cloud" # fill in
livekit_api_key = ""                                 # fill in (e.g. APIxxxxxxxxxxxx)

# Long-lived AWS IAM key for the Route53-only IAM user.
# Create the user with: aws iam create-user --user-name kodama-route53
# Attach: arn:aws:iam::aws:policy/AmazonRoute53FullAccess
# Then: aws iam create-access-key --user-name kodama-route53
aws_access_key_id     = "" # fill in
aws_secret_access_key = "" # fill in
