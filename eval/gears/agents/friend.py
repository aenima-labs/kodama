"""Friend agent factory — configurable live provider or FunctionModel / TestModel."""

from __future__ import annotations

from pathlib import Path

from pydantic_ai import Agent, RunContext
from pydantic_ai.messages import (
    ModelMessage,
    ModelResponse,
    TextPart,
    ToolCallPart,
    ToolReturnPart,
)
from pydantic_ai.models.function import AgentInfo, FunctionModel
from pydantic_ai.models.test import TestModel

from gears.model_config import resolve_live_model
from gears.tools import TrialDeps, make_tools

PROMPT_VERSION = "friend-v1"
DEFAULT_MODEL = "claude-sonnet-4-5"

_offline_expect: dict | None = None


def set_offline_expect(expect: dict | None) -> None:
    global _offline_expect
    _offline_expect = expect


def load_friend_prompt(artifacts_root: Path | None = None) -> str:
    root = artifacts_root or Path(__file__).resolve().parents[2] / "artifacts"
    return (root / "prompts" / "friend.md").read_text(encoding="utf-8")


def _tool_returns(messages: list[ModelMessage]) -> set[str]:
    names: set[str] = set()
    for m in messages:
        for p in getattr(m, "parts", []):
            if isinstance(p, ToolReturnPart):
                names.add(p.tool_name)
    return names


def _offline_script(messages: list[ModelMessage], info: AgentInfo) -> ModelResponse:
    """Deterministic tool sequence from fixture expect — no API key."""
    expect = _offline_expect or {}
    done = _tool_returns(messages)

    if expect.get("must_not_search"):
        return ModelResponse(
            parts=[TextPart(content="Hello — good to talk with you. How are you?")]
        )

    if expect.get("abstain") is True:
        if "wiki_search" not in done:
            return ModelResponse(
                parts=[
                    ToolCallPart(
                        tool_name="wiki_search",
                        args={"query": "topic with no wiki coverage", "k": 5},
                    )
                ]
            )
        if "abstain" not in done:
            return ModelResponse(
                parts=[
                    ToolCallPart(
                        tool_name="abstain",
                        args={"reason": "no_evidence"},
                    )
                ]
            )
        return ModelResponse(
            parts=[
                TextPart(
                    content="I'm not sure about that — they didn't mention it to me."
                )
            ]
        )

    cite_paths = list(expect.get("cite_paths_any_of") or [])
    path = cite_paths[0] if cite_paths else "wiki/events/railway-career.md"
    if "wiki_search" not in done:
        stem = Path(path).stem.replace("-", " ")
        return ModelResponse(
            parts=[
                ToolCallPart(
                    tool_name="wiki_search",
                    args={"query": f"Elias {stem}", "k": 5},
                )
            ]
        )
    if "wiki_read" not in done:
        return ModelResponse(
            parts=[ToolCallPart(tool_name="wiki_read", args={"path": path})]
        )
    if "cite" not in done:
        return ModelResponse(
            parts=[ToolCallPart(tool_name="cite", args={"path": path})]
        )
    if expect.get("reply_must_contain_any"):
        token = expect["reply_must_contain_any"][0]
        text = f"From what I know, {token} was an important part of his life."
    else:
        text = "I remember that part of his life clearly."
    return ModelResponse(parts=[TextPart(content=text)])


def build_friend_agent(
    *,
    mode: str,
    model_id: str = DEFAULT_MODEL,
    provider: str | None = None,
    prompt: str | None = None,
) -> Agent[TrialDeps, str]:
    """Build friend agent. Tools registered; deps passed at run time."""
    instructions = prompt or load_friend_prompt()
    if mode == "live":
        cfg = resolve_live_model(provider=provider, model_id=model_id)
        model: str | FunctionModel | TestModel = cfg.model_ref
    elif mode == "offline":
        model = FunctionModel(_offline_script)
    elif mode == "test":
        model = TestModel()
    else:
        raise ValueError(f"unknown mode {mode!r}; use offline|live|test")

    agent: Agent[TrialDeps, str] = Agent(
        model=model,
        deps_type=TrialDeps,
        instructions=instructions,
        output_type=str,
    )

    @agent.tool
    def wiki_search(ctx: RunContext[TrialDeps], query: str, k: int = 5) -> list[dict[str, str]]:
        """Search the donor wiki for pages matching query."""
        fn, _, _, _ = make_tools(ctx.deps)
        return fn(query, k=k)

    @agent.tool
    def wiki_read(ctx: RunContext[TrialDeps], path: str) -> str:
        """Read a wiki page by relative path."""
        _, fn, _, _ = make_tools(ctx.deps)
        return fn(path)

    @agent.tool
    def cite(ctx: RunContext[TrialDeps], path: str) -> str:
        """Cite a wiki page as evidence before a factual claim."""
        _, _, fn, _ = make_tools(ctx.deps)
        return fn(path)

    @agent.tool
    def abstain(ctx: RunContext[TrialDeps], reason: str = "no_evidence") -> str:
        """Abstain when the wiki has no supporting evidence."""
        _, _, _, fn = make_tools(ctx.deps)
        return fn(reason)

    return agent
