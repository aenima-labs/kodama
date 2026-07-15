"""Dev stack lifecycle tasks.

uv run inv dev.setup       # bootstrap a fresh clone (hooks + submodules) — run first
uv run inv dev.up          # start all docker services (postgres, livekit, audio, kodama) + run db migrations
uv run inv dev.down        # stop all docker services
uv run inv dev.reset       # wipe data volumes, restart with a clean state
uv run inv dev.logs        # tail logs for all (or one) service
uv run inv dev.shell       # exec a shell into a container
uv run inv dev.beacon      # (deprecated) mDNS beacon now runs inside the kodama binary
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

COMPOSE_FILE = Path(__file__).parent.parent / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"
BACKEND = Path(__file__).parent.parent / "backend"

PREREQS = ["docker", "go", "flutter", "uv", "ollama"]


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
    """Start the local development stack (livekit, audio, kodama).

    The backend uses embedded SQLite — no separate database service needed.
    NATS JetStream is embedded inside the kodama container.
    Ollama is expected to already be running on the host (see llm.pull).
    """
    check_prerequisites(["docker"])
    header(c, "Starting docker services...")
    c.run(f"{COMPOSE} up -d --build --remove-orphans", pty=True)

    success(c, "Dev stack ready. Run 'uv run inv dev.logs' to tail logs.")


@task
def down(c):
    """Stop the local development stack."""
    check_prerequisites(["docker"])
    header(c, "Stopping docker services...")
    c.run(f"{COMPOSE} down", pty=True)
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
    """(Deprecated) The mDNS beacon now runs inside the kodama binary automatically.

    This task is kept for backward compatibility when running the backend
    directly on the host (outside Docker) via 'go run ./cmd/kodama'.

    Usage:
        uv run inv dev.beacon   # only needed for on-host development
    """
    check_prerequisites(["go"])
    header(c, "Starting kodama on-host (with embedded mDNS beacon)...")
    info(c, "  The binary embeds the mDNS beacon — no separate discoveryd needed.")
    info(c, "  Press Ctrl-C to stop.")
    with c.cd(str(BACKEND)):
        c.run("go run ./cmd/kodama", pty=True)


# (SQLite schema is applied automatically by OpenSQLite on first start — no migrations needed)
