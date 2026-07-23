"""Unit tests for the Kodama audio sidecar (infra/audio/server.py).

All heavy model dependencies (faster-whisper, piper-tts, higgs-audio) are
mocked so tests run without GPU and complete in seconds.

Run:
    cd infra/audio
    pip install -r requirements-test.txt
    pytest test_server.py -v
"""

import importlib
import io
import sys
import types
import wave
from unittest.mock import MagicMock, patch

import pytest
from fastapi.testclient import TestClient


# ---------------------------------------------------------------------------
# Helpers to inject lightweight model stubs before importing server.py
# ---------------------------------------------------------------------------

def _make_wav_bytes(n_frames: int = 100, sample_rate: int = 16000) -> bytes:
    """Build a minimal valid 16-bit mono WAV."""
    buf = io.BytesIO()
    with wave.open(buf, "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(sample_rate)
        wf.writeframes(b"\x00\x00" * n_frames)
    return buf.getvalue()


def _build_whisper_stub() -> MagicMock:
    """Return a WhisperModel stub that returns a single segment 'hello world'."""
    segment = MagicMock()
    segment.text = "hello world"
    stub = MagicMock()
    stub.transcribe.return_value = ([segment], MagicMock())
    return stub


def _build_piper_voice_stub() -> MagicMock:
    """Return a PiperVoice stub that writes minimal WAV when synthesize() is called."""

    def _synthesize(text, wav_file):
        wav_file.setnchannels(1)
        wav_file.setsampwidth(2)
        wav_file.setframerate(22050)
        wav_file.writeframes(b"\x00\x00" * 100)

    stub = MagicMock()
    stub.synthesize.side_effect = _synthesize
    return stub


# ---------------------------------------------------------------------------
# Fixtures
# ---------------------------------------------------------------------------

@pytest.fixture(scope="module")
def piper_client():
    """TestClient for the server with Piper TTS (default engine)."""
    # Pre-install fake modules so server.py module-level code does not import
    # the real heavy libraries.
    fake_fw = types.ModuleType("faster_whisper")
    fake_fw.WhisperModel = MagicMock(return_value=_build_whisper_stub())
    sys.modules.setdefault("faster_whisper", fake_fw)

    # Piper sub-modules
    fake_piper_pkg = types.ModuleType("piper")
    fake_piper_voice = types.ModuleType("piper.voice")
    fake_piper_dl = types.ModuleType("piper.download")

    voice_stub = _build_piper_voice_stub()
    fake_piper_voice.PiperVoice = MagicMock(
        load=MagicMock(return_value=voice_stub),
        return_value=voice_stub,
    )
    fake_piper_dl.ensure_voice_exists = MagicMock()
    fake_piper_dl.get_voices = MagicMock(return_value={})

    for name, mod in [
        ("piper", fake_piper_pkg),
        ("piper.voice", fake_piper_voice),
        ("piper.download", fake_piper_dl),
    ]:
        sys.modules.setdefault(name, mod)

    # Also patch the model-loading path so the .onnx glob returns a fake file.
    # server.py eagerly loads the default Piper voice at *both* module-import
    # time and again on the importlib.reload() below (each full module
    # execution calls _get_piper_voice once at startup, see the try/except
    # near the bottom of server.py's Piper setup block). A one-shot
    # `return_value=iter([...])` gets exhausted by the first execution,
    # leaving the second (reload) run with an empty iterator and a spurious
    # FileNotFoundError — use side_effect to hand back a fresh iterator on
    # every call instead.
    glob_patcher = patch(
        "pathlib.Path.glob",
        side_effect=lambda *_a, **_kw: iter([MagicMock(name="en_US-lessac-medium.onnx")]),
    )
    mkdir_patcher = patch("pathlib.Path.mkdir")
    glob_patcher.start()
    mkdir_patcher.start()

    # Force a fresh import of server.py with TTS_ENGINE=piper.
    with patch.dict("os.environ", {"TTS_ENGINE": "piper", "PIPER_VOICE": "en_US-lessac-medium"}):
        # Remove cached module if present (e.g. from a previous test run).
        sys.modules.pop("server", None)
        import server as srv_mod
        importlib.reload(srv_mod)

    yield TestClient(srv_mod.app), srv_mod

    glob_patcher.stop()
    mkdir_patcher.stop()


# ---------------------------------------------------------------------------
# Health endpoint
# ---------------------------------------------------------------------------

class TestHealth:
    def test_health_returns_ok(self, piper_client):
        client, _ = piper_client
        resp = client.get("/health")
        assert resp.status_code == 200
        data = resp.json()
        assert data["status"] == "ok"

    def test_health_includes_stt_model(self, piper_client):
        client, _ = piper_client
        data = client.get("/health").json()
        assert "stt_model" in data
        assert isinstance(data["stt_model"], str)

    def test_health_includes_tts_engine(self, piper_client):
        client, _ = piper_client
        data = client.get("/health").json()
        assert "tts_engine" in data

    def test_health_includes_tts_voice(self, piper_client):
        client, _ = piper_client
        data = client.get("/health").json()
        assert "tts_voice" in data


# ---------------------------------------------------------------------------
# STT endpoint
# ---------------------------------------------------------------------------

class TestTranscribe:
    def _post_audio(self, client, audio_bytes: bytes, filename: str = "audio.wav"):
        return client.post(
            "/v1/audio/transcriptions",
            files={"file": (filename, audio_bytes, "audio/wav")},
            data={"model_name": "whisper-1", "response_format": "json"},
        )

    def test_transcribe_returns_json(self, piper_client):
        client, _ = piper_client
        audio = _make_wav_bytes(n_frames=1000)  # > MIN_AUDIO_BYTES
        resp = self._post_audio(client, audio)
        assert resp.status_code == 200
        data = resp.json()
        assert "text" in data
        assert isinstance(data["text"], str)

    def test_transcribe_short_audio_returns_empty(self, piper_client):
        client, _ = piper_client
        # < MIN_AUDIO_BYTES (100) — server returns {"text": ""}
        resp = self._post_audio(client, b"\x00" * 10)
        assert resp.status_code == 200
        assert resp.json()["text"] == ""

    def test_transcribe_requires_file_field(self, piper_client):
        client, _ = piper_client
        # POST without a file field should fail (422 Unprocessable Entity).
        resp = client.post(
            "/v1/audio/transcriptions",
            data={"model_name": "whisper-1"},
        )
        assert resp.status_code == 422

    def test_transcribe_text_response_format(self, piper_client):
        client, _ = piper_client
        audio = _make_wav_bytes(n_frames=1000)
        resp = client.post(
            "/v1/audio/transcriptions",
            files={"file": ("audio.wav", audio, "audio/wav")},
            data={"response_format": "text"},
        )
        assert resp.status_code == 200
        # text format returns a plain string
        assert isinstance(resp.text, str)


# ---------------------------------------------------------------------------
# TTS endpoint
# ---------------------------------------------------------------------------

class TestSynthesize:
    def test_synthesize_returns_wav(self, piper_client):
        client, _ = piper_client
        resp = client.post("/v1/tts", json={"text": "Hello world"})
        assert resp.status_code == 200
        assert resp.headers["content-type"] == "audio/wav"
        assert len(resp.content) > 0

    def test_synthesize_empty_text_returns_400(self, piper_client):
        client, _ = piper_client
        resp = client.post("/v1/tts", json={"text": "   "})
        assert resp.status_code == 400
        assert "error" in resp.json()

    def test_synthesize_missing_text_key(self, piper_client):
        client, _ = piper_client
        resp = client.post("/v1/tts", json={"voice": "en_US-lessac-medium"})
        # Missing "text" key — should fail with 400 (empty text).
        assert resp.status_code == 400

    def test_synthesize_wav_header(self, piper_client):
        client, _ = piper_client
        resp = client.post("/v1/tts", json={"text": "Test synthesis"})
        assert resp.status_code == 200
        # All WAV files start with the RIFF header.
        assert resp.content[:4] == b"RIFF", (
            f"expected RIFF header, got {resp.content[:4]!r}"
        )
