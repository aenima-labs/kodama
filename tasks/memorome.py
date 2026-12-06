"""Memorome management tasks.

uv run inv memorome.bootstrap --donor=donor-elias
uv run inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house
uv run inv memorome.bootstrap --donor=donor-aina   # synthetic demo presence (docs/16-demo.md)
uv run inv memorome.maintain --session=<uuid>
uv run inv memorome.recall-bench --queries=queries.jsonl --out=report.json
uv run inv memorome.compile --root=./memoromes --presence=aina-scratch --file=sitting-06.md
"""

import json
import os
import shlex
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


@task(
    help={
        "queries": "Labelled query file: one JSON object per line with tail and needed",
        "presence": "Presence slug (default aina-full)",
        "db": "SQLite database (default data/kodama.db, the laptop stack's)",
        "levels": "Levels to measure, e.g. 0,1,2",
        "k": "Pages loaded per query",
        "repeat": "Timed runs of every query per level",
        "embed": "configured (the configured embedding model) or none (keywords only)",
        "reader": "Level 2's reader: stub (no model) or model (the recall reader model)",
        "reader_ms": "Level 2's stub reader waits this long, standing in for the model",
        "reader_provider": "--reader model: provider id (default the deployment's LLM provider)",
        "reader_model": "--reader model: model id (default the provider's recall_reader default)",
        "reader_prompt": "--reader model: factory or a prompt file",
        "reader_temperature": "--reader model: sampling temperature, 0 to 2 (0 the provider's default)",
        "out": "Also save the report as JSON to this file",
        "per_query": "Include every query's result in the JSON",
    }
)
def recall_bench(
    c,
    queries,
    presence="aina-full",
    db="",
    levels="0,1,2",
    k=4,
    repeat=1,
    embed="configured",
    reader="stub",
    reader_ms=0,
    reader_provider="",
    reader_model="",
    reader_prompt="factory",
    reader_temperature=0.0,
    out="",
    per_query=False,
):
    """Measure the recall levels on labelled queries (backend/cmd/recall-bench).

    Prints, per level, the share of queries with a needed page among the k
    loaded and the median and 90th percentile time of one recall. Runs on
    this machine against a SQLite file; nothing is sent to the hosted stack.
    """
    check_prerequisites(["go"])
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    db = os.path.abspath(db or os.path.join(root, "data", "kodama.db"))
    args = [
        f"--db={db}",
        f"--presence={presence}",
        f"--queries={os.path.abspath(queries)}",
        f"--levels={levels}",
        f"--k={k}",
        f"--repeat={repeat}",
        f"--embed={embed}",
        f"--reader={reader}",
    ]
    if reader == "model":
        args.append(f"--reader-prompt={reader_prompt if reader_prompt == 'factory' else os.path.abspath(reader_prompt)}")
        if reader_provider:
            args.append(f"--reader-provider={reader_provider}")
        if reader_model:
            args.append(f"--reader-model={reader_model}")
        if float(reader_temperature):
            args.append(f"--reader-temperature={reader_temperature}")
    else:
        args.append(f"--reader-ms={reader_ms}")
    if out:
        args.append(f"--out={os.path.abspath(out)}")
    if per_query:
        args.append("--per-query")
    header(c, f"Recall benchmark on {presence}...")
    with c.cd(os.path.join(root, "backend")):
        c.run(
            "go run -tags sqlite_fts5 ./cmd/recall-bench " + " ".join(args),
            pty=True,
            env={"KODAMA_CONFIG_DIR": os.path.join(root, "config")},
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


@task(
    iterable=["file"],
    help={
        "root": "Memorome root: the folder that holds <presence>/SCHEMA.md",
        "presence": "Presence slug",
        "file": "Transcript or letter file (repeat for several; compiled in the order given)",
        "model": "Memorizer model (default: the config's Ollama model)",
        "think": "Ollama thinking: on or off (default: the config's ollama.think)",
        "num_ctx": "Ollama context length (default: the config's ollama.num_ctx)",
        "timeout": "Limit for one pass (default 5m, the pipeline worker's limit)",
        "log": "Append one JSON line per file here",
        "force": "Compile a file again though an earlier pass finished",
    },
)
def compile(c, root, presence, file, model="", think="", num_ctx=0, timeout="5m", log="", force=False):
    """Run the memorizer over transcript files, without a spoken session.

    Needs no running stack and no NATS: it opens its own SQLite index under
    <root>/.compile/ and uses local Ollama for the model. Embeddings come from
    the config's models.embed_provider.
    Finished files are skipped on the next call; a failed one runs again.
    See backend/cmd/memorome-compile.
    """
    check_prerequisites(["go"])
    if not file:
        error("--file is required")
    args = ["--root", os.path.abspath(root), "--presence", presence, "--timeout", timeout]
    if model:
        args += ["--model", model]
    if think:
        args += ["--think", think]
    if num_ctx:
        args += ["--num-ctx", str(num_ctx)]
    if log:
        args += ["--log", os.path.abspath(log)]
    if force:
        args.append("--force")
    args += [os.path.abspath(f) for f in file]
    with c.cd("backend"):
        c.run("go run -tags sqlite_fts5 ./cmd/memorome-compile " + " ".join(shlex.quote(a) for a in args), pty=True)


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
