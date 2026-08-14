"""Wiki management tasks.

uv run inv wiki.bootstrap --donor=donor-elias   # initialise wiki volume for a donor
uv run inv wiki.maintain --session=<uuid>        # trigger maintainer agent for a session
uv run inv queue.dlq                             # inspect dead-letter queues
"""

import json
import urllib.error
import urllib.request
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

COMPOSE_FILE = Path(__file__).parent.parent / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"
WIKI_STARTER = Path(__file__).parent.parent / "data" / "wiki-starter"
API_BASE = "http://127.0.0.1:8080"
DONOR_TOKEN = "dev-donor-token"


@task(
    help={
        "donor": "Donor slug (e.g. donor-elias)",
        "force": "Overwrite existing wiki (default: false)",
    }
)
def bootstrap(c, donor="donor-elias", force=False):
    """Initialise the wiki volume for a donor presence.

    Copies data/wiki-starter/<donor>/ into the Docker volume at /wikis/<donor>/,
    ensures the presence row exists via the API, and restarts kodama so the
    wiki indexer sweeps the new files.
    """
    check_prerequisites(["docker"])
    header(c, f"Bootstrapping wiki for {donor}...")

    starter = WIKI_STARTER / donor
    if not starter.exists():
        error(f"Starter wiki not found: {starter}")

    _require_kodama(c)

    # Presence first (API scaffolds an empty skeleton), then overlay starter.
    header(c, "Ensuring presence row exists...")
    _ensure_presence(c, donor)

    # Check if donor wiki already has starter content (heuristic: events dir).
    result = c.run(
        f"{COMPOSE} exec -T kodama sh -c "
        f"'test -d /wikis/{donor}/wiki/events && "
        f"ls /wikis/{donor}/wiki/events/*.md >/dev/null 2>&1 && echo exists || echo missing'",
        hide=True,
        warn=True,
    )
    already_exists = result.ok and "exists" in (result.stdout or "")

    if already_exists and not force:
        info(c, f"  Wiki for {donor} already has content. Use --force to overwrite.")
    else:
        if already_exists and force:
            info(c, f"  Removing existing wiki for {donor}...")
            c.run(
                f"{COMPOSE} exec -T kodama rm -rf /wikis/{donor}",
                hide=True,
            )
            c.run(
                f"{COMPOSE} exec -T kodama mkdir -p /wikis/{donor}",
                hide=True,
            )
        info(c, "  Copying starter wiki to volume...")
        c.run(
            f"{COMPOSE} exec -T kodama mkdir -p /wikis/{donor}",
            hide=True,
        )
        # docker compose cp uses the service name; trailing /. copies contents.
        c.run(
            f"{COMPOSE} cp {starter}/. kodama:/wikis/{donor}/",
            hide=True,
        )

    # docker cp does not reliably fire inotify; restart so indexer fullSweep runs.
    header(c, "Restarting kodama to reindex wiki...")
    c.run(f"{COMPOSE} restart kodama", hide=True)
    info(c, "  Waiting for API...")
    _wait_api(c)

    success(c, f"Wiki for {donor} is ready.")


@task(help={"session": "Session UUID to process"})
def maintain(c, session):
    """Trigger the wiki maintainer agent for a completed session.

    Publishes a wiki.maintain.session message to NATS JetStream with MsgID
    deduplication. The pipeline worker inside kodama picks it up.
    """
    check_prerequisites(["docker"])
    if not session:
        error("--session is required")

    header(c, f"Publishing wiki.maintain.session for {session}...")
    _publish_via_python(c, session)
    success(c, f"Maintenance job queued for session {session}.")


@task
def dlq(c):
    """Inspect dead-letter queues for failed embedding and maintenance jobs."""
    check_prerequisites(["docker"])
    header(c, "Dead-letter queue contents...")
    info(
        c,
        "  NATS is embedded in kodama — use nats CLI against localhost:4222 "
        "or inspect via JetStream tooling. Container `nats` was removed.",
    )
    for subject in ["embeddings.dlq.>", "wiki.maintain.dlq.>"]:
        info(c, f"\n  Subject: {subject}")
        c.run(
            f"nats sub --count=10 '{subject}'",
            warn=True,
        )


# ---------------------------------------------------------------------------
# Internal helpers
# ---------------------------------------------------------------------------


def _require_kodama(c):
    result = c.run(
        f"{COMPOSE} ps --status running --services",
        hide=True,
        warn=True,
    )
    services = (result.stdout or "").split()
    if "kodama" not in services:
        error("kodama is not running. Start the stack: uv run inv dev.up")


def _ensure_presence(c, donor: str):
    """Create the presence via API if missing (idempotent)."""
    display_name = donor.replace("donor-", "").replace("-", " ").title()

    # Fast path: already listed.
    try:
        with urllib.request.urlopen(f"{API_BASE}/v1/presences", timeout=10) as resp:
            existing = json.loads(resp.read().decode())
            if any(p.get("Slug") == donor or p.get("slug") == donor for p in existing):
                info(c, f"  Presence {donor} already exists.")
                return
    except Exception:
        pass

    try:
        req = urllib.request.Request(
            f"{API_BASE}/v1/presences",
            data=json.dumps(
                {"slug": donor, "display_name": display_name}
            ).encode(),
            headers={
                "Authorization": f"Bearer {DONOR_TOKEN}",
                "Content-Type": "application/json",
            },
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=10) as resp:
            body = json.loads(resp.read().decode())
            info(c, f"  Created presence {body.get('id')} ({donor}).")
            return
    except urllib.error.HTTPError as e:
        body = e.read().decode()
        if e.code == 409 or "unique" in body.lower():
            info(c, f"  Presence {donor} already exists.")
            return
        error(f"POST /v1/presences failed: HTTP {e.code}: {body}")
    except urllib.error.URLError as e:
        error(
            f"API not reachable at {API_BASE}: {e.reason}. "
            "Is kodama healthy? Check: uv run inv dev.logs --service=kodama"
        )


def _wait_api(c, attempts: int = 30):
    import time

    for _ in range(attempts):
        try:
            with urllib.request.urlopen(f"{API_BASE}/v1/presences", timeout=2) as resp:
                if resp.status == 200:
                    return
        except Exception:
            time.sleep(1)
    error(f"API did not become ready at {API_BASE} after restart")


def _publish_via_python(c, session: str):
    """Publish via nats.py in the invoke venv."""
    try:
        import asyncio

        import nats  # type: ignore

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
        error(
            "Could not publish: nats.py not installed. "
            "Install with: uv add nats-py  (or use a NATS client against localhost:4222)."
        )
