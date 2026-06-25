#!/usr/bin/env bash
# infra/terraform/bootstrap.sh
#
# One-time setup for the Terraform remote state bucket.
# Run ONCE before the first `terraform init`.
#
# Usage:
#   cd infra/terraform
#   ./bootstrap.sh
#
# Requirements: gcloud CLI authenticated as a project owner.
set -euo pipefail

PROJECT_ID="kodama-500509"
REGION="europe-west1"
BUCKET="${PROJECT_ID}-tfstate"

echo "Enabling required APIs..."
gcloud services enable \
  cloudresourcemanager.googleapis.com \
  iam.googleapis.com \
  storage.googleapis.com \
  --project="$PROJECT_ID"

echo "Creating Terraform state bucket: $BUCKET"
if ! gsutil ls -b "gs://${BUCKET}" &>/dev/null; then
  gsutil mb -p "$PROJECT_ID" -l "$REGION" "gs://${BUCKET}"
  gsutil versioning set on "gs://${BUCKET}"
  gsutil lifecycle set - "gs://${BUCKET}" <<EOF
{
  "rule": [
    {
      "action": {"type": "Delete"},
      "condition": {"numNewerVersions": 10}
    }
  ]
}
EOF
  echo "Bucket created and versioning enabled."
else
  echo "Bucket already exists — skipping."
fi

echo ""
echo "Bootstrap complete. Now run:"
echo "  cd infra/terraform"
echo "  terraform init"
echo "  terraform plan -var env=dev"
echo "  terraform apply -var env=dev"
