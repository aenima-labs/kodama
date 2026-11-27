import asyncio
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "recall"))

from stop_rule import GuardedSubject, StopRun


class FakeSession:
    def __init__(self, outcome: str) -> None:
        self.outcome = outcome
        self.closed = False

    async def execute(self, action, *, timeout_s):
        if self.outcome == "raise":
            raise RuntimeError("turn failed")
        if self.outcome == "hang":
            await asyncio.sleep(10)
        return ["event"]

    async def close(self) -> None:
        self.closed = True


class FakeSubject:
    descriptor = "fake"

    def __init__(self, outcomes: list[str]) -> None:
        self.outcomes = outcomes

    async def prepare(self, trial):
        outcome = self.outcomes.pop(0)
        if outcome == "setup":
            raise TimeoutError("memorome clone not embedded")
        return FakeSession(outcome)


async def run_trial(subject: GuardedSubject) -> Exception | None:
    """What the Circumstances runner does with one trial: any failure is
    recorded and the run goes on."""
    session = None
    try:
        session = await subject.prepare("trial")
        async with asyncio.timeout(0.05):
            await session.execute("action", timeout_s=0.05)
    except Exception as exc:  # noqa: BLE001 - the runner records any failure
        return exc
    finally:
        if session is not None:
            await session.close()
    return None


def test_three_failures_in_a_row_stop_the_run() -> None:
    async def scenario() -> GuardedSubject:
        subject = GuardedSubject(FakeSubject(["setup", "raise", "hang", "ok"]), limit=3)
        for _ in range(3):
            await run_trial(subject)
        with pytest.raises(StopRun):
            await run_trial(subject)
        return subject

    subject = asyncio.run(scenario())
    assert subject.failed_in_row == 3


def test_a_finished_trial_resets_the_count() -> None:
    async def scenario() -> GuardedSubject:
        outcomes = ["setup", "setup", "ok", "setup", "raise", "ok", "ok"]
        subject = GuardedSubject(FakeSubject(outcomes), limit=3)
        for _ in range(7):
            await run_trial(subject)
        return subject

    assert asyncio.run(scenario()).failed_in_row == 0


def test_limit_zero_never_stops() -> None:
    async def scenario() -> GuardedSubject:
        subject = GuardedSubject(FakeSubject(["setup"] * 5), limit=0)
        for _ in range(5):
            await run_trial(subject)
        return subject

    assert asyncio.run(scenario()).failed_in_row == 4
