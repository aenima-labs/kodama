"""Drive the listener web app through the demo with Playwright.

The app is voice-only, so the page's microphone is replaced before it loads:
getUserMedia returns a Web Audio stream, and each scripted line is spoken
into it from a WAV made locally with macOS `say`. The app signs in with the
test listener's device token, written where the app's SharedPreferences
read it, so no real person's passkey is touched. Each turn's reply is read
back from kodama-api, and every scene leaves a screenshot.
"""

import base64
import json
import subprocess
import sys
import time
from pathlib import Path

# Replaces the microphone with a stream the script can speak into.
FAKE_MIC = """
(() => {
  const ctx = new AudioContext({ sampleRate: 48000 });
  const dest = ctx.createMediaStreamDestination();
  const hush = ctx.createGain();
  hush.gain.value = 0;
  const osc = ctx.createOscillator();
  osc.connect(hush).connect(dest);
  osc.start();
  const real = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
  navigator.mediaDevices.getUserMedia = async (c) => {
    // A fresh track per call, as a real microphone gives: the app may stop
    // the stream it opened to check permission, and a shared track would
    // then be ended in the stream it publishes.
    if (c && c.audio) {
      await ctx.resume();
      return new MediaStream(dest.stream.getAudioTracks().map((t) => t.clone()));
    }
    return real(c);
  };
  window.__kodamaSay = async (b64) => {
    await ctx.resume();
    const bytes = Uint8Array.from(atob(b64), (ch) => ch.charCodeAt(0));
    const buf = await ctx.decodeAudioData(bytes.buffer);
    const src = ctx.createBufferSource();
    src.buffer = buf;
    src.connect(dest);
    src.start();
    return buf.duration;
  };
})();
"""


def speak_to_wav(text: str, path: Path, voice: str = "Daniel") -> Path:
    """Synthesise one line with macOS `say` as 16 kHz mono PCM WAV."""
    subprocess.run(
        [
            "say",
            "-v",
            voice,
            "-o",
            str(path),
            "--file-format=WAVE",
            "--data-format=LEI16@16000",
            text,
        ],
        check=True,
    )
    return path


def sign_in_script(
    token: str, presence: str, presence_name: str, backend_id: str = "gcp-dev"
) -> str:
    """Writes the app's SharedPreferences (web: localStorage, flutter. prefix)."""
    prefs = {
        "flutter.kodama_device_token": token,
        "flutter.kodama_backend_selected_id": backend_id,
        "flutter.kodama_backend_last_profile": json.dumps(
            {backend_id: {"slug": presence, "displayName": presence_name}}
        ),
        "flutter.kodama_listen_mode": "auto",
    }
    lines = [
        f"localStorage.setItem({json.dumps(k)}, {json.dumps(json.dumps(v))});"
        for k, v in prefs.items()
    ]
    return "(() => {" + "".join(lines) + "})();"


def enable_semantics(page) -> None:
    """Flutter web renders to canvas; its accessibility tree gives selectors."""
    page.wait_for_selector("flt-semantics-placeholder, flutter-view", timeout=60000)
    page.evaluate("() => document.querySelector('flt-semantics-placeholder')?.click()")
    page.wait_for_timeout(500)


def _unshadow_stdlib() -> None:
    """invoke puts tasks/ on sys.path, where queue.py hides the stdlib queue."""
    here = str(Path(__file__).resolve().parent)
    sys.path[:] = [p for p in sys.path if str(Path(p or ".").resolve()) != here]
    if getattr(sys.modules.get("queue"), "SimpleQueue", None) is None:
        sys.modules.pop("queue", None)


def run_listener(
    *,
    app_url: str,
    api: str,
    token: str,
    presence: str,
    presence_name: str,
    scenes: list[dict],
    out: Path,
    http,
    headless: bool = True,
) -> list[dict]:
    _unshadow_stdlib()
    from playwright.sync_api import sync_playwright

    results = []
    wav_dir = out / "wav"
    wav_dir.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(
            headless=headless,
            args=[
                "--use-fake-ui-for-media-stream",
                "--autoplay-policy=no-user-gesture-required",
            ],
        )
        context = browser.new_context(
            permissions=["microphone"], viewport={"width": 430, "height": 900}
        )
        context.add_init_script(FAKE_MIC)
        context.add_init_script(sign_in_script(token, presence, presence_name))
        page = context.new_page()
        page.goto(app_url, wait_until="networkidle")
        enable_semantics(page)
        page.screenshot(path=str(out / "00-locked.png"))

        with page.expect_response(
            lambda r: (
                r.request.method == "POST"
                and r.url.rstrip("/").endswith("/v1/sessions")
            ),
            timeout=60000,
        ) as created:
            page.get_by_role("button", name="Connect and begin session").click(
                timeout=30000
            )
        session_id = created.value.json()["session_id"]
        _wait_ready(http, api, token, session_id)
        page.wait_for_timeout(4000)  # the guide's greeting
        page.screenshot(path=str(out / "01-connected.png"))

        for scene in scenes:
            if scene["actor"] != "listener":
                continue
            before = _turn_count(http, api, token, session_id)
            wav = speak_to_wav(scene["say"], wav_dir / f"{scene['id']}.wav")
            seconds = page.evaluate(
                "(b) => window.__kodamaSay(b)",
                base64.b64encode(wav.read_bytes()).decode(),
            )
            page.wait_for_timeout(int(seconds * 1000) + 1500)
            turn = _wait_for_turn(http, api, token, session_id, before)
            page.wait_for_timeout(2000)
            page.screenshot(path=str(out / f"{scene['id']}.png"))
            results.append({"scene": scene["id"], "turn": turn})
        context.close()
        browser.close()
    return [{"session_id": session_id, **r} for r in results]


def _wait_ready(http, api, token, sid, timeout=90):
    deadline = time.time() + timeout
    while time.time() < deadline:
        _, doc = http("GET", f"{api}/v1/sessions/{sid}", token)
        if doc.get("ready"):
            return
        time.sleep(2)
    raise RuntimeError(f"session {sid} never became ready")


def _turn_count(http, api, token, sid) -> int:
    _, doc = http("GET", f"{api}/v1/sessions/{sid}", token)
    return len(
        [t for t in doc.get("turns") or [] if (t.get("kind") or "user") == "user"]
    )


def _wait_for_turn(http, api, token, sid, before, timeout=150) -> dict:
    deadline = time.time() + timeout
    while time.time() < deadline:
        _, doc = http("GET", f"{api}/v1/sessions/{sid}", token)
        turns = [
            t for t in doc.get("turns") or [] if (t.get("kind") or "user") == "user"
        ]
        if len(turns) > before and (
            turns[-1].get("reply") or turns[-1].get("gate", {}).get("kdl_id")
        ):
            return turns[-1]
        time.sleep(2)
    return {"error": "no reply within the time limit"}
