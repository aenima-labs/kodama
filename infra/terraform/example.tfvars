# Copy to terraform.tfvars and fill in real values.
# terraform.tfvars is gitignored.

project_id          = "kodama-500509"
region              = "europe-west1"
env                 = "dev"
livekit_domain      = "livekit.kodama.house"
livekit_api_key     = "kodama"
backend_domain      = "api.kodama.house"
aws_region          = "us-east-1"
service_name_prefix = "kodama"

# Long-lived AWS IAM key for the Route53-only IAM user.
# Create the user with: aws iam create-user --user-name kodama-route53
# Attach: arn:aws:iam::aws:policy/AmazonRoute53FullAccess
# Then: aws iam create-access-key --user-name kodama-route53
aws_access_key_id     = ""   # fill in
aws_secret_access_key = ""   # fill in
