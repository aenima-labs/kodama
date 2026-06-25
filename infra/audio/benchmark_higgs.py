#!/usr/bin/env python3
"""Higgs Audio v2 TTFA / RTF benchmark on Apple Silicon (MLX or Transformers).

Usage:
    # Install Higgs Audio from GitHub first (not on PyPI):
    git clone https://github.com/boson-ai/higgs-audio
    cd higgs-audio && pip install -e .

    # Then run:
    python benchmark_higgs.py

    # If Higgs passes the 1-second TTFA target, set TTS_ENGINE=higgs in the
    # audio sidecar. Piper remains the default.


Outputs:
    - Time to first audio (TTFA) for a short reply sentence
    - Real-time factor (RTF = synthesis_time / audio_duration)
    - Pass/fail verdict against the 1-second TTFA target
"""

import sys
import time
import wave
import io

SENTENCES = [
    "He loved sailing and would spend weekends on the bay.",
    "She was a teacher for thirty years and touched many lives.",
    "He always said that family was everything to him.",
]

TARGET_TTFA_S = 1.0  # latency target for realtime voice

def measure_higgs():
    try:
        from higgs_audio import HiggsAudioPipeline  # type: ignore[import]
    except ImportError:
        print("higgs-audio not installed. Run: pip install higgs-audio")
        sys.exit(1)

    print("Loading Higgs Audio v2 …")
    t0 = time.perf_counter()
    pipeline = HiggsAudioPipeline.from_pretrained(
        "bosonai/higgs-audio-v2-generation-3B-base"
    )
    load_ms = (time.perf_counter() - t0) * 1000
    print(f"  Model loaded in {load_ms:.0f} ms\n")

    results = []
    for sentence in SENTENCES:
        t1 = time.perf_counter()
        wav_bytes = pipeline.generate(text=sentence, return_wav=True)
        elapsed = time.perf_counter() - t1

        # Determine audio duration from WAV bytes
        audio_dur = _wav_duration(wav_bytes)
        rtf = elapsed / audio_dur if audio_dur > 0 else float("inf")
        results.append((sentence, elapsed, audio_dur, rtf))

        status = "PASS" if elapsed <= TARGET_TTFA_S else "FAIL"
        print(f"  [{status}] {sentence[:50]:50s}  TTFA={elapsed*1000:.0f}ms  dur={audio_dur:.2f}s  RTF={rtf:.2f}")

    ttfas = [r[1] for r in results]
    p50 = sorted(ttfas)[len(ttfas) // 2]
    verdict = "PASS — suitable for realtime TTS" if p50 <= TARGET_TTFA_S else f"FAIL — P50 TTFA {p50*1000:.0f}ms > {TARGET_TTFA_S*1000:.0f}ms target"
    print(f"\nP50 TTFA: {p50*1000:.0f} ms  →  {verdict}")
    return p50 <= TARGET_TTFA_S


def _wav_duration(wav_bytes: bytes) -> float:
    """Return duration in seconds of a WAV file given as bytes."""
    try:
        with wave.open(io.BytesIO(wav_bytes)) as wf:
            return wf.getnframes() / wf.getframerate()
    except Exception:
        return 0.0


if __name__ == "__main__":
    passed = measure_higgs()
    sys.exit(0 if passed else 1)
