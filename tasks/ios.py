"""iOS signing: one Apple team for both apps, and the domain association files.

uv run inv ios.team --id=ABCDE12345   # switch both apps to a team
uv run inv ios.check                  # every place agrees
uv run inv ios.check --live           # and kodama.house + Apple's CDN serve it

The team is written once, in apps/apple-team.xcconfig. Xcode includes that
file and the fastlane lanes read it. The App IDs in the apple-app-site-association
files embed it too (TEAM.bundle-id), so `ios.team` rewrites those:
the two web apps' files here (applinks, invite links) and kodama.house's
file in the kodama-website checkout (webcredentials, passkeys).
"""

import json
import re
import urllib.request
from pathlib import Path

from invoke import task

from tasks._utils import error, header, info, success

REPO = Path(__file__).parent.parent
TEAM_FILE = REPO / "apps" / "apple-team.xcconfig"
PLACEHOLDER = "XXXXXXXXXX"
TEAM_RE = re.compile(r"^DEVELOPMENT_TEAM\s*=\s*(\S+)", re.MULTILINE)
APPS = {
    "listener": "house.kodama.listener",
    "donor": "house.kodama.donor",
}
PASSKEY_DOMAIN = "kodama.house"
CDN = "https://app-site-association.cdn-apple.com/a/v1/"


def _team() -> str:
    m = TEAM_RE.search(TEAM_FILE.read_text())
    if not m:
        error(f"{TEAM_FILE.relative_to(REPO)} has no DEVELOPMENT_TEAM line")
    return m.group(1)


def _web_aasa(app: str) -> Path:
    return REPO / "apps" / app / "web" / ".well-known" / "apple-app-site-association"


def _website_aasa() -> Path | None:
    # The kodama-website checkout sits next to kodama, or next to the
    # worktrees folder when this runs from a worktree.
    for base in (REPO.parent, REPO.parent.parent):
        p = base / "kodama-website" / ".well-known" / "apple-app-site-association"
        if p.is_file():
            return p
    return None


def _app_ids(team: str) -> dict[str, str]:
    return {app: f"{team}.{bundle}" for app, bundle in APPS.items()}


@task(help={"id": "The 10-character Apple Developer team ID"})
def team(c, id=""):
    """Point both iOS apps and the association files at one Apple team."""
    team_id = id.strip().upper()
    if not re.fullmatch(r"[A-Z0-9]{10}", team_id) or team_id == PLACEHOLDER:
        error(
            "pass --id=<10-character team ID> (developer.apple.com → Membership details)"
        )

    text = TEAM_FILE.read_text()
    TEAM_FILE.write_text(TEAM_RE.sub(f"DEVELOPMENT_TEAM = {team_id}", text, count=1))
    info(c, f"  {TEAM_FILE.relative_to(REPO)}: {team_id}")

    for app, app_id in _app_ids(team_id).items():
        path = _web_aasa(app)
        data = json.loads(path.read_text())
        for detail in data["applinks"]["details"]:
            detail["appID"] = app_id
        path.write_text(json.dumps(data, indent=2) + "\n")
        info(c, f"  {path.relative_to(REPO)}: applinks {app_id}")

    site = _website_aasa()
    if site is None:
        info(
            c,
            "  kodama-website checkout not found: set kodama.house's webcredentials by hand",
        )
    else:
        data = json.loads(site.read_text())
        data.setdefault("webcredentials", {})["apps"] = list(_app_ids(team_id).values())
        site.write_text(json.dumps(data, separators=(",", ":")) + "\n")
        info(c, f"  {site}: webcredentials {', '.join(_app_ids(team_id).values())}")
        info(
            c,
            "  Commit and push kodama-website too: passkeys in the apps depend on it.",
        )
    check(c)


def _fetch_json(url: str) -> dict | None:
    req = urllib.request.Request(url, headers={"User-Agent": "kodama-ios-check"})
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            return json.loads(resp.read())
    except Exception:  # noqa: BLE001 - report any fetch or parse failure the same way
        return None


def _entitlement_domains(app: str) -> list[str]:
    text = (REPO / "apps" / app / "ios" / "Runner" / "Runner.entitlements").read_text()
    return re.findall(r"<string>((?:applinks|webcredentials):[^<]+)</string>", text)


@task(
    help={
        "live": "Also fetch the association files from the web and Apple's CDN",
        "prod": "With --live, include the prod app hosts (not deployed yet)",
    }
)
def check(c, live=False, prod=False):
    """Check that bundle IDs, team and association files agree."""
    header(c, "Checking iOS signing and domain association...")
    problems: list[str] = []
    team_id = _team()
    if team_id == PLACEHOLDER:
        problems.append(
            f"team not set in {TEAM_FILE.relative_to(REPO)} (run: uv run inv ios.team --id=<ID>)"
        )
    ids = _app_ids(team_id)

    for app, bundle in APPS.items():
        ios = REPO / "apps" / app / "ios"
        pbx = (ios / "Runner.xcodeproj" / "project.pbxproj").read_text()
        if "DEVELOPMENT_TEAM" in pbx:
            problems.append(
                f"{app}: project.pbxproj sets DEVELOPMENT_TEAM; it must come from apple-team.xcconfig"
            )
        runner_ids = set(re.findall(r"PRODUCT_BUNDLE_IDENTIFIER = ([^;]+);", pbx)) - {
            f"{bundle}.RunnerTests"
        }
        if runner_ids != {bundle}:
            problems.append(
                f"{app}: Runner bundle IDs are {sorted(runner_ids)}, expected {bundle}"
            )
        # The entitlements file only counts if every Runner configuration
        # (Debug, Release, Profile) signs with it; the listener shipped
        # without it until 16 Nov, so invite links opened in the browser.
        wired = pbx.count("CODE_SIGN_ENTITLEMENTS = Runner/Runner.entitlements;")
        if wired != 3:
            problems.append(
                f"{app}: {wired} of 3 Runner configurations set CODE_SIGN_ENTITLEMENTS = Runner/Runner.entitlements"
            )
        # App Store upload rejects an NFC entitlement without a purpose string,
        # and the NDEF format (TAG covers NDEF reading) since the iOS 26 SDK.
        ents = (ios / "Runner" / "Runner.entitlements").read_text()
        if "nfc.readersession" in ents:
            if "NFCReaderUsageDescription" not in (ios / "Runner" / "Info.plist").read_text():
                problems.append(f"{app}: NFC entitlement without NFCReaderUsageDescription in Info.plist")
            if "<string>NDEF</string>" in ents:
                problems.append(f"{app}: NFC entitlement lists NDEF; App Store accepts only TAG")
        for cfg in ("Debug", "Release"):
            if (
                "apple-team.xcconfig"
                not in (ios / "Flutter" / f"{cfg}.xcconfig").read_text()
            ):
                problems.append(
                    f"{app}: Flutter/{cfg}.xcconfig does not include apple-team.xcconfig"
                )
        for rel in (
            "fastlane/Appfile",
            "fastlane/Matchfile",
            "fastlane/Fastfile",
            "ExportOptions.plist",
        ):
            if bundle not in (ios / rel).read_text():
                problems.append(f"{app}: {rel} does not name {bundle}")

        domains = _entitlement_domains(app)
        if f"webcredentials:{PASSKEY_DOMAIN}" not in domains:
            problems.append(f"{app}: entitlements lack webcredentials:{PASSKEY_DOMAIN}")
        aasa = json.loads(_web_aasa(app).read_text())
        listed = {d["appID"] for d in aasa["applinks"]["details"]}
        if listed != {ids[app]}:
            problems.append(
                f"{app}: web apple-app-site-association lists {sorted(listed)}, expected {ids[app]}"
            )

    site = _website_aasa()
    if site is not None:
        apps = set(
            json.loads(site.read_text()).get("webcredentials", {}).get("apps", [])
        )
        if not set(ids.values()) <= apps:
            problems.append(
                f"kodama-website webcredentials list {sorted(apps)}, expected {sorted(ids.values())}"
            )

    if live:
        hosts = {PASSKEY_DOMAIN: ("webcredentials", set(ids.values()))}
        for app in APPS:
            for d in _entitlement_domains(app):
                kind, host = d.split(":", 1)
                if kind == "applinks" and (prod or host.startswith("dev.")):
                    hosts[host] = ("applinks", {ids[app]})
        for host, (kind, want) in sorted(hosts.items()):
            for label, url in (
                ("site", f"https://{host}/.well-known/apple-app-site-association"),
                ("Apple CDN", CDN + host),
            ):
                data = _fetch_json(url)
                if data is None:
                    problems.append(f"{host} ({label}): no JSON at {url}")
                    continue
                if kind == "webcredentials":
                    got = set(data.get("webcredentials", {}).get("apps", []))
                else:
                    got = {
                        d.get("appID")
                        for d in data.get("applinks", {}).get("details", [])
                    }
                if want <= got:
                    info(
                        c, f"  {host} ({label}): {kind} lists {', '.join(sorted(want))}"
                    )
                else:
                    problems.append(
                        f"{host} ({label}): {kind} lists {sorted(got)}, expected {sorted(want)}"
                    )

    for p in problems:
        info(c, f"  ✗ {p}")
    if problems:
        error(f"{len(problems)} problem(s)")
    success(c, f"iOS signing consistent for team {team_id}.")
