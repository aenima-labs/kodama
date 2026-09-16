"""Listener app tasks (apps/listener/).

uv run inv listener.run           # laptop stack (localhost)
uv run inv listener.run --device=macos
uv run inv listener.run --hosted  # laptop client against GCP-dev; no docker
uv run inv listener.analyze       # flutter analyze
uv run inv listener.test          # flutter test
uv run inv listener.config-gen    # regenerate apps/listener/lib/generated/config.dart
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success

MOBILE = Path(__file__).parent.parent / "apps" / "listener"
FLUTTER = "flutter"


@task
def run(c, device="", hosted=False):
    """Run the listener Flutter app.

    Laptop stack (default): bakes localhost into the generated config.

    Laptop client against GCP-dev: pass --hosted to pin `gcp-dev`
    (dev.api.kodama.house) without docker. Uses auth.gcp_dev_listener_token
    from secrets.yaml. This is not a local stack.

    Usage:
        uv run inv listener.run
        uv run inv listener.run --device=macos
        uv run inv listener.run --hosted
        uv run inv listener.run --hosted --device=macos
    """
    check_prerequisites(["flutter"])
    if hosted:
        config_gen(c, force_backend="gcp-dev")
    else:
        config_gen(c)
    header(c, "Launching listener app...")
    with c.cd(str(MOBILE)):
        d = f"-d {device}" if device else ""
        c.run(f"{FLUTTER} run {d}", pty=True)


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
def config_gen(c, host="", force_backend=""):
    """Generate mobile-listener/lib/generated/config.dart from the resolved config.

    Pass --host to set the *default* backend (e.g. a production domain or LAN
    IP). When --host is a domain name (contains a dot), https/wss URLs are used
    automatically. Without --host, defaults to localhost with plain http/ws.

    The default is only a starting point: the app's debug backend selector can
    switch to GCP dev/prod or a custom URL at runtime, using the
    gcpDevBearerToken/gcpProdBearerToken baked in here. `listener.run --hosted`
    sets forceBackendId=gcp-dev so a leftover localhost preference cannot win.

    Usage:
        uv run inv listener.config-gen                         # localhost (dev)
        uv run inv listener.config-gen --host=dev.api.kodama.house  # GCP-dev (TestFlight)
        uv run inv listener.config-gen --host=192.168.1.5       # LAN IP
    """
    from tasks._config import load_config
    cfg = load_config()
    port = cfg.get("http", {}).get("port", 8080)

    if host:
        is_domain = "." in host and ":" not in host
        if is_domain:
            api_url = f"https://{host}"
            lk_url = cfg.get("livekit", {}).get("public_url") or f"wss://{host}"
        else:
            api_url = f"http://{host}:{port}"
            lk_url = f"ws://{host}:7880"
    else:
        api_url = f"http://localhost:{port}"
        lk_url = cfg.get("livekit", {}).get("url", "ws://localhost:7880")

    auth = cfg.get("auth", {})
    gcp_dev = auth.get("gcp_dev_listener_token", "") or ""
    gcp_prod = auth.get("gcp_prod_listener_token", "") or ""
    if force_backend == "gcp-dev" and not gcp_dev:
        raise ValueError(
            "listener.run --hosted needs auth.gcp_dev_listener_token in "
            "config/secrets.yaml (gitignored; see secrets.example.yaml)"
        )
    _write_config(
        app_dir=MOBILE,
        lk_url=lk_url,
        api_url=api_url,
        bearer_token=auth.get("listener_token", "dev-listener-token") or "dev-listener-token",
        dev_listener_id=cfg.get("dev_listener_id", "") or "",
        gcp_dev_bearer_token=gcp_dev,
        gcp_prod_bearer_token=gcp_prod,
        force_backend=force_backend,
    )
    force_note = f", forceBackendId={force_backend}" if force_backend else ""
    info(c, f"  Written {MOBILE / 'lib' / 'generated' / 'config.dart'} (apiUrl={api_url}{force_note})")


# ---------------------------------------------------------------------------

def _write_config(
    app_dir: Path,
    lk_url: str,
    api_url: str,
    bearer_token: str,
    dev_listener_id: str,
    gcp_dev_bearer_token: str = "",
    gcp_prod_bearer_token: str = "",
    force_backend: str = "",
):
    gen_dir = app_dir / "lib" / "generated"
    gen_dir.mkdir(parents=True, exist_ok=True)
    dart_file = gen_dir / "config.dart"

    # NOTE: config.dart is gitignored (never commit — it may carry real GCP
    # bearer tokens read from the local, gitignored config/secrets.yaml).
    dart_file.write_text(f"""\
// GENERATED — do not edit by hand. Never commit — may contain real secrets.
// Re-generate with: uv run inv listener.config-gen
// Pass --host=dev.api.kodama.house to make GCP-dev the default backend.
// apiUrl/bearerToken are only the *default* backend — the in-app backend
// selector can switch to GCP dev/prod or a custom URL at runtime.
// forceBackendId, when set (listener.run --hosted), pins that backend for
// this process even if SharedPreferences remembers a previous house.
// gcpDevBearerToken/gcpProdBearerToken come from config/secrets.yaml
// (auth.gcp_dev_listener_token / auth.gcp_prod_listener_token), gitignored.

class KodamaConfig {{
  static const String livekitUrl         = '{lk_url}';
  static const String apiUrl             = '{api_url}';
  static const String bearerToken        = '{bearer_token}';
  static const String devListenerId      = '{dev_listener_id}';
  static const String forceBackendId     = '{force_backend}';
  static const String gcpDevBearerToken  = '{gcp_dev_bearer_token}';
  static const String gcpProdBearerToken = '{gcp_prod_bearer_token}';
}}
""")
