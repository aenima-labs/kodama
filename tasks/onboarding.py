"""Donor onboarding graph tasks — validate and visualize kodama/onboarding/.

uv run inv onboarding.validate    # static graph checks; wired into CI
uv run inv onboarding.graph       # render a mermaid diagram to stdout
uv run inv onboarding.answer-fixture --donor=donor-aina   # post a fixture's L1 answers
"""

import json
import os
import urllib.error
import urllib.request
from pathlib import Path

import yaml
from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

REPO = Path(__file__).parent.parent
BACKEND = REPO / "backend"
ONBOARDING_ROOT = REPO / "onboarding"


@task
def validate(c):
    """Statically validate the onboarding graph (kodama/onboarding/).

    Checks every edge target resolves, every node is reachable, every fact
    referenced by a `success`/`when` predicate is declared, and every
    instrument/module reference resolves and is actually used. Fails with a
    non-zero exit and the full list of problems found — this is the CI gate
    that keeps a malformed graph edit from ever reaching a donor session.

    Usage:
        uv run inv onboarding.validate
    """
    check_prerequisites(["go"])
    header(c, "Validating onboarding graph...")
    with c.cd(str(BACKEND)):
        c.run(f"go run ./cmd/onboarding-tool validate --root={ONBOARDING_ROOT}", pty=True)
    success(c, "Onboarding graph is valid.")


@task
def graph(c, out=""):
    """Render the onboarding graph as a mermaid diagram.

    Usage:
        uv run inv onboarding.graph                  # print to stdout
        uv run inv onboarding.graph --out=graph.mmd   # write to a file
    """
    check_prerequisites(["go"])
    header(c, "Rendering onboarding graph...")
    with c.cd(str(BACKEND)):
        result = c.run(
            f"go run ./cmd/onboarding-tool graph --root={ONBOARDING_ROOT}",
            pty=False,
            hide="stdout",
        )
    if out:
        Path(out).write_text(result.stdout)
        success(c, f"Wrote {out}.")
    else:
        print(result.stdout)


@task(
    help={
        "donor": "Presence slug to answer for (donor-aina)",
        "fixture": "Fixture directory under onboarding/fixtures/ (default: slug without donor-)",
        "url": "kodama-api origin (laptop stack default; GCP-dev is https://dev.api.kodama.house)",
        "limit": "Stop after this many answers (0: answer everything)",
    }
)
def answer_fixture(c, donor="donor-aina", fixture="", url="", limit=0):
    """Post a fixture's L1 self-portrait answers through the onboarding API.

    Uses POST /v1/presences/{slug}/onboarding/answer, the same path as the
    donor app's form, so the engine scores each instrument and writes the
    Persona Spec. Token: KODAMA_DONOR_TOKEN (default dev-donor-token).
    --limit stops after that many answers, in instrument order, to leave a
    donor part-way through the self-portrait.

    Usage:
        uv run inv memorome.bootstrap --donor=donor-aina
        uv run inv onboarding.answer-fixture --donor=donor-aina
        uv run inv onboarding.answer-fixture --donor=donor-tapio --limit=120
    """
    api = (url or os.environ.get("KODAMA_API_URL") or "http://127.0.0.1:8080").rstrip("/")
    token = os.environ.get("KODAMA_DONOR_TOKEN") or "dev-donor-token"
    name = fixture or donor.removeprefix("donor-")
    path = ONBOARDING_ROOT / "fixtures" / name / "l1_responses.yaml"
    if not path.exists():
        error(f"No fixture at {path}")
    responses = yaml.safe_load(path.read_text())["responses"]

    header(c, f"Answering L1 for {donor} from {path.relative_to(REPO)} at {api}...")
    left = int(limit) or None
    for ref, items in responses.items():
        if left == 0:
            break
        if ref == "mfq-30":
            items = {**items["relevance"], **items["judgment"]}
        items = dict(list(items.items())[:left])
        complete = False
        for item_id, value in items.items():
            answer = value["answer"] if isinstance(value, dict) else value
            body = {"bank": "instrument", "ref": ref, "item_id": str(item_id), "response": str(answer)}
            complete = _donor_post(api + f"/v1/presences/{donor}/onboarding/answer", token, body).get("complete", False)
        info(c, f"  {ref}: {len(items)} answers, complete={complete}")
        if left is not None:
            left -= len(items)
    if left == 0:
        success(c, f"Stopped after {limit} answers: {donor} is part-way through L1.")
        return
    success(c, f"L1 answered for {donor}. Persona Spec: GET /v1/presences/{donor}/onboarding/persona-spec")


def _donor_post(url: str, token: str, body: dict) -> dict:
    req = urllib.request.Request(
        url,
        data=json.dumps(body).encode(),
        method="POST",
        headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return json.loads(resp.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        error(f"POST {url}: HTTP {e.code}: {e.read().decode()}")
    except urllib.error.URLError as e:
        error(f"API not reachable at {url}: {e.reason}")
