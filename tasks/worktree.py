"""Git worktree lifecycle tasks — create and manage sibling worktrees for
running multiple agents/branches in parallel against the same repo.

uv run inv worktree.add --name=hotfix              # new ../kodama-hotfix worktree, bootstrapped
uv run inv worktree.add --name=hotfix --base=main   # ...forked from a specific base branch
uv run inv worktree.list                            # list worktrees, flag the dev-stack owner
uv run inv worktree.remove --name=hotfix            # remove a worktree (refuses if dirty/active)

See the worktree-git-safety and shared-dev-stack rules for why this matters:
worktrees share one .git (branches, stash stack, submodules) and one docker
dev stack (fixed ports/volumes, see tasks/_devstack.py).
"""

import shutil
from pathlib import Path

from invoke import task

from tasks import _devstack
from tasks._utils import error, header, info, success

PROJECT_PREFIX = "kodama"

# Gitignored local files a fresh worktree needs copied in, since git worktrees
# only ever contain tracked content.
LOCAL_FILES_TO_COPY = (".secrets", "config/secrets.yaml")


def _sibling_path(name: str) -> Path:
    repo_root = _devstack.current_worktree()
    return repo_root.parent / f"{PROJECT_PREFIX}-{name}"


@task(
    help={
        "name": "Worktree slug, e.g. 'hotfix' creates ../kodama-hotfix",
        "base": "Branch to fork the new branch from (default: main)",
        "branch": "New branch name (default: same as name)",
    },
)
def add(c, name, base="main", branch=None):
    """Create a new sibling worktree on a fresh branch, fully bootstrapped.

    Fetches origin/<base>, creates ../kodama-<name> on a new branch off it,
    runs the same bootstrap a fresh clone needs (submodules, uv sync), and
    copies gitignored local secrets so the new worktree works immediately.
    """
    branch_name = branch or name
    target = _sibling_path(name)
    if target.exists():
        error(f"{target} already exists.")

    repo_root = _devstack.current_worktree()

    header(c, f"Fetching origin/{base}...")
    c.run(f"git fetch origin {base}", pty=True)

    header(c, f"Creating worktree {target} on branch {branch_name}...")
    c.run(f"git worktree add -b {branch_name} {target} origin/{base}", pty=True)

    header(c, "Bootstrapping submodules...")
    c.run(f"git -C {target} submodule update --init", pty=True)

    header(c, "Syncing Python environment...")
    with c.cd(str(target)):
        c.run("uv sync", pty=True)

    header(c, "Copying local secrets (gitignored, not tracked by git)...")
    for rel in LOCAL_FILES_TO_COPY:
        src = repo_root / rel
        dst = target / rel
        if not src.exists():
            continue
        dst.parent.mkdir(parents=True, exist_ok=True)
        if src.is_dir():
            shutil.copytree(src, dst, dirs_exist_ok=True)
        else:
            shutil.copy2(src, dst)
        info(c, f"  copied {rel}")

    success(
        c,
        f"{target} ready on branch {branch_name}. "
        "cd there and run 'uv run inv dev.status' before touching the dev stack.",
    )


@task(name="list")
def list_worktrees(c):
    """List all worktrees, annotating which one currently owns the dev stack."""
    header(c, "Worktrees:")
    result = c.run("git worktree list", hide=True, warn=True)
    owner = _devstack.read_owner()
    owner_path = Path(owner["worktree"]).resolve() if owner else None
    for line in (result.stdout if result else "").splitlines():
        path_str = line.split()[0]
        marker = "  <- owns dev stack" if owner_path and Path(path_str).resolve() == owner_path else ""
        info(c, f"{line}{marker}")


@task(
    help={
        "name": "Worktree slug to remove, e.g. 'hotfix' removes ../kodama-hotfix",
        "force": "Remove even if the worktree has local changes or owns the running dev stack",
    },
)
def remove(c, name, force=False):
    """Remove a sibling worktree created by worktree.add.

    Refuses if the worktree has uncommitted changes, or currently owns the
    running dev stack — pass --force to override either check.
    """
    target = _sibling_path(name)
    if not target.exists():
        error(f"No worktree found at {target}")

    status_result = c.run(f"git -C {target} status --porcelain", hide=True, warn=True)
    if status_result and status_result.stdout.strip() and not force:
        error(f"{target} has uncommitted changes — commit or stash to a branch first, or pass --force.")

    owner = _devstack.read_owner()
    if owner and Path(owner["worktree"]).resolve() == target.resolve():
        from tasks import dev as dev_mod

        if dev_mod._containers_running(c) and not force:
            error(f"{target} currently owns the running dev stack — run 'uv run inv dev.down' first, or pass --force.")

    header(c, f"Removing worktree {target}...")
    c.run(f"git worktree remove {'--force' if force else ''} {target}".strip(), pty=True)
    success(c, f"Removed {target}. Run 'git worktree prune' if git still lists it.")
