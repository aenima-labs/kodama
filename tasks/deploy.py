"""Deployment tasks for the GCP hosted environment.

These tasks wrap Terraform and gcloud CLI to make deployments one command.

Prerequisites:
    brew install terraform gcloud
    gcloud auth login
    gcloud auth application-default login
    gcloud config set project kodama-500509

One-time bootstrap (creates Terraform state bucket):
    uv run inv deploy.bootstrap

Provision infrastructure:
    uv run inv deploy.plan           # terraform plan (dev env)
    uv run inv deploy.apply          # terraform apply (dev env)

Build and deploy the Go backend:
    uv run inv deploy.build          # build + push Docker image to Artifact Registry
    uv run inv deploy.run --env=dev  # deploy to Cloud Run (dev)

Populate secrets (after terraform apply):
    uv run inv deploy.set-secret --name=kodama-db-url-dev --value='postgres://...'

Tail logs:
    uv run inv deploy.logs --env=dev
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success, error

REPO = Path(__file__).parent.parent
TF_DIR = REPO / "infra" / "terraform"
BACKEND_DIR = REPO / "backend"

PROJECT_ID = "kodama-500509"
REGION = "europe-west1"
REGISTRY = f"{REGION}-docker.pkg.dev/{PROJECT_ID}/kodama"


@task
def bootstrap(c):
    """One-time: create Terraform remote state bucket and enable GCP APIs.

    Run once before 'deploy.plan' / 'deploy.apply'.
    """
    check_prerequisites(["gcloud"])
    header(c, "Bootstrapping GCP project...")
    c.run(f"bash {TF_DIR}/bootstrap.sh", pty=True)
    success(c, "Bootstrap complete. Run 'uv run inv deploy.plan' next.")


@task(help={"env": "Target environment (default: dev)"})
def plan(c, env="dev"):
    """Run terraform plan for the given environment.

    Usage:
        uv run inv deploy.plan
        uv run inv deploy.plan --env=prod
    """
    check_prerequisites(["terraform"])
    header(c, f"Terraform plan ({env})...")
    _tf_init(c)
    with c.cd(str(TF_DIR)):
        c.run(f'terraform plan -var env={env}', pty=True)


@task(help={"env": "Target environment (default: dev)"})
def apply(c, env="dev"):
    """Run terraform apply for the given environment.

    Usage:
        uv run inv deploy.apply
        uv run inv deploy.apply --env=prod
    """
    check_prerequisites(["terraform"])
    header(c, f"Terraform apply ({env})...")
    _tf_init(c)
    with c.cd(str(TF_DIR)):
        c.run(f'terraform apply -var env={env}', pty=True)
    success(c, f"Infrastructure up for {env}.")


@task(help={"tag": "Image tag (default: latest)"})
def build(c, tag="latest"):
    """Build the kodama Docker image and push to Artifact Registry.

    Usage:
        uv run inv deploy.build
        uv run inv deploy.build --tag=abc1234
    """
    check_prerequisites(["docker", "gcloud"])
    header(c, "Building and pushing kodama image...")
    image = f"{REGISTRY}/backend:{tag}"
    c.run(
        f"docker buildx build "
        f"--file {BACKEND_DIR}/Dockerfile "
        f"--tag {image} "
        f"--push "
        f"{REPO}",
        pty=True,
    )
    success(c, f"Image pushed: {image}")


@task(help={"env": "Target environment (default: dev)", "image": "Full image URI (optional)"})
def run(c, env="dev", image=""):
    """Deploy a new revision to Cloud Run.

    Usage:
        uv run inv deploy.run --env=dev
        uv run inv deploy.run --env=prod --image=europe-west1-docker.pkg.dev/.../backend:abc123
    """
    check_prerequisites(["gcloud"])
    if not image:
        image = f"{REGISTRY}/backend:latest"
    service = f"kodama-{env}"
    header(c, f"Deploying {image} to {service}...")
    c.run(
        f"gcloud run deploy {service} "
        f"--image={image} "
        f"--region={REGION} "
        f"--project={PROJECT_ID} "
        f"--platform=managed",
        pty=True,
    )
    _smoke_test(c, service)
    success(c, f"Deployed to {service}.")


@task(
    help={
        "name": "Secret name in Secret Manager",
        "value": "Secret value (or pass via stdin for security)",
    }
)
def set_secret(c, name, value=""):
    """Create or update a Secret Manager secret.

    Usage:
        uv run inv deploy.set-secret --name=kodama-db-url-dev --value='postgres://...'
    """
    check_prerequisites(["gcloud"])
    if not value:
        value = input(f"Enter value for '{name}': ")
    import tempfile, os
    with tempfile.NamedTemporaryFile(mode="w", delete=False, suffix=".txt") as f:
        f.write(value)
        tmp = f.name
    try:
        result = c.run(
            f"gcloud secrets describe {name} --project={PROJECT_ID}",
            warn=True, hide=True,
        )
        if result.ok:
            c.run(
                f"gcloud secrets versions add {name} "
                f"--data-file={tmp} "
                f"--project={PROJECT_ID}",
                pty=True,
            )
        else:
            c.run(
                f"gcloud secrets create {name} "
                f"--data-file={tmp} "
                f"--replication-policy=automatic "
                f"--project={PROJECT_ID}",
                pty=True,
            )
    finally:
        os.unlink(tmp)
    success(c, f"Secret '{name}' updated.")


@task(help={"env": "Target environment (default: dev)", "tail": "Lines to stream"})
def logs(c, env="dev", tail=100):
    """Tail Cloud Run logs for the given environment.

    Usage:
        uv run inv deploy.logs
        uv run inv deploy.logs --env=prod
    """
    check_prerequisites(["gcloud"])
    service = f"kodama-{env}"
    header(c, f"Tailing logs for {service}...")
    c.run(
        f"gcloud beta run services logs tail {service} "
        f"--region={REGION} "
        f"--project={PROJECT_ID}",
        pty=True,
    )


@task
def tf_outputs(c):
    """Print Terraform outputs (e.g. Cloud Run URL, WIF provider, DB IP)."""
    check_prerequisites(["terraform"])
    _tf_init(c)
    with c.cd(str(TF_DIR)):
        c.run("terraform output", pty=True)


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def _tf_init(c):
    """Run terraform init if needed."""
    tf_lock = TF_DIR / ".terraform"
    if not tf_lock.exists():
        info(c, "  Running terraform init...")
        with c.cd(str(TF_DIR)):
            c.run("terraform init", pty=True)


def _smoke_test(c, service):
    """GET /healthz and check {"status":"ok"}."""
    import urllib.request, json, time
    for _ in range(3):
        try:
            result = c.run(
                f"gcloud run services describe {service} "
                f"--region={REGION} --project={PROJECT_ID} "
                f"--format='value(status.url)'",
                hide=True,
            )
            url = result.stdout.strip()
            resp = urllib.request.urlopen(f"{url}/healthz", timeout=10)
            data = json.loads(resp.read())
            if data.get("status") == "ok":
                info(c, f"  Health check passed: {url}/healthz")
                return
        except Exception as e:
            info(c, f"  Smoke test attempt failed: {e}")
            time.sleep(5)
    error("Smoke test failed after 3 attempts")
