"""Dev stack lifecycle tasks.

uv run inv dev.setup       # bootstrap a fresh clone (hooks + submodules) — run first
uv run inv dev.up          # start the laptop stack (postgres, livekit, audio, kodama) + host mDNS beacon
uv run inv dev.down        # stop all docker services + the host mDNS beacon
uv run inv dev.reset       # wipe data volumes, restart with a clean state
uv run inv dev.logs        # tail logs for all (or one) service
uv run inv dev.shell       # exec a shell into a container
uv run inv dev.beacon      # run the host mDNS beacon in the foreground (its own terminal)
uv run inv dev.status      # show who owns the dev stack right now

The stack (compose project, host ports, volumes) is machine-global — see
tasks/_devstack.py and the shared-dev-stack rule. `dev.up`/`down`/`reset` guard
against clobbering another worktree's running stack; pass --force to override.
"""

import os
import signal
import subprocess
from pathlib import Path

from invoke import task

from tasks import _devstack
from tasks._utils import check_prerequisites, error, header, info, success

COMPOSE_FILE = Path(__file__).parent.parent / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"
BACKEND = Path(__file__).parent.parent / "backend"
DISCOVERYD_PID_FILE = Path(__file__).parent.parent / ".dev-discoveryd.pid"
DISCOVERYD_LOG_FILE = Path(__file__).parent.parent / ".dev-discoveryd.log"

PREREQS = ["docker", "go", "flutter", "uv", "ollama"]


def _start_discoveryd() -> None:
    """Start `backend/cmd/discoveryd` detached on the host and remember its pid.

    The `kodama` container embeds its own mDNS beacon (see
    `backend/cmd/kodama/main.go`), but Docker Desktop for macOS runs
    containers inside a Linux VM — multicast never reaches the Mac's LAN
    interface from there, so a phone on the same Wi-Fi can never discover a
    beacon running only inside the container. `discoveryd` is the same
    beacon built as a standalone binary meant to run directly on the host
    instead (see its own header comment for why).
    """
    _stop_discoveryd()
    log_handle = open(DISCOVERYD_LOG_FILE, "w")
    proc = subprocess.Popen(
        ["go", "run", "./cmd/discoveryd"],
        cwd=str(BACKEND),
        stdout=log_handle,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    )
    DISCOVERYD_PID_FILE.write_text(str(proc.pid))


def _stop_discoveryd() -> None:
    if DISCOVERYD_PID_FILE.exists():
        try:
            pid = int(DISCOVERYD_PID_FILE.read_text().strip())
        except ValueError:
            pid = None
        if pid:
            _kill_pid(pid)
        DISCOVERYD_PID_FILE.unlink(missing_ok=True)
    _reap_orphan_discoveryd()


def _kill_pid(pid: int) -> None:
    """SIGTERM the process group first (`go run` + compiled discoveryd)."""
    try:
        os.killpg(pid, signal.SIGTERM)
        return
    except (ProcessLookupError, PermissionError, OSError):
        pass
    try:
        os.kill(pid, signal.SIGTERM)
    except (ProcessLookupError, PermissionError, OSError):
        pass


def _reap_orphan_discoveryd() -> None:
    """Kill leftover `discoveryd` binaries whose parent `go run` already died.

    Stopping only the recorded pid leaked beacons that keep advertising
    stale hostnames (e.g. `host.local.local`) and confuse iOS mDNS.
    """
    try:
        out = subprocess.check_output(["pgrep", "-x", "discoveryd"], text=True)
    except (subprocess.CalledProcessError, FileNotFoundError):
        return
    for raw in out.split():
        try:
            pid = int(raw)
        except ValueError:
            continue
        try:
            os.kill(pid, signal.SIGTERM)
        except (ProcessLookupError, PermissionError, OSError):
            continue


def _containers_running(c) -> bool:
    result = c.run(f"{COMPOSE} ps -q", hide=True, warn=True)
    return bool(result and result.stdout.strip())


def _guard_stack_ownership(c, force: bool, action: str) -> None:
    """Abort unless this worktree owns the stack, containers are actually
    down already, or the caller passed --force.
    """
    owner = _devstack.is_owned_by_other(_containers_running(c))
    if owner and not force:
        error(
            f"Dev stack is owned by another {_devstack.describe(owner)}.\n"
            f"Run 'uv run inv dev.status' to check, or pass --force to {action} anyway."
        )


@task
def setup(c):
    """Bootstrap a fresh clone: install git hooks and initialise submodules.

    The pre-commit hook (.githooks/pre-commit) runs CI's cheap checks on the
    staged files: spelling, go vet, the platform's eslint and tsc, flutter analyze.

    Run once after cloning:
        uv run inv dev.setup
    """
    header(c, "Installing git hooks...")
    c.run("git config core.hooksPath .githooks")
    header(c, "Initialising submodules...")
    c.run("git submodule update --init")
    success(c, "Repo ready. Run 'uv run inv dev.up' to start the stack.")


@task(
    help={"force": "Take over the stack even if another worktree currently owns it"},
)
def up(c, force=False):
    """Start the laptop stack (livekit, audio, kodama) plus the
    host mDNS discovery beacon.

    This is Docker Compose on the Mac with local models (Ollama / Whisper /
    Piper). It is not GCP-dev and not `donor.run --hosted`.

    The backend uses embedded SQLite — no separate database service needed.
    NATS JetStream is embedded inside the kodama container.
    Ollama is expected to already be running on the host (see llm.pull).

    Refuses to take over a stack another worktree already owns — pass
    --force to override (see tasks/_devstack.py).
    """
    check_prerequisites(["docker", "go"])
    _guard_stack_ownership(c, force, "start")

    other_beacon = _devstack.other_beacon_alive()
    if other_beacon and not force:
        error(
            f"Host mDNS beacon is already running from another {_devstack.describe(other_beacon)}.\n"
            "Pass --force to start a second one anyway (not recommended)."
        )

    header(c, "Starting docker services...")
    c.run(f"{COMPOSE} up -d --build --remove-orphans", pty=True)
    _devstack.acquire()

    header(c, "Starting mDNS discovery beacon on the host...")
    _start_discoveryd()
    pid = int(DISCOVERYD_PID_FILE.read_text().strip()) if DISCOVERYD_PID_FILE.exists() else None
    _devstack.update_beacon_pid(pid)
    info(c, "  discoveryd running detached (logs: .dev-discoveryd.log).")
    info(c, "  It has to run on the host, not in Docker — see dev.beacon's docstring.")

    success(c, "Dev stack ready. Run 'uv run inv dev.logs' to tail logs.")


@task(
    help={"force": "Stop the stack even if another worktree currently owns it"},
)
def down(c, force=False):
    """Stop the local development stack and the host mDNS beacon.

    Refuses to stop a stack another worktree owns — pass --force to override.
    """
    check_prerequisites(["docker"])
    _guard_stack_ownership(c, force, "stop")
    header(c, "Stopping docker services...")
    c.run(f"{COMPOSE} down", pty=True)
    _stop_discoveryd()
    _devstack.release()
    success(c, "Done.")


@task(
    help={"force": "Wipe shared volumes even though a dev-stack lock is recorded"},
)
def reset(c, force=False):
    """Wipe data volumes (SQLite DB + NATS) and restart with a clean state.

    This destroys volumes shared by every worktree on this machine, so it
    requires --force whenever any dev-stack lock is recorded at all — even
    one owned by this worktree — since other worktrees may depend on that
    data surviving.
    """
    check_prerequisites(["docker"])
    owner = _devstack.read_owner()
    if owner and not force:
        error(
            f"A dev-stack lock is recorded ({_devstack.describe(owner)}).\n"
            "dev.reset destroys shared volumes used by every worktree — pass --force to proceed."
        )
    header(c, "Stopping services and removing data volumes...")
    c.run(f"{COMPOSE} down -v", pty=True)
    _stop_discoveryd()
    _devstack.release()
    up(c, force=force)
    success(c, "Dev stack reset.")


@task
def status(c):
    """Show docker compose service status plus who owns the dev stack."""
    check_prerequisites(["docker"])
    header(c, "Docker services:")
    c.run(f"{COMPOSE} ps", pty=True)

    header(c, "Dev-stack lock:")
    owner = _devstack.read_owner()
    if owner is None:
        info(c, "  No lock recorded — stack is free (or was never started via dev.up).")
        return
    mine = _devstack.is_own_lock(owner)
    info(c, f"  Owner: {_devstack.describe(owner)}{' (this worktree)' if mine else ''}")
    beacon_alive = _devstack.is_pid_alive(owner.get("beacon_pid"))
    info(c, f"  Beacon pid {owner.get('beacon_pid')}: {'alive' if beacon_alive else 'not running'}")


@task(
    help={
        "service": "Container name to tail (default: all services)",
        "tail": "Number of lines to show (default: 50)",
    },
)
def logs(c, service="", tail=50):
    """Tail logs for one or all services.

    Usage:
        uv run inv dev.logs
        uv run inv dev.logs --service=api
    """
    check_prerequisites(["docker"])
    svc = service or ""
    c.run(f"{COMPOSE} logs --tail={tail} -f {svc}", pty=True)


@task(
    help={"service": "Container name to exec into"},
)
def shell(c, service):
    """Open an interactive shell inside a docker compose container.

    Usage:
        uv run inv dev.shell --service=postgres
    """
    check_prerequisites(["docker"])
    c.run(f"{COMPOSE} exec {service} /bin/sh", pty=True)


@task
def beacon(c):
    """Run the standalone mDNS discovery beacon (backend/cmd/discoveryd) on
    the host, in the foreground.

    'uv run inv dev.up' already starts this detached automatically — reach
    for this task instead when you want it in its own terminal (e.g. to
    watch its logs live, or because dev.up's docker containers are running
    separately, e.g. on a different machine, from where you want the beacon
    itself to run).

    Docker Desktop for macOS runs containers inside a Linux VM, so mDNS
    multicast from the `kodama` container's embedded beacon never reaches
    the Mac's LAN interface — this standalone binary is the fix, and it must
    run directly on the host, never inside a container.

    Usage:
        uv run inv dev.beacon
    """
    check_prerequisites(["go"])
    header(c, "Starting discoveryd on-host (foreground)...")
    info(c, "  Advertises _kodama._tcp so devices on the LAN can find the API.")
    info(c, "  Press Ctrl-C to stop.")
    with c.cd(str(BACKEND)):
        c.run("go run ./cmd/discoveryd", pty=True)


# (SQLite schema is applied automatically by OpenSQLite on first start — no migrations needed)
