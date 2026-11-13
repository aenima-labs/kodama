from circumstances.models import MessageEvent, ObservationEvent, PolicyDecisionEvent, ToolCallEvent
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
