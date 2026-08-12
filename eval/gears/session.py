"""EvalSession — LK Agents test-shaped API over the Go agent (room hidden)."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Self

from gears.session_factory import SessionFactory
from gears.transport.livekit_room import RoomTransport
from heuristics.models import Outcome, Trace, ToolCall


@dataclass
class TurnResult:
    user_input: str
    events: list[dict[str, Any]]
    outcome: Outcome
    trace: Trace

    def expect(self) -> ExpectBuilder:
        return ExpectBuilder(self)


class ExpectBuilder:
    """Thin fluent checks (optional). Pack grading stays on grade_qa."""

    def __init__(self, result: TurnResult) -> None:
        self._r = result
        self._errors: list[str] = []

    def reply_contains_any(self, needles: list[str]) -> Self:
        reply = (self._r.outcome.reply or "").lower()
        if not any(n.lower() in reply for n in needles):
            self._errors.append(f"reply missing any of {needles}")
        return self

    def cited_any_of(self, paths: list[str]) -> Self:
        cites = self._r.outcome.cite_paths
        if not any(any(p.endswith(c) or c.endswith(p) or p in c for c in cites) for p in paths):
            self._errors.append(f"cite_paths missing any of {paths}; got {cites}")
        return self

    def not_abstained(self) -> Self:
        if self._r.outcome.abstained:
            self._errors.append("expected not abstained")
        return self

    def abstained(self) -> Self:
        if not self._r.outcome.abstained:
            self._errors.append("expected abstained")
        return self

    def check(self) -> None:
        if self._errors:
            raise AssertionError("; ".join(self._errors))


class EvalSession:
    """Black-box handle to a live Kodama agent turn loop (Go core over LK)."""

    def __init__(self, factory: SessionFactory, transport: RoomTransport) -> None:
        self._factory = factory
        self._transport = transport
        self._preserve = False

    @classmethod
    def from_env(cls) -> Self:
        return cls(SessionFactory.from_env(), RoomTransport())

    def set_preserve(self, preserve: bool) -> None:
        self._preserve = preserve
        self._factory.set_preserve(preserve)

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(self, *exc: object) -> None:
        await self._transport.close()
        await self._factory.finish(preserve=self._preserve)
        await self._factory.aclose()

    async def start(self, *, fixture: dict[str, Any]) -> None:
        handle = await self._factory.create(fixture)
        await self._transport.connect(handle.url, handle.token)
        await self._transport.wait_ready()

    async def run(self, user_input: str, *, timeout_s: float = 120) -> TurnResult:
        await self._transport.send_user_text(user_input)
        events, outcome = await self._transport.wait_turn(timeout_s=timeout_s)
        tool_calls = [
            ToolCall(name=e["name"], args=e.get("args") or {})
            for e in events
            if e.get("type") == "tool.called" and e.get("name")
        ]
        if not tool_calls:
            # Prefer tool_calls embedded on turn.completed when streamed events missed.
            for e in reversed(events):
                if e.get("type") == "turn.completed" and e.get("tool_calls"):
                    tool_calls = [
                        ToolCall(name=t["name"], args=t.get("args") or {})
                        for t in e["tool_calls"]
                        if t.get("name")
                    ]
                    break
        trace = Trace(
            user_input=user_input,
            reply=outcome.reply,
            tool_calls=tool_calls,
            n_turns=1,
            n_toolcalls=len(tool_calls),
        )
        return TurnResult(
            user_input=user_input,
            events=events,
            outcome=outcome,
            trace=trace,
        )
