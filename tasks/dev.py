"""Dev stack lifecycle tasks.

uv run inv dev.setup       # bootstrap a fresh clone (hooks + submodules) — run first
uv run inv dev.up          # start all docker services (postgres, livekit, audio, kodama) + host mDNS beacon
uv run inv dev.down        # stop all docker services + the host mDNS beacon
uv run inv dev.reset       # wipe data volumes, restart with a clean state
uv run inv dev.logs        # tail logs for all (or one) service
uv run inv dev.shell       # exec a shell into a container
uv run inv dev.beacon      # run the host mDNS beacon in the foreground (its own terminal)
"""

import os
import signal
import subprocess
from pathlib import Path

from invoke import task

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
    if not DISCOVERYD_PID_FILE.exists():
        return
    try:
        pid = int(DISCOVERYD_PID_FILE.read_text().strip())
        os.kill(pid, signal.SIGTERM)
    except (ValueError, ProcessLookupError):
        pass
    DISCOVERYD_PID_FILE.unlink(missing_ok=True)


@task
def setup(c):
    """Bootstrap a fresh clone: install git hooks and initialise submodules.

    Run once after cloning:
        uv run inv dev.setup
    """
    header(c, "Installing git hooks...")
    c.run("git config core.hooksPath .githooks")
    header(c, "Initialising submodules...")
    c.run("git submodule update --init")
    success(c, "Repo ready. Run 'uv run inv dev.up' to start the stack.")


@task
def up(c):
    """Start the local development stack (livekit, audio, kodama) plus the
    host mDNS discovery beacon.

    The backend uses embedded SQLite — no separate database service needed.
    NATS JetStream is embedded inside the kodama container.
    Ollama is expected to already be running on the host (see llm.pull).
    """
    check_prerequisites(["docker", "go"])
    header(c, "Starting docker services...")
    c.run(f"{COMPOSE} up -d --build --remove-orphans", pty=True)

    header(c, "Starting mDNS discovery beacon on the host...")
    _start_discoveryd()
    info(c, "  discoveryd running detached (logs: .dev-discoveryd.log).")
    info(c, "  It has to run on the host, not in Docker — see dev.beacon's docstring.")

    success(c, "Dev stack ready. Run 'uv run inv dev.logs' to tail logs.")


@task
def down(c):
    """Stop the local development stack and the host mDNS beacon."""
    check_prerequisites(["docker"])
    header(c, "Stopping docker services...")
    c.run(f"{COMPOSE} down", pty=True)
    _stop_discoveryd()
    success(c, "Done.")


@task
def reset(c):
    """Wipe data volumes (SQLite DB + NATS) and restart with a clean state."""
    check_prerequisites(["docker"])
    header(c, "Stopping services and removing data volumes...")
    c.run(f"{COMPOSE} down -v", pty=True)
    up(c)
    success(c, "Dev stack reset.")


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
