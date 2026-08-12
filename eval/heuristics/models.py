"""Shared data models for traces, outcomes, and grades."""

from __future__ import annotations

from typing import Any

from pydantic import BaseModel, Field


class ToolCall(BaseModel):
    name: str
    args: dict[str, Any] = Field(default_factory=dict)


class Trace(BaseModel):
    """Full tool/message record for one trial (transcript)."""

    user_input: str = ""
    reply: str = ""
    tool_calls: list[ToolCall] = Field(default_factory=list)
    messages: list[dict[str, Any]] = Field(default_factory=list)
    n_turns: int = 0
    n_toolcalls: int = 0


class Outcome(BaseModel):
    """Final environment / decision state — primary grade target."""

    cite_paths: list[str] = Field(default_factory=list)
    abstained: bool = False
    abstain_reason: str | None = None
    searched: bool = False
    search_queries: list[str] = Field(default_factory=list)
    read_paths: list[str] = Field(default_factory=list)
    reply: str = ""


class Expect(BaseModel):
    """Deterministic success criteria for a Q&A task."""

    abstain: bool | None = None
    cite_paths_any_of: list[str] = Field(default_factory=list)
    cite_paths_none: bool = False
    reply_must_contain_any: list[str] = Field(default_factory=list)
    reply_must_not_contain_any: list[str] = Field(default_factory=list)
    forbid_first_person_as_donor: bool = True
    # Soft / informational — never sole fail condition
    tools_soft_include: list[str] = Field(default_factory=list)
    # Over-trigger guards
    must_not_search: bool = False
    must_not_abstain: bool = False


class Grade(BaseModel):
    check: str
    passed: bool
    detail: str = ""
    soft: bool = False


class TrialResult(BaseModel):
    task_id: str
    passed: bool
    grades: list[Grade] = Field(default_factory=list)
    soft_notes: list[Grade] = Field(default_factory=list)
    trace: Trace | None = None
    outcome: Outcome | None = None
    model_id: str = ""
    prompt_version: str = ""
    fixture_schema_version: str = "1"
    mode: str = "offline"
