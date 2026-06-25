"""Whisper.cpp FastAPI sidecar.

Exposes an OpenAI-compatible /v1/audio/transcriptions endpoint
and a /health endpoint.

Env vars:
  WHISPER_MODEL    Model name passed to faster-whisper (default: base.en)
  WHISPER_LANGUAGE Language code override (default: en)
"""

import io
import logging
import os
import tempfile
from pathlib import Path

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import JSONResponse
from faster_whisper import WhisperModel

MODEL_NAME = os.environ.get("WHISPER_MODEL", "base.en")
LANGUAGE   = os.environ.get("WHISPER_LANGUAGE", "en")

# Minimum audio size that faster-whisper can process (a valid WAV header is 44 bytes).
MIN_AUDIO_BYTES = 100

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("whisper-server")

log.info(f"Loading whisper model: {MODEL_NAME}")
model = WhisperModel(MODEL_NAME, device="cpu", compute_type="int8")
log.info("Model loaded.")

app = FastAPI(title="Kodama whisper sidecar")


@app.get("/health")
def health():
    return {"status": "ok", "model": MODEL_NAME}


@app.post("/v1/audio/transcriptions")
async def transcribe(
    file: UploadFile = File(...),
    model_name: str = Form(default="whisper-1"),  # ignored; we use the loaded model
    language: str = Form(default=""),
    response_format: str = Form(default="json"),
):
    """Transcribe an audio file. Accepts WAV, MP3, OGG, WebM, etc."""
    lang = language or LANGUAGE or None
    data = await file.read()

    if len(data) < MIN_AUDIO_BYTES:
        log.warning(f"Audio too short ({len(data)} bytes), returning empty transcript")
        if response_format == "text":
            return ""
        return JSONResponse({"text": ""})

    suffix = Path(file.filename or "audio.wav").suffix or ".wav"
    tmp_path = None
    try:
        with tempfile.NamedTemporaryFile(suffix=suffix, delete=False) as f:
            f.write(data)
            tmp_path = f.name

        segments, info = model.transcribe(tmp_path, language=lang, beam_size=1)
        text = " ".join(seg.text.strip() for seg in segments)

    except Exception as exc:
        log.error(f"Transcription failed for {len(data)}-byte file: {exc}", exc_info=True)
        raise HTTPException(status_code=500, detail=str(exc))
    finally:
        if tmp_path:
            Path(tmp_path).unlink(missing_ok=True)

    log.info(f"Transcribed {len(data)} bytes -> '{text[:80]}'")

    if response_format == "text":
        return text

    return JSONResponse({"text": text})
