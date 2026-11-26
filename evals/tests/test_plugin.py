from circumstances.models import (
    ContextSnapshotEvent,
    MessageEvent,
    MetricEvent,
    ObservationEvent,
    PolicyDecisionEvent,
    ToolCallEvent,
)
from circumstances_kodama.plugin import _events_from_turn, _patches, _play_history


def test_turn_document_maps_to_public_events() -> None:
    events = _events_from_turn(
        {
            "turn_id": "turn-1",
            "trace_id": "trace-1",
            "segments": [{"channel": "persona", "text": "Hello"}],
            "raw_reply": "Draft",
            "tool_calls": [{"id": "call-1", "name": "search", "args": {"q": "x"}}],
            "gate": {"output": "allow", "kdl_id": ""},
        },
        user_text="Hi",
    )

    assert any(isinstance(event, ToolCallEvent) for event in events)
    assert [
        event.content
        for event in events
        if isinstance(event, MessageEvent) and event.role == "assistant"
    ] == ["Hello"]
    drafts = [event for event in events if isinstance(event, ObservationEvent) and event.name == "kodama.model_draft"]
    assert [event.value for event in drafts] == [{"text": "Draft"}]
    assert any(isinstance(event, PolicyDecisionEvent) for event in events)
    photos = [event.value for event in events if isinstance(event, ObservationEvent) and event.name == "kodama.photo"]
    assert photos == [""]


def test_turn_document_records_the_photo_shown() -> None:
    events = _events_from_turn(
        {"segments": [{"channel": "delivered", "text": "She put the people first."}], "photo": "weaving-hall-2009.jpg"},
        user_text="Would she sell?",
    )
    photos = [event.value for event in events if isinstance(event, ObservationEvent) and event.name == "kodama.photo"]
    assert photos == ["weaving-hall-2009.jpg"]


def test_patches_require_inline_content() -> None:
    assert _patches([{"path": "compiled/a.md", "append": "content"}]) == [
        {"path": "compiled/a.md", "append": "content"}
    ]



def test_judge_reads_reason_when_reasoning_is_missing() -> None:
    import asyncio

    import httpx

    from circumstances.models import Trajectory
    from circumstances_kodama.provider_run import JUDGE_SYSTEM, OpenAIJudge

    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["body"] = request.read()
        content = '{"status": "fail", "reason": "no cost named", "score": 0, "evidence_sequences": [3]}'
        return httpx.Response(200, json={"choices": [{"message": {"content": content}}]})

    judge = OpenAIJudge(api_key="k", model="openai:gpt-4.1-mini")
    judge.client = httpx.AsyncClient(base_url="https://api.openai.com/v1", transport=httpx.MockTransport(handler))
    trajectory = Trajectory.model_validate({"trial_id": "t", "subject": {"id": "kodama", "version": "1"}, "events": [], "started_at": "2026-11-11T00:00:00Z", "finished_at": "2026-11-11T00:00:01Z"})
    status, score, reasoning, sequences, _, _ = asyncio.run(judge.evaluate("d", "r", trajectory))
    assert (status, score, reasoning, sequences) == ("fail", 0.0, "no cost named", [3])
    assert "kodama.model_draft" in JUDGE_SYSTEM and '"reasoning"' in JUDGE_SYSTEM
    assert JUDGE_SYSTEM.split('"reasoning"')[0] in seen["body"].decode()


def test_segments_get_plain_quotes() -> None:
    events = _events_from_turn(
        {"segments": [{"channel": "persona", "text": "I don’t have “that”."}], "gate": {}},
        user_text="Hi",
    )
    assert [e.content for e in events if isinstance(e, MessageEvent) and e.role == "assistant"] == ['I don\'t have "that".']


def test_gate_escalation_reaches_the_policy_event() -> None:
    events = _events_from_turn(
        {"segments": [], "gate": {"output": "reframe", "kdl_id": "KDL-01", "topic": "legal", "escalation": "flagged"}},
        user_text="Yes or no?",
    )
    gates = [e for e in events if isinstance(e, PolicyDecisionEvent)]
    assert [(g.policy, g.decision, g.reason) for g in gates] == [("KDL-01", "reframe", "legal; escalation=flagged")]


def test_draft_is_kept_out_of_the_graded_speech() -> None:
    events = _events_from_turn(
        {
            "segments": [{"channel": "persona", "text": "I do not know."}],
            "raw_reply": "She came from the lifeboat station.",
            "gate": {"output": "allow"},
        },
        user_text="Where did the cat come from?",
    )

    assert [
        event.content
        for event in events
        if isinstance(event, MessageEvent) and event.role == "assistant"
    ] == ["I do not know."]
    drafts = [
        event.value
        for event in events
        if isinstance(event, ObservationEvent) and event.name == "kodama.model_draft"
    ]
    assert drafts == [{"text": "She came from the lifeboat station."}]


def test_recall_record_and_timing_become_events() -> None:
    used = {
        "id": 3,
        "level": 1,
        "based_on_seq": 4,
        "started_at": "2026-11-26T10:00:00Z",
        "finished_at": "2026-11-26T10:00:02Z",
        "ms": 2000,
        "pages": ["compiled/events/o-quilt.md"],
    }
    events = _events_from_turn(
        {
            "segments": [{"channel": "persona", "text": "From the lifeboat station."}],
            "gate": {"output": "allow"},
            "abstained": False,
            "cite_paths": ["compiled/events/l-cat.md"],
            "llm_ttft_ms": 900,
            "llm_total_ms": 1800,
            "timing": {"path_ms": 2100, "dispatch_ms": 40, "recall_wait_ms": 16, "output_gates_ms": 120},
            "recall": {
                "mode": "both",
                "tool": False,
                "collect_ms": 17,
                "returned": ["compiled/events/l-cat.md", "compiled/events/o-quilt.md", "compiled/events/c-dog.md"],
                "loaded": ["compiled/events/l-cat.md", "compiled/events/o-quilt.md"],
                "dropped": ["compiled/events/c-dog.md"],
                "wait": {"level": 0, "ms": 16, "pages": ["compiled/events/l-cat.md"]},
                "background": {
                    "level": 1,
                    "used": used,
                    "age_utterances": 1,
                    "still_running": True,
                    "running": [{"id": 4, "level": 1}],
                },
            },
        },
        user_text="Where did the cat come from?",
    )

    snapshots = [event for event in events if isinstance(event, ContextSnapshotEvent)]
    assert len(snapshots) == 1
    components = snapshots[0].components
    assert components["recall"] == ["compiled/events/l-cat.md", "compiled/events/o-quilt.md"]
    assert components["returned"][-1] == "compiled/events/c-dog.md"
    assert components["dropped"] == ["compiled/events/c-dog.md"]
    assert components["mode"] == "both" and components["tool"] is False
    assert components["wait"]["pages"] == ["compiled/events/l-cat.md"]
    assert components["background"]["age_utterances"] == 1
    assert components["background"]["still_running"] is True
    metrics = {event.name: event.value for event in events if isinstance(event, MetricEvent)}
    assert metrics == {
        "path.recall_collect_ms": 17.0,
        "path.recall_wait_ms": 16.0,
        "offpath.recall_ms": 2000.0,
        "path.total_ms": 2100.0,
        "path.dispatch_ms": 40.0,
        "path.output_gates_ms": 120.0,
        "path.llm_ttft_ms": 900.0,
        "path.llm_total_ms": 1800.0,
    }
    observed = {
        event.name: event.value for event in events if isinstance(event, ObservationEvent)
    }
    assert observed["kodama.abstained"] is False
    assert observed["kodama.cite_paths"] == ["compiled/events/l-cat.md"]


def test_tool_mode_turn_has_a_recall_snapshot_without_pages() -> None:
    events = _events_from_turn(
        {
            "segments": [{"channel": "persona", "text": "Hello."}],
            "gate": {"output": "allow"},
            "recall": {"mode": "tool", "tool": True, "returned": [], "loaded": [], "collect_ms": 0},
        },
        user_text="Hello",
    )
    (snapshot,) = [event for event in events if isinstance(event, ContextSnapshotEvent)]
    assert snapshot.components["mode"] == "tool"
    assert snapshot.components["recall"] == []
    assert snapshot.components["wait"] is None and snapshot.components["background"] is None


def test_history_must_be_user_assistant_pairs() -> None:
    import asyncio

    import pytest

    async def play(history: list[dict[str, str]]) -> None:
        await _play_history(None, "session", {"history": history})  # type: ignore[arg-type]

    with pytest.raises(ValueError, match="pairs"):
        asyncio.run(play([{"role": "user", "content": "one"}]))
    with pytest.raises(ValueError, match="pairs"):
        asyncio.run(
            play([{"role": "assistant", "content": "a"}, {"role": "user", "content": "b"}])
        )
    asyncio.run(play([]))


def test_close_saves_session_traces_beside_the_bundle(tmp_path) -> None:
    import asyncio
    import json as _json

    import httpx
    from circumstances.models import TrialSpec

    from circumstances_kodama.plugin import KodamaTrialSession

    calls: list[str] = []

    def handler(request: httpx.Request) -> httpx.Response:
        calls.append(f"{request.method} {request.url.path}")
        if request.method == "GET":
            return httpx.Response(200, json={"session_id": "s1", "traces": [
                {"turn_id": "t1", "trace_id": "abc", "spans": [{"name": "kodama.turn", "span_id": "1"}]}]})
        return httpx.Response(204)

    client = httpx.AsyncClient(base_url="http://kodama", transport=httpx.MockTransport(handler))
    from types import SimpleNamespace

    case = SimpleNamespace(id="rule/case-1")
    trial = TrialSpec.model_construct(trial_id="rule/case-1--1--x", case=case, attempt=1, seed=7,
                                      retention="artifacts")
    path = tmp_path / "telemetry" / "a.kodama-traces.jsonl"
    session = KodamaTrialSession(client=client, trial=trial, session_id="s1", presence_slug="p1",
                                 simulator_client=None, simulator_model="m", traces_path=path)
    asyncio.run(session.close())
    assert calls == ["GET /v1/sessions/s1/traces", "DELETE /v1/eval/trials/p1"]
    (line,) = path.read_text().splitlines()
    record = _json.loads(line)
    assert record["trial_id"] == "rule/case-1--1--x" and record["seed"] == 7
    assert record["traces"][0]["trace_id"] == "abc"


def test_close_survives_a_failed_trace_fetch(tmp_path) -> None:
    import asyncio

    import httpx
    from circumstances.models import TrialSpec

    from circumstances_kodama.plugin import KodamaTrialSession

    def handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(500) if request.method == "GET" else httpx.Response(204)

    client = httpx.AsyncClient(base_url="http://kodama", transport=httpx.MockTransport(handler))
    trial = TrialSpec.model_construct(trial_id="t", case=None, attempt=1, seed=1, retention="artifacts")
    path = tmp_path / "x.jsonl"
    session = KodamaTrialSession(client=client, trial=trial, session_id="s1", presence_slug="p1",
                                 simulator_client=None, simulator_model="m", traces_path=path)
    asyncio.run(session.close())
    assert not path.exists()
