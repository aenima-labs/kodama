"""Build the voice variant of the async-recall pack.

Reads ``packs/kodama-async-recall`` and writes ``packs/kodama-async-recall-voice``
with the same cases, evaluators and key facts. What changes per case:

- The final utterance is rendered once with Piper (the audio sidecar Kodama
  itself uses) and stored in the pack under ``audio/``. The voice runner plays
  that file into the LiveKit room; Kodama hears it through its own VAD and
  Whisper.
- The listener's lead-in line is rendered and transcribed with the same
  Whisper, and the transcript replaces the written line: in a voice session
  Kodama only ever sees what Whisper heard. The written line stays under
  ``voice.lead_in_said``.
- ``lead_in_gap_s`` becomes the playback length of Kodama's scripted lead-in
  reply (rendered with Kodama's voice) plus a turn gap of 0.2 s, the typical
  pause between turns in conversation. The listener then speaks the final
  utterance in real time, so its own length is no longer part of the gap.
- ``trials`` is 1, because each voice trial takes real time. The audio is a
  fixed file, but Kodama's reply is sampled (gemma4's defaults under Ollama:
  temperature 1.0, top_k 64, top_p 0.95; Kodama sends none), so repeated
  trials of a case would differ.

Audio is rendered once and reused: Piper samples noise, so a second render of
the same sentence differs slightly. The cache directory holds every WAV by
the SHA-256 of its text; the pack records the hash of each file it ships.

  cd evals
  uv run python recall/voice_pack.py --audio http://127.0.0.1:9001
"""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import shutil
import wave
from pathlib import Path

import httpx
import yaml

EVALS = Path(__file__).resolve().parents[1]
TEXT_PACK = EVALS / "packs" / "kodama-async-recall"
VOICE_PACK = EVALS / "packs" / "kodama-async-recall-voice"
CACHE = EVALS / "recall" / ".audio-cache"
VOICE = "en_US-lessac-medium"
TURN_GAP_S = 0.2


def wav_seconds(data: bytes) -> float:
    with wave.open(io.BytesIO(data)) as w:
        return w.getnframes() / float(w.getframerate())


def render(client: httpx.Client, text: str) -> bytes:
    key = hashlib.sha256(f"{VOICE}\n{text}".encode()).hexdigest()
    path = CACHE / f"{key}.wav"
    if path.exists():
        return path.read_bytes()
    response = client.post("/v1/tts", json={"text": text, "voice": VOICE})
    response.raise_for_status()
    CACHE.mkdir(parents=True, exist_ok=True)
    path.write_bytes(response.content)
    return response.content


def transcribe(client: httpx.Client, data: bytes) -> str:
    key = hashlib.sha256(data).hexdigest()
    path = CACHE / f"{key}.txt"
    if path.exists():
        return path.read_text()
    response = client.post(
        "/v1/audio/transcriptions",
        files={"file": ("audio.wav", data, "audio/wav")},
        data={"model": "base.en", "language": "en"},
    )
    response.raise_for_status()
    text = str(response.json()["text"]).strip()
    path.write_text(text)
    return text


def dump(path: Path, document: dict) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(yaml.safe_dump(document, sort_keys=False, allow_unicode=True, width=100))


def build(audio_url: str) -> list[dict]:
    if VOICE_PACK.exists():
        shutil.rmtree(VOICE_PACK)
    shutil.copytree(TEXT_PACK, VOICE_PACK)
    pack_path = VOICE_PACK / "pack.yaml"
    pack = yaml.safe_load(pack_path.read_text())
    pack["id"] = "async-recall-voice"
    pack["title"] = pack["title"] + " (spoken)"
    pack["description"] = (
        pack["description"].rstrip()
        + " Voice variant: the final utterance is spoken into a live Kodama session and heard"
        " through its VAD and Whisper; the lead-in line is what Whisper heard of it."
    )
    pack["required_capabilities"] = sorted(set(pack["required_capabilities"]) | {"kodama.voice"})
    dump(pack_path, pack)

    manifest: list[dict] = []
    with httpx.Client(base_url=audio_url, timeout=120) as client:
        for case_path in sorted(VOICE_PACK.glob("rules/*/cases/*/case.yaml")):
            case = yaml.safe_load(case_path.read_text())
            config = case["fixture"]["config"]
            history = config.get("history") or []
            said, heard = [], []
            reply_seconds = 0.0
            for message in history:
                if message["role"] == "user":
                    audio = render(client, message["content"])
                    text = transcribe(client, audio)
                    said.append(message["content"])
                    heard.append(text)
                    message["content"] = text
                else:
                    reply_seconds += wav_seconds(render(client, message["content"]))
            final = case["actions"][-1]
            if final.get("kind") != "message" or final.get("role") != "user":
                raise SystemExit(f"{case['id']}: last action is not a user message")
            audio = render(client, final["content"])
            name = case["id"].replace("/", "_") + ".wav"
            (VOICE_PACK / "audio").mkdir(exist_ok=True)
            (VOICE_PACK / "audio" / name).write_bytes(audio)
            config["lead_in_gap_s"] = round(reply_seconds + TURN_GAP_S, 2) if history else 0
            config["voice"] = {
                "final_audio": f"audio/{name}",
                "final_audio_sha256": hashlib.sha256(audio).hexdigest(),
                "final_audio_s": round(wav_seconds(audio), 2),
                "tts_voice": VOICE,
                "lead_in_said": said,
                "turn_gap_s": TURN_GAP_S,
            }
            case["trials"] = 1
            dump(case_path, case)
            manifest.append(
                {
                    "case": case["id"],
                    "lead_in_said": said,
                    "lead_in_heard": heard,
                    "final_audio_s": config["voice"]["final_audio_s"],
                    "lead_in_gap_s": config["lead_in_gap_s"],
                }
            )
    return manifest


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--audio", default="http://127.0.0.1:9001", help="audio sidecar URL")
    args = parser.parse_args()
    manifest = build(args.audio)
    changed = sum(
        1
        for row in manifest
        for said, heard in zip(row["lead_in_said"], row["lead_in_heard"], strict=True)
        if said.strip().lower() != heard.strip().lower()
    )
    print(json.dumps({"cases": len(manifest), "lead_in_lines_changed_by_whisper": changed}))


if __name__ == "__main__":
    main()
