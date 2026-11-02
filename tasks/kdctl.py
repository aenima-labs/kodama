"""Install the operator CLI next to Homebrew's other binaries.

uv run inv kdctl.install
"""

import shlex
import shutil
import subprocess
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, success

REPO = Path(__file__).parent.parent
BACKEND = REPO / "backend"


def _bindir() -> Path:
    brew = shutil.which("brew")
    if brew:
        out = subprocess.run([brew, "--prefix"], capture_output=True, text=True, check=False)
        prefix = out.stdout.strip()
        if out.returncode == 0 and prefix:
            return Path(prefix) / "bin"
    return Path("/usr/local/bin")


@task
def install(c):
    """Build kdctl and copy it onto the Homebrew bin path."""
    check_prerequisites(["go"])
    dest_dir = _bindir()
    if not dest_dir.is_dir():
        error(f"{dest_dir} does not exist")
    dest = dest_dir / "kdctl"
    header(c, f"Installing kdctl to {dest}...")
    with c.cd(str(BACKEND)):
        c.run(f"go build -trimpath -o {shlex.quote(str(dest))} ./cmd/kdctl")
    dest.chmod(0o755)
    success(c, f"kdctl is on PATH at {dest}. Sign in with: kdctl login --env dev")
