"""Stop a recall run after several trials in a row did not finish.

A trial counts as failed when its setup raised (for example, the memorome
clone was not embedded within 180 s), when one of its actions raised, or when
the runner cancelled it at its timeout. It counts as finished when every
action it was given returned. Grades play no part: a wrong reply is a result,
not a failure of the run.

The check runs when the next trial is prepared, so after ``limit`` failures
in a row no further trial starts. ``StopRun`` is not an ``Exception``, so the
Circumstances runner does not record it as one more failed trial and go on:
it ends the run without a bundle.
"""

from __future__ import annotations

from collections.abc import Sequence
from typing import Any


class StopRun(BaseException):
    """Ends the run; the condition writes no bundle."""


class GuardedSession:
    def __init__(self, inner: Any, state: dict[str, bool]) -> None:
        self._inner = inner
        self._state = state

    def __getattr__(self, name: str) -> Any:
        return getattr(self._inner, name)

    async def execute(self, action: Any, *, timeout_s: float) -> Sequence[Any]:
        # Not finished until this action returns; an exception or a
        # cancellation at the trial timeout leaves it marked failed.
        self._state["ok"] = False
        events = await self._inner.execute(action, timeout_s=timeout_s)
        self._state["ok"] = True
        return events

    async def close(self) -> None:
        await self._inner.close()


class GuardedSubject:
    def __init__(self, inner: Any, limit: int) -> None:
        self._inner = inner
        self.limit = limit
        self.failed_in_row = 0
        self._open: dict[str, bool] | None = None

    def __getattr__(self, name: str) -> Any:
        return getattr(self._inner, name)

    def _settle(self) -> None:
        if self._open is not None:
            self.failed_in_row = 0 if self._open["ok"] else self.failed_in_row + 1
            self._open = None

    async def prepare(self, trial: Any) -> GuardedSession:
        self._settle()
        if self.limit and self.failed_in_row >= self.limit:
            raise StopRun(
                f"{self.failed_in_row} trials in a row failed or timed out; run stopped"
            )
        self._open = {"ok": False}
        session = await self._inner.prepare(trial)
        return GuardedSession(session, self._open)
