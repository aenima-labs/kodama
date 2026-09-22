"""Kodama platform desk (admin/frontend/) — the operator Next.js app.

uv run inv admin.run          # pnpm dev on :3000, rewrites to kodama-platform :8090
# Desk evals: gears docker-compose.job.yml + platform.eval_runner=http in local.yaml
uv run inv admin.analyze      # pnpm lint
uv run inv admin.test         # pnpm lint + typecheck
uv run inv admin.build-web    # pnpm build for the Next image
"""

from pathlib import Path

from invoke import task

from tasks._utils import header, success

FRONTEND = Path(__file__).parent.parent / "admin" / "frontend"


def _pnpm(c, args, pty=True):
    with c.cd(str(FRONTEND)):
        c.run(f"mise exec -- pnpm {args}", pty=pty)


@task
def run(c):
    """Run the platform desk (Next HMR on :3000)."""
    header(c, "Launching Kodama platform desk…")
    _pnpm(c, "install")
    _pnpm(c, "dev")


@task
def analyze(c):
    """Lint the desk."""
    header(c, "Linting platform desk...")
    _pnpm(c, "lint")
    success(c, "Lint done.")


@task
def test(c):
    """Lint and typecheck the desk."""
    header(c, "Checking platform desk...")
    _pnpm(c, "lint")
    _pnpm(c, "typecheck")
    _pnpm(c, "test")
    success(c, "Desk checks passed.")


@task
def build_web(c):
    """Build the Next desk for the kodama-admin image."""
    header(c, "Building platform desk (Next)...")
    _pnpm(c, "build")
    success(c, "Next build done.")
