"""Donor onboarding graph tasks — validate and visualize kodama/onboarding/.

uv run inv onboarding.validate    # static graph checks; wired into CI
uv run inv onboarding.graph       # render a mermaid diagram to stdout
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, success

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
