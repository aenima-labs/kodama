"""Donor app tasks (apps/donor/).

uv run inv donor.run                    # laptop stack: mDNS discovery (starts a Go beacon)
uv run inv donor.run --device=macos     # macOS target (uses localhost)
uv run inv donor.run --host=10.0.0.5   # explicit LAN host override (skip mDNS)
uv run inv donor.run --hosted           # laptop client against GCP-dev (dev.api.kodama.house); no docker / no local Go
uv run inv donor.analyze       # flutter analyze
uv run inv donor.test          # flutter test
uv run inv donor.config-gen    # regenerate apps/donor/lib/generated/config.dart
uv run inv donor.config-gen --default-backend=gcp-dev  # TestFlight default
"""

from pathlib import Path

from invoke import task

from tasks._app_config import generate_config, resolve_host, start_beacon
from tasks._utils import check_prerequisites, header, info, success

MOBILE = Path(__file__).parent.parent / "apps" / "donor"
FLUTTER = "flutter"


@task
def run(c, device="", host="", hosted=False):
    """Run the donor Flutter app.

    Laptop stack (default): starts an mDNS beacon so the app can discover
    the compose backend on the LAN. Pass --host or --device=macos to skip
    the beacon.

    Laptop client against GCP-dev: pass --hosted to talk to
    `dev.api.kodama.house` without docker, Ollama, or a local Go binary.
    Uses the GCP-dev bearer from config/secrets.yaml. Tail the service
    with `inv deploy.logs`. This is not a local stack.

    Usage:
        uv run inv donor.run                   # physical device — discovers backend via mDNS
        uv run inv donor.run --device=macos    # macOS target — uses localhost directly
        uv run inv donor.run --host=10.0.0.5  # explicit LAN host override — skip mDNS
        uv run inv donor.run --hosted          # laptop client against GCP-dev
        uv run inv donor.run --hosted --device=macos
    """
    if hosted and host:
        raise ValueError("pass --hosted or --host, not both")
    check_prerequisites(["flutter"] if hosted else ["flutter", "go"])
    if hosted:
        config_gen(c, default_backend="gcp-dev", force_backend="gcp-dev")
    else:
        config_gen(c, host=resolve_host(device, host))

    beacon_proc = None
    if not hosted and device != "macos" and not host:
        header(c, "Starting mDNS beacon...")
        beacon_proc = start_beacon()
        info(c, "  Beacon running — the app will discover the backend via Bonjour.")

    header(c, "Launching donor app...")
    try:
        with c.cd(str(MOBILE)):
            d = f"-d {device}" if device else ""
            c.run(f"{FLUTTER} run {d}", pty=True)
    finally:
        if beacon_proc is not None:
            beacon_proc.terminate()
            beacon_proc.wait()
            info(c, "  mDNS beacon stopped.")


@task
def analyze(c):
    """Run flutter analyze on the donor app."""
    check_prerequisites(["flutter"])
    header(c, "Analyzing donor app...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} analyze", pty=True, warn=True)
    success(c, "Analyze done.")


@task
def test(c):
    """Run flutter test on the donor app."""
    check_prerequisites(["flutter"])
    header(c, "Running donor app tests...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} test", pty=True)
    success(c, "Flutter tests passed.")


@task
def config_gen(c, host="", default_backend="local", web_hosted=False, force_backend=""):
    """Generate apps/donor/lib/generated/config.dart from the resolved config.

    The host is no longer baked into the generated file — the app discovers
    the backend at runtime via Bonjour/mDNS.  Pass --host to write a
    manualHostOverride (e.g. when targeting the macOS simulator or when mDNS
    is unavailable on the current network).

    Pass --default-backend=gcp-dev (TestFlight) so a fresh install starts on
    the hosted GCP-dev backend instead of "Local network". Local `donor.run`
    leaves this at `local`. `donor.run --hosted` also sets forceBackendId so
    a leftover SharedPreferences "local" choice cannot win.

    Pass --web-hosted to emit empty bearer tokens (the JS bundle of a hosted
    Flutter web build must not contain GCP donor tokens; QR pairing is login).
    """
    info(
        c,
        "  "
        + generate_config(
            "donor",
            host=host,
            default_backend=default_backend,
            web_hosted=web_hosted,
            force_backend=force_backend,
        ),
    )
