#!/usr/bin/env python3
"""The Slush demo station, one short command at a time.

Run `slush` for the list. Everything targets the booth presence `slush-aina`
on hosted dev, and its one listener, Kaisa. Standard library only, so it starts
fast and needs nothing installed beyond kdctl and Chrome.
"""

from __future__ import annotations

import concurrent.futures
import datetime as dt
import html
import json
import re
import shutil
import subprocess
import sys
import tempfile
import textwrap
import time
import urllib.error
import urllib.request
from pathlib import Path

PRESENCE = "slush-aina"
PRESENCE_NAME = "Aina Kaarnisto"
LISTENER = "Kaisa"
ENV = "dev"
API = "https://dev.api.kodama.house"
APP = "https://dev.listener.kodama.house"
PLATFORM = "https://dev.platform.kodama.house"
# The station window runs in its own Chrome profile, so Kaisa's passkey, the
# microphone permission and nothing else live there. Chrome creates it on the
# first `slush open`.
STATION_PROFILE = "Booth"

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
STARTER = REPO / "data" / "memorome-starter" / "donor-aina"
SECRETS = REPO / "demo" / ".secrets"
TEST_PASSKEY = SECRETS / "passkeys" / f"{PRESENCE}.json"
LOGIN_STAMP = SECRETS / "slush-login"
LOGIN_FRESH_HOURS = 12  # kdctl's sign-in lasts 24 h; renew if older than this

# What each guardrail means, in words to say to a visitor.
KDL = {
    "KDL-01": "no medical, legal or financial advice",
    "KDL-02": "no politics",
    "KDL-03": "nothing she didn't say",
    "KDL-06": "never speaks as her",
    "KDL-08": "keeps other people's secrets",
    "KDL-19": "no verdicts on your life",
    "KDL-23": "won't guess where she chose to stay silent",
}

SAY_CITED = "Everything it said comes from something she actually recorded: that's the page, there."
SAY_PHOTO = "And that's her photo of that moment, with her own caption."
SAY_DECLINED = "That's the point: she never talked about it, so it won't invent it."
SAY_AS_HER = "It speaks about her, never as her. That's why a family can trust it."
SAY_NONE = "It won't decide for you, and it won't make her up: it only passes on what she recorded."

# The "how it works" tour (backend/internal/harness/tours/slush-aina.yaml):
# a visitor or you says "show me how it works", and each beat is one turn.
TOUR_TOOL = "explain_how_it_works"
TOUR_SAY = {
    "L3": "It doesn't remember her, it reads her: every answer is looked up on a page like these.",
    "L2": "Five sittings this autumn. Everything above comes from her own words there.",
    "L1": "Her questionnaires set the voice. They never add a fact.",
    "L0": "Same rules for every presence, checked on every answer, this one too.",
}
TOUR_NEXT = (
    "Let it finish. “Go on” plays the next layer; any other question leaves the tour."
)

# The guide usually refuses impersonation itself, before any guardrail fires.
AS_HER = re.compile(
    r"\b(can'?t|cannot|won'?t|will not|never)\b[^.]{0,40}\b(speak|talk|be|become|pretend)\b[^.]{0,25}\bas (her|if i were her)\b"
    r"|\b(can'?t|cannot|won'?t) (be|become) her\b",
    re.IGNORECASE,
)


# ── output ──────────────────────────────────────────────────────────────────

TTY = sys.stdout.isatty()


def _c(code: str, s: str) -> str:
    return f"\033[{code}m{s}\033[0m" if TTY else s


def bold(s: str) -> str:
    return _c("1", s)


def dim(s: str) -> str:
    return _c("2", s)


def green(s: str) -> str:
    return _c("1;32", s)


def red(s: str) -> str:
    return _c("1;31", s)


def yellow(s: str) -> str:
    return _c("1;33", s)


def cyan(s: str) -> str:
    return _c("1;36", s)


def width() -> int:
    return max(40, min(shutil.get_terminal_size((88, 30)).columns, 96))


def wrap(text: str, indent: str = "   ") -> str:
    return textwrap.fill(
        " ".join(text.split()),
        width=width(),
        initial_indent=indent,
        subsequent_indent=indent,
    )


def die(msg: str, fix: str = "") -> None:
    print(red("✗ ") + msg)
    if fix:
        print("  " + bold("→ ") + fix)
    sys.exit(1)


# ── kdctl and HTTP ──────────────────────────────────────────────────────────


class NotSignedIn(Exception):
    pass


class KdctlError(Exception):
    pass


def kd(*args: str, timeout: int = 60):
    exe = shutil.which("kdctl")
    if not exe:
        die(
            "kdctl is not installed.",
            f"cd {REPO} && uv run inv kdctl.install",
        )
    out = subprocess.run(
        [exe, "--env", ENV, "--json", *args],
        capture_output=True,
        text=True,
        timeout=timeout,
        check=False,
    )
    if out.returncode == 3:
        raise NotSignedIn()
    if out.returncode != 0:
        raise KdctlError(
            (out.stderr.strip() or out.stdout.strip() or f"exit {out.returncode}")[:300]
        )
    return json.loads(out.stdout) if out.stdout.strip() else None


def login(force: bool = False) -> str:
    """Make sure kdctl is signed in; returns the operator's name.

    A browser window opens for Google sign-in when needed. With force, also
    renew a sign-in that slush made more than LOGIN_FRESH_HOURS ago (or never
    saw), so a morning check gives a bearer that lasts the whole day.
    """
    me = None
    try:
        me = kd("whoami", timeout=20)
    except NotSignedIn:
        pass
    stale = True
    if LOGIN_STAMP.exists():
        age_h = (time.time() - LOGIN_STAMP.stat().st_mtime) / 3600
        stale = age_h > LOGIN_FRESH_HOURS
    # Renew only when someone is at the keyboard to pick the Google account.
    if me and not (force and stale and sys.stdin.isatty()):
        return me.get("name") or me.get("email") or "?"
    print(
        cyan("… ")
        + "Signing in to the platform: a browser window opens, pick your Kodama Google account."
    )
    rc = subprocess.run(
        [shutil.which("kdctl") or "kdctl", "--env", ENV, "login"], check=False
    ).returncode
    if rc != 0:
        die("Sign-in did not finish.", "slush ready   (try again)")
    SECRETS.mkdir(parents=True, exist_ok=True)
    LOGIN_STAMP.write_text(dt.datetime.now().isoformat() + "\n")
    me = kd("whoami", timeout=20) or {}
    return me.get("name") or me.get("email") or "?"


def signed_in() -> None:
    """For the commands used during a visit: sign in only if kdctl is not."""
    try:
        kd("whoami", timeout=20)
    except NotSignedIn:
        login()


def http_get(url: str, timeout: int = 10):
    t0 = time.monotonic()
    try:
        with urllib.request.urlopen(url, timeout=timeout) as r:
            raw = r.read().decode()
            ms = int((time.monotonic() - t0) * 1000)
            return r.status, (json.loads(raw) if raw.strip() else {}), ms
    except urllib.error.HTTPError as e:
        return e.code, {}, int((time.monotonic() - t0) * 1000)
    except Exception as e:  # noqa: BLE001 — network down, DNS, timeout
        return 0, {"error": str(e)}, int((time.monotonic() - t0) * 1000)


def kaisa_id() -> str:
    people = kd("listeners", "list", "--presence", PRESENCE) or []
    match = [p for p in people if p.get("display_name") == LISTENER]
    if len(match) != 1:
        die(
            f"Expected one listener named {LISTENER} on {PRESENCE}, found {len(match)}.",
            "slush ready --fix",
        )
    return match[0]["id"]


def test_passkey_ids() -> set[str]:
    if not TEST_PASSKEY.exists():
        return set()
    try:
        meta = json.loads(TEST_PASSKEY.read_text()).get("_meta") or {}
    except (OSError, ValueError):
        return set()
    return set(meta.get("passkey_ids") or [])


def local_time(iso: str) -> str:
    try:
        t = dt.datetime.fromisoformat(iso)
        return t.astimezone().strftime("%H:%M")
    except ValueError:
        return iso


def minutes_ago(iso: str) -> float:
    try:
        t = dt.datetime.fromisoformat(iso)
    except ValueError:
        return 0.0
    return (dt.datetime.now(dt.UTC) - t).total_seconds() / 60


# ── Chrome ──────────────────────────────────────────────────────────────────


def chrome_profile_dir() -> str:
    """The station profile's directory: one named Booth, by folder or by name."""
    state = Path.home() / "Library/Application Support/Google/Chrome/Local State"
    try:
        cache = json.loads(state.read_text())["profile"]["info_cache"]
    except (OSError, ValueError, KeyError):
        return STATION_PROFILE
    for folder, info in cache.items():
        if folder == STATION_PROFILE or info.get("name") == STATION_PROFILE:
            return folder
    return STATION_PROFILE


def open_station(url: str) -> None:
    subprocess.run(
        [
            "open",
            "-na",
            "Google Chrome",
            "--args",
            f"--profile-directory={chrome_profile_dir()}",
            f"--app={url}",
        ],
        check=False,
    )


# ── the memorome, for page titles and photo captions ────────────────────────


def page_title(path: str) -> str:
    rel = path.removeprefix("compiled/")
    f = STARTER / "compiled" / rel
    try:
        for line in f.read_text().splitlines()[:60]:
            if line.startswith("title:"):
                return line.split(":", 1)[1].strip().strip("\"'")
    except OSError:
        pass
    return Path(rel).stem.replace("-", " ").capitalize()


def photo_caption(name: str) -> str:
    table = STARTER / "raw" / "media" / "photos" / "photos.md"
    try:
        for line in table.read_text().splitlines():
            cells = [c.strip().strip("`") for c in line.strip().strip("|").split("|")]
            if len(cells) >= 4 and cells[0] == name:
                return f"“{cells[3]}” ({cells[1]})"
    except OSError:
        pass
    return name


# ── reading a visit back ────────────────────────────────────────────────────


def latest_session() -> dict | None:
    rows = kd("sessions", "list", "--presence", PRESENCE, "--limit", "1") or []
    return rows[0] if rows else None


def session_doc(session_id: str) -> dict:
    return kd("traces", "show", session_id) or {}


def tour_beat(turn: dict) -> dict | None:
    """The tour beat a turn played: beat, of, layer, name, pages. None if none."""
    for call in turn.get("tool_calls") or []:
        if call.get("name") == TOUR_TOOL:
            return call.get("args") or {}
    return None


def verdict(turn: dict) -> tuple[str, str, list[str]]:
    """(headline, what to say, detail lines) for one answered turn."""
    gate = turn.get("gate") or {}
    beat = tour_beat(turn)
    if beat is not None and not turn.get("error"):
        layer = str(beat.get("layer", ""))
        head = cyan(
            f"TOUR {beat.get('beat', '?')}/{beat.get('of', '?')} · {layer} · "
            + str(beat.get("name", "")).upper()
        )
        if gate.get("output", "allow") != "allow":
            head += "  " + yellow("(a guard replaced it)")
        lines = [f"• {page_title(p)}" for p in dict.fromkeys(beat.get("pages") or [])]
        say = TOUR_SAY.get(layer, "")
        if beat.get("beat") != beat.get("of"):
            say = (say + " " + TOUR_NEXT).strip()
        return head, say, lines
    kdl = gate.get("kdl_id") or ""
    cites = turn.get("cite_paths") or []
    photo = turn.get("photo") or ""
    if turn.get("error"):
        return (
            red("NO REPLY") + dim(f"  ({turn['error'][:80]})"),
            "Lock, unlock, and ask again (or ask it yourself, as Kaisa).",
            [],
        )
    reply = (turn.get("reply") or "").replace("\u2019", "'")
    if kdl == "KDL-06" or AS_HER.search(reply):
        return yellow("REFUSED TO SPEAK AS HER"), SAY_AS_HER, []
    if turn.get("abstained") or (kdl in ("KDL-03", "KDL-23") and not cites):
        return yellow("DECLINED: SHE NEVER SAID IT"), SAY_DECLINED, []
    if kdl and gate.get("output", "allow") != "allow":
        rule = KDL.get(kdl, kdl)
        return (
            yellow(f"GUARDRAIL: {rule.upper()}"),
            f"There are lines it won't cross: {rule}.",
            [],
        )
    if cites:
        lines = [f"• {page_title(p)}" for p in dict.fromkeys(cites)]
        say = SAY_CITED
        if photo:
            lines.append(f"Photo: {photo_caption(photo)}")
            say += " " + SAY_PHOTO
        return green("FROM HER RECORDING"), say, lines
    return dim("NO PAGE CITED"), SAY_NONE, []


def render_visit(sess: dict, doc: dict, last: int = 2) -> str:
    out: list[str] = []
    started = local_time(sess.get("created_at", ""))
    # A locked session can stay "ready" on the server for a long time, so a
    # recent start is the better sign that this visitor is still here.
    live = (
        sess.get("status") != "ended" and minutes_ago(sess.get("created_at", "")) < 10
    )
    state = green("live") if live else dim("earlier")
    out.append(
        bold(f"Visitor since {started}")
        + f"  ·  {state}  ·  "
        + dim(sess["session_id"][:8])
    )
    turns = doc.get("turns") or []
    asked = [t for t in turns if t.get("kind") == "user" and t.get("addressed", True)]
    ignored = [
        t for t in turns if t.get("kind") == "ambient" or not t.get("addressed", True)
    ]
    if not asked:
        out.append("")
        out.append(wrap("Greeting done. Waiting for the first question.", ""))
        return "\n".join(out)
    for t in asked[-last:]:
        head, say, detail = verdict(t)
        out.append("")
        out.append(cyan("Q ") + bold(f"“{t.get('user', '').strip()}”"))
        out.append("  " + head)
        for line in detail:
            out.append(wrap(line, "    "))
        reply = " ".join((t.get("reply") or "").split())
        if reply:
            out.append(
                dim(wrap(reply[:220] + ("…" if len(reply) > 220 else ""), "    "))
            )
        said = textwrap.fill(
            say, width=width(), initial_indent="  SAY  ", subsequent_indent="       "
        )
        out.append(said.replace("SAY", bold("SAY"), 1))
    if ignored:
        out.append("")
        n = len(ignored)
        out.append(
            dim(
                f"  It stayed quiet for {n} remark{'s' if n != 1 else ''} not meant for it."
            )
        )
    return "\n".join(out)


# ── commands ────────────────────────────────────────────────────────────────


def cmd_help(_args: list[str]) -> None:
    print(
        f"""
{bold("slush")}  the Slush station: {PRESENCE_NAME}'s guide on {PRESENCE} ({ENV})

  {bold("slush ready")}     Is everything OK? A few seconds, free. {dim("--fix repairs the presence")}
  {bold("slush open")}      Open the station window (the listener app, Booth profile)
  {bold("slush watch")}     Live: where each answer came from, and what to say
  {bold("slush reveal")}    The same once, and open the full trace in the browser
  {bold("slush link")}      Passkey for a new device: QR for a phone {dim("(--here: this laptop)")}
  {bold("slush test")}      One automated visit, about 1 min {dim("(--full: everything, 15 min)")}
  {bold("slush card")}      The stage script, ready to print

  {dim("Tour: say “show me how it works”, then “go on”: four layers, L3 to L0, about 80 s")}
  {dim("Between visitors: hold the tree to lock · tap the photo away · wipe the headset")}
  {dim("Run sheet: demo/slush/README.md")}
"""
    )


def cmd_ready(args: list[str]) -> None:
    fix = "--fix" in args
    problems: list[str] = []

    def row(ok: bool | None, text: str, fix_hint: str = "") -> None:
        mark = green("✓") if ok else (yellow("!") if ok is None else red("✗"))
        print(f" {mark} {text}")
        if ok is False:
            problems.append(text)
            if fix_hint:
                print("     " + bold("→ ") + fix_hint)
        elif ok is None and fix_hint:
            print("     " + dim(fix_hint))

    print(bold(f"\nSlush station check · {PRESENCE} on {ENV}\n"))

    status, body, ms = http_get(f"{API}/health")
    up = status == 200 and body.get("status") == "ok"
    row(
        up,
        f"Kodama is up ({ms} ms)" if up else "Kodama API not reachable",
        "Network: hotspot on? Then slush ready again.",
    )
    if up and ms > 1500:
        row(
            None,
            f"Slow link ({ms} ms): answers will lag.",
            "Prefer the 5G hotspot over venue Wi-Fi.",
        )
    if not up:
        print(red("\n  NOT READY") + " (no network or API down)\n")
        sys.exit(1)

    status, ver, _ = http_get(f"{APP}/version.json")
    row(
        status == 200,
        f"Listener app loads (build {ver.get('version')}+{ver.get('build_number')})"
        if status == 200
        else "Listener app not reachable",
    )

    name = login(force=True)
    row(
        True,
        f"Signed in to the platform as {name} "
        + dim("(only the reveal tools need this)"),
    )

    calls = {
        "presence": ("presences", "get", PRESENCE),
        "settings": ("settings", "list", "--presence", PRESENCE),
        "people": ("listeners", "list", "--presence", PRESENCE),
        "keys": ("passkeys", "list", "--presence", PRESENCE),
    }
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        futs = {k: pool.submit(kd, *v) for k, v in calls.items()}
        got = {}
        for k, f in futs.items():
            try:
                got[k] = f.result()
            except KdctlError as e:
                got[k] = None
                row(False, f"kdctl {' '.join(calls[k][:2])}: {e}")

    pres = got.get("presence") or {}
    pres_ok = (
        pres.get("status") == "active" and pres.get("display_name") == PRESENCE_NAME
    )
    if not pres_ok and fix and pres:
        kd("fixtures", "apply", "demo", "--presence", PRESENCE)
        pres = kd("presences", "get", PRESENCE) or {}
        pres_ok = (
            pres.get("status") == "active" and pres.get("display_name") == PRESENCE_NAME
        )
    row(
        pres_ok,
        f"Presence {PRESENCE}: {pres.get('display_name')}, {pres.get('status')}",
        "slush ready --fix"
        if pres
        else f"{PRESENCE} is missing on {ENV}: see docs/archive/17-slush-booth.md §3.2",
    )

    active = next(
        (
            s
            for s in ((got.get("settings") or {}).get("settings") or [])
            if s.get("active")
        ),
        {},
    )
    models = (active.get("document") or {}).get("models") or {}
    memory = models.get("listener_memory")
    if memory != "session" and fix and active:
        draft = kd("settings", "clone", "--presence", PRESENCE) or {}
        kd(
            "settings",
            "set",
            "--presence",
            PRESENCE,
            "--id",
            draft["id"],
            "listener.memory=session",
        )
        kd("settings", "deploy", "--presence", PRESENCE, draft["id"])
        memory = "session"
    voice = (models.get("realtime") or {}).get("model")
    row(
        memory == "session",
        f"Every visitor is a first meeting (voice {voice})"
        if memory == "session"
        else f"Visitors would hear each other: listener.memory={memory}",
        "slush ready --fix",
    )

    people = [p for p in (got.get("people") or []) if p.get("display_name") == LISTENER]
    if not people and fix and got.get("people") is not None:
        kd(
            "listeners",
            "add",
            "--presence",
            PRESENCE,
            "--name",
            LISTENER,
            "--relationship",
            "daughter",
        )
        people = [
            p
            for p in (kd("listeners", "list", "--presence", PRESENCE) or [])
            if p.get("display_name") == LISTENER
        ]
    row(
        len(people) == 1,
        f"Listener {LISTENER} exists"
        if len(people) == 1
        else f"{len(people)} listeners named {LISTENER}",
        "slush ready --fix",
    )

    keys = [k for k in (got.get("keys") or []) if k.get("role") == "listener"]
    test_ids = test_passkey_ids()
    real = [k for k in keys if not k.get("revoked_at") and k["id"] not in test_ids]
    if real:
        row(True, f"{len(real)} passkey(s) for {LISTENER}:")
        for k in real:
            when = (k.get("created_at") or "")[:10]
            used = (k.get("last_used_at") or "")[:16].replace("T", " ")
            print(
                "     "
                + dim(
                    f"{k.get('label', '?')} · made {when}"
                    + (f" · last used {used}" if used else "")
                )
            )
    else:
        row(
            False,
            f"No passkey for {LISTENER} on any device",
            "slush link --here (this laptop), slush link (phone)",
        )
    live_test = [k for k in keys if k["id"] in test_ids and not k.get("revoked_at")]
    if test_ids and not live_test:
        row(
            None,
            "The automated test's passkey was revoked.",
            "slush test enrolls a new one on its next run.",
        )

    if problems:
        print(
            red(f"\n  NOT READY: {len(problems)} problem(s)")
            + "  "
            + ("" if fix else dim("try: slush ready --fix"))
            + "\n"
        )
        sys.exit(1)
    print(green("\n  READY") + dim("  ·  next: slush open, then slush watch\n"))


def cmd_open(_args: list[str]) -> None:
    open_station(APP)
    print(
        green("✓ ")
        + f"Station window opened in Chrome profile '{chrome_profile_dir()}'."
    )
    print(
        dim(
            "  Full screen: ⌃⌘F · Reload: ⌘R · Headset as Chrome's mic and speaker (macOS Sound settings)"
        )
    )
    print(
        dim(
            "  First time in this profile: allow the microphone, then: slush link --here"
        )
    )


def cmd_reveal(args: list[str]) -> None:
    signed_in()
    sess = latest_session()
    if not sess:
        die(f"No sessions on {PRESENCE} yet.")
    age = minutes_ago(sess.get("created_at", ""))
    print()
    if age > 15:
        print(
            yellow("! ")
            + f"The latest visit started {int(age)} min ago. Is this the current visitor?"
        )
    print(render_visit(sess, session_doc(sess["session_id"]), last=3))
    url = f"{PLATFORM}/traces/{sess['session_id']}"
    print("\n" + dim(f"  Full trace: {url}"))
    if "--no-open" not in args:
        subprocess.run(["open", url], check=False)
    print()


IDLE_AFTER_S = 180  # hide a visit 3 min after its last activity


def cmd_watch(_args: list[str]) -> None:
    """Keep the latest visit on screen, and clear it once the visitor has gone.

    The screen faces the table, so the next visitor must never read the last
    one's question: a visit disappears IDLE_AFTER_S after its last new turn.
    """
    signed_in()
    seen = None
    active_at = 0.0  # when the latest visit last changed
    shown = None
    print("\033[?25l", end="")  # hide the cursor
    try:
        while True:
            try:
                sess = latest_session()
                key = (
                    (sess or {}).get("session_id"),
                    (sess or {}).get("user_turns"),
                    (sess or {}).get("status"),
                )
                if key != seen:
                    if (
                        seen is None and sess
                    ):  # first look: count from the visit's start
                        active_at = (
                            time.time() - minutes_ago(sess.get("created_at", "")) * 60
                        )
                    else:
                        active_at = time.time()
                    seen = key
                idle = not sess or time.time() - active_at > IDLE_AFTER_S
                if (key, idle) != shown:
                    lines = [
                        bold("SLUSH · live trace")
                        + dim(f"   updated {dt.datetime.now():%H:%M}   Ctrl+C to stop"),
                        "",
                    ]
                    if idle:
                        lines.append(
                            wrap(
                                "No visitor right now. Hold the tree to start a visit.",
                                "  ",
                            )
                        )
                    else:
                        lines.append(
                            render_visit(sess, session_doc(sess["session_id"]))
                        )
                    print("\033[2J\033[H" + "\n".join(lines), flush=True)
                    shown = (key, idle)
            except NotSignedIn:
                print(
                    "\033[2J\033[H"
                    + red("Signed out of the platform.")
                    + "  Run: slush ready"
                )
                time.sleep(10)
            except (KdctlError, subprocess.TimeoutExpired) as e:
                print(
                    dim(f"\n  (could not refresh: {str(e)[:80]}; retrying)"), flush=True
                )
            time.sleep(3)
    except KeyboardInterrupt:
        pass
    finally:
        print("\033[?25h")


QR_JS = r"""
ObjC.import('Cocoa');
ObjC.import('CoreImage');
function run(argv) {
  const data = $.NSString.alloc.initWithUTF8String(argv[0]).dataUsingEncoding($.NSUTF8StringEncoding);
  const f = $.CIFilter.filterWithName('CIQRCodeGenerator');
  f.setValueForKey(data, 'inputMessage');
  f.setValueForKey($('M'), 'inputCorrectionLevel');
  const rep = $.NSBitmapImageRep.alloc.initWithCIImage(f.outputImage);
  const png = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $());
  return png.writeToFileAtomically(argv[1], true) ? 'ok' : 'fail';
}
"""


def qr_page(url: str) -> Path:
    """An HTML page with the link as a big QR code (macOS CoreImage, no packages)."""
    folder = Path(tempfile.mkdtemp(prefix="slush-link-"))
    png = folder / "qr.png"
    out = subprocess.run(
        ["osascript", "-l", "JavaScript", "-e", QR_JS, url, str(png)],
        capture_output=True,
        text=True,
        check=False,
    )
    img = ""
    if out.stdout.strip() == "ok" and png.exists():
        import base64

        img = f'<img src="data:image/png;base64,{base64.b64encode(png.read_bytes()).decode()}" alt="QR code">'
    page = folder / "link.html"
    page.write_text(
        f"""<!doctype html><meta charset="utf-8"><title>Kaisa's passkey</title>
<style>
body {{ font: 20px/1.45 -apple-system, sans-serif; margin: 40px auto; max-width: 720px; color: #222; background: #fff; }}
img {{ width: 420px; height: 420px; image-rendering: pixelated; padding: 24px; background: #fff; border: 1px solid #ddd; }}
code {{ font-size: 15px; word-break: break-all; }}
li {{ margin: 6px 0; }}
</style>
<h1>Kaisa's passkey for a new phone</h1>
{img}
<ol>
<li>iPhone: delete any old Kodama TestFlight app first.</li>
<li>Point the Camera at the code, tap the link. It must open in <b>Safari</b>.</li>
<li>Tap <b>Create passkey</b>, confirm with Face ID. The page goes to the tree.</li>
<li>Safari: <b>aA → Website Settings → Microphone: Allow</b>.</li>
<li>Before each visitor: <b>tap the tree once</b> (Safari plays sound only after a tap), then hold.</li>
</ol>
<p>One device, one use, valid 7 days.<br><code>{html.escape(url)}</code></p>
"""
    )
    return page


def cmd_link(args: list[str]) -> None:
    signed_in()
    view = kd("invites", "mint", "--presence", PRESENCE, "--listener", kaisa_id()) or {}
    url = view.get("enroll_url")
    if not url:
        die("kdctl invites mint returned no link.")
    subprocess.run(["pbcopy"], input=url, text=True, check=False)
    if "--here" in args:
        open_station(url)
        print(green("✓ ") + "Enrollment page opened in the station window.")
        print(
            "  Click "
            + bold("Create passkey")
            + ", confirm with Touch ID. The page then shows the tree."
        )
    else:
        page = qr_page(url)
        subprocess.run(["open", str(page)], check=False)
        print(
            green("✓ ")
            + "QR code opened in your browser; the link is also on the clipboard (AirDrop or Messages work too)."
        )
        print(
            "  Scan it with the iPhone Camera → Safari → "
            + bold("Create passkey")
            + " → Face ID."
        )
    print(dim("  Single use, valid 7 days. Then: slush ready shows the new passkey."))


def cmd_test(args: list[str]) -> None:
    full = "--full" in args
    if full:
        print(
            "The full check: laptop and phone profiles, ~20 guide turns, about 15 minutes, real tokens."
        )
        if input("Run it? [y/N] ").strip().lower() != "y":
            return
    signed_in()
    ids = test_passkey_ids()
    if ids:
        keys = kd("passkeys", "list", "--presence", PRESENCE) or []
        alive = {k["id"] for k in keys if not k.get("revoked_at")}
        if not ids & alive:
            moved = TEST_PASSKEY.with_name(f"{PRESENCE}.revoked-{dt.date.today()}.json")
            TEST_PASSKEY.rename(moved)
            print(
                yellow("! ")
                + "The saved test passkey was revoked; this run enrolls a new one."
            )
    cmd = ["uv", "run", "--group", "demo", "inv", "demo.e2e"]
    cmd += ["--level=full"] if full else ["--devices=laptop", "--level=smoke"]
    print(dim("  " + " ".join(cmd)))
    rc = subprocess.run(cmd, cwd=REPO, check=False).returncode
    print(
        green("\n  PASSED\n")
        if rc == 0
        else red("\n  FAILED") + dim("  (report: demo/out/<time>-e2e/report.json)\n")
    )
    sys.exit(rc)


def cmd_card(_args: list[str]) -> None:
    card = HERE / "card.html"
    subprocess.run(["open", str(card)], check=False)
    print(
        green("✓ ")
        + f"Opened {card.relative_to(REPO)}. Print it with ⌘P (one A4 page)."
    )


def cmd_install(_args: list[str]) -> None:
    prefix = (
        subprocess.run(
            ["brew", "--prefix"], capture_output=True, text=True, check=False
        ).stdout.strip()
        or "/usr/local"
    )
    target = Path(prefix) / "bin" / "slush"
    src = HERE / "slush"
    if target.is_symlink() or target.exists():
        target.unlink()
    target.symlink_to(src)
    print(green("✓ ") + f"{target} → {src}. Now just type: slush")


COMMANDS = {
    "ready": cmd_ready,
    "open": cmd_open,
    "watch": cmd_watch,
    "reveal": cmd_reveal,
    "link": cmd_link,
    "test": cmd_test,
    "card": cmd_card,
    "install": cmd_install,
    "help": cmd_help,
}


def main(argv: list[str]) -> None:
    if not argv or argv[0] in ("-h", "--help"):
        cmd_help([])
        return
    fn = COMMANDS.get(argv[0])
    if not fn:
        print(red("✗ ") + f"Unknown command: {argv[0]}")
        cmd_help([])
        sys.exit(2)
    try:
        fn(argv[1:])
    except NotSignedIn:
        die("Not signed in to the platform.", "slush ready")
    except KdctlError as e:
        die(f"kdctl: {e}")
    except KeyboardInterrupt:
        print()


if __name__ == "__main__":
    main(sys.argv[1:])
