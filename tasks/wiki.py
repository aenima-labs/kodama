"""Wiki management tasks.

uv run inv wiki.bootstrap --donor=donor-elias   # initialise wiki volume for a donor
uv run inv wiki.maintain --session=<uuid>        # trigger maintainer agent for a session
uv run inv queue.dlq                             # inspect dead-letter queues
"""

import shutil
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

COMPOSE_FILE = Path(__file__).parent.parent / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"
WIKI_STARTER = Path(__file__).parent.parent / "data" / "wiki-starter"


@task(
    help={
        "donor": "Donor slug (e.g. donor-elias)",
        "force": "Overwrite existing wiki (default: false)",
    }
)
def bootstrap(c, donor="donor-elias", force=False):
    """Initialise the wiki volume for a donor presence.

    Copies data/wiki-starter/<donor>/ into the Docker volume at /wikis/<donor>/,
    inserts the presence row into Postgres if missing, and triggers an initial index sweep.
    """
    check_prerequisites(["docker"])
    header(c, f"Bootstrapping wiki for {donor}...")

    starter = WIKI_STARTER / donor
    if not starter.exists():
        error(f"Starter wiki not found: {starter}")

    # Check if donor already exists in volume
    result = c.run(
        f"{COMPOSE} run --rm --no-deps pipeline-worker "
        f"sh -c 'test -d /wikis/{donor} && echo exists || echo missing'",
        hide=True, warn=True
    )
    already_exists = result.ok and "exists" in result.stdout.strip()

    if already_exists and not force:
        info(c, f"  Wiki for {donor} already exists. Use --force to overwrite.")
    else:
        if already_exists and force:
            info(c, f"  Removing existing wiki for {donor}...")
            c.run(
                f"{COMPOSE} run --rm --no-deps pipeline-worker "
                f"rm -rf /wikis/{donor}",
                hide=True
            )
        # Copy starter wiki into volume via a temporary container
        info(c, f"  Copying starter wiki to volume...")
        # Create the target directory
        c.run(
            f"{COMPOSE} run --rm --no-deps pipeline-worker "
            f"mkdir -p /wikis/{donor}",
            hide=True
        )
        # Use docker cp to copy files into the named volume via a temporary container
        result = c.run(
            f"{COMPOSE} run --rm --no-deps --detach pipeline-worker sleep 60",
            hide=True
        )
        container_id = result.stdout.strip()
        try:
            c.run(f"docker cp {starter}/. {container_id}:/wikis/{donor}/", hide=True)
        finally:
            c.run(f"docker stop {container_id}", hide=True, warn=True)

    # Insert presence row into Postgres if missing
    header(c, "Ensuring presence row exists in database...")
    _ensure_presence(c, donor)

    success(c, f"Wiki for {donor} is ready. The agent-worker will index it on next start.")


@task(
    help={"session": "Session UUID to process"}
)
def maintain(c, session):
    """Trigger the wiki maintainer agent for a completed session.

    Publishes a wiki.maintain.session message to NATS JetStream with MsgID
    deduplication. The pipeline-worker picks it up and runs the maintainer agent.
    """
    check_prerequisites(["docker"])
    if not session:
        error("--session is required")

    header(c, f"Publishing wiki.maintain.session for {session}...")

    # Publish via nats CLI inside a container, or via a small Go snippet
    # We use nats pub with JetStream via the nats container directly
    result = c.run(
        f"{COMPOSE} exec -T nats "
        f'nats pub --js "wiki.maintain.session" '
        f'--header "Nats-Msg-Id:session:{session}" '
        f'"{{\\"session_id\\":\\"{session}\\"}}"',
        warn=True, hide=True
    )
    if not result.ok:
        # nats CLI may not be available in the container image; fall back to python nats client
        _publish_via_python(c, session)

    success(c, f"Maintenance job queued for session {session}.")


@task
def dlq(c):
    """Inspect dead-letter queues for failed embedding and maintenance jobs."""
    check_prerequisites(["docker"])
    header(c, "Dead-letter queue contents...")

    # List messages on DLQ subjects via nats CLI
    for subject in ["embeddings.dlq.>", "wiki.maintain.dlq.>"]:
        info(c, f"\n  Subject: {subject}")
        c.run(
            f"{COMPOSE} exec -T nats nats sub --count=10 '{subject}'",
            warn=True
        )


# ---------------------------------------------------------------------------
# Internal helpers
# ---------------------------------------------------------------------------

def _ensure_presence(c, donor: str):
    """Insert donor + presence rows if missing."""
    import uuid as _uuid

    donor_id = str(_uuid.uuid5(_uuid.NAMESPACE_DNS, f"donor.{donor}"))
    user_id = str(_uuid.uuid5(_uuid.NAMESPACE_DNS, f"user.{donor}"))
    presence_id = str(_uuid.uuid5(_uuid.NAMESPACE_DNS, f"presence.{donor}"))

    # Display name from slug
    display_name = donor.replace("donor-", "").replace("-", " ").title()

    sql = f"""
    INSERT INTO users (id, display_name) VALUES ('{user_id}', '{display_name}')
    ON CONFLICT (id) DO NOTHING;

    INSERT INTO donors (id, user_id) VALUES ('{donor_id}', '{user_id}')
    ON CONFLICT (id) DO NOTHING;

    INSERT INTO presences (id, donor_id, display_name, slug)
    VALUES ('{presence_id}', '{donor_id}', '{display_name}', '{donor}')
    ON CONFLICT (id) DO NOTHING;

    UPDATE presences SET slug = '{donor}' WHERE id = '{presence_id}' AND slug IS NULL;
    """

    c.run(
        f"{COMPOSE} exec -T postgres psql -U kodama -d kodama -c \"{sql.strip()}\"",
        hide=True, warn=True
    )
    info(c, f"  Presence {presence_id} ({donor}) ensured.")


def _publish_via_python(c, session: str):
    """Fallback: publish via nats.py in the invoke venv."""
    try:
        import nats  # type: ignore
        import asyncio

        async def _pub():
            from tasks._config import load_config
            cfg = load_config()
            nc = await nats.connect(cfg.nats.url)
            js = nc.jetstream()
            await js.publish(
                "wiki.maintain.session",
                f'{{"session_id":"{session}"}}'.encode(),
                headers={"Nats-Msg-Id": f"session:{session}"},
            )
            await nc.drain()

        asyncio.run(_pub())
    except ImportError:
        error("Could not publish: nats CLI not available and nats.py not installed.")
