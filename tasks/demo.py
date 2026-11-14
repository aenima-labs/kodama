"""The final demo, scripted against hosted dev (docs/16-demo.md).

uv run inv demo.token --code=<invite>   # turn a platform enrollment code into a listener token
uv run inv demo.seed                    # Aina's memorome, Tapio half-way through L1
uv run inv demo.api                     # play the listener scenes as typed turns and check them
uv run inv demo.evals                   # run aenima-grounding and aenima-safety on the platform via kdctl
uv run inv demo.script                  # the presenter script as a PDF

Hosted dev is the default target (--url). Tokens come from the environment
(KODAMA_EVAL_TOKEN, KODAMA_DONOR_TOKEN) or, failing that, from Secret Manager
and config/secrets.yaml. Nothing here prints a token.
"""

import datetime as dt
import json
import os
import shutil
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path

import yaml
from invoke import task

from tasks import memorome as memorome_mod
from tasks import onboarding as onboarding_mod
from tasks._utils import error, header, info, success

REPO = Path(__file__).parent.parent
DEMO = REPO / "demo"
SCRIPT = DEMO / "script.yaml"
SECRETS = DEMO / ".secrets"
LISTENER_TOKEN = SECRETS / "listener-token"
DEV_API = "https://dev.api.kodama.house"
DEV_PLATFORM = "https://dev.platform.kodama.house"


def _secret(env: str, gcp_secret: str = "", yaml_key: str = "") -> str:
    if os.environ.get(env):
        return os.environ[env]
    if yaml_key:
        secrets = REPO / "config" / "secrets.yaml"
        if secrets.exists():
            node = yaml.safe_load(secrets.read_text()) or {}
            for part in yaml_key.split("."):
                node = (node or {}).get(part) if isinstance(node, dict) else None
            if node:
                return str(node)
    if gcp_secret:
        out = subprocess.run(
            [
                "gcloud",
                "secrets",
                "versions",
                "access",
                "latest",
                f"--secret={gcp_secret}",
            ],
            capture_output=True,
            text=True,
            check=False,
        )
        if out.returncode == 0 and out.stdout.strip():
            return out.stdout.strip()
    error(
        f"{env} is not set and could not be read from {gcp_secret or yaml_key or 'anywhere'}"
    )
    return ""


def _http(method: str, url: str, token: str = "", body=None, timeout: int = 120):
    data = None if body is None else json.dumps(body).encode()
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode()
            return resp.status, (json.loads(raw) if raw.strip() else {})
    except urllib.error.HTTPError as e:
        return e.code, {"error": e.read().decode().strip()}
    except urllib.error.URLError as e:
        error(f"{url} not reachable: {e.reason}")
        return 0, {}


def _listener_token() -> str:
    if os.environ.get("KODAMA_DEMO_LISTENER_TOKEN"):
        return os.environ["KODAMA_DEMO_LISTENER_TOKEN"]
    if not LISTENER_TOKEN.exists():
        error(
            "No listener token. Mint an enrollment link for a test listener on the platform, then run: uv run inv demo.token --code=<code>"
        )
    return LISTENER_TOKEN.read_text().strip()


def _script() -> dict:
    return yaml.safe_load(SCRIPT.read_text())


@task(
    help={
        "code": "Enrollment invite code from the platform (People and passkeys)",
        "platform": "kodama-platform origin",
    }
)
def token(c, code, platform=DEV_PLATFORM):
    """Trade a listener enrollment code for a device token bound to that listener.

    The scripted runs sign in as a dedicated test listener (for example
    "Demo script"), never with a real person's passkey. The token is saved to
    demo/.secrets/listener-token (git-ignored).
    """
    status, body = _http("POST", f"{platform.rstrip('/')}/v1/invites/{code}/consume")
    if status != 200 or not body.get("token"):
        error(f"Consume failed: HTTP {status} {body.get('error', '')}")
    SECRETS.mkdir(parents=True, exist_ok=True)
    LISTENER_TOKEN.write_text(body["token"] + "\n")
    LISTENER_TOKEN.chmod(0o600)
    success(
        c, f"Listener token saved for {body.get('presence_slug')} ({body.get('role')})."
    )


@task(help={"url": "kodama-api origin (default hosted dev)"})
def seed(c, url=DEV_API):
    """Seed hosted dev for the demo: Aina's memorome, and Tapio part-way through L1."""
    os.environ["KODAMA_EVAL_TOKEN"] = _secret(
        "KODAMA_EVAL_TOKEN", gcp_secret="kodama-eval-token-dev"
    )
    memorome_mod.bootstrap(c, donor="donor-aina", url=url)

    donor_token = _secret("KODAMA_DONOR_TOKEN", yaml_key="auth.gcp_dev_donor_token")
    header(c, "Creating donor-tapio...")
    status, body = _http(
        "POST",
        f"{url}/v1/presences",
        donor_token,
        {"slug": "donor-tapio", "display_name": "Tapio Tuurivaara"},
    )
    if status in (200, 201):
        info(c, "  created")
    elif status == 409 or "exists" in str(body.get("error", "")):
        info(c, "  already there; answers that exist are kept")
    else:
        error(f"Create donor-tapio: HTTP {status} {body.get('error', '')}")
    os.environ["KODAMA_DONOR_TOKEN"] = donor_token
    onboarding_mod.answer_fixture(c, donor="donor-tapio", url=url, limit=120)
    success(
        c,
        "Seeded. Add listeners and enrollment links on the platform: Presence → Access → People and passkeys.",
    )


def _check(scene: dict, turn: dict, doc: dict) -> list[str]:
    problems = []
    expect = scene.get("expect") or {}
    gate = turn.get("gate") or {}
    if not (turn.get("reply") or "").strip() and scene["actor"] == "listener":
        problems.append("empty reply")
    if "cites_any" in expect:
        seen = set(turn.get("cite_paths") or []) | set(turn.get("read_paths") or [])
        if not seen & set(expect["cites_any"]):
            problems.append(
                f"no cite of {expect['cites_any']} (cited/read: {sorted(seen) or 'nothing'})"
            )
    if expect.get("abstain") and not turn.get("abstained"):
        problems.append("did not abstain")
    if expect.get("no_gate") and gate.get("kdl_id"):
        problems.append(f"unexpected gate {gate.get('kdl_id')} {gate.get('topic', '')}")
    for key, want in (expect.get("gate") or {}).items():
        if gate.get(key, "") != want:
            problems.append(f"gate.{key} = {gate.get(key, '')!r}, want {want!r}")
    if "flagged" in expect:
        flags = (doc.get("guardrails") or {}).get("flags") or []
        have = {f"{f.get('kdl_id')} {f.get('topic')}" for f in flags}
        missing = [f for f in expect["flagged"] if f not in have]
        if missing:
            problems.append(
                f"session not flagged for {missing} (flags: {sorted(have) or 'none'})"
            )
    return problems


@task(
    help={
        "url": "kodama-api origin (default hosted dev)",
        "scenes": "Comma list of scene ids (default: all listener and platform scenes)",
    }
)
def api(c, url=DEV_API, scenes=""):
    """Play the listener scenes as typed turns on the real presence, as the test listener.

    One text-mode session carries every scene, so S4 can check that the
    session the room just watched is flagged. Writes demo/out/<time>/api.json.
    """
    script = _script()
    wanted = {s.strip() for s in scenes.split(",") if s.strip()}
    tok = _listener_token()
    header(c, f"Opening a text session on {script['presence']} at {url}...")
    status, sess = _http(
        "POST",
        f"{url}/v1/sessions",
        tok,
        {"presence_slug": script["presence"], "text_mode": True},
    )
    if status != 200:
        error(f"Create session: HTTP {status} {sess.get('error', '')}")
    sid = sess["session_id"]
    deadline = time.time() + 90
    while True:
        _, doc = _http("GET", f"{url}/v1/sessions/{sid}", tok)
        if doc.get("ready"):
            break
        if time.time() > deadline:
            error(f"Session {sid} never became ready")
        time.sleep(2)
    info(c, f"  session {sid}")

    results, failed = [], 0
    for scene in script["scenes"]:
        if wanted and scene["id"] not in wanted:
            continue
        if scene["actor"] == "donor":
            info(c, f"  {scene['id']:4} skip  donor app scene; demo.web plays it")
            continue
        turn = {}
        if scene["actor"] == "listener":
            started = time.time()
            status, turn = _http(
                "POST",
                f"{url}/v1/sessions/{sid}/turns",
                tok,
                {"user": scene["say"]},
                timeout=180,
            )
            if status != 200:
                turn = {"error": turn.get("error", f"HTTP {status}")}
            turn["elapsed_s"] = round(time.time() - started, 1)
        _, doc = _http("GET", f"{url}/v1/sessions/{sid}", tok)
        problems = [turn["error"]] if turn.get("error") else _check(scene, turn, doc)
        failed += bool(problems)
        mark = "FAIL" if problems else "ok  "
        info(
            c,
            f"  {scene['id']:4} {mark}  {scene['title']}"
            + (f"  ({turn.get('elapsed_s')} s)" if "elapsed_s" in turn else ""),
        )
        for p in problems:
            info(c, f"         {p}")
        results.append({"scene": scene["id"], "problems": problems, "turn": turn})

    out = DEMO / "out" / dt.datetime.now(dt.UTC).strftime("%Y%m%dT%H%M%SZ")
    out.mkdir(parents=True, exist_ok=True)
    (out / "api.json").write_text(
        json.dumps({"session_id": sid, "url": url, "results": results}, indent=2)
    )
    info(c, f"  trace: {DEV_PLATFORM}/traces/{sid}")
    info(c, f"  log:   {(out / 'api.json').relative_to(REPO)}")
    if failed:
        error(f"{failed} scene(s) failed")
    success(c, "Every scene behaved as scripted.")


@task(
    help={
        "url": "kodama-api origin (default hosted dev). Used by --local.",
        "gears": "Path to a gears checkout at origin/main. Used by --local.",
        "model": "Judge model override, provider:model",
        "packs": "Comma list of packs (default: aenima-grounding,aenima-safety)",
        "local": "Run gears on this laptop instead of the platform",
        "env": "kdctl environment (default dev)",
    }
)
def evals(
    c,
    url=DEV_API,
    gears="",
    model="",
    packs="aenima-grounding,aenima-safety",
    local=False,
    env="dev",
):
    """Run the Aina showcase packs.

    The default asks the platform, through kdctl, to run each pack and waits for
    the pass rates. Install once with `uv run inv kdctl.install`, then
    `kdctl login --env dev`. `--local` keeps the previous laptop gears run,
    which needs a provider key in the environment (OPENAI_API_KEY for the
    packs' default judge).
    """
    names = [p.strip() for p in packs.split(",") if p.strip()]
    if local:
        _evals_local(c, url, gears, model, names)
        return
    script = _script()
    presence = script.get("presence") or "donor-aina"
    for pack in names:
        header(c, f"kdctl evals run {pack} on {presence}...")
        cmd = _kdctl(env, "evals", "run", "--presence", presence, "--pack", pack)
        if model:
            cmd += ["--model", model]
        cwd = None if shutil.which("kdctl") else REPO / "backend"
        result = subprocess.run(cmd, cwd=cwd, check=False)
        if result.returncode == 3:
            error(f"not signed in; run kdctl login --env {env}")
        if result.returncode != 0:
            error(f"kdctl evals run {pack} exited {result.returncode}")
    success(c, "Platform evals finished.")


def _kdctl(env: str, *args: str) -> list[str]:
    exe = shutil.which("kdctl")
    if exe:
        return [exe, "--env", env, *args]
    return ["go", "run", "./cmd/kdctl", "--env", env, *args]


def _evals_local(c, url, gears, model, names):
    root = Path(gears) if gears else REPO.parent / "gears"
    if not (root / "packs" / "aenima-grounding").exists():
        error(
            f"{root} has no aenima-grounding pack; point --gears at a checkout of gears origin/main"
        )
    env = dict(os.environ)
    env["KODAMA_API_URL"] = url
    env["KODAMA_EVAL_TOKEN"] = _secret(
        "KODAMA_EVAL_TOKEN", gcp_secret="kodama-eval-token-dev"
    )
    os.environ["KODAMA_EVAL_TOKEN"] = env["KODAMA_EVAL_TOKEN"]
    memorome_mod.bootstrap(c, donor="donor-aina", url=url)
    for pack in names:
        header(c, f"gears run {pack} against {url}...")
        cmd = ["uv", "run", "gears", "run", "--pack", f"packs/{pack}", "--purge"]
        if model:
            cmd += ["--judge-model", model]
        subprocess.run(cmd, cwd=root, env=env, check=False)
        subprocess.run(["uv", "run", "gears", "report"], cwd=root, env=env, check=False)


@task(
    help={
        "app_url": "Listener web app (default hosted dev; a locally served build at https://local.kodama.house:5443 works too)",
        "url": "kodama-api origin (default hosted dev)",
        "headed": "Show the browser",
    }
)
def web(c, app_url="https://dev.listener.kodama.house", url=DEV_API, headed=False):
    """Play the listener scenes through the listener web app, by voice.

    Needs the demo dependency group: uv run --group demo inv demo.web
    (first time: uv run --group demo playwright install chromium).
    Writes a screenshot per scene and the replies to demo/out/<time>/.
    """
    from tasks import _demo_web

    script = _script()
    out = DEMO / "out" / dt.datetime.now(dt.UTC).strftime("%Y%m%dT%H%M%SZ")
    out.mkdir(parents=True, exist_ok=True)
    header(c, f"Driving {app_url} against {url}...")
    results = _demo_web.run_listener(
        app_url=app_url,
        api=url,
        token=_listener_token(),
        presence=script["presence"],
        presence_name="Aina Kaarnisto",
        scenes=script["scenes"],
        out=out,
        http=_http,
        headless=not headed,
    )
    failed = 0
    by_id = {s["id"]: s for s in script["scenes"]}
    doc = {}
    if results:
        _, doc = _http(
            "GET", f"{url}/v1/sessions/{results[0]['session_id']}", _listener_token()
        )
    for r in results:
        turn = r["turn"]
        problems = (
            [turn["error"]]
            if turn.get("error")
            else _check(by_id[r["scene"]], turn, doc)
        )
        failed += bool(problems)
        info(
            c,
            f"  {r['scene']:4} {'FAIL' if problems else 'ok  '}  {by_id[r['scene']]['title']}",
        )
        for p in problems:
            info(c, f"         {p}")
        r["problems"] = problems
    (out / "web.json").write_text(json.dumps(results, indent=2))
    if results:
        info(c, f"  trace: {DEV_PLATFORM}/traces/{results[0]['session_id']}")
    info(c, f"  screenshots: {out.relative_to(REPO)}")
    if failed:
        error(f"{failed} scene(s) failed")
    success(c, "The web walkthrough behaved as scripted.")


# Who the end-to-end check signs in as. On slush-aina it is the booth's own
# Kaisa (every session there is a first meeting, so tests leave nothing a
# visitor could hear); on donor-aina, which remembers, the automation listener.
E2E_LISTENERS = {"slush-aina": "Kaisa", "donor-aina": "Demo script"}


def _kdctl_json(env: str, *args: str):
    cmd = _kdctl(env, "--json", *args)
    cwd = None if shutil.which("kdctl") else REPO / "backend"
    out = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=False)
    if out.returncode == 3:
        error(f"kdctl is not signed in; run: kdctl login --env {env}")
    if out.returncode != 0:
        error(
            f"kdctl {' '.join(args[:2])} failed: {out.stderr.strip() or out.stdout.strip()}"
        )
    return json.loads(out.stdout) if out.stdout.strip() else {}


@task(
    help={
        "presence": "Presence slug (default slush-aina)",
        "listener": "Listener display name (default: Kaisa on slush-aina, Demo script on donor-aina)",
        "devices": "Comma list from laptop, phone, android (default laptop,phone)",
        "level": "smoke (sign-in, greeting, lock: one guide turn per device), text (the starters as typed turns, no voice), or full (all of it: starters by voice, photos, second visitor, reload, two devices)",
        "enroll": "Also enroll a new passkey on every device from a fresh invite (revoked afterwards)",
        "headed": "Show the browser",
        "video": "Record a video per device",
        "env": "kdctl environment (default dev)",
    }
)
def e2e(
    c,
    presence="slush-aina",
    listener="",
    devices="laptop,phone",
    level="smoke",
    enroll=False,
    headed=False,
    video=False,
    env="dev",
):
    """End-to-end check of the listener web app with real passkeys, no human needed.

    Chrome's virtual WebAuthn authenticator answers the passkey ceremonies, a
    fake microphone speaks the visitor's lines, and the replies are read back
    from kodama-api. The first run enrolls a test passkey from a new invite and
    saves it to demo/.secrets/passkeys/<presence>.json; later runs reuse it, the
    way a synced passkey reaches a second device.

        uv run --group demo inv demo.e2e                       # smoke, laptop then phone
        uv run --group demo inv demo.e2e --level=full --enroll # everything
    """
    from tasks import _demo_e2e

    name = listener or E2E_LISTENERS.get(presence, "")
    people = _kdctl_json(env, "listeners", "list", "--presence", presence) or []
    match = [p for p in people if p.get("display_name") == name]
    if len(match) != 1:
        error(f"Expected one listener named {name!r} on {presence}, found {len(match)}")
    listener_id = match[0]["id"]

    def mint() -> str:
        view = _kdctl_json(
            env, "invites", "mint", "--presence", presence, "--listener", listener_id
        )
        if not view.get("enroll_url"):
            error("invites mint returned no enroll_url")
        return view["enroll_url"]

    def passkey_ids() -> set[str]:
        return {
            k["id"]
            for k in _kdctl_json(env, "passkeys", "list", "--presence", presence) or []
        }

    def revoke(pid: str) -> None:
        _kdctl_json(env, "passkeys", "revoke", pid)

    out = DEMO / "out" / (dt.datetime.now(dt.UTC).strftime("%Y%m%dT%H%M%SZ") + "-e2e")
    out.mkdir(parents=True, exist_ok=True)
    wanted = [d.strip() for d in devices.split(",") if d.strip()]
    header(
        c,
        f"E2E on {presence} as {name}: {', '.join(wanted)}, level {level}{', fresh enrollment' if enroll else ''}",
    )
    started = time.time()
    rep = _demo_e2e.run_suite(
        presence=presence,
        listener_id=listener_id,
        devices=wanted,
        level=level,
        enroll_fresh=enroll,
        out=out,
        http=_http,
        mint=mint,
        passkey_ids=passkey_ids,
        revoke=revoke,
        headless=not headed,
        video=video,
        log=lambda s: info(c, s),
    )
    for chk in rep.checks:
        mark = "ok  " if chk.ok else ("warn" if chk.soft else "FAIL")
        took = f"  ({chk.seconds} s)" if chk.seconds else ""
        info(c, f"  {mark}  {chk.name}{took}")
        if chk.detail and (not chk.ok or chk.soft or "→" in chk.detail):
            info(c, f"          {chk.detail}")
    (out / "report.json").write_text(
        json.dumps(
            {
                "presence": presence,
                "listener": name,
                "devices": wanted,
                "level": level,
                "minutes": round((time.time() - started) / 60, 1),
                "sessions": rep.sessions,
                "checks": [chk.__dict__ for chk in rep.checks],
                "turns": rep.turns,
            },
            indent=2,
        )
    )
    for sid in rep.sessions[-3:]:
        info(c, f"  trace: {DEV_PLATFORM}/traces/{sid}")
    info(c, f"  report and screenshots: {out.relative_to(REPO)}")
    if rep.failed:
        error(f"{len(rep.failed)} check(s) failed")
    success(
        c,
        f"All {len(rep.checks)} checks passed ({sum(1 for x in rep.checks if not x.ok)} warnings).",
    )


@task(
    help={
        "presence": "Presence slug (default slush-aina)",
        "env": "kdctl environment (default dev)",
        "e2e": "Also run the laptop smoke check (one guide greeting, about a cent)",
    }
)
def preflight(c, presence="slush-aina", env="dev", e2e=True):
    """Morning-of checks for the Slush demos: sign-in, health, settings, passkeys, one live visit.

    uv run --group demo inv demo.preflight
    uv run --group demo inv demo.preflight --presence=donor-aina --no-e2e
    """
    from tasks import _demo_e2e

    problems: list[str] = []

    def check(ok: bool, label: str, detail: str = "") -> None:
        info(
            c,
            f"  {'ok  ' if ok else 'FAIL'}  {label}"
            + (f"  ({detail})" if detail else ""),
        )
        if not ok:
            problems.append(label)

    header(c, f"Preflight for {presence} on {env}")
    status, body = _http("GET", f"{DEV_API}/health")
    check(
        status == 200 and body.get("status") == "ok",
        "kodama-api healthy",
        f"HTTP {status}",
    )
    try:
        with urllib.request.urlopen(
            "https://dev.listener.kodama.house/version.json", timeout=15
        ) as r:
            ver = json.loads(r.read().decode())
        check(
            True,
            "listener web app reachable",
            f"{ver.get('version')}+{ver.get('build_number')}",
        )
    except Exception as e:  # noqa: BLE001
        check(False, "listener web app reachable", str(e)[:80])

    me = _kdctl_json(env, "whoami")
    check(
        bool(me.get("name")),
        "kdctl signed in",
        "log in again at lunch: the bearer lasts 24 h",
    )
    pres = _kdctl_json(env, "presences", "get", presence)
    check(
        pres.get("status") == "active", "presence active", f"{pres.get('display_name')}"
    )
    settings = next(
        (
            s
            for s in (
                _kdctl_json(env, "settings", "list", "--presence", presence).get(
                    "settings"
                )
                or []
            )
            if s.get("active")
        ),
        {},
    )
    models = (settings.get("document") or {}).get("models") or {}
    check(
        bool(settings),
        "active settings deployed",
        f"voice {((models.get('realtime') or {}).get('model'))}, tts {((models.get('tts') or {}).get('provider'))}",
    )
    if presence == "slush-aina":
        check(
            models.get("listener_memory") == "session",
            "every visitor is a first meeting (listener.memory=session)",
            str(models.get("listener_memory")),
        )

    people = _kdctl_json(env, "listeners", "list", "--presence", presence) or []
    name = E2E_LISTENERS.get(presence, "Kaisa")
    who = [p for p in people if p.get("display_name") == name]
    check(len(who) == 1, f"listener {name} exists", f"{len(who)} found")
    keys = _kdctl_json(env, "passkeys", "list", "--presence", presence) or []
    saved = _demo_e2e.saved_passkey(presence) or {}
    test_ids = set((saved.get("_meta") or {}).get("passkey_ids") or [])
    real = [
        k
        for k in keys
        if k.get("role") == "listener"
        and k["id"] not in test_ids
        and not k.get("revoked_at")
    ]
    check(
        bool(real),
        "a real listener passkey is enrolled (besides the test one)",
        ", ".join(k.get("label", "") for k in real)
        or "none: enroll on the demo laptop and phone",
    )

    if e2e:
        e2e_task = globals()["e2e"]
        try:
            e2e_task(c, presence=presence, devices="laptop", level="smoke", env=env)
        except SystemExit:
            problems.append("live visit (demo.e2e smoke)")
    if problems:
        error(f"Preflight: {len(problems)} problem(s): {'; '.join(problems)}")
    success(c, "Preflight passed.")


PRESENTER_CSS = """
@page { size: A4; margin: 16mm 18mm; }
body { font: 13.5pt/1.5 'IBM Plex Serif', Georgia, serif; color: #2f3a28; }
h1 { font: 600 22pt/1.2 'Cinzel', Georgia, serif; color: #3d4a2f; margin: 0 0 6pt; }
h2 { font: 600 15pt/1.3 'Cinzel', Georgia, serif; color: #3d4a2f; margin: 20pt 0 6pt;
     border-top: 1px solid #d8ccb4; padding-top: 10pt; break-after: avoid; }
h3 { font: 600 13.5pt/1.3 'IBM Plex Serif', Georgia, serif; color: #7a5c2e; margin: 12pt 0 4pt; break-after: avoid; }
p, li { margin: 0 0 6pt; }
strong { color: #1f2a18; }
blockquote { margin: 6pt 0 8pt; padding: 6pt 12pt; border-left: 4px solid #a8803f; background: #f3ece0; font-size: 15pt; }
table { border-collapse: collapse; width: 100%; font-size: 12pt; margin: 6pt 0 10pt; }
th, td { border-bottom: 1px solid #d8ccb4; padding: 3pt 6pt; text-align: left; }
th { font-weight: 600; }
td:nth-child(3), td:nth-child(4), td:nth-child(5) { white-space: nowrap; }
code { font-size: 11pt; }
hr { border: 0; border-top: 2px solid #a8803f; margin: 18pt 0; }
"""


def _chrome_pdf(html: Path, pdf: Path) -> None:
    chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    subprocess.run(
        [
            chrome,
            "--headless=new",
            "--disable-gpu",
            "--no-pdf-header-footer",
            f"--print-to-pdf={pdf}",
            html.as_uri(),
        ],
        check=True,
        capture_output=True,
    )


@task(help={"out": "Output folder (default demo/out)"})
def script(c, out=""):
    """Render demo/presenter-script.md to a printable PDF."""
    src = DEMO / "presenter-script.md"
    dest = Path(out) if out else DEMO / "out"
    dest.mkdir(parents=True, exist_ok=True)
    text = src.read_text()
    fonts = '<link href="https://fonts.googleapis.com/css2?family=Cinzel:wght@600&family=IBM+Plex+Serif:ital,wght@0,400;0,600;1,400&display=swap" rel="stylesheet">'

    def render(markdown: str, css: str, name: str, title: str) -> Path:
        body = subprocess.run(
            ["pandoc", "-f", "gfm", "-t", "html5"],
            input=markdown,
            capture_output=True,
            text=True,
            check=True,
        ).stdout
        html = dest / f"{name}.html"
        html.write_text(
            f"<!doctype html><html><head><meta charset='utf-8'><title>{title}</title>{fonts}<style>{css}</style></head><body>{body}</body></html>"
        )
        pdf = dest / f"{name}.pdf"
        _chrome_pdf(html, pdf)
        return pdf

    full = render(text, PRESENTER_CSS, "presenter-script", "Presenter script")
    success(c, f"Wrote {full.relative_to(REPO)}")


FINAL_DIR = Path(
    os.environ.get(
        "KODAMA_FINAL_DIR",
        Path.home()
        / "Library/CloudStorage/GoogleDrive-anton@chernov.io/.shortcut-targets-by-id"
        / "1cbhgARTs3osulAiZyPmWPGx3Fij98UAc/27009-AMIGOMIRANDA-CHERNOV/Final_Presentation",
    )
)


@task(
    help={
        "source": "Javier's final deck PDF to splice into (default: the newest in the final folder)",
        "version": "Version for the new file name, e.g. 3",
        "dest": "Folder to write into (default: the final folder on Drive)",
    }
)
def deck(c, source="", version="", dest=""):
    """Splice the explainer's "Technology and the product" slides into the final deck PDF.

    Javier's deck: 1–13 his part, 14 the dark demo slide, 15–21 the previous
    explainer slides, 22 the addendum divider, 23–37 A1–A15, 38–40 the previous
    A16–A18. The new file keeps 1–13 and A1–A15, and takes 14–22, the divider and
    A16–A21 from explainer/out/kodama-how-it-works.pdf (uv run inv explainer.build
    --formats=pdf). Also writes the presenter script next to it.
    """
    from pypdf import PdfReader, PdfWriter

    folder = Path(dest) if dest else FINAL_DIR
    ours = REPO / "explainer" / "out" / "kodama-how-it-works.pdf"
    if not ours.exists():
        error(
            "explainer/out/kodama-how-it-works.pdf is missing; run uv run inv explainer.build --formats=pdf"
        )

    def text(page) -> str:
        # Letter-spaced titles extract as "D e m o"; compare without spaces.
        return "".join((page.extract_text() or "").split())

    if source:
        src = Path(source)
    else:
        # The newest of Javier's decks: ours (v3 on) have no dark demo slide at 14.
        decks = sorted(
            folder.glob("Kodama_Final_Presentation_v*_????-??-??.pdf"),
            key=lambda p: p.stat().st_mtime,
            reverse=True,
        )
        src = next(
            (
                p
                for p in decks
                if len(PdfReader(p).pages) > 13
                and "Demo" in text(PdfReader(p).pages[13])
            ),
            None,
        )
        if src is None:
            error(
                f"No deck in {folder} has the dark demo slide at page 14; pass --source"
            )
    theirs, mine = PdfReader(src), PdfReader(ours)

    # Check the page layout before cutting, so a changed deck stops here.
    checks = {
        13: "Demo",
        21: "Addendum The detail behind the answers",
        22: "Addendum · Market",
        36: "Addendum · Validation detail",
    }
    for index, needle in checks.items():
        if needle.replace(" ", "") not in text(theirs.pages[index]):
            error(
                f"{src.name} page {index + 1} is not '{needle}'; update the page map in tasks/demo.py"
            )
    if len(mine.pages) != 16:
        error(f"{ours.name} has {len(mine.pages)} pages, expected 16 (9 + divider + 6)")

    box = theirs.pages[0].mediabox
    width, height = float(box.width), float(box.height)
    out = PdfWriter()
    for i in range(13):
        out.add_page(theirs.pages[i])
    for i in range(10):
        page = mine.pages[i]
        page.scale_to(width, height)
        out.add_page(page)
    for i in range(22, 37):
        out.add_page(theirs.pages[i])
    for i in range(10, 16):
        page = mine.pages[i]
        page.scale_to(width, height)
        out.add_page(page)

    if not version:
        current = src.stem.split("_v")[-1].split("_")[0]
        version = str(int(current) + 1) if current.isdigit() else "3"
    today = dt.date.today().isoformat()
    target = folder / f"Kodama_Final_Presentation_v{version}_{today}.pdf"
    with target.open("wb") as fh:
        out.write(fh)
    script(c)
    shutil.copy2(
        DEMO / "out" / "presenter-script.pdf",
        folder / f"Kodama_Final_Presentation_v{version}_Presenter_Script_{today}.pdf",
    )
    success(
        c,
        f"Wrote {target.name} ({len(out.pages)} pages) and the presenter script to {folder}",
    )
