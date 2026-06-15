"""Dev stack lifecycle tasks.

uv run inv dev.setup       # bootstrap a fresh clone (hooks + submodules) — run first
uv run inv dev.up          # start all docker services + run db migrations
uv run inv dev.down        # stop all docker services
uv run inv dev.reset       # wipe postgres + minio data, re-run migrations
uv run inv dev.logs        # tail logs for all (or one) service
uv run inv dev.shell       # exec a shell into a container
uv run inv dev.beacon      # start the mDNS beacon (foreground) so mobile apps can discover the backend
"""

import time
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
    """Start the local development stack (postgres, nats, minio, livekit, whisper, piper).

    Also waits for postgres to be healthy and applies DB migrations.
    Ollama is expected to already be running on the host (see llm.pull).
    """
    check_prerequisites(["docker"])
    header(c, "Starting docker services...")
    c.run(f"{COMPOSE} up -d --remove-orphans", pty=True)

    header(c, "Waiting for postgres to be healthy...")
    for _ in range(30):
        result = c.run(
            f"{COMPOSE} exec -T postgres pg_isready -U kodama -d kodama",
            warn=True, hide=True,
        )
        if result.ok:
            break
        time.sleep(2)
    else:
        error("Postgres did not become healthy within 60 s")

    header(c, "Running DB migrations...")
    _run_migrations(c)

    success(c, "Dev stack ready.")


@task
def down(c):
    """Stop the local development stack."""
    check_prerequisites(["docker"])
    header(c, "Stopping docker services...")
    c.run(f"{COMPOSE} down", pty=True)
    success(c, "Done.")


@task
def reset(c):
    """Wipe postgres + minio data volumes and restart with a clean state."""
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
    """Start the mDNS beacon so mobile apps can discover the backend on the LAN.

    Run this in its own terminal while 'dev.up' is running.  The beacon
    advertises _kodama._tcp over Bonjour so the donor app finds the backend
    host without a hardcoded IP address.

    Usage:
        uv run inv dev.beacon
    """
    check_prerequisites(["go"])
    header(c, "Starting mDNS beacon...")
    info(c, "  Advertising _kodama._tcp on the local network.")
    info(c, "  Press Ctrl-C to stop.")
    with c.cd(str(BACKEND)):
        c.run("go run ./cmd/discoveryd", pty=True)


# ---------------------------------------------------------------------------
# Internal helpers
# ---------------------------------------------------------------------------

def _run_migrations(c):
    """Apply all SQL migrations in backend/db/schema/ against the local DB."""
    from tasks._config import load_config
    cfg = load_config()
    schema_dir = Path(__file__).parent.parent / "backend" / "db" / "schema"
    if not schema_dir.exists():
        info(c, f"  No schema dir found at {schema_dir} — skipping migrations")
        return
    for sql_file in sorted(schema_dir.glob("*.sql")):
        info(c, f"  Applying {sql_file.name}...")
        c.run(
            f'docker compose -f {COMPOSE_FILE} exec -T postgres '
            f'psql -U kodama -d kodama -f /dev/stdin < {sql_file}',
            warn=True,
        )
