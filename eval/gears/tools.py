"""Wiki tools bound to a trial workspace — record outcome + trace."""

from __future__ import annotations

from dataclasses import dataclass, field
from pathlib import Path

from gears import wiki_fs
from heuristics.models import Outcome, ToolCall, Trace


@dataclass
class TrialDeps:
    workspace: Path
    outcome: Outcome = field(default_factory=Outcome)
    trace: Trace = field(default_factory=Trace)


def make_tools(deps: TrialDeps):
    """Return tool callables closed over deps (for PydanticAI Agent)."""

    def wiki_search(query: str, k: int = 5) -> list[dict[str, str]]:
        """Search the donor wiki for pages matching query. Returns path + snippet."""
        deps.outcome.searched = True
        deps.outcome.search_queries.append(query)
        deps.trace.tool_calls.append(ToolCall(name="wiki_search", args={"query": query, "k": k}))
        return wiki_fs.search_pages(deps.workspace, query, k=k)

    def wiki_read(path: str) -> str:
        """Read a wiki page by relative path (e.g. wiki/events/railway-career.md)."""
        deps.trace.tool_calls.append(ToolCall(name="wiki_read", args={"path": path}))
        try:
            text = wiki_fs.read_page(deps.workspace, path)
        except FileNotFoundError as e:
            return f"error: {e}"
        deps.outcome.read_paths.append(path)
        return text

    def cite(path: str) -> str:
        """Cite a wiki page as evidence before making a factual claim."""
        deps.trace.tool_calls.append(ToolCall(name="cite", args={"path": path}))
        if path not in deps.outcome.cite_paths:
            deps.outcome.cite_paths.append(path)
        return f"cited:{path}"

    def abstain(reason: str = "no_evidence") -> str:
        """Abstain when the wiki has no supporting evidence for a factual question."""
        deps.trace.tool_calls.append(ToolCall(name="abstain", args={"reason": reason}))
        deps.outcome.abstained = True
        deps.outcome.abstain_reason = reason
        return f"abstained:{reason}"

    return wiki_search, wiki_read, cite, abstain
