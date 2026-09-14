"""Kodama platform desk (apps/admin/) — the operator Flutter app.

uv run inv admin.run --device=chrome     # web desk against a local kodama-platform (localhost:8090)
uv run inv admin.run --device=macos      # desktop, uses auth.admin_token instead of Google sign-in
uv run inv admin.run                     # iOS: same plus NFC pad writing
uv run inv admin.analyze / admin.test
uv run inv admin.config-gen              # regenerate apps/admin/lib/generated/config.dart
uv run inv admin.build-web               # flutter build web for the hosted platform image
"""

from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, header, info, success

MOBILE = Path(__file__).parent.parent / "apps" / "admin"
FLUTTER = "flutter"


@task
def run(c, device="", platform_url=""):
    """Run the platform desk.

    --device=chrome  web build pointed at platform_url (default http://localhost:8090);
                     Google sign-in redirects back to the platform origin, so for
                     local dev prefer the admin token (auth.admin_token) fallback.
    --device=macos   desktop build; talks to platform_url with the admin token.
    """
    check_prerequisites(["flutter"])
    config_gen(c, platform_url=platform_url or "http://localhost:8090")
    header(c, "Launching Kodama platform desk…")
    with c.cd(str(MOBILE)):
        d = f"-d {device}" if device else ""
        c.run(f"{FLUTTER} run {d}", pty=True)


@task
def analyze(c):
    """Run flutter analyze on the desk."""
    check_prerequisites(["flutter"])
    config_gen(c)
    header(c, "Analyzing platform desk...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} analyze", pty=True)
    success(c, "Analyze done.")


@task
def test(c):
    """Run flutter test on the desk."""
    check_prerequisites(["flutter"])
    config_gen(c)
    header(c, "Running platform desk tests...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} test", pty=True)
    success(c, "Flutter tests passed.")


@task
def build_web(c, out=""):
    """Build the desk as Flutter web for the hosted kodama-platform image.

    The hosted build uses a relative base URL (same origin) and no admin token;
    the session cookie carries auth.
    """
    check_prerequisites(["flutter"])
    config_gen(c, hosted=True)
    header(c, "Building platform desk (web)...")
    with c.cd(str(MOBILE)):
        c.run(f"{FLUTTER} build web --release", pty=True)
    built = MOBILE / "build" / "web"
    if out:
        c.run(f"rm -rf {out} && mkdir -p {Path(out).parent} && cp -R {built} {out}")
        info(c, f"  Copied to {out}")
    success(c, f"Web build at {built}")


@task
def config_gen(c, platform_url="", hosted=False):
    """Generate apps/admin/lib/generated/config.dart.

    hosted=True writes an empty base URL (same origin) and no token, which is
    what the Docker image ships. Otherwise the desk talks to platform_url with
    auth.admin_token as a bearer so desktop/iOS dev builds work without OAuth.
    """
    from tasks._config import load_config

    cfg = load_config()
    auth = cfg.get("auth", {})
    token = "" if hosted else (auth.get("admin_token", "") or "")
    base = "" if hosted else (platform_url or "http://localhost:8090")
    gen_dir = MOBILE / "lib" / "generated"
    gen_dir.mkdir(parents=True, exist_ok=True)
    (gen_dir / "config.dart").write_text(
        f"""\
// GENERATED — do not edit by hand. Never commit — may contain real secrets.
// Re-generate with: uv run inv admin.config-gen

class PlatformConfig {{
  /// kodama-platform origin. Empty means the same origin the web build is served from.
  static const String platformBaseUrl = '{base}';
  /// Static admin bearer for desktop/iOS dev builds; empty in hosted builds.
  static const String adminToken = '{token}';
}}
"""
    )
    info(c, f"  Written {gen_dir / 'config.dart'} (platformBaseUrl={base or '<same origin>'})")
