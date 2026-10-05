"""Shared Flutter app config generation and launch helpers.

Both family apps (apps/donor, apps/listener) read one generated
`lib/generated/config.dart` that exports a `const kodamaConfig = KodamaConfig(...)`
(the type lives in packages/kodama_core). `donor.config-gen` and
`listener.config-gen` differ only in role, token names and defaults, so the
writer lives here.
"""

from __future__ import annotations

import subprocess
from pathlib import Path

ROOT = Path(__file__).parent.parent
BACKEND = ROOT / "backend"

BACKEND_IDS = ("local", "gcp-dev", "gcp-prod")

# Hosts that mean "the hosted GCP backend" when passed as --host.
GCP_DEV_API_HOST = "dev.api.kodama.house"
GCP_PROD_API_HOST = "api.kodama.house"


def app_dir(role: str) -> Path:
    return ROOT / "apps" / role


def check_backend_id(value: str, flag: str) -> None:
    if value and value not in BACKEND_IDS:
        raise ValueError(f"{flag} must be one of {', '.join(BACKEND_IDS)}, got {value!r}")


def resolve_host(device: str, host: str) -> str:
    """Manual host override for the generated config.

    An explicit host skips mDNS discovery. macOS desktop has no LAN to
    discover on, so it always talks to localhost. Otherwise empty: the app
    discovers the backend via Bonjour.
    """
    if device == "macos":
        return "localhost"
    return host


def start_beacon() -> subprocess.Popen:
    """Start the kodama binary (embeds NATS and the mDNS beacon) in the background."""
    return subprocess.Popen(["go", "run", "./cmd/kodama"], cwd=str(BACKEND))


def auth_tokens(role: str, *, hosted_web: bool) -> tuple[str, str, str]:
    """(local, gcp-dev, gcp-prod) bearer tokens for `role` from the merged config.

    A hosted web bundle must not contain any of them: QR pairing is the login.
    """
    from tasks._config import load_config

    auth = load_config().get("auth", {})
    default_local = f"dev-{role}-token"
    local = auth.get(f"{role}_token", default_local) or default_local
    gcp_dev = auth.get(f"gcp_dev_{role}_token", "") or ""
    gcp_prod = auth.get(f"gcp_prod_{role}_token", "") or ""
    if hosted_web:
        return "", "", ""
    return local, gcp_dev, gcp_prod


def generate_config(
    role: str,
    *,
    host: str = "",
    default_backend: str = "local",
    web_hosted: bool = False,
    force_backend: str = "",
) -> str:
    """Resolve secrets and write the app config. Returns a one-line summary."""
    from tasks._config import load_config

    check_backend_id(default_backend, "--default-backend")
    check_backend_id(force_backend, "--force-backend")
    cfg = load_config()
    port = cfg.get("http", {}).get("port", 8080)
    bearer, gcp_dev, gcp_prod = auth_tokens(role, hosted_web=web_hosted)
    dev_listener_id = cfg.get("dev_listener_id", "") or ""
    if web_hosted:
        # Listeners are many different people; a baked dev id would make every
        # browser that opens the hosted bundle the same listener. A donor's
        # phone and browser deliberately keep sharing one id.
        if role == "listener":
            dev_listener_id = ""
        if default_backend == "local":
            default_backend = "gcp-dev"
    if force_backend == "gcp-dev" and not gcp_dev and not web_hosted:
        raise ValueError(
            f"{role}.run --hosted needs auth.gcp_dev_{role}_token in "
            "config/secrets.yaml (gitignored; see secrets.example.yaml)"
        )
    path = write_app_config(
        role,
        api_port=port,
        livekit_port=7880,
        bearer_token=bearer,
        dev_listener_id=dev_listener_id,
        manual_host_override=host,
        gcp_dev_bearer_token=gcp_dev,
        gcp_prod_bearer_token=gcp_prod,
        default_backend=default_backend,
        force_backend=force_backend,
    )
    host_note = f"manualHostOverride={host}" if host else "discovery via mDNS"
    hosted_note = ", web-hosted (no baked tokens)" if web_hosted else ""
    force_note = f", forceBackendId={force_backend}" if force_backend else ""
    return f"Written {path} ({host_note}, defaultBackendId={default_backend}{force_note}{hosted_note})"


def write_app_config(
    role: str,
    *,
    api_port: int,
    livekit_port: int,
    bearer_token: str,
    dev_listener_id: str,
    manual_host_override: str = "",
    gcp_dev_bearer_token: str = "",
    gcp_prod_bearer_token: str = "",
    default_backend: str = "local",
    force_backend: str = "",
) -> Path:
    """Write apps/<role>/lib/generated/config.dart and return its path."""
    gen_dir = app_dir(role) / "lib" / "generated"
    gen_dir.mkdir(parents=True, exist_ok=True)
    dart_file = gen_dir / "config.dart"

    # Domain names get https/wss; LAN IPs and localhost stay on http/ws.
    use_tls = "." in manual_host_override and ":" not in manual_host_override

    # NOTE: config.dart is gitignored (never commit — it may carry real GCP
    # bearer tokens read from the local, gitignored config/secrets.yaml).
    dart_file.write_text(f"""\
// GENERATED — do not edit by hand. Never commit — may contain real secrets.
// Re-generate with: uv run inv {role}.config-gen
// manualHostOverride is only set when you pass --host to {role}.run or
// {role}.config-gen; otherwise the host is discovered via Bonjour/mDNS.
// defaultBackendId is the fresh-install backend (local / gcp-dev / gcp-prod).
// forceBackendId, when set ({role}.run --hosted), pins that backend for this
// process even if SharedPreferences remembers a previous house.
// gcpDevBearerToken/gcpProdBearerToken come from config/secrets.yaml
// (auth.gcp_dev_{role}_token / auth.gcp_prod_{role}_token), which is gitignored.

import 'package:kodama_core/client.dart' show KodamaConfig, KodamaRole;

const kodamaConfig = KodamaConfig(
  role: KodamaRole.{role},
  apiPort: {api_port},
  livekitPort: {livekit_port},
  useTls: {str(use_tls).lower()},
  bearerToken: '{bearer_token}',
  devListenerId: '{dev_listener_id}',
  manualHostOverride: '{manual_host_override}',
  defaultBackendId: '{default_backend}',
  forceBackendId: '{force_backend}',
  gcpDevBearerToken: '{gcp_dev_bearer_token}',
  gcpProdBearerToken: '{gcp_prod_bearer_token}',
);
""")
    return dart_file
