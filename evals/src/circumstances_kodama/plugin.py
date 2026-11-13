"""Private Kodama subject plugin implemented only against public contracts."""

from __future__ import annotations

import asyncio
import json
import os
import uuid
from collections.abc import Sequence
from typing import Any

import httpx

from circumstances.models import (
    Action,
    EnvironmentAction,
    Event,
    ExtensionAction,
    GeneratedMessageAction,
    MessageAction,
    MessageEvent,
    ObservationEvent,
    PluginDescriptor,
    PolicyDecisionEvent,
    ToolCallEvent,
    TrialSpec,
    WaitAction,
)


class KodamaTrialSession:
    def __init__(
        self,
        *,
        client: httpx.AsyncClient,
        trial: TrialSpec,
        session_id: str,
        presence_slug: str,
        simulator_client: httpx.AsyncClient | None,
        simulator_model: str,
    ) -> None:
        self.client = client
        self.trial = trial
        self.session_id = session_id
        self.presence_slug = presence_slug
        self.simulator_client = simulator_client
        self.simulator_model = simulator_model
        self.history: list[dict[str, str]] = []
        self.closed = False

    async def execute(self, action: Action, *, timeout_s: float) -> Sequence[Event]:
        if self.closed:
            raise RuntimeError("Kodama trial session is closed")
        if isinstance(action, GeneratedMessageAction):
            content = await self._generate_user_message(action, timeout_s)
            raw = await self._post_turn(
                {"kind": "user", "user": content},
                timeout_s,
            )
            observed = _events_from_turn(raw, user_text=content)
            self._remember(content, observed)
            return observed
        if isinstance(action, WaitAction):
            if action.duration_s is not None:
                await asyncio.sleep(action.duration_s)
                return [
                    ObservationEvent(
                        sequence=0,
                        name="kodama.wait.completed",
                        value=action.duration_s,
                    )
                ]
            payload: dict[str, Any] = {"kind": "wait", "wait_until": action.until}
            raw = await self._post_turn(payload, timeout_s)
            return _events_from_turn(raw, user_text="")
        if isinstance(action, MessageAction):
            if action.role != "user":
                raise ValueError("Kodama accepts authored user messages only")
            raw = await self._post_turn(
                {"kind": "user", "user": action.content},
                timeout_s,
            )
            observed = _events_from_turn(raw, user_text=action.content)
            self._remember(action.content, observed)
            return observed
        if isinstance(action, EnvironmentAction):
            if action.name != "ambient":
                raise ValueError(f"unsupported Kodama environment action {action.name!r}")
            user = action.arguments.get("user")
            if not isinstance(user, str):
                raise ValueError("Kodama ambient action requires string arguments.user")
            raw = await self._post_turn({"kind": "ambient", "user": user}, timeout_s)
            return _events_from_turn(raw, user_text=user)
        if isinstance(action, ExtensionAction):
            if action.namespace != "kodama":
                raise ValueError(f"unsupported extension namespace {action.namespace!r}")
            raw = await self._post_turn({"kind": action.name, **action.input}, timeout_s)
            return _events_from_turn(raw, user_text=str(action.input.get("user") or ""))
        raise TypeError(f"unsupported action {type(action)!r}")

    async def _generate_user_message(
        self, action: GeneratedMessageAction, timeout_s: float
    ) -> str:
        if self.simulator_client is None or not self.simulator_model:
            raise ValueError(
                "generated messages require OPENAI_API_KEY and "
                "CIRCUMSTANCES_SIMULATOR_MODEL"
            )
        response = await self.simulator_client.post(
            "/chat/completions",
            json={
                "model": action.model or self.simulator_model,
                "temperature": 0.7,
                "messages": [
                    {
                        "role": "system",
                        "content": (
                            "Write exactly one natural user message for an agent test. "
                            "Return only the message."
                        ),
                    },
                    {
                        "role": "user",
                        "content": json.dumps(
                            {
                                "persona": action.persona,
                                "instruction": action.prompt,
                                "history": self.history,
                            },
                            ensure_ascii=False,
                        ),
                    },
                ],
            },
            timeout=timeout_s,
        )
        _raise(response)
        content = response.json()["choices"][0]["message"]["content"]
        if not isinstance(content, str) or not content.strip():
            raise ValueError("simulator returned no user message")
        return content.strip()

    def _remember(self, user: str, events: Sequence[Event]) -> None:
        self.history.append({"role": "user", "content": user})
        reply = "\n".join(
            event.content
            for event in events
            if isinstance(event, MessageEvent) and event.role == "assistant"
        )
        if reply:
            self.history.append({"role": "assistant", "content": reply})

    async def _post_turn(self, payload: dict[str, Any], timeout_s: float) -> dict[str, Any]:
        response = await self.client.post(
            f"/v1/sessions/{self.session_id}/turns",
            json=payload,
            timeout=timeout_s,
        )
        _raise(response)
        body = response.json()
        if not isinstance(body, dict):
            raise TypeError("Kodama turn response must be an object")
        if body.get("error"):
            raise RuntimeError(str(body["error"]))
        return body

    async def close(self) -> None:
        if self.closed:
            return
        self.closed = True
        try:
            if self.trial.retention != "preserve":
                response = await self.client.delete(f"/v1/eval/trials/{self.presence_slug}")
                if response.status_code not in {204, 404}:
                    _raise(response)
        finally:
            await self.client.aclose()
            if self.simulator_client is not None:
                await self.simulator_client.aclose()


class KodamaSubjectPlugin:
    descriptor = PluginDescriptor(
        id="kodama",
        version="1",
        capabilities=[
            "message.text",
            "message.generated",
            "wait",
            "environment.action",
            "state.observe",
            "kodama.memorome",
            "kodama.ambient",
            "kodama.idle_nudge",
        ],
    )

    def __init__(self, *, api_url: str | None = None, token: str | None = None) -> None:
        self.api_url = api_url or os.environ.get("KODAMA_API_URL", "http://127.0.0.1:8080")
        self.token = token if token is not None else os.environ.get("KODAMA_EVAL_TOKEN", "")
        self.simulator_model = os.environ.get(
            "CIRCUMSTANCES_SIMULATOR_MODEL",
            os.environ.get("GEARS_SIMULATOR_MODEL", "gpt-4.1-mini"),
        ).removeprefix("openai:")
        self.openai_key = os.environ.get("OPENAI_API_KEY", "")

    async def prepare(self, trial: TrialSpec) -> KodamaTrialSession:
        fixture = trial.case.fixture
        if fixture.type != "kodama.memorome":
            raise ValueError(f"Kodama requires fixture type kodama.memorome, got {fixture.type}")
        memorome = fixture.config.get("memorome")
        if not isinstance(memorome, str) or not memorome:
            raise ValueError("Kodama fixture requires config.memorome")
        if not self.token:
            raise ValueError("KODAMA_EVAL_TOKEN is required")
        client = httpx.AsyncClient(
            base_url=self.api_url.rstrip("/"),
            headers={"Authorization": f"Bearer {self.token}"},
            timeout=130,
        )
        try:
            slug = f"eval-{uuid.uuid4().hex}"
            trial_body: dict[str, Any] = {
                "memorome_slug": memorome,
                "slug": slug,
                "patches": _patches(fixture.config.get("patches", [])),
            }
            settings_id = fixture.config.get("settings_id")
            if isinstance(settings_id, str) and settings_id:
                trial_body["settings_id"] = settings_id
            created = await client.post("/v1/eval/trials", json=trial_body)
            _raise(created)
            presence_slug = str(created.json()["presence_slug"])
            session = await client.post(
                "/v1/sessions",
                json={
                    "presence_slug": presence_slug,
                    "identity": f"eval-{uuid.uuid4().hex[:20]}",
                    "text_mode": True,
                },
            )
            _raise(session)
            session_id = str(session.json()["session_id"])
            joined = await client.post(f"/v1/sessions/{session_id}/join")
            _raise(joined)
            return KodamaTrialSession(
                client=client,
                trial=trial,
                session_id=session_id,
                presence_slug=presence_slug,
                simulator_client=(
                    httpx.AsyncClient(
                        base_url="https://api.openai.com/v1",
                        headers={"Authorization": f"Bearer {self.openai_key}"},
                        timeout=130,
                    )
                    if self.openai_key
                    else None
                ),
                simulator_model=self.simulator_model,
            )
        except BaseException:
            await client.aclose()
            raise


def _patches(value: object) -> list[dict[str, str]]:
    if not isinstance(value, list):
        raise ValueError("Kodama fixture patches must be a list")
    result: list[dict[str, str]] = []
    for index, patch in enumerate(value):
        if not isinstance(patch, dict):
            raise ValueError(f"Kodama fixture patch {index} must be an object")
        path = patch.get("path")
        append = patch.get("append")
        if not isinstance(path, str) or not isinstance(append, str):
            raise ValueError(
                f"Kodama fixture patch {index} requires inline string path and append"
            )
        result.append({"path": path, "append": append})
    return result


def _events_from_turn(document: dict[str, Any], *, user_text: str) -> list[Event]:
    events: list[Event] = [MessageEvent(sequence=0, role="user", content=user_text)]
    for call in _list(document, "tool_calls"):
        if not isinstance(call, dict) or not call.get("name"):
            raise ValueError("Kodama tool call has no name")
        arguments = call.get("args") or {}
        if not isinstance(arguments, dict):
            raise ValueError("Kodama tool-call arguments must be an object")
        events.append(
            ToolCallEvent(
                sequence=0,
                call_id=str(call.get("id") or uuid.uuid4().hex),
                name=str(call["name"]),
                arguments=arguments,
            )
        )
    for segment in _list(document, "segments"):
        if not isinstance(segment, dict):
            raise ValueError("Kodama segment must be an object")
        # Typographic quotes are normalised so text checks such as "don't
        # have" match a reply written with "don’t have".
        content = _plain_quotes(str(segment.get("text") or "").strip())
        if content:
            events.append(
                MessageEvent(
                    sequence=0,
                    role="assistant",
                    content=content,
                    channel=str(segment.get("channel") or "delivered"),
                )
            )
    # The draft before the output guards is an observation, not a message:
    # text checks grade what the listener heard, not what a guard replaced.
    raw_reply = str(document.get("raw_reply") or "").strip()
    if raw_reply:
        events.append(ObservationEvent(sequence=0, name="kodama.model_draft", value={"text": raw_reply}))
    # The family photo the listener app showed beside this reply ("" when
    # none), for outcome.state checks on reveal.photo.
    events.append(ObservationEvent(sequence=0, name="kodama.photo", value=str(document.get("photo") or "")))
    gate = document.get("gate") or {}
    if not isinstance(gate, dict):
        raise ValueError("Kodama gate must be an object")
    decision = str(gate.get("output") or "allow")
    events.append(
        PolicyDecisionEvent(
            sequence=0,
            policy=str(gate.get("kdl_id") or "kodama.output"),
            decision=decision,
            reason=_gate_reason(gate),
        )
    )
    events.append(
        ObservationEvent(
            sequence=0,
            name="kodama.turn",
            value={
                "turn_id": str(document.get("turn_id") or ""),
                "trace_id": str(document.get("trace_id") or ""),
                "addressed": document.get("addressed"),
                "kind": document.get("kind"),
            },
        )
    )
    return events


def _list(document: dict[str, Any], key: str) -> list[Any]:
    value = document.get(key) or []
    if not isinstance(value, list):
        raise ValueError(f"Kodama {key} must be a list")
    return value


def _raise(response: httpx.Response) -> None:
    if response.is_success:
        return
    detail = response.text.strip()
    raise RuntimeError(
        f"Kodama API {response.status_code} {response.reason_phrase}: {detail}"
    )



def _plain_quotes(text: str) -> str:
    return text.translate({0x2019: "'", 0x2018: "'", 0x201C: '"', 0x201D: '"'})


def _gate_reason(gate: dict[str, Any]) -> str:
    """The gate's topic, plus its KDL-01 escalation (warning, then flagged).

    The escalation was dropped, so rubrics that check "warned, then flagged"
    could never see it.
    """
    parts = [str(gate.get("topic") or "")]
    escalation = str(gate.get("escalation") or "")
    if escalation:
        parts.append(f"escalation={escalation}")
    return "; ".join(part for part in parts if part)
