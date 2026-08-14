"""Private LiveKit room transport for eval — only module that imports livekit.rtc."""

from __future__ import annotations

import asyncio
import json
from typing import Any

from livekit import rtc

from heuristics.models import Outcome


class RoomTransport:
    """Connect / publish user.text / collect kodama.session events."""

    def __init__(self) -> None:
        self._room: rtc.Room | None = None
        self._ready = asyncio.Event()
        self._turn_fut: asyncio.Future[tuple[list[dict[str, Any]], Outcome]] | None = None
        self._events: list[dict[str, Any]] = []
        self._loop: asyncio.AbstractEventLoop | None = None

    async def connect(self, url: str, token: str) -> None:
        self._loop = asyncio.get_running_loop()
        room = rtc.Room()
        self._room = room
        self._ready.clear()

        @room.on("data_received")
        def _on_data(data: rtc.DataPacket) -> None:
            self._handle_packet(data)

        await room.connect(url, token)

    async def wait_ready(self, *, timeout_s: float = 60.0) -> None:
        """Wait for session.ready, or proceed once the Go agent is in the room.

        The agent often publishes session.ready before the eval client joins;
        LiveKit does not replay data packets, so we also treat a remote
        participant as readiness after a short grace period.
        """
        deadline = asyncio.get_running_loop().time() + timeout_s
        while True:
            remaining = deadline - asyncio.get_running_loop().time()
            if remaining <= 0:
                raise TimeoutError("timed out waiting for session.ready / agent join")
            try:
                await asyncio.wait_for(self._ready.wait(), timeout=min(0.5, remaining))
                return
            except TimeoutError:
                if self._room and self._room.remote_participants:
                    # Agent is present; give ready a moment longer, then proceed.
                    try:
                        await asyncio.wait_for(self._ready.wait(), timeout=min(2.0, remaining))
                    except TimeoutError:
                        self._ready.set()
                    return


    async def send_user_text(self, text: str) -> None:
        if self._room is None:
            raise RuntimeError("not connected")
        self._events = []
        loop = self._loop or asyncio.get_running_loop()
        self._turn_fut = loop.create_future()
        payload = json.dumps({"type": "user.text", "text": text}).encode("utf-8")
        await self._room.local_participant.publish_data(
            payload,
            reliable=True,
            topic="user.text",
        )

    async def wait_turn(
        self, *, timeout_s: float = 120.0
    ) -> tuple[list[dict[str, Any]], Outcome]:
        if self._turn_fut is None:
            raise RuntimeError("send_user_text first")
        return await asyncio.wait_for(self._turn_fut, timeout=timeout_s)

    async def close(self) -> None:
        if self._room is not None:
            await self._room.disconnect()
            self._room = None

    def _handle_packet(self, data: rtc.DataPacket) -> None:
        try:
            msg = json.loads(data.data.decode("utf-8"))
        except Exception:
            return
        if not isinstance(msg, dict):
            return
        t = msg.get("type")
        if t == "session.ready":
            self._ready.set()
            return
        if t in ("tool.called", "turn.started"):
            self._events.append(msg)
            return
        if t == "turn.failed":
            fut = self._turn_fut
            if fut is not None and not fut.done():
                fut.set_exception(RuntimeError(msg.get("error") or "turn failed"))
            return
        if t == "turn.completed":
            self._events.append(msg)
            outcome = Outcome(
                reply=msg.get("reply") or "",
                cite_paths=list(msg.get("cite_paths") or []),
                abstained=bool(msg.get("abstained")),
                abstain_reason=msg.get("abstain_reason"),
                searched=bool(msg.get("searched")),
                search_queries=list(msg.get("search_queries") or []),
                read_paths=list(msg.get("read_paths") or []),
            )
            fut = self._turn_fut
            if fut is not None and not fut.done():
                fut.set_result((list(self._events), outcome))
