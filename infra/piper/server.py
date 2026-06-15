"""Piper TTS FastAPI sidecar.

Accepts text and returns WAV audio. Exposes:
  POST /v1/tts     { "text": "...", "voice": "en_US-lessac-medium" }
  GET  /health

Env vars:
  PIPER_VOICE   Default voice (default: en_US-lessac-medium)
"""

import io
import logging
import os
from pathlib import Path

from fastapi import FastAPI
from fastapi.responses import Response, JSONResponse
from piper.voice import PiperVoice
from piper.download import ensure_voice_exists, get_voices
import wave

DEFAULT_VOICE = os.environ.get("PIPER_VOICE", "en_US-lessac-medium")
MODELS_DIR = Path("/app/models")
MODELS_DIR.mkdir(parents=True, exist_ok=True)

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("piper-server")

_voices: dict[str, PiperVoice] = {}


def _get_voice(voice_name: str) -> PiperVoice:
    if voice_name not in _voices:
        log.info(f"Loading voice: {voice_name}")
        ensure_voice_exists(voice_name, [MODELS_DIR], MODELS_DIR, get_voices())
        model_path = next(MODELS_DIR.glob(f"{voice_name}*.onnx"), None)
        if model_path is None:
            raise FileNotFoundError(f"Voice model not found: {voice_name}")
        _voices[voice_name] = PiperVoice.load(str(model_path))
        log.info(f"Voice loaded: {voice_name}")
    return _voices[voice_name]


# Pre-load default voice at startup
try:
    _get_voice(DEFAULT_VOICE)
except Exception as e:
    log.warning(f"Failed to pre-load default voice: {e}")

app = FastAPI(title="Kodama piper sidecar")


@app.get("/health")
def health():
    return {"status": "ok", "default_voice": DEFAULT_VOICE}


@app.post("/v1/tts")
async def synthesize(body: dict):
    text = body.get("text", "")
    voice_name = body.get("voice", DEFAULT_VOICE)

    if not text.strip():
        return JSONResponse({"error": "empty text"}, status_code=400)

    voice = _get_voice(voice_name)

    # Synthesize to an in-memory WAV buffer
    buf = io.BytesIO()
    with wave.open(buf, "wb") as wav_file:
        voice.synthesize(text, wav_file)
    wav_bytes = buf.getvalue()

    return Response(content=wav_bytes, media_type="audio/wav")
