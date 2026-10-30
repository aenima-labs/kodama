"""Listener app tasks (apps/listener/).

uv run inv listener.run           # laptop stack: mDNS discovery (starts a Go beacon)
uv run inv listener.run --device=macos
uv run inv listener.run --hosted  # laptop client against GCP-dev; no docker
uv run inv listener.analyze       # flutter analyze
uv run inv listener.test          # flutter test
uv run inv listener.config-gen    # regenerate apps/listener/lib/generated/config.dart
uv run inv listener.config-gen --default-backend=gcp-dev  # TestFlight default
"""

from pathlib import Path

from invoke import task

from tasks._app_config import (
    GCP_DEV_API_HOST,
    GCP_PROD_API_HOST,
    generate_config,
    resolve_host,
    start_beacon,
)
from tasks._utils import check_prerequisites, header, info, success

MOBILE = Path(__file__).parent.parent / "apps" / "listener"
FLUTTER = "flutter"


@task
def run(c, device="", host="", hosted=False):
    """Run the listener Flutter app.

    Laptop stack (default): starts an mDNS beacon so the app can discover
    the compose backend on the LAN. Pass --host or --device=macos to skip
    the beacon.

    Laptop client against GCP-dev: pass --hosted to pin `gcp-dev`
    (dev.api.kodama.house) without docker. Uses auth.gcp_dev_listener_token
    from secrets.yaml. This is not a local stack.

    Usage:
        uv run inv listener.run
        uv run inv listener.run --device=macos
        uv run inv listener.run --device=chrome
        uv run inv listener.run --host=10.0.0.5
        uv run inv listener.run --hosted
        uv run inv listener.run --hosted --device=macos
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

    header(c, "Launching listener app...")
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
    """Run flutter analyze on the listener app."""
    check_prerequisites(["flutter"])
    header(c, "Analyzing listener app...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} analyze", pty=True, warn=True)
    success(c, "Analyze done.")


@task
def test(c):
    """Run flutter test on the listener app."""
    check_prerequisites(["flutter"])
    header(c, "Running listener app tests...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} test", pty=True)
    success(c, "Flutter tests passed.")


@task
def config_gen(c, host="", default_backend="local", web_hosted=False, force_backend=""):
    """Generate apps/listener/lib/generated/config.dart from the resolved config.

    The host is not baked in: the app discovers the backend via Bonjour/mDNS.
    Pass --host to write a manualHostOverride (LAN IP, localhost). The hosted
    GCP domains map to the built-in houses instead:
    --host=dev.api.kodama.house is --default-backend=gcp-dev, and
    --host=api.kodama.house is --default-backend=gcp-prod.

    Pass --default-backend=gcp-dev (TestFlight) so a fresh install starts on
    the hosted GCP-dev backend. `listener.run --hosted` also sets
    forceBackendId so a leftover SharedPreferences "local" choice cannot win.

    Pass --web-hosted to emit empty bearer tokens and no shared dev listener
    id (the JS bundle of a hosted Flutter web build must not contain GCP
    listener tokens; QR pairing is login).

    Usage:
        uv run inv listener.config-gen                              # discovery
        uv run inv listener.config-gen --default-backend=gcp-dev    # TestFlight
        uv run inv listener.config-gen --host=192.168.1.5           # LAN IP
        uv run inv listener.config-gen --web-hosted --default-backend=gcp-dev
    """
    if host == GCP_DEV_API_HOST:
        host, default_backend = "", "gcp-dev"
    elif host == GCP_PROD_API_HOST:
        host, default_backend = "", "gcp-prod"
    info(
        c,
        "  "
        + generate_config(
            "listener",
            host=host,
            default_backend=default_backend,
            web_hosted=web_hosted,
            force_backend=force_backend,
        ),
    )
