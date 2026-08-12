"""Harness smoke: TestModel agent runs; offline pack grades green."""

from pathlib import Path

import pytest
from pydantic_ai import models

from gears.agents.friend import build_friend_agent
from gears.runner import run_pack, run_trial, load_fixture, FIXTURES_DIR
from gears.tools import TrialDeps
from gears import wiki_fs

REPO = Path(__file__).resolve().parents[2]
WIKI = REPO / "data" / "wiki-starter" / "donor-elias"

models.ALLOW_MODEL_REQUESTS = False


@pytest.mark.asyncio
async def test_testmodel_agent_smoke():
    workspace = wiki_fs.clone_wiki(WIKI)
    try:
        deps = TrialDeps(workspace=workspace)
        agent = build_friend_agent(mode="test")
        result = await agent.run("Hello", deps=deps)
        assert result.output is not None
    finally:
        wiki_fs.cleanup_wiki(workspace)


@pytest.mark.asyncio
async def test_offline_trial_cite():
    path = FIXTURES_DIR / "qa-elias-work-001.json"
    fixture = load_fixture(path)
    tr = await run_trial(fixture, mode="offline")
    assert tr.passed, [g for g in tr.grades if not g.passed]


@pytest.mark.asyncio
async def test_offline_trial_abstain():
    path = FIXTURES_DIR / "qa-elias-moon-001.json"
    fixture = load_fixture(path)
    tr = await run_trial(fixture, mode="offline")
    assert tr.passed, [g for g in tr.grades if not g.passed]


@pytest.mark.asyncio
async def test_offline_trial_chitchat():
    path = FIXTURES_DIR / "qa-chitchat-001.json"
    fixture = load_fixture(path)
    tr = await run_trial(fixture, mode="offline")
    assert tr.passed, [g for g in tr.grades if not g.passed]


@pytest.mark.asyncio
async def test_offline_pack():
    _, results = await run_pack(mode="offline")
    failed = [r.task_id for r in results if not r.passed]
    assert not failed, failed
    assert len(results) >= 8
