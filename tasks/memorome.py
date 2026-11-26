"""Memorome management tasks.

uv run inv memorome.bootstrap --donor=donor-elias
uv run inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house
uv run inv memorome.bootstrap --donor=donor-aina   # synthetic demo presence (docs/16-demo.md)
uv run inv memorome.maintain --session=<uuid>
"""

import json
import os
import urllib.error
import urllib.request

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

DEFAULT_API = "http://127.0.0.1:8080"
DEFAULT_EVAL_TOKEN = "dev-eval-token"


@task(
    help={
        "donor": "Fixture slug (donor-elias, donor-aina, slush-aina); aina-full is seeded with kdctl memorome import",
        "force": "Overwrite an already-seeded memorome",
        "url": "kodama-api origin (laptop stack default; GCP-dev is https://dev.api.kodama.house)",
    }
)
def bootstrap(c, donor="donor-elias", force=False, url=""):
    """Seed a git-shipped memorome fixture via PUT /v1/eval/fixtures/{slug}.

    Works against the laptop stack and GCP-dev. Token: KODAMA_EVAL_TOKEN
    (default dev-eval-token). URL: --url or KODAMA_API_URL.
    """
    api = (url or os.environ.get("KODAMA_API_URL") or DEFAULT_API).rstrip("/")
    token = os.environ.get("KODAMA_EVAL_TOKEN") or DEFAULT_EVAL_TOKEN
    header(c, f"Seeding fixture {donor} at {api}...")
    path = f"/v1/eval/fixtures/{donor}"
    if force:
        path += "?force=true"
    body = _eval_json("PUT", api + path, token)
    if body.get("already"):
        info(c, f"  {donor} already had event pages; indexer refreshed.")
    else:
        info(c, f"  Overlayed starter; {body.get('event_pages')} event pages.")
    health = _eval_json("GET", api + f"/v1/eval/fixtures/{donor}", token)
    if not health.get("indexed"):
        error(
            f"Fixture {donor} is on disk but {health.get('sample_path')} is not indexed. "
            "kodama-api must be able to SweepPresence."
        )
    success(
        c,
        f"Fixture {donor} ready (indexed={health.get('indexed')} "
        f"event_pages={health.get('event_pages')}).",
    )


@task(help={"session": "Session UUID to process"})
def maintain(c, session):
    """Trigger memorizer ingest for a completed session.

    Publishes a memorome.maintain.session message to NATS JetStream with MsgID
    deduplication. The pipeline worker inside kodama picks it up.
    """
    check_prerequisites(["docker"])
    if not session:
        error("--session is required")

    header(c, f"Publishing memorome.maintain.session for {session}...")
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
    for subject in ["embeddings.dlq.>", "memorome.maintain.dlq.>"]:
        info(c, f"\n  Subject: {subject}")
        c.run(
            f"nats sub --count=10 '{subject}'",
            warn=True,
        )


def _eval_json(method: str, url: str, token: str) -> dict:
    req = urllib.request.Request(
        url,
        method=method,
        headers={"Authorization": f"Bearer {token}"},
    )
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            raw = resp.read().decode()
            if not raw:
                error(f"{method} {url}: empty body")
            return json.loads(raw)
    except urllib.error.HTTPError as e:
        body = e.read().decode()
        error(f"{method} {url}: HTTP {e.code}: {body}")
    except urllib.error.URLError as e:
        error(
            f"API not reachable at {url}: {e.reason}. "
            "Laptop stack: uv run inv dev.up. GCP-dev: check KODAMA_API_URL / eval token."
        )
    except json.JSONDecodeError as e:
        error(f"{method} {url}: invalid JSON: {e}")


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
                "memorome.maintain.session",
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
