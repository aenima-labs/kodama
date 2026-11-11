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
