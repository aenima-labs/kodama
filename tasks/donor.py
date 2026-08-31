"""Donor app tasks (apps/donor/).

uv run inv donor.run                    # flutter run on connected device (auto-discovers backend via mDNS)
uv run inv donor.run --device=macos     # macOS target (uses localhost)
uv run inv donor.run --host=10.0.0.5   # explicit host override (skip mDNS)
uv run inv donor.analyze       # flutter analyze
uv run inv donor.test          # flutter test
uv run inv donor.config-gen    # regenerate apps/donor/lib/generated/config.dart
uv run inv donor.config-gen --default-backend=gcp-dev  # TestFlight default
"""

import subprocess
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success

MOBILE = Path(__file__).parent.parent / "apps" / "donor"
BACKEND = Path(__file__).parent.parent / "backend"
FLUTTER = "flutter"


def _start_beacon() -> subprocess.Popen:
    """Start the kodama binary as a background process (it includes the mDNS beacon).

    Used when running a physical device build without a full docker stack.
    The binary embeds NATS, so no other processes are required.
    """
    return subprocess.Popen(
        ["go", "run", "./cmd/kodama"],
        cwd=str(BACKEND),
    )


def _resolve_host(device: str, host: str) -> str:
    """Return the manual host override for the mobile app config.

    When a host is explicitly provided, write it as the manualHostOverride in
    config.dart so the app skips mDNS discovery.  For the normal case (no
    --host flag) return an empty string — the app will discover the host at
    runtime via Bonjour.
    """
    if device == "macos":
        return "localhost"
    return host


@task
def run(c, device="", host=""):
    """Run the donor Flutter app.

    Automatically starts the mDNS beacon so the app can discover the backend
    on the local network without a hardcoded IP.  The beacon is stopped when
    flutter exits.

    Usage:
        uv run inv donor.run                   # physical device — discovers backend via mDNS
        uv run inv donor.run --device=macos    # macOS target — uses localhost directly
        uv run inv donor.run --host=10.0.0.5  # explicit host override — skip mDNS
    """
    check_prerequisites(["flutter", "go"])
    resolved = _resolve_host(device, host)
    config_gen(c, host=resolved)

    beacon_proc = None
    if device != "macos" and not host:
        header(c, "Starting mDNS beacon...")
        beacon_proc = _start_beacon()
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


_DEFAULT_BACKENDS = ("local", "gcp-dev", "gcp-prod")


@task
def config_gen(c, host="", default_backend="local", web_hosted=False):
    """Generate apps/donor/lib/generated/config.dart from the resolved config.

    The host is no longer baked into the generated file — the app discovers
    the backend at runtime via Bonjour/mDNS.  Pass --host to write a
    manualHostOverride (e.g. when targeting the macOS simulator or when mDNS
    is unavailable on the current network).

    Pass --default-backend=gcp-dev (TestFlight) so a fresh install starts on
    the hosted GCP-dev backend instead of "Local network". Local `donor.run`
    leaves this at `local`.

    Pass --web-hosted to emit empty bearer tokens (the JS bundle of a hosted
    Flutter web build must not contain GCP donor tokens; QR pairing is login).
    """
    if default_backend not in _DEFAULT_BACKENDS:
        raise ValueError(
            f"--default-backend must be one of {', '.join(_DEFAULT_BACKENDS)}, "
            f"got {default_backend!r}"
        )
    from tasks._config import load_config
    cfg = load_config()
    port = cfg.get("http", {}).get("port", 8080)
    lk_port = 7880
    auth = cfg.get("auth", {})
    bearer = auth.get("donor_token", "dev-donor-token") or "dev-donor-token"
    gcp_dev = auth.get("gcp_dev_donor_token", "") or ""
    gcp_prod = auth.get("gcp_prod_donor_token", "") or ""
    if web_hosted:
        bearer = ""
        gcp_dev = ""
        gcp_prod = ""
        if default_backend == "local":
            default_backend = "gcp-dev"
    _write_config(
        app_dir=MOBILE,
        api_port=port,
        livekit_port=lk_port,
        bearer_token=bearer,
        dev_listener_id=cfg.get("dev_listener_id", "") or "",
        manual_host_override=host,
        gcp_dev_bearer_token=gcp_dev,
        gcp_prod_bearer_token=gcp_prod,
        default_backend=default_backend,
    )
    host_note = f"manualHostOverride={host}" if host else "discovery via mDNS"
    hosted_note = ", web-hosted (no baked tokens)" if web_hosted else ""
    info(c, f"  Written {MOBILE / 'lib' / 'generated' / 'config.dart'} ({host_note}, defaultBackendId={default_backend}{hosted_note})")


# ---------------------------------------------------------------------------

def _write_config(
    app_dir: Path,
    api_port: int,
    livekit_port: int,
    bearer_token: str,
    dev_listener_id: str,
    manual_host_override: str = "",
    gcp_dev_bearer_token: str = "",
    gcp_prod_bearer_token: str = "",
    default_backend: str = "local",
):
    gen_dir = app_dir / "lib" / "generated"
    gen_dir.mkdir(parents=True, exist_ok=True)
    dart_file = gen_dir / "config.dart"

    # Use TLS when the host override is a domain name (has a dot, no colon).
    # LAN IPs and localhost get plain http/ws; domain names get https/wss.
    use_tls = "." in manual_host_override and ":" not in manual_host_override

    # NOTE: config.dart is gitignored (never commit — it may carry real GCP
    # bearer tokens read from the local, gitignored config/secrets.yaml).
    dart_file.write_text(f"""\
// GENERATED — do not edit by hand. Never commit — may contain real secrets.
// Re-generate with: uv run inv donor.config-gen
// The host is resolved at runtime via Bonjour/mDNS discovery.
// manualHostOverride is only set when you pass --host to donor.run or donor.config-gen.
// defaultBackendId is the fresh-install backend (local / gcp-dev / gcp-prod).
// gcpDevBearerToken/gcpProdBearerToken come from config/secrets.yaml
// (auth.gcp_dev_donor_token / auth.gcp_prod_donor_token), which is gitignored.

class KodamaConfig {{
  static const int    apiPort            = {api_port};
  static const int    livekitPort        = {livekit_port};
  static const bool   useTls             = {str(use_tls).lower()};
  static const String bearerToken        = '{bearer_token}';
  static const String devListenerId      = '{dev_listener_id}';
  static const String manualHostOverride = '{manual_host_override}';
  static const String defaultBackendId   = '{default_backend}';
  static const String gcpDevBearerToken  = '{gcp_dev_bearer_token}';
  static const String gcpProdBearerToken = '{gcp_prod_bearer_token}';
}}
""")
