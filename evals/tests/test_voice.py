import importlib.util
import math
from pathlib import Path

from circumstances.models import MetricEvent, ObservationEvent
from circumstances_kodama.voice import _record_events, _trace_summary, _voice_events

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


def test_voice_segments_follow_the_clips() -> None:
    analyze = _analyze()
    clips = [
        {"first_ms": 3900.0, "ready_ms": 3950.0, "play_ms": 3950.0, "audio_s": 3.0},
        {"first_ms": 5200.0, "ready_ms": 5260.0, "play_ms": 6950.0, "audio_s": 2.5},
    ]
    speech = {
        "mode": "clauses",
        "early": "spoken",
        "clips": [{"text": "Her heather honey won second prize."}],
        "rest": "Dunmere, in 1991.",
    }
    segments = analyze.voice_segments(clips, speech, 3900.0, 5.5, "ignored")
    assert segments == [
        (3950.0, 3000.0, "Her heather honey won second prize."),
        (6950.0, 2500.0, "Dunmere, in 1991."),
    ]
    assert analyze.answer_ms(segments, ["Dunmere"]) == 6950.0
    assert analyze.answer_ms(segments, ["second prize"]) > 3950.0
    # A clip count that does not match the trace falls back to one segment.
    one = analyze.voice_segments(clips[:1], speech, 3900.0, 3.0, "Whole reply.")
    assert one == [(3900.0, 3000.0, "Whole reply.")]
    # Without clause speech the reply is one segment, as before.
    assert analyze.voice_segments([], None, 7000.0, 8.0, "Reply.") == [
        (7000.0, 8000.0, "Reply.")
    ]


def test_clip_timeline_plays_clips_in_order() -> None:
    import io
    import wave

    def wav(seconds: float) -> bytes:
        buf = io.BytesIO()
        with wave.open(buf, "wb") as w:
            w.setnchannels(1)
            w.setsampwidth(2)
            w.setframerate(1000)
            w.writeframes(b"\0\0" * int(1000 * seconds))
        return buf.getvalue()

    path = Path(__file__).resolve().parents[1] / "recall" / "listener" / "clips.py"
    spec = importlib.util.spec_from_file_location("listener_clips", path)
    clips_module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(clips_module)
    eos = 1_000_000_000
    clips = [
        {
            "parts": {0: wav(3.0)},
            "first_ns": eos + 4_000_000_000,
            "ready_ns": eos + 4_050_000_000,
        },
        {
            "parts": {0: wav(2.0)},
            "first_ns": eos + 5_000_000_000,
            "ready_ns": eos + 5_100_000_000,
        },
        {"parts": {0: b""}, "first_ns": eos + 9_000_000_000},
    ]
    got = clips_module.clip_timeline(clips, eos)
    # The second clip arrived at 5.1 s but plays when the first ends, at 7.05 s;
    # the third never arrived whole.
    assert [c["play_ms"] for c in got] == [4050.0, 7050.0]
    assert [c["audio_s"] for c in got] == [3.0, 2.0]


def _load_run():
    spec = importlib.util.spec_from_file_location(
        "recall_run", ANALYZE.with_name("run.py")
    )
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def test_sampling_record_reports_model_defaults_when_nothing_is_sent() -> None:
    run = _load_run()
    defaults = run.ollama_sampling_defaults(
        "temperature                    1\ntop_k                          64\ntop_p                          0.95"
    )
    assert defaults == {"temperature": 1.0, "top_k": 64.0, "top_p": 0.95}
    record = run.sampling_record(
        {"model": "gemma4:e4b", "provider": "ollama-local"}, defaults
    )
    assert record["sent"] == {}
    assert record["effective"] == {"temperature": 1.0, "top_k": 64.0, "top_p": 0.95}


def test_sampling_record_a_zero_temperature_is_not_sent() -> None:
    run = _load_run()
    defaults = {"temperature": 1.0, "top_k": 64.0, "top_p": 0.95}
    record = run.sampling_record(
        {"model": "gemma4:e4b", "temperature": 0, "top_p": 0.5}, defaults
    )
    assert record["sent"] == {}
    assert record["effective"]["temperature"] == 1.0
    record = run.sampling_record({"model": "gemma4:e4b", "temperature": 0.7}, defaults)
    assert record["sent"] == {"temperature": 0.7}
    assert record["effective"] == {"temperature": 0.7, "top_k": 64.0, "top_p": 0.95}


def test_turn_record_is_read_from_the_trace() -> None:
    record = {
        "turn_id": "t1",
        "kind": "user",
        "recall": {"mode": "both", "loaded": ["compiled/events/l-cat.md"]},
        "timing": {"path_ms": 1800, "first_audio_ms": 2300, "reply_audio_ms": 2300, "speak_ms": 900},
    }
    traces = [
        {"turn_id": "t0", "spans": [{"name": "kodama.turn.record", "output": {"turn_id": "t0"}}]},
        {
            "turn_id": "t1",
            "spans": [
                {"name": "kodama.stt", "start_unix_nano": 1_000_000, "end_unix_nano": 401_000_000},
                {"name": "kodama.turn.record", "start_unix_nano": 5, "end_unix_nano": 5, "output": record},
            ],
        },
    ]
    spans, got = _trace_summary(traces, "t1")
    assert spans["kodama.stt"] == 400.0
    assert got == record

    events = _record_events(got)
    observed = {e.name: e.value for e in events if isinstance(e, ObservationEvent)}
    assert observed["kodama.turn_record"]["recall"]["mode"] == "both"
    metrics = {e.name: e.value for e in events if isinstance(e, MetricEvent)}
    assert metrics == {
        "server.first_audio_ms": 2300.0,
        "server.reply_audio_ms": 2300.0,
        "server.speak_ms": 900.0,
    }
    # A backend without the record span: nothing is added.
    assert _trace_summary([{"turn_id": "t1", "spans": []}], "t1") == ({}, None)
    assert _record_events(None) == []


def test_analyzer_reads_the_recall_placement_record() -> None:
    analyze = _analyze()
    used = {"id": 2, "level": 1, "pages": ["compiled/events/o-quilt.md"], "ms": 1500}
    both = analyze.recall_fields(
        {
            "mode": "both",
            "recall": ["compiled/events/l-cat.md", "compiled/events/o-quilt.md"],
            "wait": {"level": 0, "ms": 16, "pages": ["compiled/events/l-cat.md"]},
            "background": {"used": used, "age_utterances": 3, "still_running": True},
        }
    )
    assert both["mode"] == "both"
    assert both["blocking"] == {"pages": ["compiled/events/l-cat.md"], "ms": 16}
    assert both["backthought"] == {"state": "ready", "pages": ["compiled/events/o-quilt.md"], "lag": 3}
    assert both["still_running"] is True

    nothing_yet = analyze.recall_fields({"mode": "background", "background": {"still_running": True}})
    assert nothing_yet["backthought"]["state"] == "missing" and nothing_yet["blocking"] == {}
    stale = analyze.recall_fields(
        {"mode": "background", "background": {"dropped_stale": True, "age_utterances": 5}}
    )
    assert stale["backthought"] == {"state": "stale", "pages": [], "lag": 5}
    tool = analyze.recall_fields({"mode": "tool", "wait": None, "background": None})
    assert tool["blocking"] == {} and tool["backthought"] == {} and tool["still_running"] is False

    # A bundle made on the w003 branch keeps its meaning.
    old = analyze.recall_fields(
        {"blocking": {"ms": 9, "pages": ["a.md"]}, "backthought": {"state": "ready", "lag": 1, "pages": ["b.md"]}}
    )
    assert old["blocking"]["ms"] == 9 and old["backthought"]["lag"] == 1 and old["mode"] == ""

    assert analyze.draft_text({"text": "A draft."}) == "A draft."
    assert analyze.draft_text("An old draft.") == "An old draft."
