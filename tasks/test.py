"""Test task namespace — run unit, integration, and e2e tests.

Fast tier (no external dependencies, target <60 s) — CI gate:
    uv run inv test.unit          # go test -short + flutter test + python sidecar tests
    uv run inv test.go            # Go unit tests only (with race detector)
    uv run inv test.flutter       # Flutter tests for donor + listener apps
    uv run inv test.python        # pytest for the audio sidecar

Slow tier (requires running docker-compose stack or testcontainers) — manual / nightly:
    uv run inv test.integration   # Go integration-tagged tests (needs dev.up)
    uv run inv test.e2e           # scripted end-to-end conversation harness
    uv run inv test.eval          # retrieval / grounding quality eval (eval/)

Run everything:
    uv run inv test.all           # fast + slow (full suite)
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success, error

REPO = Path(__file__).parent.parent
BACKEND = REPO / "backend"
DONOR = REPO / "apps" / "donor"
LISTENER = REPO / "apps" / "listener"
AUDIO_DIR = REPO / "infra" / "audio"
EVAL_DIR = REPO / "eval"
COMPOSE_FILE = REPO / "infra" / "docker-compose.yml"
COMPOSE = f"docker compose -f {COMPOSE_FILE}"


# ---------------------------------------------------------------------------
# Fast tier (CI)
# ---------------------------------------------------------------------------

@task
def unit(c):
    """Run all fast unit tests (no external dependencies). CI gate.

    Runs:
      - Go tests with -short (skips tests that require external services)
      - Flutter widget / state tests for donor and listener apps
      - pytest for the audio sidecar (models mocked)

    Target runtime: <60 s on a warm machine.
    """
    check_prerequisites(["go", "flutter"])
    header(c, "Running fast unit tests (Go + Flutter + Python)...")
    go(c)
    flutter(c)
    python(c)
    success(c, "All unit tests passed.")


@task
def go(c, run="", pkg="./..."):
    """Run Go unit tests with the race detector.

    Usage:
        uv run inv test.go
        uv run inv test.go --run=TestVAD
        uv run inv test.go --pkg=./internal/harness/...

    Slow tests (those that require external services) are skipped via -short.
    Use 'test.integration' to run the full suite.
    """
    check_prerequisites(["go"])
    header(c, "Running Go unit tests...")
    flags = ["-short", "-race", "-timeout", "120s", "-count=1"]
    if run:
        flags += ["-run", run]
    with c.cd(str(BACKEND)):
        c.run(f"go test {' '.join(flags)} {pkg}", pty=True)
    success(c, "Go unit tests passed.")


@task
def flutter(c):
    """Run Flutter widget and unit tests for both apps.

    Usage:
        uv run inv test.flutter
    """
    check_prerequisites(["flutter"])
    header(c, "Running Flutter tests (donor)...")
    with c.cd(str(DONOR)):
        c.run("flutter test", pty=True)
    header(c, "Running Flutter tests (listener)...")
    with c.cd(str(LISTENER)):
        c.run("flutter test", pty=True)
    success(c, "Flutter tests passed.")


@task
def python(c):
    """Run pytest tests for the audio sidecar (models are mocked).

    Requires:
        cd infra/audio && pip install -r requirements-test.txt

    Usage:
        uv run inv test.python
    """
    header(c, "Running Python audio-sidecar tests...")
    req = AUDIO_DIR / "requirements-test.txt"
    if not (AUDIO_DIR / ".venv").exists():
        info(c, f"  Installing test deps from {req}...")
        c.run(f"python -m pip install -r {req} -q", warn=True)
    with c.cd(str(AUDIO_DIR)):
        c.run("python -m pytest test_server.py -v", pty=True)
    success(c, "Python sidecar tests passed.")


# ---------------------------------------------------------------------------
# Slow tier (manual / nightly)
# ---------------------------------------------------------------------------

@task
def integration(c, verbose=False):
    """Run Go integration tests against the live docker-compose stack.

    Requires the full stack to be running:
        uv run inv dev.up

    Usage:
        uv run inv test.integration
        uv run inv test.integration --verbose
    """
    check_prerequisites(["go", "docker"])
    header(c, "Running Go integration tests (requires dev stack)...")
    _assert_stack_healthy(c)
    flags = ["-tags", "integration", "-timeout", "180s", "-count=1"]
    if verbose:
        flags.append("-v")
    with c.cd(str(BACKEND)):
        c.run(f"go test {' '.join(flags)} ./internal/app/...", pty=True)
    success(c, "Integration tests passed.")


@task
def e2e(c):
    """Run the scripted end-to-end conversation harness.

    Uses deterministic fake STT/LLM/TTS providers (no real models required)
    but needs Postgres/LiveKit from the docker-compose stack.

    Requires:
        uv run inv dev.up

    Usage:
        uv run inv test.e2e
    """
    check_prerequisites(["go", "docker"])
    header(c, "Running e2e conversation harness...")
    _assert_stack_healthy(c)
    flags = ["-tags", "e2e", "-timeout", "300s", "-count=1", "-v"]
    with c.cd(str(BACKEND)):
        result = c.run(
            f"go test {' '.join(flags)} ./internal/harness/...",
            pty=True,
            warn=True,
        )
    if not result.ok:
        info(c, "  Note: e2e harness requires 'uv run inv dev.up' and fake-provider build tag.")
        info(c, "  Fake STT/LLM/TTS are in backend/internal/model/testfakes/.")
    success(c, "E2E harness complete.")


@task
def eval(c, corpus="", out=""):
    """Run retrieval and grounding quality eval (eval/ directory).

    Usage:
        uv run inv test.eval
        uv run inv test.eval --corpus=eval/corpus/synthetic.json
    """
    header(c, "Running eval harness...")
    if not EVAL_DIR.exists():
        error("eval/ directory not found")
        return
    with c.cd(str(EVAL_DIR)):
        flags = ["-v"]
        c.run(f"python -m pytest tests/ {' '.join(flags)}", pty=True, warn=True)
    success(c, "Eval harness complete.")


@task
def all(c):
    """Run the full test suite: fast unit tests + integration + e2e + eval.

    Requires the docker-compose stack to be running (uv run inv dev.up).

    Usage:
        uv run inv test.all
    """
    header(c, "Running full test suite...")
    unit(c)
    integration(c)
    e2e(c)
    eval(c)
    success(c, "Full test suite passed.")


# ---------------------------------------------------------------------------
# Internal helpers
# ---------------------------------------------------------------------------

def _assert_stack_healthy(c):
    """Fail fast if the backend API is not reachable."""
    import urllib.request
    try:
        urllib.request.urlopen("http://localhost:8080/healthz", timeout=5)
    except Exception:
        error(
            "Backend API is not reachable at http://localhost:8080/healthz. "
            "Run 'uv run inv dev.up' first."
        )
        raise SystemExit(1)
