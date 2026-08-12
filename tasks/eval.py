"""Eval harness invoke tasks — thin wrappers around `uv` in eval/.

All Python tooling runs from the eval project root:

    cd eval && uv sync
    cd eval && uv run pytest
    cd eval && uv run python -m gears.cli run --mode=offline

Repo-root invoke (optional convenience):

    uv run inv eval.setup
    uv run inv eval.test
"""

import os
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

REPO = Path(__file__).resolve().parents[1]
EVAL = REPO / "eval"


def _uv(c, args: str, *, warn: bool = False):
    """Run `uv …` with cwd=eval/ so the venv and lockfile stay project-local.

    Drop VIRTUAL_ENV inherited from `uv run inv` (repo-root .venv) so uv does
    not warn and still creates/uses eval/.venv — not the root task-runner env.
    """
    check_prerequisites(["uv"])
    env = {k: v for k, v in os.environ.items() if k != "VIRTUAL_ENV"}
    with c.cd(str(EVAL)):
        return c.run(
            f"uv {args}",
            pty=True,
            warn=warn,
            env=env,
            replace_env=True,
        )


@task
def setup(c):
    """Create eval/.venv via uv sync (run from eval project root)."""
    header(c, "uv sync in eval/...")
    _uv(c, "sync")
    env = EVAL / ".env"
    example = EVAL / ".env.example"
    if not env.exists() and example.exists():
        info(c, "Copy eval/.env.example → eval/.env; set EVAL_PROVIDER + API key for live runs.")
    success(c, "eval/.venv ready (uv).")


@task
def test(c):
    """Run offline pytest via `uv run` in eval/."""
    if not (EVAL / ".venv").exists():
        error("eval/.venv missing — run: uv run inv eval.setup  (or: cd eval && uv sync)")
    header(c, "uv run pytest in eval/...")
    _uv(c, "run pytest tests/ -v")
    success(c, "Eval tests passed.")


@task(
    help={
        "mode": "offline (default), live (PydanticAI), or livekit (Go agent over LiveKit)",
        "provider": "Live provider: anthropic|openai|ollama (default: EVAL_PROVIDER)",
        "model": "Model id or provider:model (default: EVAL_MODEL)",
        "preserve": "Keep eval trial presence after livekit run",
    }
)
def run(c, mode="offline", provider="", model="", preserve=False):
    """Run the friend Q&A fixture pack via `uv run` in eval/."""
    if not (EVAL / ".venv").exists():
        error("eval/.venv missing — run: uv run inv eval.setup  (or: cd eval && uv sync)")
    header(c, f"uv run pack mode={mode}...")
    flags = f"--mode={mode}"
    if provider:
        flags += f" --provider={provider}"
    if model:
        flags += f" --model={model}"
    if preserve:
        flags += " --preserve"
    _uv(c, f"run python -m gears.cli run {flags}")
    success(c, "Eval run complete.")


@task
def transcripts(c):
    """Print failing transcripts from the latest run."""
    if not (EVAL / ".venv").exists():
        error("eval/.venv missing — run: uv run inv eval.setup  (or: cd eval && uv sync)")
    header(c, "Failing transcripts...")
    _uv(c, "run python -m gears.cli transcripts")
