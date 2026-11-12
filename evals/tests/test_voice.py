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


def test_answer_time_is_where_the_key_fact_is_spoken() -> None:
    analyze = _analyze()
    # One audio of 8 s starting 7 s after the listener stopped; the key fact
    # begins a quarter of the way into the text.
    reply = "x" * 25 + "Second Prize" + "y" * 63
    assert (
        analyze.answer_ms([(7000.0, 8000.0, reply)], ["Dunmere", "second prize"])
        == 9000.0
    )
    # A chunked reply: a filler first, the fact at the start of the second chunk.
    chunks = [(1200.0, 600.0, "Let me think."), (4000.0, 3000.0, "Dunmere, in 1991.")]
    assert analyze.answer_ms(chunks, ["Dunmere"]) == 4000.0
    # An abstention case has no key strings: the reply itself is the answer.
    assert analyze.answer_ms(chunks, []) == 1200.0
    assert math.isnan(analyze.answer_ms(chunks, ["heather"]))
    assert math.isnan(analyze.answer_ms([], ["Dunmere"]))


def test_dead_air_counts_silence_beyond_the_tolerance() -> None:
    analyze = _analyze()
    assert analyze.dead_air_ms([(7000.0, 8000.0, "one audio")]) == 6000.0
    # 0.2 s over before the filler, then 2.2 s of silence after it: 1.2 s over.
    chunks = [(1200.0, 600.0, "Let me think."), (4000.0, 3000.0, "Dunmere, in 1991.")]
    assert analyze.dead_air_ms(chunks) == 200.0 + 1200.0
    assert analyze.dead_air_ms([(800.0, 500.0, "Mm.")]) == 0.0
    assert math.isnan(analyze.dead_air_ms([]))


def test_on_time_score() -> None:
    analyze = _analyze()
    assert analyze.on_time(True, 0.0, 10) == 1.0
    assert analyze.on_time(True, 2500.0, 10) == 0.75
    assert analyze.on_time(True, 12000.0, 10) == 0.0
    assert analyze.on_time(False, 2500.0, 10) == 0.0
    assert analyze.on_time(True, float("nan"), 10) == 0.0
    rows = [
        {"passed": True, "answer_ms": 4000.0},
        {"passed": True, "answer_ms": 9000.0},
        {"passed": False, "answer_ms": 3000.0},
        {"passed": True, "answer_ms": float("nan")},
    ]
    assert analyze.correct_by(rows, 5) == 0.25
    assert analyze.correct_by(rows, 10) == 0.5
