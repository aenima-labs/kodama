"""The final demo, scripted against hosted dev (docs/16-demo.md).

uv run inv demo.token --code=<invite>   # turn a desk enrollment code into a listener token
uv run inv demo.seed                    # Aino's memorome, Tapio half-way through L1
uv run inv demo.api                     # play the listener scenes as typed turns and check them
uv run inv demo.evals                   # run aenima-grounding and aenima-safety on the desk via kdctl
uv run inv demo.script                  # presenter script and phone run sheet as PDFs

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
            "No listener token. Mint an enrollment link for a test listener on the desk, then run: uv run inv demo.token --code=<code>"
        )
    return LISTENER_TOKEN.read_text().strip()


def _script() -> dict:
    return yaml.safe_load(SCRIPT.read_text())


@task(
    help={
        "code": "Enrollment invite code from the desk (People and passkeys)",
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
    """Seed hosted dev for the demo: Aino's memorome, and Tapio part-way through L1."""
    os.environ["KODAMA_EVAL_TOKEN"] = _secret(
        "KODAMA_EVAL_TOKEN", gcp_secret="kodama-eval-token-dev"
    )
    memorome_mod.bootstrap(c, donor="donor-aino", url=url)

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
        "Seeded. Add listeners and enrollment links on the desk: Presence → Access → People and passkeys.",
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
        "scenes": "Comma list of scene ids (default: all listener and desk scenes)",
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
        "local": "Run gears on this laptop instead of the desk",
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
    """Run the Aino showcase packs.

    The default asks the desk, through kdctl, to run each pack and waits for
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
    presence = script.get("presence") or "donor-aino"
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
    success(c, "Desk evals finished.")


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
    memorome_mod.bootstrap(c, donor="donor-aino", url=url)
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
        presence_name="Aino Kaarnisto",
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

PHONE_CSS = """
@page { size: 80mm 195mm; margin: 4mm; }
body { font: 11pt/1.3 'IBM Plex Serif', Georgia, serif; color: #2f3a28; }
h1 { font: 600 12pt/1.2 'Cinzel', Georgia, serif; margin: 0 0 4pt; }
table { border-collapse: collapse; width: 100%; }
td, th { border-bottom: 1px solid #d8ccb4; padding: 2.5pt 2pt; text-align: left; }
th { font-size: 9pt; }
td:first-child { white-space: nowrap; font-variant-numeric: tabular-nums; font-weight: 600; }
td:nth-child(2) { width: 6mm; color: #7a5c2e; }
p { font-size: 9.5pt; margin: 4pt 0; }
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
    """Render demo/presenter-script.md to a printable PDF, and its run sheet as a phone-width PDF."""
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
    # The phone gets the times first and the slide names short: From–To, slide, what.
    rows = ["| Time | | |", "|---|---|---|"]
    for line in text[text.index("## Run sheet") : text.index("**Behind")].splitlines():
        cells = [x.strip() for x in line.strip().strip("|").split("|")]
        if len(cells) == 5 and cells[3][:1].isdigit():
            rows.append(f"| {cells[3]}–{cells[4]} | {cells[0]} | {cells[1]} |")
    sheet = (
        "# Stopwatch from slide 14\n\n"
        + "\n".join(rows)
        + "\n\n"
        + text[text.index("**Behind") :].split("\n")[0]
    )
    phone = render(sheet, PHONE_CSS, "run-sheet-phone", "Run sheet")
    success(c, f"Wrote {full.relative_to(REPO)} and {phone.relative_to(REPO)}")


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
    --formats=pdf). Also writes the presenter script and run sheet next to it.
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
    for name, label in (
        ("presenter-script", "Presenter_Script"),
        ("run-sheet-phone", "Run_Sheet_Phone"),
    ):
        shutil.copy2(
            DEMO / "out" / f"{name}.pdf",
            folder / f"Kodama_Final_Presentation_v{version}_{label}_{today}.pdf",
        )
    success(
        c,
        f"Wrote {target.name} ({len(out.pages)} pages), the presenter script and the phone run sheet to {folder}",
    )
