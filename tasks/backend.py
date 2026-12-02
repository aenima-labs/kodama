"""Backend (Go) build/test/lint/proto tasks.

uv run inv backend.build        # go build ./... (produces a single 'kodama' binary)
uv run inv backend.test         # go test -race ./...
uv run inv backend.lint         # golangci-lint run
uv run inv backend.proto        # buf generate
uv run inv backend.adk-update   # bump google.golang.org/adk/v2 to the latest tagged release
uv run inv backend.run          # run the kodama binary on the host (dev mode)
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success

BACKEND = Path(__file__).parent.parent / "backend"


@task
def build(c):
    """Build all Go binaries (produces cmd/kodama — the single backend binary)."""
    check_prerequisites(["go"])
    header(c, "Building backend...")
    with c.cd(str(BACKEND)):
        c.run("go build ./...", pty=True)
    success(c, "Build done.")


@task
def run(c):
    """Run the kodama binary on the host in dev mode.

    Requires postgres and livekit to be running (e.g. 'uv run inv infra.start --service=postgres').
    NATS is embedded, so no separate NATS process is needed.

    Usage:
        uv run inv backend.run
    """
    check_prerequisites(["go"])
    header(c, "Running kodama on host...")
    info(c, "  NATS JetStream is embedded — no external nats needed.")
    with c.cd(str(BACKEND)):
        c.run("go run ./cmd/kodama", pty=True)


@task
def test(c, run=""):
    """Run Go tests with race detector.

    Usage:
        uv run inv backend.test
        uv run inv backend.test --run=TestRetrieve
    """
    check_prerequisites(["go"])
    header(c, "Running tests...")
    flags = ["-race", "-timeout", "120s", "-count=1"]
    if run:
        flags += ["-run", run]
    with c.cd(str(BACKEND)):
        c.run(f"go test {' '.join(flags)} ./...", pty=True)
    success(c, "Tests passed.")


@task
def lint(c):
    """Run golangci-lint."""
    check_prerequisites(["go"])
    header(c, "Linting...")
    with c.cd(str(BACKEND)):
        c.run("golangci-lint run ./...", pty=True, warn=True)
    success(c, "Lint done.")


@task
def proto(c):
    """Regenerate protobuf bindings via buf.

    Deletes and regenerates backend/gen/ from backend/proto/.
    """
    check_prerequisites(["buf"])
    header(c, "Regenerating protobuf bindings...")
    with c.cd(str(BACKEND)):
        c.run("buf generate proto/", pty=True)
    success(c, "Proto done.")


@task
def adk_update(c):
    """Bump google.golang.org/adk/v2 to the latest tagged release.

    Runs `go get` + `go mod tidy` in backend/. Review the diff and commit
    manually — this is a major-version-sensitive dependency: read the release
    notes before bumping, and fix problems upstream rather than forking.

    Usage:
        uv run inv backend.adk-update
    """
    check_prerequisites(["go"])
    header(c, "Bumping google.golang.org/adk/v2...")
    with c.cd(str(BACKEND)):
        c.run("go get google.golang.org/adk/v2@latest", pty=True)
        c.run("go mod tidy", pty=True)
    info(c, "  Review with: git diff backend/go.mod backend/go.sum")
    info(c, "  Then commit after reading the ADK release notes.")
    success(c, "go.mod updated. Commit when satisfied.")
