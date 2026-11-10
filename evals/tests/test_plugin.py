from circumstances.models import MessageEvent, PolicyDecisionEvent, ToolCallEvent
from circumstances_kodama.plugin import _events_from_turn, _patches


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

