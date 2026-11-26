"""Timing of the audio clips of one Kodama reply, as the listener bot receives them.

Kept apart from bot.py, which needs LiveKit, so the analysis tests can load it.
"""

from __future__ import annotations

import io
import wave
from typing import Any


def wav_seconds(wav_bytes: bytes) -> float | None:
    try:
        with wave.open(io.BytesIO(wav_bytes)) as w:
            return w.getnframes() / float(w.getframerate())
    except (wave.Error, EOFError):
        return None


def clip_timeline(clips: list[dict[str, Any]], eos_ns: int) -> list[dict[str, Any]]:
    """When each received clip arrived and when a client playing them in order hears it.

    Times are milliseconds after the end of the listener's speech. A clip
    plays when all of it has arrived and the clip before it has finished,
    which is what the app's clip queue does. A clip that never arrived whole
    is left out.
    """
    out: list[dict[str, Any]] = []
    free_ms = float("-inf")
    for clip in clips:
        if not clip.get("ready_ns"):
            continue
        wav = b"".join(clip["parts"][k] for k in sorted(clip["parts"]))
        seconds = wav_seconds(wav)
        ready_ms = round((clip["ready_ns"] - eos_ns) / 1e6, 1)
        play_ms = max(ready_ms, free_ms)
        free_ms = play_ms + 1000 * (seconds or 0.0)
        out.append(
            {
                "first_ms": round((clip["first_ns"] - eos_ns) / 1e6, 1),
                "ready_ms": ready_ms,
                "play_ms": play_ms,
                "audio_s": seconds,
            }
        )
    return out
