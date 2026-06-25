"""Kodama audio sidecar — merged STT + TTS server.

Exposes:
  POST /v1/audio/transcriptions   Whisper STT (OpenAI-compatible)
  POST /v1/tts                    TTS synthesis, engine selectable via TTS_ENGINE env var
  GET  /health

Env vars:
  WHISPER_MODEL     Model passed to faster-whisper (default: base.en)
  WHISPER_LANGUAGE  Language code override (default: en)
  TTS_ENGINE        "piper" or "higgs" (default: piper)
  PIPER_VOICE       Default Piper voice (default: en_US-lessac-medium)
"""

import io
import logging
import os
import tempfile
from pathlib import Path

from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import JSONResponse, Response

# ---- Logging ----------------------------------------------------------------

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("audio-server")

# ---- Config -----------------------------------------------------------------

WHISPER_MODEL = os.environ.get("WHISPER_MODEL", "base.en")
WHISPER_LANGUAGE = os.environ.get("WHISPER_LANGUAGE", "en")
TTS_ENGINE = os.environ.get("TTS_ENGINE", "piper").lower()
PIPER_VOICE = os.environ.get("PIPER_VOICE", "en_US-lessac-medium")
MODELS_DIR = Path("/app/models")
MODELS_DIR.mkdir(parents=True, exist_ok=True)

MIN_AUDIO_BYTES = 100

# ---- Whisper (STT) ----------------------------------------------------------

log.info(f"Loading Whisper model: {WHISPER_MODEL}")
from faster_whisper import WhisperModel
_whisper = WhisperModel(WHISPER_MODEL, device="cpu", compute_type="int8")
log.info("Whisper model loaded.")

# ---- TTS backend ------------------------------------------------------------

if TTS_ENGINE == "higgs":
    log.info("Loading Higgs Audio v2 TTS model …")
    try:
        from higgs_audio import HiggsAudioPipeline  # type: ignore[import]
        _higgs_pipeline = HiggsAudioPipeline.from_pretrained(
            "bosonai/higgs-audio-v2-generation-3B-base",
        )
        log.info("Higgs Audio v2 model loaded.")
    except Exception as exc:
        log.error(f"Failed to load Higgs Audio — falling back to Piper: {exc}")
        TTS_ENGINE = "piper"

if TTS_ENGINE == "piper":
    import wave
    from piper.voice import PiperVoice
    from piper.download import ensure_voice_exists, get_voices

    _piper_voices: dict[str, PiperVoice] = {}

    def _get_piper_voice(voice_name: str) -> PiperVoice:
        if voice_name not in _piper_voices:
            log.info(f"Loading Piper voice: {voice_name}")
            # Try loading from disk first (voice may have been baked into the image).
            model_path = next(MODELS_DIR.glob(f"{voice_name}*.onnx"), None)
            if model_path is None:
                log.info(f"Voice not on disk — downloading: {voice_name}")
                # piper-tts 1.2.0 requires download_dir as a positional arg to get_voices().
                ensure_voice_exists(voice_name, [MODELS_DIR], MODELS_DIR, get_voices(str(MODELS_DIR)))
                model_path = next(MODELS_DIR.glob(f"{voice_name}*.onnx"), None)
            if model_path is None:
                raise FileNotFoundError(f"Piper voice model not found: {voice_name}")
            _piper_voices[voice_name] = PiperVoice.load(str(model_path))
            log.info(f"Piper voice ready: {voice_name} ({model_path.name})")
        return _piper_voices[voice_name]

    try:
        _get_piper_voice(PIPER_VOICE)
    except Exception as exc:
        log.error(f"Failed to load default Piper voice '{PIPER_VOICE}': {exc}", exc_info=True)

# ---- App --------------------------------------------------------------------

app = FastAPI(title="Kodama audio sidecar")


@app.get("/health")
def health():
    return {
        "status": "ok",
        "stt_model": WHISPER_MODEL,
        "tts_engine": TTS_ENGINE,
        "tts_voice": PIPER_VOICE if TTS_ENGINE == "piper" else "higgs-v2",
    }


# ---- STT endpoint -----------------------------------------------------------

@app.post("/v1/audio/transcriptions")
async def transcribe(
    file: UploadFile = File(...),
    model_name: str = Form(default="whisper-1"),  # ignored; we use the loaded model
    language: str = Form(default=""),
    response_format: str = Form(default="json"),
):
    """Transcribe an audio file. Accepts WAV, MP3, OGG, WebM, etc."""
    lang = language or WHISPER_LANGUAGE or None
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

        segments, _ = _whisper.transcribe(tmp_path, language=lang, beam_size=1)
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


# ---- TTS endpoint -----------------------------------------------------------

@app.post("/v1/tts")
async def synthesize(body: dict):
    """Synthesize speech and return raw WAV bytes."""
    text = body.get("text", "")
    if not text.strip():
        return JSONResponse({"error": "empty text"}, status_code=400)

    if TTS_ENGINE == "higgs":
        wav_bytes = _synthesize_higgs(text)
    else:
        voice_name = body.get("voice", PIPER_VOICE)
        wav_bytes = _synthesize_piper(text, voice_name)

    return Response(content=wav_bytes, media_type="audio/wav")


def _synthesize_piper(text: str, voice_name: str) -> bytes:
    voice = _get_piper_voice(voice_name)
    buf = io.BytesIO()
    with wave.open(buf, "wb") as wav_file:
        voice.synthesize(text, wav_file)
    return buf.getvalue()


def _synthesize_higgs(text: str) -> bytes:
    """Synthesize with Higgs Audio v2. Returns WAV bytes."""
    wav_bytes = _higgs_pipeline.generate(text=text, return_wav=True)
    return wav_bytes
