"""Kodama platform (platform/frontend/) — the operator Next.js app.

Registered as the `platform` collection in tasks/__init__.py (this file is not
named platform.py so it cannot hide the stdlib `platform` module).

The frontend and the catalog API ship as one Cloud Run service, kodama-platform.
In the container Next listens on :3000 and the Go binary (cmd/platform) on
127.0.0.1:8090; Next proxies /v1 /auth /health /ready to it. Locally the same
split is Next HMR on the host (:3000) and the `platform` compose service
(Go only, :8090), so BACKEND_URL is the same address in both places.

uv run inv platform.run          # pnpm dev on :3000, proxies to the Go catalog API :8090
# Platform evals: platform.eval_runner=http in local.yaml, served by kodama-circumstances-catalog (evals/) on :8091
uv run inv platform.analyze      # pnpm lint
uv run inv platform.test         # pnpm lint + typecheck + unit tests
uv run inv platform.build-web    # pnpm build (standalone output the image copies)
"""

from pathlib import Path

from invoke import task

from tasks._utils import header, success

FRONTEND = Path(__file__).parent.parent / "platform" / "frontend"

# Where the Go process listens. Same value as the container's BACKEND_URL.
BACKEND_URL = "http://127.0.0.1:8090"


def _pnpm(c, args, pty=True, env=None):
    with c.cd(str(FRONTEND)):
        c.run(f"mise exec -- pnpm {args}", pty=pty, env=env or {})


@task
def run(c):
    """Run the platform (Next HMR on :3000), proxying to the Go API on :8090."""
    header(c, "Launching Kodama platform…")
    _pnpm(c, "install")
    _pnpm(c, "dev", env={"BACKEND_URL": BACKEND_URL})


@task
def analyze(c):
    """Lint the platform."""
    header(c, "Linting platform...")
    _pnpm(c, "lint")
    success(c, "Lint done.")


@task
def test(c):
    """Lint, typecheck and test the platform."""
    header(c, "Checking platform...")
    _pnpm(c, "lint")
    _pnpm(c, "typecheck")
    _pnpm(c, "test")
    success(c, "Platform checks passed.")


@task
def build_web(c):
    """Build the Next frontend (the standalone output the kodama-platform image copies)."""
    header(c, "Building platform (Next)...")
    _pnpm(c, "build")
    success(c, "Next build done.")
