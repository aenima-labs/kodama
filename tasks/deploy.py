"""Deployment tasks for the GCP hosted environment.

These tasks wrap Terraform and gcloud CLI to make deployments one command.
In production, all deployment goes through GitHub Actions CI (canonical path).
These tasks are for local development + debugging only.

Prerequisites:
    brew install terraform gcloud
    gcloud auth login
    gcloud auth application-default login
    gcloud config set project kodama-500509
    # Set ROUTE53_AWS_ACCESS_KEY_ID + ROUTE53_AWS_SECRET_ACCESS_KEY in terraform.tfvars
    # (dedicated long-lived IAM key for Route53 — see example.tfvars)

One-time bootstrap (creates Terraform state bucket):
    uv run inv deploy.bootstrap

Provision infrastructure:
    uv run inv deploy.plan           # terraform plan (dev env)
    uv run inv deploy.apply          # terraform apply (dev env)

Build and deploy the Go backend (normally done by CI):
    uv run inv deploy.build          # build + push Docker image to Artifact Registry
    uv run inv deploy.run --env=dev  # deploy to Cloud Run (dev)

Populate secrets (after terraform apply):
    uv run inv deploy.set-secret --name=kodama-livekit-secret --value='...'

Tail logs:
    uv run inv deploy.logs --env=dev

Decide which dev artifacts a push should ship (also the Deploy workflow):
    uv run inv deploy.relevant-changes --env=dev
"""

import os
import re
import subprocess
import sys
import tempfile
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

    bootstrap_apis = [
        "cloudresourcemanager.googleapis.com",
        "iam.googleapis.com",
        "storage.googleapis.com",
    ]
    info(c, f"  Enabling bootstrap APIs: {', '.join(bootstrap_apis)}")
    c.run(
        f"gcloud services enable {' '.join(bootstrap_apis)} --project={PROJECT_ID}",
        pty=True,
    )

    bucket_name = f"{PROJECT_ID}-tfstate"
    info(c, f"  Checking Terraform state bucket: gs://{bucket_name}")
    result = c.run(
        f"gcloud storage buckets describe gs://{bucket_name} --project={PROJECT_ID}",
        warn=True, hide=True,
    )
    if result.ok:
        info(c, "  Bucket already exists — skipping creation.")
    else:
        info(c, f"  Creating bucket gs://{bucket_name} in {REGION}...")
        c.run(
            f"gcloud storage buckets create gs://{bucket_name} "
            f"--location={REGION} "
            f"--uniform-bucket-level-access "
            f"--project={PROJECT_ID}",
            pty=True,
        )
        info(c, "  Enabling versioning...")
        c.run(
            f"gcloud storage buckets update gs://{bucket_name} "
            f"--versioning "
            f"--project={PROJECT_ID}",
            pty=True,
        )
        info(c, "  Bucket created with versioning.")

    # Grant the GitHub Actions SA access to the state bucket.
    # This is a bootstrap dependency that Terraform cannot manage itself.
    ga_sa = f"serviceAccount:kodama-github-actions@{PROJECT_ID}.iam.gserviceaccount.com"
    info(c, f"  Granting tfstate bucket access to {ga_sa} ...")
    c.run(
        f"gcloud storage buckets add-iam-policy-binding gs://{bucket_name} "
        f"--member={ga_sa} "
        f"--role=roles/storage.admin "
        f"--project={PROJECT_ID}",
        pty=True, warn=True,
    )

    success(c, "Bootstrap complete. Run 'uv run inv deploy.apply' next.")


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
    aws = _aws_env(c)
    with c.cd(str(TF_DIR)):
        c.run(f'terraform plan -var env={env}', pty=True, env=aws)


@task(
    help={
        "env": "Target environment (default: dev)",
        "auto_approve": "Skip interactive confirmation (default: False)",
    }
)
def apply(c, env="dev", auto_approve=False):
    """Run terraform apply for the given environment.

    Usage:
        uv run inv deploy.apply
        uv run inv deploy.apply --env=prod
        uv run inv deploy.apply --auto-approve
    """
    check_prerequisites(["terraform"])
    header(c, f"Terraform apply ({env})...")
    _tf_init(c)
    aws = _aws_env(c)
    approve_flag = " -auto-approve" if auto_approve else ""
    with c.cd(str(TF_DIR)):
        c.run(f'terraform apply -var env={env}{approve_flag}', pty=True, env=aws)
    success(c, f"Infrastructure up for {env}.")


@task(help={"tag": "Image tag (default: latest)"})
def build_local(c, tag="latest"):
    """Build the kodama image without pulling from Docker Hub.

    Use this when Docker Desktop can't reach Docker Hub.
    Compiles inside the locally cached alpine:latest container (apk networking
    works even when docker-pull is broken), then packages the binary into a
    fresh minimal image.  Produces a linux/arm64 image (native on Apple
    Silicon) which Cloud Run supports.

    Usage:
        uv run inv deploy.build-local
    """
    import os, textwrap
    check_prerequisites(["docker", "gcloud"])

    header(c, "Configuring Docker for Artifact Registry...")
    token_result = c.run(
        "gcloud auth application-default print-access-token",
        hide=True,
    )
    token = token_result.stdout.strip()
    c.run(
        f"docker login -u oauth2accesstoken -p {token} https://{REGION}-docker.pkg.dev",
        hide=True,
    )

    binary_path = "/tmp/kodama"
    image = f"{REGISTRY}/backend:{tag}"

    header(c, "Compiling Go binary inside alpine container (CGO + opus)...")
    # Download Go 1.26 from go.dev inside the container — container networking
    # works even when docker-pull is broken. Alpine's packaged Go is too old.
    GO_VERSION = "1.26.4"
    GO_ARCH = "arm64"  # Apple Silicon → linux/arm64
    GO_URL = f"https://go.dev/dl/go{GO_VERSION}.linux-{GO_ARCH}.tar.gz"
    c.run(
        f"docker run --rm "
        f"-v {REPO}:/src "
        f"-v /tmp:/out "
        f"alpine:latest "
        f"sh -c \""
        f"apk add --no-cache gcc musl-dev opus-dev ca-certificates wget && "
        f"wget -q {GO_URL} -O /tmp/go.tar.gz && "
        f"tar -C /usr/local -xzf /tmp/go.tar.gz && "
        f"export PATH=/usr/local/go/bin:\\$PATH && "
        f"cd /src/backend && "
        f"go build -tags sqlite_fts5 -trimpath -o /out/kodama ./cmd/kodama"
        f"\"",
        pty=True,
    )

    header(c, "Packaging binary into alpine image...")
    build_ctx = "/tmp/kodama-build-ctx"
    os.makedirs(build_ctx, exist_ok=True)
    import shutil
    shutil.copy(binary_path, os.path.join(build_ctx, "kodama"))
    with open(os.path.join(build_ctx, "Dockerfile"), "w") as f:
        f.write(textwrap.dedent("""\
            FROM alpine:latest
            RUN apk add --no-cache opus ca-certificates
            COPY kodama /kodama
            ENTRYPOINT ["/kodama"]
        """))
    c.run(f"docker build -t {image} {build_ctx}", pty=True)

    header(c, "Pushing image...")
    c.run(f"docker push {image}", pty=True)
    success(c, f"Image pushed: {image}")


@task(help={"tag": "Image tag (default: latest)"})
def build(c, tag="latest"):
    """Build the kodama Docker image and push to Artifact Registry.

    Usage:
        uv run inv deploy.build
        uv run inv deploy.build --tag=abc1234
    """
    check_prerequisites(["docker", "gcloud"])
    header(c, "Configuring Docker for Artifact Registry...")
    # Use the application-default access token for Docker auth. This works even
    # when the gcloud user session is expired, as long as ADC is valid.
    token_result = c.run(
        "gcloud auth application-default print-access-token",
        hide=True,
    )
    token = token_result.stdout.strip()
    c.run(
        f"docker login -u oauth2accesstoken -p {token} https://{REGION}-docker.pkg.dev",
        hide=True,
    )
    header(c, "Building and pushing kodama image...")
    image = f"{REGISTRY}/backend:{tag}"
    # Build context = repo root so both backend/ and config/ are accessible.
    c.run(
        f"docker buildx build "
        f"--platform linux/amd64 "
        f"--file {BACKEND_DIR}/Dockerfile "
        f"--tag {image} "
        f"--push "
        f"{REPO}",
        pty=True,
    )
    success(c, f"Image pushed: {image}")


@task(help={"tag": "Image tag (default: latest)"})
def build_platform(c, tag="latest"):
    """Build the kodama-platform Go image and push it.

    Usage:
        uv run inv deploy.build-platform
    """
    check_prerequisites(["docker", "gcloud"])
    token = c.run("gcloud auth application-default print-access-token", hide=True).stdout.strip()
    c.run(
        f"docker login -u oauth2accesstoken -p {token} https://{REGION}-docker.pkg.dev",
        hide=True,
    )
    header(c, "Building and pushing kodama-platform image...")
    image = f"{REGISTRY}/platform:{tag}"
    c.run(
        f"docker buildx build "
        f"--platform linux/amd64 "
        f"--file {BACKEND_DIR}/Dockerfile.platform "
        f"--tag {image} "
        f"--push "
        f"{REPO}",
        pty=True,
    )
    success(c, f"Image pushed: {image}")


@task(help={"tag": "Image tag (default: latest)"})
def build_admin(c, tag="latest"):
    """Build the kodama-admin Next image and push it.

    Usage:
        uv run inv deploy.build-admin
    """
    check_prerequisites(["docker", "gcloud"])
    token = c.run("gcloud auth application-default print-access-token", hide=True).stdout.strip()
    c.run(
        f"docker login -u oauth2accesstoken -p {token} https://{REGION}-docker.pkg.dev",
        hide=True,
    )
    header(c, "Building and pushing kodama-admin image...")
    image = f"{REGISTRY}/admin:{tag}"
    frontend = REPO / "admin" / "frontend"
    c.run(
        f"docker buildx build "
        f"--platform linux/amd64 "
        f"--file {frontend}/Dockerfile "
        f"--tag {image} "
        f"--push "
        f"{frontend}",
        pty=True,
    )
    success(c, f"Image pushed: {image}")


@task(help={"tag": "Image tag (default: latest)", "gears": "Path to the gears checkout"})
def build_gears_run(c, tag="latest", gears=""):
    """Build the gears-run Cloud Run Job image from the sibling gears repo.

    Usage:
        uv run inv deploy.build-gears-run
        uv run inv deploy.build-gears-run --gears=/path/to/gears
    """
    check_prerequisites(["docker", "gcloud"])
    gears_dir = gears or str(REPO.parent / "gears")
    if not os.path.isfile(os.path.join(gears_dir, "Dockerfile")):
        error(f"gears checkout not found at {gears_dir} (pass --gears=...)")
    token = c.run("gcloud auth application-default print-access-token", hide=True).stdout.strip()
    c.run(
        f"docker login -u oauth2accesstoken -p {token} https://{REGION}-docker.pkg.dev",
        hide=True,
    )
    header(c, "Building and pushing gears-run image...")
    image = f"{REGISTRY}/gears-run:{tag}"
    c.run(
        f"docker buildx build --platform linux/amd64 --tag {image} --push {gears_dir}",
        pty=True,
    )
    success(c, f"Image pushed: {image}")


@task(help={"env": "Target environment (default: dev)", "image": "Full image URI (optional)"})
def run_platform(c, env="dev", image=""):
    """Deploy a new kodama-platform revision and update the gears-run job image.

    Usage:
        uv run inv deploy.run-platform --env=dev
    """
    check_prerequisites(["gcloud"])
    if not image:
        image = f"{REGISTRY}/platform:latest"
    service = f"kodama-platform-{env}"
    header(c, f"Deploying {image} to {service}...")
    c.run(
        f"gcloud run deploy {service} --image={image} --region={REGION} "
        f"--project={PROJECT_ID} --platform=managed",
        pty=True,
    )
    header(c, f"Updating gears-run-{env} job image...")
    c.run(
        f"gcloud run jobs update gears-run-{env} --image={REGISTRY}/gears-run:latest "
        f"--region={REGION} --project={PROJECT_ID}",
        pty=True,
        warn=True,
    )
    _smoke_test(c, service)
    success(c, f"Deployed to {service}.")


@task(help={"env": "Target environment (default: dev)", "image": "Full image URI (optional)"})
def run_admin(c, env="dev", image=""):
    """Deploy a new kodama-admin revision.

    Usage:
        uv run inv deploy.run-admin --env=dev
    """
    check_prerequisites(["gcloud"])
    if not image:
        image = f"{REGISTRY}/admin:latest"
    service = f"kodama-admin-{env}"
    header(c, f"Deploying {image} to {service}...")
    c.run(
        f"gcloud run deploy {service} --image={image} --region={REGION} "
        f"--project={PROJECT_ID} --platform=managed",
        pty=True,
    )
    success(c, f"Deployed to {service}.")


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
    service = f"kodama-api-{env}"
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
        uv run inv deploy.set-secret --name=kodama-livekit-secret --value='...'
    """
    check_prerequisites(["gcloud"])
    if not value:
        value = input(f"Enter value for '{name}': ")
    import os
    import tempfile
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
    service = f"kodama-api-{env}"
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
    aws = _aws_env(c)
    with c.cd(str(TF_DIR)):
        c.run("terraform output", pty=True, env=aws)


@task(help={"env": "Target environment (default: dev)"})
def check(c, env="dev"):
    """Verify the deployment: custom backend domain + LiveKit Cloud reachability.

    Checks:
      1. Custom backend domain (dev.api.kodama.house / api.kodama.house)
      2. Cloud Run *.run.app URL           (raw Cloud Run endpoint)
      3. LiveKit Cloud project URL         (TLS handshake, read from terraform output)

    Usage:
        uv run inv deploy.check
        uv run inv deploy.check --env=prod
    """
    import urllib.request
    import urllib.error
    import ssl

    check_prerequisites(["gcloud"])
    header(c, f"Checking deployment ({env})...")

    aws = _aws_env(c)
    _tf_init(c)
    with c.cd(str(TF_DIR)):
        cr_url_result = c.run(
            "terraform output -raw cloud_run_url", pty=False, hide=True, env=aws, warn=True
        )
        backend_url_result = c.run(
            "terraform output -raw backend_url", pty=False, hide=True, env=aws, warn=True
        )

    # 1. Raw Cloud Run URL (from Terraform output — the service name changes
    # across renames, so this avoids hardcoding it here).
    run_url = cr_url_result.stdout.strip() if cr_url_result.ok else ""
    info(c, f"  Cloud Run URL: {run_url}")
    if run_url:
        _check_healthz(c, run_url)

    # 2. Custom backend domain
    backend_url = backend_url_result.stdout.strip() if backend_url_result.ok else ""
    info(c, f"  Custom domain: {backend_url}")
    if backend_url:
        _check_healthz(c, backend_url)

    # 3. LiveKit Cloud (TLS handshake only — LiveKit rejects plain HTTP GETs)
    with c.cd(str(TF_DIR)):
        result = c.run("terraform output -raw livekit_url", pty=False, hide=True, env=aws, warn=True)
    livekit_ws_url = result.stdout.strip() if result.ok else ""
    livekit_ok = False
    if livekit_ws_url:
        livekit_https_url = livekit_ws_url.replace("wss://", "https://")
        info(c, f"  LiveKit Cloud: {livekit_https_url}")
        try:
            ctx = ssl.create_default_context()
            req = urllib.request.urlopen(livekit_https_url, context=ctx, timeout=10)
            info(c, f"    → HTTP {req.status} (TLS OK)")
            livekit_ok = True
        except urllib.error.HTTPError as e:
            info(c, f"    → HTTP {e.code} (TLS OK — LiveKit rejects non-WebSocket requests)")
            livekit_ok = True
        except Exception as e:
            info(c, f"    ✗ LiveKit TLS check failed: {e}")
    else:
        info(c, "  LiveKit Cloud: skipped (no livekit_url in terraform output)")
        livekit_ok = True

    if livekit_ok:
        success(c, "All checks passed.")
    else:
        error("One or more checks failed — see output above.")


@task(
    help={
        "env": "Environment whose running dev revisions are compared (default: dev)",
        "force": "Report every artifact as needing a deploy",
        "head": "Commit to compare (default: HEAD)",
        "platform_base": "Skip the Cloud Run lookup and diff the platform image from this commit",
        "admin_base": "Skip the Cloud Run lookup and diff the desk image from this commit",
        "donor_base": "Skip the marker lookup and diff donor web from this commit",
        "listener_base": "Skip the marker lookup and diff listener web from this commit",
    }
)
def relevant_changes(
    c,
    env="dev",
    force=False,
    head="",
    platform_base="",
    admin_base="",
    donor_base="",
    listener_base="",
):
    """Say which dev artifacts differ from the revision that is serving.

    Prints platform, admin, donor_web, and listener_web as true or false.
    When GITHUB_OUTPUT is set (Actions), the same lines are appended there
    for the deploy workflow. An unknown baseline is true, so a service left
    untagged still catches up. Test-only Go files do not count.

    Usage:
        uv run inv deploy.relevant-changes
        uv run inv deploy.relevant-changes --force
    """
    # gcloud and go are invoked directly; c is the invoke context.
    del c
    head_sha = _resolve_commit(head or "HEAD")
    if force:
        print("force: rebuilding platform, admin, donor web, listener web")
        for name in ("platform", "admin", "donor_web", "listener_web"):
            _emit_change(name, True)
        return

    if not platform_base or not admin_base:
        check_prerequisites(["gcloud"])
    if not donor_base or not listener_base:
        check_prerequisites(["gcloud"])

    platform_from = platform_base or _running_commit(f"kodama-platform-{env}", "platform")
    admin_from = admin_base or _running_commit(f"kodama-admin-{env}", "admin")
    donor_from = donor_base or _marker_commit(f"donor-web-{env}")
    listener_from = listener_base or _marker_commit(f"listener-web-{env}")
    print(
        "baselines:"
        f" platform={platform_from or '<unknown>'}"
        f" admin={admin_from or '<unknown>'}"
        f" donor={donor_from or '<unknown>'}"
        f" listener={listener_from or '<unknown>'}"
        f" head={head_sha}"
    )

    paths = _platform_paths()
    if paths is None:
        print("could not list platform inputs; will deploy", file=sys.stderr)
        platform = True
    else:
        platform = _inputs_changed(platform_from, head_sha, paths)
    admin = _inputs_changed(admin_from, head_sha, ["admin/frontend"])
    shared = [
        "packages/aenima_brand",
        "packages/kodama_core",
        "packages/kodama_permissions",
        "tasks/_app_config.py",
        "tasks/_config.py",
        "config/base.yaml",
        "config/gcp.yaml",
        "config/local.yaml",
    ]
    donor_web = _inputs_changed(
        donor_from, head_sha, ["apps/donor", "tasks/donor.py", *shared]
    )
    listener_web = _inputs_changed(
        listener_from, head_sha, ["apps/listener", "tasks/listener.py", *shared]
    )
    print(
        "deploy:"
        f" platform={str(platform).lower()}"
        f" admin={str(admin).lower()}"
        f" donor_web={str(donor_web).lower()}"
        f" listener_web={str(listener_web).lower()}"
    )
    _emit_change("platform", platform)
    _emit_change("admin", admin)
    _emit_change("donor_web", donor_web)
    _emit_change("listener_web", listener_web)


@task(
    help={
        "app": "donor or listener",
        "env": "Environment name used in the marker (default: dev)",
        "sha": "Commit now serving (default: HEAD)",
    }
)
def mark_web(c, app, env="dev", sha=""):
    """Record the commit that was just uploaded as a hosted web bundle.

    The next relevant-changes run diffs against this. The marker lives in
    the Terraform state bucket, outside the site bucket, so the web rsync
    does not delete it.

    Usage:
        uv run inv deploy.mark-web --app=donor
    """
    if app not in ("donor", "listener"):
        error(f"app must be donor or listener, got {app!r}")
    check_prerequisites(["gcloud"])
    commit = _resolve_commit(sha or "HEAD")
    if not commit:
        error(f"cannot resolve commit {sha or 'HEAD'!r}")
    uri = f"gs://{PROJECT_ID}-tfstate/deploy-markers/{app}-web-{env}"
    header(c, f"Recording {app} web {env} at {commit}")
    with tempfile.NamedTemporaryFile("w", delete=False, encoding="utf-8") as fh:
        fh.write(commit + "\n")
        tmp = fh.name
    try:
        c.run(f"gcloud storage cp {tmp} {uri}", pty=False)
    finally:
        os.unlink(tmp)
    success(c, f"Marker written: {uri}")


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

_SHA = re.compile(r"^[0-9a-f]{40}$")


def _emit_change(name, needed):
    line = f"{name}={'true' if needed else 'false'}"
    print(line)
    path = os.environ.get("GITHUB_OUTPUT")
    if path:
        with open(path, "a", encoding="utf-8") as fh:
            fh.write(line + "\n")


def _run_text(args, cwd=None, env=None):
    try:
        result = subprocess.run(
            args, cwd=cwd, env=env, capture_output=True, text=True, check=False,
        )
    except FileNotFoundError:
        return None
    if result.returncode != 0:
        return None
    return result.stdout


def _resolve_commit(ref):
    out = _run_text(["git", "rev-parse", "--verify", f"{ref}^{{commit}}"], cwd=REPO)
    if not out:
        return ""
    return out.strip()


def _inputs_changed(base, head, paths):
    """True when base..head touches paths. An empty or unknown base is true."""
    if not base or not head or not _SHA.match(_resolve_commit(base) or ""):
        if base and not _resolve_commit(base):
            print(f"baseline {base} is not in this clone; treating inputs as changed", flush=True)
        return True
    base_sha = _resolve_commit(base)
    diff = _run_text(["git", "diff", "--name-only", base_sha, head, "--", *paths], cwd=REPO)
    if diff is None:
        return True
    names = [line for line in diff.splitlines() if line and not line.endswith("_test.go")]
    if not names:
        return False
    for line in names[:15]:
        print(f"  {line}", flush=True)
    extra = len(names) - 15
    if extra > 0:
        print(f"  … and {extra} more", flush=True)
    return True


def _running_commit(service, image_name):
    """Git sha tagged on the digest Cloud Run is serving. Empty if unknown."""
    image = _run_text([
        "gcloud", "run", "services", "describe", service,
        f"--region={REGION}", f"--project={PROJECT_ID}",
        "--format=value(spec.template.spec.containers[0].image)",
    ])
    if not image:
        print(f"could not describe {service}; will deploy", file=sys.stderr)
        return ""
    image = image.strip()
    if "@sha256:" in image:
        digest = image.split("@", 1)[1]
    else:
        described = _run_text([
            "gcloud", "artifacts", "docker", "images", "describe", image,
            "--format=value(image_summary.digest)",
        ])
        digest = (described or "").strip()
    if not digest:
        print(f"could not resolve digest for {service} ({image}); will deploy", file=sys.stderr)
        return ""
    tags = _run_text([
        "gcloud", "artifacts", "docker", "tags", "list",
        f"{REGISTRY}/{image_name}",
        f"--filter=version:{digest}",
        "--format=value(tag)",
    ])
    for tag in (tags or "").split():
        if _SHA.match(tag):
            return tag
    print(f"{service} image {digest} has no git sha tag; will deploy", file=sys.stderr)
    return ""


def _marker_commit(name):
    text = _run_text([
        "gcloud", "storage", "cat",
        f"gs://{PROJECT_ID}-tfstate/deploy-markers/{name}",
    ])
    sha = "".join((text or "").split())
    if _SHA.match(sha):
        return sha
    print(f"no deploy marker for {name}; will build", file=sys.stderr)
    return ""


def _platform_paths():
    """Repo paths that go into the platform image. None if they cannot be listed."""
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    listed = _run_text(
        ["go", "list", "-deps", "-f", "{{if not .Standard}}{{.Dir}}{{end}}", "./cmd/platform"],
        cwd=BACKEND_DIR,
        env=env,
    )
    if listed is None:
        return None
    root = REPO.resolve()
    paths = []
    for line in listed.splitlines():
        raw = line.strip()
        if not raw:
            continue
        try:
            paths.append(str(Path(raw).resolve().relative_to(root)))
        except ValueError:
            continue
    paths.extend([
        "backend/Dockerfile.platform",
        "backend/go.mod",
        "backend/go.sum",
        "config",
    ])
    return paths


def _aws_env(c):
    """Return AWS credential env vars sourced from the active CLI session.

    The Terraform AWS provider reads standard env vars
    (AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY / AWS_SESSION_TOKEN).
    When credentials come from a session credential helper (e.g. aws-vault,
    SSO, Identity Center), the provider can't find them on its own — we
    export them explicitly via `aws configure export-credentials`.
    """
    result = c.run(
        "aws configure export-credentials --format env",
        hide=True, warn=True,
    )
    env = {}
    if result.ok:
        for line in result.stdout.splitlines():
            # Each line looks like: export KEY=VALUE
            if line.startswith("export "):
                _, kv = line.split(" ", 1)
                key, _, val = kv.partition("=")
                env[key.strip()] = val.strip()
    return env


def _tf_init(c):
    """Run terraform init, upgrading providers if the lock file is stale.

    Always runs so that newly added providers (e.g. the AWS provider) are
    downloaded even when .terraform already exists from a previous init.
    """
    lock_file = TF_DIR / ".terraform.lock.hcl"
    upgrade_flag = " -upgrade" if lock_file.exists() else ""
    info(c, f"  Running terraform init{upgrade_flag}...")
    aws = _aws_env(c)
    with c.cd(str(TF_DIR)):
        c.run(f"terraform init{upgrade_flag}", pty=True, env=aws)


def _check_healthz(c, base_url):
    """GET {base_url}/health and assert {"status":"ok"}. Returns True on success.

    NOTE: uses /health, not /healthz — Cloud Run's Google Front End reserves
    and intercepts paths ending in "z" for internal use, returning a generic
    404 before the request reaches the container. See
    https://cloud.google.com/run/docs/known-issues.
    """
    import json
    import urllib.request
    import urllib.error

    url = f"{base_url}/health"
    try:
        resp = urllib.request.urlopen(url, timeout=15)
        data = json.loads(resp.read())
        if data.get("status") == "ok":
            info(c, f"    → {resp.status} ok")
            return True
        info(c, f"    ✗ Unexpected body: {data}")
        return False
    except urllib.error.HTTPError as e:
        info(c, f"    ✗ HTTP {e.code} from {url}")
        return False
    except Exception as e:
        info(c, f"    ✗ {url} unreachable: {e}")
        return False


def _smoke_test(c, service):
    """GET /health and check {"status":"ok"}."""
    import json
    import time
    import urllib.request
    for _ in range(3):
        try:
            result = c.run(
                f"gcloud run services describe {service} "
                f"--region={REGION} --project={PROJECT_ID} "
                f"--format='value(status.url)'",
                hide=True,
            )
            url = result.stdout.strip()
            resp = urllib.request.urlopen(f"{url}/health", timeout=10)
            data = json.loads(resp.read())
            if data.get("status") == "ok":
                info(c, f"  Health check passed: {url}/health")
                return
        except Exception as e:
            info(c, f"  Smoke test attempt failed: {e}")
            time.sleep(5)
    error("Smoke test failed after 3 attempts")
