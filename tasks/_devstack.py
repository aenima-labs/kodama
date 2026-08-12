"""Dev-stack ownership lock — shared across all worktrees via the common `.git` dir.

`infra/docker-compose.yml` pins a single compose project name, fixed host ports,
and named volumes, so only one worktree can safely own the stack at a time on a
given machine (see the `shared-dev-stack` rule). This module tracks who currently
owns it, using a lock file written next to the shared `.git` internals — every
worktree resolves `git rev-parse --git-common-dir` to the same path, so the lock
is automatically visible to all of them without any extra configuration.
"""

import json
import os
import subprocess
import time
from pathlib import Path

LOCK_FILENAME = "kodama-devstack-owner.json"


def _git(*args: str) -> str:
    return subprocess.check_output(["git", *args], text=True).strip()


def git_common_dir() -> Path:
    """Absolute path to the `.git` dir shared by every worktree of this repo."""
    raw = _git("rev-parse", "--git-common-dir")
    path = Path(raw)
    return path if path.is_absolute() else Path.cwd() / path


def current_worktree() -> Path:
    return Path(_git("rev-parse", "--show-toplevel")).resolve()


def current_branch() -> str:
    return _git("rev-parse", "--abbrev-ref", "HEAD")


def lock_path() -> Path:
    return git_common_dir() / LOCK_FILENAME


def read_owner() -> dict | None:
    """Return the recorded lock owner, or None if there is no valid lock."""
    path = lock_path()
    if not path.exists():
        return None
    try:
        return json.loads(path.read_text())
    except (json.JSONDecodeError, OSError):
        return None


def is_pid_alive(pid: int | None) -> bool:
    if not pid:
        return False
    try:
        os.kill(pid, 0)
    except OSError:
        return False
    return True


def is_own_lock(owner: dict) -> bool:
    return Path(owner.get("worktree", "")) == current_worktree()


def is_owned_by_other(containers_running: bool) -> dict | None:
    """Return the owner dict if the stack is owned by a different worktree and
    actually appears to be running there. Returns None if the lock is free,
    stale (no containers actually running), or belongs to this worktree.
    """
    owner = read_owner()
    if owner is None or is_own_lock(owner) or not containers_running:
        return None
    return owner


def other_beacon_alive() -> dict | None:
    """Return the owner dict if a different worktree's host mDNS beacon is
    still alive, so a second one is never started concurrently.
    """
    owner = read_owner()
    if owner is None or is_own_lock(owner):
        return None
    return owner if is_pid_alive(owner.get("beacon_pid")) else None


def acquire(beacon_pid: int | None = None) -> None:
    owner = {
        "worktree": str(current_worktree()),
        "branch": current_branch(),
        "beacon_pid": beacon_pid,
        "started_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
    }
    lock_path().write_text(json.dumps(owner, indent=2))


def update_beacon_pid(pid: int | None) -> None:
    owner = read_owner() or {}
    owner["beacon_pid"] = pid
    lock_path().write_text(json.dumps(owner, indent=2))


def release() -> None:
    """Remove the lock, but only if it belongs to this worktree."""
    owner = read_owner()
    if owner and is_own_lock(owner):
        lock_path().unlink(missing_ok=True)


def describe(owner: dict) -> str:
    return (
        f"worktree {owner.get('worktree', '?')} "
        f"(branch {owner.get('branch', '?')}, started {owner.get('started_at', '?')})"
    )
