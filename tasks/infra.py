"""Infrastructure / docker-compose helper tasks.

These are lower-level than dev.* (which wraps them with migration logic).
Use dev.up / dev.down for normal development; use infra.* for
finer-grained control when debugging a specific service.

Current services: postgres, livekit, audio, kodama
Removed (consolidated): nats (embedded in kodama), minio, whisper, piper
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, success

COMPOSE_FILE = Path(__file__).parent.parent / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"


@task(
    help={"service": "Start only this service (default: all)"},
)
def start(c, service=""):
    """Start one or all docker compose services (no migrations)."""
    check_prerequisites(["docker"])
    header(c, f"Starting {'all services' if not service else service}...")
    c.run(f"{COMPOSE} up -d {service}", pty=True)
    success(c, "Started.")


@task(
    help={"service": "Stop only this service (default: all)"},
)
def stop(c, service=""):
    """Stop one or all docker compose services."""
    check_prerequisites(["docker"])
    c.run(f"{COMPOSE} stop {service}", pty=True)
    success(c, "Stopped.")


@task
def ps(c):
    """Show docker compose service status."""
    check_prerequisites(["docker"])
    c.run(f"{COMPOSE} ps", pty=True)


@task(
    help={"service": "Rebuild only this service image (default: all)"},
)
def build_images(c, service=""):
    """Build (or rebuild) docker images without starting them."""
    check_prerequisites(["docker"])
    header(c, f"Building {'all images' if not service else service}...")
    c.run(f"{COMPOSE} build {service}", pty=True)
    success(c, "Images built.")
