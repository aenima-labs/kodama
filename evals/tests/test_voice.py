import importlib.util
import math
from pathlib import Path

from circumstances.models import MetricEvent, ObservationEvent
from circumstances_kodama.voice import _voice_events

ANALYZE = Path(__file__).resolve().parents[1] / "recall" / "analyze.py"


def _analyze():
    spec = importlib.util.spec_from_file_location("recall_analyze", ANALYZE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def test_voice_events_record_heard_text_and_timings() -> None:
    heard = {
        "outcome": "reply",
        "heard": "where did her cat vellum come from",
        "timeline": [{"t_ms": 950.0, "type": "agent.state", "state": "thinking"}],
        "speech_ms": 2400.0,
        "first_tts_chunk_ms": 4100.0,
        "tts_ready_ms": 4180.5,
        "tts_audio_s": 6.2,
    }
    events = _voice_events(heard, {"user": "Where did her cat Vellum come from?"})
    obs = {e.name: e.value for e in events if isinstance(e, ObservationEvent)}
    met = {e.name: (e.value, e.unit) for e in events if isinstance(e, MetricEvent)}
    # The turn's stored user text is what Kodama acted on; it wins over the
    # transcript the bot saw on the data channel.
    assert obs["kodama.heard"] == "Where did her cat Vellum come from?"
    assert obs["kodama.voice_outcome"] == "reply"
    assert met["voice.eos_to_audio_ready_ms"] == (4180.5, "ms")
    assert met["voice.reply_audio_s"] == (6.2, "s")


def test_voice_events_without_reply_audio_omit_audio_metrics() -> None:
    events = _voice_events({"outcome": "no_reply", "speech_ms": 1000.0}, None)
    names = {e.name for e in events if isinstance(e, MetricEvent)}
    assert names == {"voice.speech_ms"}


def test_word_error_rate() -> None:
    analyze = _analyze()
    assert analyze.wer("Where did Vellum come from?", "where did vellum come from") == 0
    assert analyze.wer("Where did Vellum come from?", "Where did Vellum come from") == 0
    assert analyze.wer("her cat Vellum", "her cat velum") == 1 / 3
    assert analyze.wer("her cat Vellum", "her cat") == 1 / 3
    assert math.isnan(analyze.wer("", "anything"))
