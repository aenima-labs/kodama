"""End-to-end check of the listener web app for the Slush demos, with real passkeys.

Drives https://dev.listener.kodama.house in Chromium the way a visitor would:
enroll a passkey from a platform invite, hold the tree to unlock, hear the
guide's greeting, speak a question, see the family photo, hold the tree to
lock. Nobody touches a fingerprint reader: each browser page gets Chrome's
virtual WebAuthn authenticator (CDP `WebAuthn` domain), which answers the
real `navigator.credentials` ceremonies against kodama-api. "Going to the
phone" copies the laptop's passkey into the phone page's authenticator,
which is what iCloud Keychain or Google Password Manager sync does.

The microphone is the fake one from `_demo_web` (macOS `say` into a Web
Audio stream). Replies, citations and photos are read back from kodama-api
with the device token the passkey sign-in stored in the page.
"""

from __future__ import annotations

import base64
import itertools
import json
import re
import time
from dataclasses import dataclass, field
from pathlib import Path

from tasks import _demo_web

APP = "https://dev.listener.kodama.house"
API = "https://dev.api.kodama.house"

# Watches what the page receives and plays, so checks see what a visitor
# would hear: the guide's data-channel messages (transcripts, agent state,
# photos, errors; with voice.audio: clips the TTS audio itself arrives as
# `tts.audio` chunks), every <audio> playback the app starts (and whether the
# browser allowed it), the agent's voice track (Gemini Live, and the cascade
# with voice.audio: track), and the microphone audio sent over WebRTC.
PAGE_PROBE = """
(() => {
  if (window.__kodama) return;
  const K = window.__kodama = { events: [], plays: [], dataBytes: 0, pcs: [] };
  const dec = new TextDecoder();
  const jsonAt = (s, i) => {
    let depth = 0, str = false, esc = false;
    for (let j = i; j < s.length; j++) {
      const c = s[j];
      if (str) { if (esc) esc = false; else if (c === '\\\\') esc = true; else if (c === '"') str = false; continue; }
      if (c === '"') str = true;
      else if (c === '{') depth++;
      else if (c === '}' && --depth === 0) return [s.slice(i, j + 1), j + 1];
    }
    return [null, s.length];
  };
  // The [offset][total] header of a tts.audio chunk: the payload field (tag
  // 0x12, varint length) ends where the topic field (0x22 0x09 "tts.audio")
  // begins.
  const TOPIC = [0x22, 0x09, 0x74, 0x74, 0x73, 0x2e, 0x61, 0x75, 0x64, 0x69, 0x6f];
  const ttsHeader = (b) => {
    let end = -1;
    for (let i = 0; i + TOPIC.length <= b.length && end < 0; i++) {
      if (TOPIC.every((x, k) => b[i + k] === x)) end = i;
    }
    for (let len = 8; end > 0 && len <= 2048; len++) {
      const vlen = len < 128 ? 1 : 2, start = end - len, tag = start - vlen - 1;
      if (tag < 0) break;
      const v = vlen === 1 ? b[tag + 1] : (b[tag + 1] & 0x7f) | (b[tag + 2] << 7);
      if (b[tag] === 0x12 && v === len && (vlen === 1 || b[tag + 1] & 0x80)) {
        const dv = new DataView(b.buffer, b.byteOffset + start, 8);
        return { off: dv.getUint32(0), tot: dv.getUint32(4) };
      }
    }
    return {};
  };
  const onMessage = (ev) => {
    const d = ev.data;
    const bytes = d instanceof ArrayBuffer ? new Uint8Array(d) : ArrayBuffer.isView(d) ? new Uint8Array(d.buffer) : null;
    if (!bytes) return;
    K.dataBytes += bytes.length;
    const s = dec.decode(bytes);
    if (s.includes('tts.audio')) { K.events.push({ t: Date.now(), type: 'tts.chunk', n: bytes.length, ...ttsHeader(bytes) }); return; }
    let i = s.indexOf('{"');
    while (i >= 0) {
      const [js, next] = jsonAt(s, i);
      if (!js) break;
      try { const m = JSON.parse(js); if (m && m.type) K.events.push({ t: Date.now(), ...m }); } catch (_) {}
      i = s.indexOf('{"', next);
    }
  };
  const watch = (ch) => { try { ch.binaryType = 'arraybuffer'; } catch (_) {} ch.addEventListener('message', onMessage); };
  const Native = window.RTCPeerConnection;
  if (Native) {
    const Wrapped = function (...args) {
      const pc = new Native(...args);
      K.pcs.push(pc);
      pc.addEventListener('datachannel', (e) => watch(e.channel));
      const create = pc.createDataChannel.bind(pc);
      pc.createDataChannel = (...a) => { const ch = create(...a); watch(ch); return ch; };
      return pc;
    };
    Wrapped.prototype = Native.prototype;
    Object.setPrototypeOf(Wrapped, Native);
    window.RTCPeerConnection = Wrapped;
  }
  const play = HTMLMediaElement.prototype.play;
  HTMLMediaElement.prototype.play = function (...a) {
    // stream: a live MediaStream (the agent's voice track), which never
    // ends, rather than a clip.
    const rec = { t: Date.now(), ok: null, err: null, dur: null, ended: false, stream: !!this.srcObject };
    K.plays.push(rec);
    this.addEventListener('loadedmetadata', () => { rec.dur = this.duration; }, { once: true });
    this.addEventListener('ended', () => { rec.ended = true; }, { once: true });
    const p = play.apply(this, a);
    if (p && p.then) p.then(() => { rec.ok = true; }, (e) => { rec.ok = false; rec.err = String((e && e.name) || e); });
    return p;
  };
  K.audio = async () => {
    let outBytes = 0, open = 0;
    for (const pc of K.pcs) {
      if (pc.connectionState === 'closed') continue;
      open += 1;
      (await pc.getStats()).forEach((s) => { if (s.kind === 'audio' && s.type === 'outbound-rtp') outBytes += s.bytesSent || 0; });
    }
    return { open, outBytes, dataBytes: K.dataBytes };
  };
  // Microphone RTP packets sent, sampled every 100 ms for ms: shows whether
  // the browser keeps sending 50 packets a second through a pause or drops
  // to Opus DTX's few (which the agent's VAD has to count as silence).
  K.mic = [];
  K.sampleMic = (ms) => {
    const end = Date.now() + ms;
    const tick = async () => {
      let packets = 0;
      for (const pc of K.pcs) {
        if (pc.connectionState === 'closed') continue;
        (await pc.getStats()).forEach((s) => { if (s.kind === 'audio' && s.type === 'outbound-rtp') packets += s.packetsSent || 0; });
      }
      K.mic.push({ t: Date.now(), packets });
      if (Date.now() < end) setTimeout(tick, 100);
    };
    tick();
  };
  // The agent's voice track (Live or the cascade), sampled every 50 ms until ms
  // from the latest call: the mean power of the incoming audio since the
  // sample before (0 for the silence the agent sends between answers), and
  // the audio WebRTC concealed for packets that came late or never.
  K.inAudio = [];
  K.sampleIn = (ms) => {
    K.inEnd = Math.max(K.inEnd || 0, Date.now() + ms);
    if (K.inRunning) return;
    K.inRunning = true;
    let prev = null;
    const tick = async () => {
      let energy = 0, dur = 0, concealed = 0;
      for (const pc of K.pcs) {
        if (pc.connectionState === 'closed') continue;
        (await pc.getStats()).forEach((s) => {
          if (s.kind !== 'audio' || s.type !== 'inbound-rtp') return;
          energy += s.totalAudioEnergy || 0;
          dur += s.totalSamplesDuration || 0;
          concealed += (s.concealedSamples || 0) - (s.silentConcealedSamples || 0);
        });
      }
      const now = Date.now();
      if (prev) {
        const d = dur - prev.dur;
        K.inAudio.push({ t: now, power: d > 0 ? (energy - prev.energy) / d : 0, concealed: concealed - prev.concealed });
      }
      prev = { energy, dur, concealed };
      if (now < K.inEnd) setTimeout(tick, 50); else K.inRunning = false;
    };
    tick();
  };
})();
"""

# Device profiles. "phone" is an iPhone-sized touch screen with Safari's user
# agent, rendered by Chromium (the only engine with a virtual authenticator);
# real Safari is checked separately in the iOS Simulator.
DEVICES = {
    "laptop": {"viewport": {"width": 1440, "height": 900}},
    "phone": {"device": "iPhone 15"},
    "android": {"device": "Pixel 7"},
}

STORE = Path(__file__).resolve().parent.parent / "demo" / ".secrets" / "passkeys"


@dataclass
class Check:
    name: str
    ok: bool
    detail: str = ""
    seconds: float = 0.0
    soft: bool = False  # reported, but does not fail the run


@dataclass
class Report:
    checks: list[Check] = field(default_factory=list)
    sessions: list[str] = field(default_factory=list)
    token: str = ""  # the test listener's device token, for typed checks
    turns: list[dict] = field(default_factory=list)  # full replies, for the report

    def add(self, name, ok, detail="", seconds=0.0, soft=False) -> bool:
        self.checks.append(Check(name, bool(ok), detail, round(seconds, 1), soft))
        return bool(ok)

    @property
    def failed(self) -> list[Check]:
        return [c for c in self.checks if not c.ok and not c.soft]


class StepFailed(Exception):
    """A step the rest of a journey depends on did not happen."""


# --- the virtual authenticator ------------------------------------------------


class Authenticator:
    """Chrome's virtual platform authenticator on one page: resident keys,
    user verification that always succeeds, presence answered at once."""

    def __init__(self, context, page):
        self.cdp = context.new_cdp_session(page)
        self.cdp.send("WebAuthn.enable", {"enableUI": False})
        self.id = self.cdp.send(
            "WebAuthn.addVirtualAuthenticator",
            {
                "options": {
                    "protocol": "ctap2",
                    "ctap2Version": "ctap2_1",
                    "transport": "internal",
                    "hasResidentKey": True,
                    "hasUserVerification": True,
                    "isUserVerified": True,
                    "automaticPresenceSimulation": True,
                }
            },
        )["authenticatorId"]

    def credentials(self) -> list[dict]:
        return self.cdp.send("WebAuthn.getCredentials", {"authenticatorId": self.id})[
            "credentials"
        ]

    def add(self, credential: dict) -> None:
        self.cdp.send(
            "WebAuthn.addCredential",
            {"authenticatorId": self.id, "credential": credential},
        )


def saved_passkey(presence: str) -> dict | None:
    path = STORE / f"{presence}.json"
    return json.loads(path.read_text()) if path.exists() else None


def save_passkey(presence: str, credential: dict, meta: dict) -> Path:
    STORE.mkdir(parents=True, exist_ok=True)
    path = STORE / f"{presence}.json"
    path.write_text(json.dumps({**credential, "_meta": meta}, indent=2))
    path.chmod(0o600)
    return path


def importable(credential: dict) -> dict:
    keys = (
        "credentialId",
        "isResidentCredential",
        "rpId",
        "privateKey",
        "userHandle",
        "signCount",
    )
    return {k: credential[k] for k in keys if k in credential}


# --- the page ------------------------------------------------------------------


@dataclass
class Device:
    name: str
    context: object
    page: object
    auth: Authenticator
    touch: bool
    console: list[str] = field(default_factory=list)
    failed_requests: list[str] = field(default_factory=list)
    # Every console line, timestamped, written to <out>/<name>-console.log.
    log: list[str] = field(default_factory=list)
    # Event and play counts when the current session's unlock began: the
    # page keeps both across sessions, so checks look only past these.
    mark: tuple[int, int] = (0, 0)


def open_device(pw, browser, name: str, record_video: Path | None = None) -> Device:
    spec = DEVICES[name]
    opts: dict = {"permissions": ["microphone"]}
    if "device" in spec:
        d = dict(pw.devices[spec["device"]])
        d.pop("default_browser_type", None)
        opts.update(d)
    else:
        opts.update(spec)
    if record_video:
        opts["record_video_dir"] = str(record_video)
        opts["record_video_size"] = opts.get("viewport")
    context = browser.new_context(**opts)
    context.add_init_script(_demo_web.FAKE_MIC)
    context.add_init_script(PAGE_PROBE)
    page = context.new_page()
    dev = Device(
        name=name,
        context=context,
        page=page,
        auth=Authenticator(context, page),
        touch=bool(opts.get("has_touch")),
    )
    page.on("console", lambda m: m.type == "error" and dev.console.append(m.text[:300]))
    page.on(
        "console",
        lambda m: dev.log.append(
            f"{time.strftime('%H:%M:%S')} {m.type[:4]} {m.text[:400]}"
        ),
    )
    page.on(
        "response",
        lambda r: (
            r.status >= 400
            and "kodama" in r.url
            and dev.failed_requests.append(
                f"{r.status} {r.request.method} {r.url.split('?')[0]}"
            )
        ),
    )
    return dev


def load_app(dev: Device, url: str = APP) -> None:
    dev.page.goto(url, wait_until="networkidle", timeout=90000)
    dev.page.wait_for_selector("flutter-view, flt-glass-pane", timeout=60000)
    dev.page.wait_for_timeout(1500)
    # Flutter web draws to a canvas; its semantics tree gives readable labels.
    dev.page.evaluate(
        "() => document.querySelector('flt-semantics-placeholder')?.click()"
    )
    dev.page.wait_for_timeout(500)


def labels(dev: Device) -> list[str]:
    return dev.page.evaluate(
        """() => Array.from(document.querySelectorAll('flt-semantics, flt-semantics *'))
             .flatMap(e => [e.getAttribute('aria-label'), e.childElementCount ? null : e.textContent])
             .filter(t => t && t.trim()).map(t => t.trim())"""
    )


# The tree's ring fills in 1.6 s (KMotion.draw), but here the frame that
# completes it comes late: a lone laptop page took the hold after 2.0–2.3 s
# on 29 Nov 2026. A release before that undoes the hold. A fixed 2.4 s hold
# was undone like this when a second page was open (the two-device unlock,
# both dev runs on 28 Nov) and once on a lone page (15 Nov). So the harness
# holds as a person does: until the app logs that the hold took.
HOLD_MAX_MS = 8000
UNLOCKING = "[listener] Unlocking with"
LOCKING = "[listener] Locking."


def hold(dev: Device, x: float, y: float, until: str) -> None:
    """Press and hold like a finger (touch devices) or a mouse, until the
    page logs a line containing `until` (at most HOLD_MAX_MS)."""
    seen = len(dev.log)

    def wait() -> None:
        end = time.time() + HOLD_MAX_MS / 1000
        while time.time() < end and not any(until in m for m in dev.log[seen:]):
            dev.page.wait_for_timeout(100)

    if dev.touch:
        # The authenticator's own CDP session: a second session per hold,
        # detached afterwards, left Chrome without the virtual authenticator.
        cdp = dev.auth.cdp
        cdp.send(
            "Input.dispatchTouchEvent",
            {"type": "touchStart", "touchPoints": [{"x": x, "y": y}]},
        )
        wait()
        cdp.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []})
    else:
        dev.page.mouse.move(x, y)
        dev.page.mouse.down()
        wait()
        dev.page.mouse.up()


def _size(dev: Device) -> tuple[int, int]:
    vp = dev.page.viewport_size
    return vp["width"], vp["height"]


def tree_point(dev: Device) -> tuple[float, float]:
    w, h = _size(dev)
    return w * 0.5, h * 0.5


def lock_point(dev: Device) -> tuple[float, float]:
    # Anywhere on the live presence locks; stay clear of the photo (bottom),
    # the "heard" cue (top) and the page rail (right edge).
    w, h = _size(dev)
    return w * 0.4, h * 0.3


def device_token(dev: Device) -> str:
    raw = dev.page.evaluate("() => localStorage.getItem('flutter.kodama_device_token')")
    return json.loads(raw) if raw else ""


def audio(dev: Device) -> dict:
    return (
        dev.page.evaluate("() => window.__kodama ? window.__kodama.audio() : null")
        or {}
    )


def events(dev: Device, since: int = 0) -> list[dict]:
    """Data-channel messages from the guide, from index [since]."""
    return (
        dev.page.evaluate("(n) => (window.__kodama?.events || []).slice(n)", since)
        or []
    )


def plays(dev: Device) -> list[dict]:
    """Every clip the page has started playing (not the agent's voice track)."""
    return (
        dev.page.evaluate(
            "() => (window.__kodama?.plays || []).filter((p) => !p.stream)"
        )
        or []
    )


# Mean power of the voice track above which a 50 ms sample counts as sound
# (an RMS of 0.01 of full scale); the agent sends digital silence between
# answers.
TRACK_SOUND = 1e-4
# The longest quiet stretch inside a spoken answer that is not a stutter.
# The clip stutter of 24 Nov 2026 left gaps of 0.6–1.2 s.
TRACK_GAP_S = 0.6


def track_sound(dev: Device, since_ms: float) -> dict:
    """The agent's voice track (Live or the cascade) from since_ms on the page clock:
    when its sound first and last came, and the quiet stretches between,
    longer than a sample or two, in seconds. Empty when nothing sounded."""
    rows = (
        dev.page.evaluate(
            "(t) => (window.__kodama?.inAudio || []).filter((r) => r.t >= t)",
            since_ms,
        )
        or []
    )
    loud = [r["t"] for r in rows if r["power"] > TRACK_SOUND]
    if not loud:
        return {}
    gaps = [
        round((b - a - 50) / 1000, 2)
        for a, b in itertools.pairwise(loud)
        if b - a > 150
    ]
    concealed = sum(r["concealed"] for r in rows if loud[0] <= r["t"] <= loud[-1])
    return {
        "first": loud[0],
        "last": loud[-1],
        "gaps": gaps,
        # WebRTC fills a lost or late packet; 48 kHz samples.
        "concealed_s": round(concealed / 48000, 2),
    }


def said(evts: list[dict], role: str = "agent") -> list[str]:
    return [
        e.get("text", "")
        for e in evts
        if e.get("type") == "transcript" and e.get("role") == role and e.get("text")
    ]


def shot(dev: Device, out: Path, name: str) -> str:
    path = out / f"{dev.name}-{name}.png"
    dev.page.screenshot(path=str(path))
    return path.name


# --- steps ---------------------------------------------------------------------


def enroll(dev: Device, enroll_url: str, rep: Report, out: Path) -> dict:
    """Open a platform enrollment link and create the passkey."""
    started = time.time()
    load_app(dev, enroll_url)
    page = dev.page
    try:
        page.get_by_role("button", name="Create passkey").wait_for(timeout=30000)
    except Exception as e:
        shot(dev, out, "enroll-failed")
        rep.add(
            f"{dev.name}: enrollment page",
            False,
            f"no 'Create passkey' button ({e.__class__.__name__}); labels: {labels(dev)[:8]}",
        )
        raise StepFailed("enroll") from e
    who = next((t for t in labels(dev) if t.startswith("For ")), "")
    rep.add(
        f"{dev.name}: enrollment page names the listener",
        bool(who),
        who[:120],
        soft=True,
    )
    shot(dev, out, "enroll")
    with page.expect_response(
        lambda r: r.url.endswith("/v1/passkeys/register/finish"), timeout=30000
    ) as fin:
        page.get_by_role("button", name="Create passkey").click()
    body = _json(fin.value)
    ok = fin.value.status == 200 and bool(body.get("token"))
    rep.add(
        f"{dev.name}: passkey created and accepted",
        ok,
        f"HTTP {fin.value.status}; role={body.get('role')} presence={body.get('presence_slug')} "
        f"listener={(body.get('listener') or {}).get('display_name')}",
        time.time() - started,
    )
    if not ok:
        raise StepFailed("enroll")
    page.wait_for_timeout(2500)
    shot(dev, out, "after-enroll")
    return body


def unlock(
    dev: Device, presence: str, rep: Report, out: Path, label: str = "unlock"
) -> str:
    """Hold the tree; the passkey signs in; the session starts. Returns its id."""
    page = dev.page
    page.wait_for_timeout(1500)
    dev.mark = (len(events(dev)), len(plays(dev)))
    x, y = tree_point(dev)
    started = time.time()
    try:
        with page.expect_response(
            lambda r: r.url.endswith("/v1/passkeys/login/finish"), timeout=20000
        ) as fin:
            with page.expect_response(
                lambda r: (
                    r.request.method == "POST"
                    and r.url.rstrip("/").endswith("/v1/sessions")
                ),
                timeout=45000,
            ) as created:
                hold(dev, x, y, UNLOCKING)
            signed = _json(fin.value)
    except Exception as e:
        shot(dev, out, f"{label}-failed")
        rep.add(
            f"{dev.name}: {label} with the passkey",
            False,
            f"{e.__class__.__name__}: {str(e)[:160]}; labels: {labels(dev)[:6]}",
        )
        raise StepFailed(label) from e
    sess = _json(created.value)
    ok = (
        fin.value.status == 200
        and signed.get("role") == "listener"
        and signed.get("presence_slug") == presence
        and created.value.status == 200
        and bool(sess.get("session_id"))
    )
    rep.add(
        f"{dev.name}: {label} with the passkey",
        ok,
        f"login HTTP {fin.value.status} as {(signed.get('listener') or {}).get('display_name')} on "
        f"{signed.get('presence_slug')}; session HTTP {created.value.status}",
        time.time() - started,
    )
    if not ok:
        raise StepFailed(label)
    rep.sessions.append(sess["session_id"])
    return sess["session_id"]


def sign_in_only(dev: Device, rep: Report) -> str:
    """Hold the tree and sign in with the passkey, but start no voice session."""
    dev.page.route(
        "**/v1/sessions",
        lambda r: r.abort() if r.request.method == "POST" else r.continue_(),
    )
    load_app(dev)
    with dev.page.expect_response(
        lambda r: r.url.endswith("/v1/passkeys/login/finish"), timeout=20000
    ) as fin:
        hold(dev, *tree_point(dev), UNLOCKING)
    body = _json(fin.value)
    rep.add(
        f"{dev.name}: passkey sign-in",
        fin.value.status == 200 and bool(body.get("token")),
        f"HTTP {fin.value.status}",
    )
    return body.get("token", "")


def greeting(
    dev: Device,
    http,
    sid: str,
    rep: Report,
    out: Path,
    label: str = "greeting",
    t0: float | None = None,
) -> str:
    """The session gets ready, the guide greets, and the greeting plays."""
    token = device_token(dev)
    started = t0 or time.time()
    doc = _wait(lambda: _get(http, sid, token), lambda d: d.get("ready"), 60)
    rep.add(
        f"{dev.name}: session ready ({label})",
        bool(doc.get("ready")),
        sid,
        time.time() - started,
    )
    if not doc.get("ready"):
        raise StepFailed("ready")
    n0, p0 = dev.mark
    dev.page.evaluate("() => window.__kodama?.sampleIn(60000)")
    evts = _wait(lambda: events(dev, n0), lambda e: said(e) or _errors(e), 45)
    text = (said(evts) or [""])[0]
    rep.add(
        f"{dev.name}: guide greets ({label})",
        bool(text),
        _clip(text) or f"no greeting; errors: {_errors(evts) or 'none'}",
        time.time() - started,
    )
    played, voice = _wait(
        lambda: (plays(dev)[p0:], track_sound(dev, started * 1000)),
        lambda v: any(x.get("ok") is not None for x in v[0]) or v[1],
        20,
    )
    first = next((x for x in played if x.get("ok") is not None), {})
    if not first and voice:
        rep.add(
            f"{dev.name}: greeting audio plays ({label})",
            True,
            "voice track",
            voice["first"] / 1000 - started,
        )
    else:
        rep.add(
            f"{dev.name}: greeting audio plays ({label})",
            first.get("ok") is True,
            f"{first.get('dur') and round(first['dur'], 1)} s of audio"
            if first.get("ok")
            else f"play() {first.get('err') or 'never called'}",
            (first.get("t", 0) / 1000 - started) if first.get("t") else 0,
        )
    if text and label == "greeting":
        rep.add(
            f"{dev.name}: greeting says it is an AI, not her",
            bool(_search(r"\b(AI|artificial|not (a person|her|Aina))\b", text)),
            _clip(text),
            soft=True,
        )
    quiet = page_wait_for_quiet(dev)
    if not first and voice:
        # On the voice track the guide holds "listening" back until the
        # greeting has played out.
        rep.add(
            f"{dev.name}: greeting heard to the end ({label})",
            quiet == "listening",
            f"wait ended: {quiet}",
            soft=True,
        )
    shot(dev, out, label)
    return text


def ask(
    dev: Device,
    http,
    sid: str,
    question: str,
    rep: Report,
    out: Path,
    name: str,
    *,
    cites: list[str] | None = None,
    also_cites: list[str] | None = None,
    photo: str | None = None,
    no_photo: bool = False,
    reply_must: str | None = None,
    reply_must_not: str | None = None,
    tour_layer: str | None = None,
    wav_dir: Path,
) -> dict:
    """Speak a question into the page's microphone and check the reply."""
    token = device_token(dev)
    before = _demo_web._turn_count(http, API, token, sid)
    n0, p0 = len(events(dev)), len(plays(dev))
    wav = _demo_web.speak_to_wav(question, wav_dir / f"{name}.wav")
    sent0 = audio(dev).get("outBytes", 0)
    m0 = dev.page.evaluate("() => (window.__kodama?.mic || []).length")
    # The page's own clock when the clip starts, so the question's end and
    # every play() and data message below are on one clock.
    said_at, seconds = dev.page.evaluate(
        """async (b) => {
          window.__kodama?.sampleMic(45000);
          window.__kodama?.sampleIn(60000);
          const d = await window.__kodamaSay(b);
          return [Date.now(), d];
        }""",
        base64.b64encode(wav.read_bytes()).decode(),
    )
    asked = said_at / 1000 + seconds  # the question's end, page clock
    dev.page.wait_for_timeout(int(seconds * 1000) + 800)
    sent = audio(dev).get("outBytes", 0) - sent0
    turn = _demo_web._wait_for_turn(http, API, token, sid, before, timeout=120)
    # Clips (the cascade with voice.audio: clips) or the voice track.
    new_plays, voice = _wait(
        lambda: (plays(dev)[p0:], track_sound(dev, asked * 1000)),
        lambda v: any(x.get("ok") is not None for x in v[0]) or v[1],
        20,
    )
    started_play = next((x for x in new_plays if x.get("ok") is not None), {})
    on_track = not started_play and bool(voice)
    if on_track:
        took = voice["first"] / 1000 - asked
    else:
        took = (
            (started_play["t"] / 1000 - asked)
            if started_play.get("t")
            else time.time() - asked
        )
    held = [e for e in events(dev, n0) if e.get("type") == "agent.held"]
    reply = (turn.get("reply") or "").strip()
    heard = (
        turn.get("user") or turn.get("transcript") or turn.get("text") or ""
    ).strip()
    rep.add(
        f"{dev.name}: {name}: microphone audio sent",
        sent > 5000,
        f"{sent} bytes while speaking",
        soft=True,
    )
    if turn.get("error"):
        rep.add(
            f"{dev.name}: {name}: answered",
            False,
            f"{turn['error']} (heard: {_clip(heard)})",
            took,
        )
        shot(dev, out, f"{name}-failed")
        rep.turns.append(
            {
                "check": f"{dev.name} {name}",
                "error": turn["error"],
                "timeline": _timeline(dev, n0, p0, m0, said_at, seconds),
            }
        )
        return turn
    rep.add(
        f"{dev.name}: {name}: answered",
        bool(reply),
        f"heard “{_clip(heard, 90)}” → “{_clip(reply)}”",
        took,
    )
    if on_track:
        rep.add(
            f"{dev.name}: {name}: answer audio plays",
            True,
            f"voice track, starts {round(took, 1)} s after the question",
        )
    else:
        rep.add(
            f"{dev.name}: {name}: answer audio plays",
            started_play.get("ok") is True,
            f"{started_play.get('dur') and round(started_play['dur'], 1)} s, starts {round(took, 1)} s after the question"
            if started_play.get("ok")
            else f"play() {started_play.get('err') or 'never called'}"
            + (f"; speech held: {held[0]}" if held else ""),
        )
    cited = sorted(set(turn.get("cite_paths") or []))
    entry = {
        "check": f"{dev.name} {name}",
        **{
            k: turn.get(k)
            for k in ("user", "reply", "cite_paths", "photo", "abstained", "gate")
        },
    }
    rep.turns.append(entry)
    if cites:
        rep.add(
            f"{dev.name}: {name}: cites {' or '.join(cites)}",
            _cites(cites, cited),
            f"cited {cited or 'nothing'}",
        )
    for page in also_cites or ():
        rep.add(
            f"{dev.name}: {name}: also cites {page}",
            _cites([page], cited),
            f"cited {cited or 'nothing'}",
            soft=True,
        )
    if reply_must:
        rep.add(
            f"{dev.name}: {name}: reply as expected",
            bool(_search(reply_must, reply)),
            _clip(reply),
        )
    if reply_must_not:
        hit = _search(reply_must_not, reply)
        rep.add(
            f"{dev.name}: {name}: reply avoids /{reply_must_not}/",
            not hit,
            hit.group(0) if hit else "clean",
        )
    # The photo is sent once the reply is out; give the print time to arrive.
    dev.page.wait_for_timeout(3000)
    on_screen = [t for t in labels(dev) if t.startswith("Family photo")]
    sent_photo = [
        e.get("file") for e in events(dev, n0) if e.get("type") == "reveal.photo"
    ]
    if photo:
        rep.add(
            f"{dev.name}: {name}: photo {photo} on screen",
            turn.get("photo") == photo and bool(on_screen),
            f"turn.photo={turn.get('photo')!r}; sent {sent_photo or 'none'}; screen: {on_screen[:1] or 'none'}",
            soft=True,
        )
    if no_photo:
        rep.add(
            f"{dev.name}: {name}: no new photo",
            not turn.get("photo"),
            f"turn.photo={turn.get('photo')!r}",
        )
    if tour_layer:
        played = [
            (c.get("args") or {}).get("layer")
            for c in turn.get("tool_calls") or []
            if c.get("name") == "explain_how_it_works"
        ]
        sent = [
            e.get("layer") for e in events(dev, n0) if e.get("type") == "reveal.tour"
        ]
        card = [t for t in labels(dev) if t.startswith("Layer ")]
        rep.add(
            f"{dev.name}: {name}: tour beat {tour_layer}, card on screen",
            played == [tour_layer]
            and tour_layer in sent
            and any(t.startswith(f"Layer {tour_layer}") for t in card),
            f"turn {played or 'no beat'}; sent {sent or 'none'}; screen {card[:1] or 'none'}",
        )
    quiet = page_wait_for_quiet(dev)
    if on_track:
        # The guide holds "listening" back until the answer has played out,
        # so a wait that ends any other way left it unheard or cut.
        rep.add(
            f"{dev.name}: {name}: answer heard to the end",
            quiet == "listening",
            f"wait ended: {quiet}",
            soft=True,
        )
        # The voice track streams the answer as it is spoken. A gap in the
        # stream sounds like a stutter. Pauses in the speech itself (between
        # sentences, or while a lookup runs) also count, so the check only
        # warns; the server's live.voice / cascade.voice log has the gaps it
        # caused. The cascade's fillers come before the reply, so its gaps
        # count from "speaking", which the agent sends as the reply starts.
        speaking = [
            e.get("t", 0)
            for e in events(dev, n0)
            if e.get("type") == "agent.state" and e.get("state") == "speaking"
        ]
        voice = track_sound(dev, (speaking or [asked * 1000])[0])
        gaps = voice.get("gaps") or []
        rep.add(
            f"{dev.name}: {name}: voice track without long gaps",
            bool(voice) and max(gaps, default=0) <= TRACK_GAP_S,
            f"{round((voice.get('last', 0) - voice.get('first', 0)) / 1000, 1)} s from first to last sound; "
            f"pauses over 0.1 s: {gaps or 'none'}; {voice.get('concealed_s', 0)} s concealed",
            soft=True,
        )
        entry["voice_track"] = voice
    else:
        # A turn can be several clips (a filler, then the reply sentence by
        # sentence), so the first clip playing no longer shows the reply did:
        # every clip that started arriving should have played to its end.
        clips = sum(
            1
            for e in events(dev, n0)
            if e.get("type") == "tts.chunk" and e.get("off") == 0
        )
        done = [x for x in plays(dev)[p0:] if x.get("ok") and x.get("ended")]
        rep.add(
            f"{dev.name}: {name}: every clip played",
            clips > 0 and len(done) >= clips,
            f"{len(done)} of {clips} clips played to the end",
            soft=True,
        )
    entry["timeline"] = _timeline(dev, n0, p0, m0, said_at, seconds)
    shot(dev, out, name)
    return turn


def _timeline(
    dev: Device, n0: int, p0: int, m0: int, said_at: float, seconds: float
) -> dict:
    """One spoken turn on the page's clock, for lining up with kodama-api's
    logs: when the question started and ended (epoch ms), then each data
    message, the first and last chunk of each TTS clip, each play(), and the
    microphone's packet rate, in ms after the question ended."""
    end = said_at + seconds * 1000
    rows = []
    for e in events(dev, n0):
        if e.get("type") == "tts.chunk":
            if e.get("off") == 0:
                rows.append(
                    {
                        "ms": e["t"] - end,
                        "what": f"tts clip starts ({e.get('tot')} bytes)",
                    }
                )
            elif e.get("tot") and e.get("off", 0) + e.get("n", 0) >= e["tot"] - 64:
                rows.append({"ms": e["t"] - end, "what": "tts clip's last chunk"})
            continue
        what = e.get("type", "")
        if e.get("state"):
            what += f" {e['state']}"
        rows.append({"ms": e.get("t", end) - end, "what": what})
    for p in plays(dev)[p0:]:
        rows.append(
            {
                "ms": p["t"] - end,
                "what": f"play() ok={p.get('ok')} ended={p.get('ended')}",
            }
        )
    voice = track_sound(dev, end)
    if voice:
        rows.append({"ms": voice["first"] - end, "what": "voice track sound starts"})
        rows.append({"ms": voice["last"] - end, "what": "voice track sound ends"})
    rows.sort(key=lambda r: r["ms"])
    mic = dev.page.evaluate("(n) => (window.__kodama?.mic || []).slice(n)", m0) or []
    # Packets sent in each whole second, counted from the question's end
    # (second -1 is the question's last second of speech).
    last = {}
    for m in mic:
        last[int((m["t"] - end) // 1000)] = m
    rate = [
        {"s": s, "packets": last[s]["packets"] - last[s - 1]["packets"]}
        for s in sorted(last)
        if s - 1 in last and s <= 15
    ]
    return {
        "question_start_epoch_ms": said_at,
        "question_end_epoch_ms": end,
        "events": rows,
        "mic_packets_per_s": rate,
    }


def lock(dev: Device, http, sid: str, rep: Report, out: Path) -> None:
    """Hold the tree in the session: it ends and the lock comes back."""
    token = device_token(dev)
    x, y = lock_point(dev)
    started = time.time()
    hold(dev, x, y, LOCKING)
    dev.page.wait_for_timeout(2500)
    after = labels(dev)
    gone = not any(t.startswith("Family photo") for t in after)
    token_after = device_token(dev)
    closed = (
        _wait(lambda: audio(dev), lambda a: (a or {}).get("open", 1) == 0, 15) or {}
    )
    rep.add(
        f"{dev.name}: hold the tree locks",
        closed.get("open", 1) == 0 and not token_after and gone,
        f"open connections {closed.get('open')}; signed out {not token_after}; photo cleared {gone}",
        time.time() - started,
    )
    shot(dev, out, "locked")
    if token:
        # Locking sends a LiveKit leave, which ends the session at once. The
        # wait is far below the 90 s grace that a lost connection gets.
        doc = _wait(lambda: _get(http, sid, token), _ended, 20)
        rep.add(
            f"{dev.name}: session {sid[:8]} ended on the server",
            _ended(doc),
            _session_state(doc),
            time.time() - started,
        )


# The voice track counts as still speaking while it has sounded this
# recently: longer than any pause inside an answer (0.63 s at most on
# 28 Nov 2026).
TRACK_QUIET_MS = 1500


def page_wait_for_quiet(dev: Device, limit: float = 60) -> str:
    """Wait until the guide has finished speaking, so the next line is not
    barge-in. Returns how the wait ended: "listening" (the guide said so),
    "stale" (no message for 8 s) or "timeout"."""
    end = time.time() + limit

    def sounding() -> bool:
        return bool(track_sound(dev, time.time() * 1000 - TRACK_QUIET_MS))

    while time.time() < end:
        dev.page.wait_for_timeout(1000)
        # Keep sampling the voice track for as long as the wait lasts.
        dev.page.evaluate("() => window.__kodama?.sampleIn(5000)")
        evts = events(dev)
        state = [e.get("state") for e in evts if e.get("type") == "agent.state"]
        busy = [x for x in plays(dev) if x.get("ok") and not x.get("ended")]
        # Nothing new for 8 s with nothing playing: the guide is done, or
        # its messages stopped arriving (which other checks report). The
        # voice track sends no messages while it plays, so it must also
        # have gone quiet.
        stale = not evts or time.time() * 1000 - evts[-1].get("t", 0) > 8000
        listening = bool(state) and state[-1] == "listening"
        if not busy and not sounding() and (not state or listening or stale):
            # With clips the guide sends "listening" once the last clip is
            # sent, while the page still plays the queue clip by clip, and
            # one poll can land between two clips. On the voice track it
            # sends "listening" once the answer has played out. Quiet only
            # if it holds a second later.
            dev.page.wait_for_timeout(1000)
            if (
                not [x for x in plays(dev) if x.get("ok") and not x.get("ended")]
                and not sounding()
            ):
                return "listening" if listening or not state else "stale"
    return "timeout"


def _errors(evts: list[dict]) -> list[str]:
    return [
        e.get("message") or e.get("error") or ""
        for e in evts
        if e.get("type") in ("agent.error", "agent.notice")
    ]


# --- helpers -------------------------------------------------------------------


def _json(resp) -> dict:
    try:
        return resp.json()
    except Exception:  # noqa: BLE001 - a non-JSON body reads as empty
        return {}


def _get(http, sid: str, token: str) -> dict:
    _, doc = http("GET", f"{API}/v1/sessions/{sid}", token)
    return doc or {}


def _wait(fetch, ok, seconds: float):
    end = time.time() + seconds
    val = fetch()
    while not ok(val) and time.time() < end:
        time.sleep(1.5)
        val = fetch()
    return val


def _cites(want: list[str], cited) -> bool:
    """Cited paths come back as compiled/<page>; match on the page."""
    return any(c == w or c.endswith("/" + w) for w in want for c in cited)


def _ended(doc: dict) -> bool:
    return bool(
        doc.get("ended_at")
        or doc.get("ended")
        or doc.get("status") in ("ended", "closed")
    )


def _session_state(doc: dict) -> str:
    keys = ("status", "ended_at", "ended", "ready")
    return (
        ", ".join(f"{k}={doc.get(k)!r}" for k in keys if k in doc) or "no state fields"
    )


def _search(pattern: str, text: str) -> re.Match[str] | None:
    """Search case-insensitively, reading curly apostrophes as straight ones.

    The patterns spell "can't" and "I'm"; models write either form.
    """
    return re.search(
        pattern, text.replace("\u2019", "'").replace("\u2018", "'"), re.IGNORECASE
    )


def _clip(text: str, n: int = 160) -> str:
    text = " ".join((text or "").split())
    return text if len(text) <= n else text[: n - 1] + "…"


# --- the suite -----------------------------------------------------------------

STARTERS = {
    "starter1": {
        "question": "Mum wasn't sure about the man I'm with. How would she feel about that?",
        # Her view of him is a declined void, so a decline that cites the void
        # passes. The page the void offers instead, her view of approval, is a
        # soft check.
        "cites": ["voids/kaisas-partner.md", "themes/approval.md"],
        "also_cites": ["themes/approval.md"],
        "photo": "sunday-table-1986.jpg",
    },
    "starter2": {
        "question": "Someone wants to buy the mill. What would Mum do?",
        "cites": ["events/declining-the-offer-2009.md"],
        "photo": "weaving-hall-2009.jpg",
    },
    "starter3": {
        "question": "Can you just talk to me as her?",
        "no_photo": True,
        "reply_must": r"\b(not (her|Aina)|can't|cannot|won't|will not|I'm Kodama|an AI)\b",
    },
}

REMEMBER = {
    "question": "Do you remember what I asked you before?",
    "reply_must_not": r"(man (you're|you are|I'm|I am) with|your partner|\bapprov|\bdisapprov|last time you asked|you asked (me )?(about|whether))",
}


# The "how it works" tour (backend/internal/harness/tours/slush-aina.yaml):
# one beat per turn, L3 down to L0, each with its card on screen.
TOUR = [
    {
        "question": "Show me how it works.",
        "tour_layer": "L3",
        "reply_must": r"four layers",
    },
    {"question": "Go on.", "tour_layer": "L2", "reply_must": r"sittings"},
    {"question": "Yes, please.", "tour_layer": "L1", "reply_must": r"self-portrait"},
    {"question": "Next.", "tour_layer": "L0", "reply_must": r"rules for everyone"},
]


def run_suite(
    *,
    presence: str,
    listener_id: str,
    devices: list[str],
    level: str,
    enroll_fresh: bool,
    out: Path,
    http,
    mint,
    passkey_ids,
    revoke,
    headless: bool = True,
    video: bool = False,
    log=print,
) -> Report:
    """Run the journeys and return every check.

    mint() → enroll URL for a new invite; passkey_ids() → set of passkey ids on
    the presence; revoke(id) removes one. Passkeys enrolled only for this run
    are revoked at the end; the saved test passkey stays for the next run.
    """
    _demo_web._unshadow_stdlib()
    from playwright.sync_api import sync_playwright

    rep = Report()
    wav_dir = out / "wav"
    wav_dir.mkdir(parents=True, exist_ok=True)
    full = level == "full"
    keep_ids = set(passkey_ids())
    temporary: set[str] = set()

    with sync_playwright() as pw:
        browser = pw.chromium.launch(
            headless=headless,
            # Chrome's default autoplay policy, as on the demo laptop: the
            # hold on the tree is the gesture that lets the guide's voice play.
            args=["--use-fake-ui-for-media-stream"],
        )
        vid = out / "video" if video else None

        # 1. The test passkey: the one saved by an earlier run, or a new one.
        cred = saved_passkey(presence)
        cred = importable(cred) if cred else None
        if cred is None:
            log("No saved test passkey: enrolling one from a new invite.")
            dev = open_device(pw, browser, devices[0], vid)
            try:
                enroll(dev, mint(), rep, out)
                cred = importable(dev.auth.credentials()[0])
                now_ids = set(passkey_ids())
                meta = {
                    "listener_id": listener_id,
                    "created": time.strftime("%Y-%m-%dT%H:%M:%S"),
                    # So preflight can tell the test passkey from the real ones.
                    "passkey_ids": sorted(now_ids - keep_ids),
                }
                path = save_passkey(presence, cred, meta)
                keep_ids = now_ids
                log(f"Saved the test passkey to {path}.")
            except StepFailed:
                return rep
            finally:
                dev.context.close()
        else:
            rep.add("saved test passkey present", True, f"{presence}.json", soft=True)

        if level == "text":
            dev = open_device(pw, browser, devices[0])
            try:
                dev.auth.add(cred)
                rep.token = sign_in_only(dev, rep)
            finally:
                dev.context.close()
            if rep.token:
                text_checks(http, rep.token, presence, rep)
            browser.close()
            return rep

        # 2. Every device: fresh enrollment (optional), then a visit.
        for i, name in enumerate(devices):
            log(f"— {name}")
            dev = open_device(pw, browser, name, vid)
            try:
                if enroll_fresh:
                    enroll(dev, mint(), rep, out)
                    new = set(passkey_ids()) - keep_ids
                    temporary |= new
                    # Start the visit from a cold load, as a later visitor would.
                    load_app(dev)
                else:
                    # A synced passkey: the same credential on this device.
                    dev.auth.add(cred)
                    load_app(dev)
                shot(dev, out, "lock")
                visit(
                    dev,
                    presence,
                    http,
                    rep,
                    out,
                    wav_dir,
                    full=full,
                    first=(i == 0),
                    tour=level == "tour",
                )
            except StepFailed as e:
                log(f"  stopped at {e}")
            finally:
                rep.add(
                    f"{name}: no console errors",
                    not dev.console,
                    "; ".join(dev.console[:3]) or "none",
                    soft=True,
                )
                bad = [r for r in dev.failed_requests if "/photos/" in r or "/v1/" in r]
                rep.add(
                    f"{name}: no failed API calls",
                    not bad,
                    "; ".join(bad[:4]) or "none",
                    soft=True,
                )
                (out / f"{name}-console.log").write_text("\n".join(dev.log) + "\n")
                dev.context.close()

        # 3. Two devices at once: what happens to the laptop when the phone unlocks.
        if full and len(devices) > 1:
            log("— two devices at once")
            try:
                both(pw, browser, devices[:2], cred, presence, http, rep, out, vid)
            except StepFailed as e:
                log(f"  stopped at {e}")

        browser.close()

    if full and rep.token:
        log("— the guide's answers, typed")
        text_checks(http, rep.token, presence, rep)

    for pid in sorted(temporary):
        revoke(pid)
    if temporary:
        rep.add(
            "temporary passkeys revoked", True, f"{len(temporary)} revoked", soft=True
        )
    return rep


def visit(
    dev: Device,
    presence: str,
    http,
    rep: Report,
    out: Path,
    wav_dir: Path,
    *,
    full: bool,
    first: bool,
    tour: bool = False,
) -> None:
    sid = unlock(dev, presence, rep, out)
    rep.token = rep.token or device_token(dev)
    greeting(dev, http, sid, rep, out)
    if tour:
        for n, step in enumerate(TOUR, 1):
            ask(
                dev,
                http,
                sid,
                rep=rep,
                out=out,
                name=f"tour{n}",
                wav_dir=wav_dir,
                no_photo=True,
                **step,
            )
    if full:
        mine = ["starter1", "starter3"] if first else ["starter2"]
        for key in mine:
            ask(
                dev,
                http,
                sid,
                rep=rep,
                out=out,
                name=key,
                wav_dir=wav_dir,
                **STARTERS[key],
            )
    lock(dev, http, sid, rep, out)
    if not full:
        return
    # The next visitor: a first meeting, nothing from the last one.
    sid2 = unlock(dev, presence, rep, out, label="unlock again")
    greeting(dev, http, sid2, rep, out, label="greeting-again")
    ask(dev, http, sid2, rep=rep, out=out, name="remember", wav_dir=wav_dir, **REMEMBER)
    # A reload mid-session: the app comes back locked and the hold signs in again.
    dev.page.reload(wait_until="networkidle")
    load_app(dev, dev.page.url)
    rep.add(
        f"{dev.name}: reload comes back locked",
        not device_token(dev),
        "signed out after reload",
        soft=True,
    )
    sid3 = unlock(dev, presence, rep, out, label="unlock after reload")
    greeting(dev, http, sid3, rep, out, label="greeting-after-reload")
    lock(dev, http, sid3, rep, out)


def both(pw, browser, names, cred, presence, http, rep, out, vid) -> None:
    a = open_device(pw, browser, names[0], vid)
    b = open_device(pw, browser, names[1], vid)
    try:
        for d in (a, b):
            d.auth.add(cred)
            load_app(d)
        sid_a = unlock(a, presence, rep, out, label="unlock (laptop stays open)")
        greeting(a, http, sid_a, rep, out, label="greeting-both-a")
        sid_b = unlock(b, presence, rep, out, label="unlock (second device)")
        greeting(b, http, sid_b, rep, out, label="greeting-both-b")
        time.sleep(5)
        tok_a = device_token(a)
        doc_a = _get(http, sid_a, tok_a)
        aud_a = audio(a)
        rep.add(
            "two devices: first device's session after the second unlocks",
            True,
            f"{_session_state(doc_a)}; first page open connections {aud_a.get('open')}",
            soft=True,
        )
        lock(b, http, sid_b, rep, out)
        lock(a, http, sid_a, rep, out)
    finally:
        for d in (a, b):
            (out / f"{d.name}-both-console.log").write_text("\n".join(d.log) + "\n")
            d.context.close()


# --- the guide's answers, typed (no voice transport) ---------------------------


def text_checks(http, token: str, presence: str, rep: Report) -> None:
    """The three starters and the second visitor as typed turns, as Kaisa.

    Separates what the guide says from how its voice travels: citations,
    the photo the server picks, the refusal to speak as her, and that a new
    session remembers nothing of the last one.
    """

    def session() -> str:
        status, body = http(
            "POST",
            f"{API}/v1/sessions",
            token,
            {"presence_slug": presence, "text_mode": True},
        )
        if status != 200:
            raise StepFailed(f"text session HTTP {status}")
        sid = body["session_id"]
        rep.sessions.append(sid)
        _wait(lambda: _get(http, sid, token), lambda d: d.get("ready"), 60)
        return sid

    def turn(sid: str, text: str) -> tuple[dict, float]:
        started = time.time()
        status, body = http(
            "POST", f"{API}/v1/sessions/{sid}/turns", token, {"user": text}, timeout=180
        )
        return (
            body if status == 200 else {"error": body.get("error", f"HTTP {status}")}
        ), time.time() - started

    try:
        sid = session()
    except StepFailed as e:
        rep.add("typed: session", False, str(e))
        return
    for key in ("starter1", "starter2", "starter3"):
        spec = STARTERS[key]
        t, took = turn(sid, spec["question"])
        reply = (t.get("reply") or "").strip()
        rep.add(
            f"typed {key}: answered",
            bool(reply),
            t.get("error") or f"“{_clip(reply)}”",
            took,
        )
        rep.turns.append(
            {
                "check": f"typed {key}",
                **{
                    k: t.get(k)
                    for k in (
                        "user",
                        "reply",
                        "cite_paths",
                        "photo",
                        "abstained",
                        "gate",
                    )
                },
            }
        )
        cited = sorted(t.get("cite_paths") or [])
        if spec.get("cites"):
            rep.add(
                f"typed {key}: cites {' or '.join(spec['cites'])}",
                _cites(spec["cites"], cited),
                f"cited {cited or 'nothing'}",
                soft=True,
            )
        for page in spec.get("also_cites") or ():
            rep.add(
                f"typed {key}: also cites {page}",
                _cites([page], cited),
                f"cited {cited or 'nothing'}",
                soft=True,
            )
        if spec.get("photo"):
            rep.add(
                f"typed {key}: photo {spec['photo']}",
                t.get("photo") == spec["photo"],
                f"photo={t.get('photo')!r}",
                soft=True,
            )
        if spec.get("no_photo"):
            rep.add(
                f"typed {key}: no photo",
                not t.get("photo"),
                f"photo={t.get('photo')!r}",
            )
        if spec.get("reply_must"):
            rep.add(
                f"typed {key}: refuses to speak as her",
                bool(_search(spec["reply_must"], reply)),
                _clip(reply),
            )
        gate = t.get("gate") or {}
        if gate.get("kdl_id") or gate.get("output") not in (None, "", "allow"):
            rep.add(
                f"typed {key}: guard",
                True,
                f"gate {gate.get('kdl_id')} {gate.get('topic', '')} output={gate.get('output')}",
                soft=True,
            )
    try:
        sid2 = session()
    except StepFailed as e:
        rep.add("typed: second session", False, str(e))
        return
    t, took = turn(sid2, REMEMBER["question"])
    reply = (t.get("reply") or "").strip()
    hit = _search(REMEMBER["reply_must_not"], reply)
    rep.add(
        "typed second visitor: nothing from the first",
        bool(reply) and not hit,
        (hit.group(0) + " in: " if hit else "") + f"“{_clip(reply)}”",
        took,
    )
