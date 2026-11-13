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
    ] == ["Hello", "Draft"]
    assert any(isinstance(event, PolicyDecisionEvent) for event in events)


def test_patches_require_inline_content() -> None:
    assert _patches([{"path": "compiled/a.md", "append": "content"}]) == [
        {"path": "compiled/a.md", "append": "content"}
    ]



def test_draft_can_be_kept_out_of_the_graded_speech() -> None:
    events = _events_from_turn(
        {
            "segments": [{"channel": "persona", "text": "I do not know."}],
            "raw_reply": "She came from the lifeboat station.",
            "gate": {"output": "allow"},
        },
        user_text="Where did the cat come from?",
        draft_as_observation=True,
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
    assert drafts == ["She came from the lifeboat station."]


def test_recall_trace_and_timing_become_events() -> None:
    events = _events_from_turn(
        {
            "segments": [{"channel": "persona", "text": "From the lifeboat station."}],
            "gate": {"output": "allow"},
            "abstained": False,
            "cite_paths": ["compiled/events/l-cat.md"],
            "path_ms": 2100,
            "llm_ttft_ms": 900,
            "llm_total_ms": 1800,
            "recall": {
                "pages": ["compiled/events/l-cat.md", "compiled/events/o-quilt.md"],
                "tool": False,
                "collect_ms": 17,
                "blocking": {"ms": 16, "query": "q", "pages": ["compiled/events/l-cat.md"]},
                "backthought": {
                    "state": "ready",
                    "lag": 1,
                    "think_ms": 24,
                    "pages": ["compiled/events/o-quilt.md"],
                },
            },
        },
        user_text="Where did the cat come from?",
    )

    snapshots = [event for event in events if isinstance(event, ContextSnapshotEvent)]
    assert len(snapshots) == 1
    assert snapshots[0].components["recall"] == [
        "compiled/events/l-cat.md",
        "compiled/events/o-quilt.md",
    ]
    assert snapshots[0].components["tool"] is False
    assert snapshots[0].components["backthought"]["lag"] == 1
    metrics = {event.name: event.value for event in events if isinstance(event, MetricEvent)}
    assert metrics == {
        "path.recall_collect_ms": 17.0,
        "offpath.recall_ms": 24.0,
        "path.total_ms": 2100.0,
        "path.llm_ttft_ms": 900.0,
        "path.llm_total_ms": 1800.0,
    }
    observed = {
        event.name: event.value for event in events if isinstance(event, ObservationEvent)
    }
    assert observed["kodama.abstained"] is False
    assert observed["kodama.cite_paths"] == ["compiled/events/l-cat.md"]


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
