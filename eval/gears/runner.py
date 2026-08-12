"""Eval harness runner — task → isolated trial → grade."""

from __future__ import annotations

import json
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from dotenv import load_dotenv

from gears.agents import friend as friend_mod
from gears.logging_setup import logger
from gears.tools import TrialDeps
from gears import wiki_fs
from heuristics.models import Expect, Outcome, Trace, TrialResult
from heuristics.qa import all_hard_passed, grade_qa

EVAL_ROOT = Path(__file__).resolve().parents[1]
REPO_ROOT = EVAL_ROOT.parent
FIXTURES_DIR = EVAL_ROOT / "artifacts" / "fixtures"
DEFAULT_WIKI = REPO_ROOT / "data" / "wiki-starter" / "donor-elias"
RESULTS_DIR = EVAL_ROOT / "results"


def load_env() -> None:
    load_dotenv(EVAL_ROOT / ".env")


def load_fixture(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def iter_fixtures(fixtures_dir: Path | None = None) -> list[Path]:
    root = fixtures_dir or FIXTURES_DIR
    return sorted(root.rglob("*.json"))


def resolve_wiki(fixture: dict[str, Any]) -> Path:
    snap = fixture.get("wiki_snapshot")
    if not snap:
        return DEFAULT_WIKI
    p = Path(snap)
    if not p.is_absolute():
        p = REPO_ROOT / p
    return p


async def run_trial(
    fixture: dict[str, Any],
    *,
    mode: str,
    model_id: str | None = None,
    provider: str | None = None,
    preserve: bool = False,
) -> TrialResult:
    task_id = fixture["id"]
    user_input = fixture["input"]["user"]
    expect = Expect.model_validate(fixture.get("expect") or {})

    if mode == "livekit":
        return await _run_trial_livekit(fixture, expect=expect, preserve=preserve)

    live_ref = ""
    if mode == "live":
        load_env()
        from gears.model_config import require_api_key, resolve_live_model

        cfg = resolve_live_model(provider=provider, model_id=model_id)
        require_api_key(cfg)
        mid = cfg.model_id
        prov = cfg.provider
        live_ref = cfg.model_ref
    else:
        mid = model_id or friend_mod.DEFAULT_MODEL
        prov = provider

    logger.debug(
        "trial start task={} mode={} model={}",
        task_id,
        mode,
        live_ref or mid,
    )
    workspace = wiki_fs.clone_wiki(resolve_wiki(fixture))
    deps = TrialDeps(workspace=workspace)
    deps.trace.user_input = user_input

    try:
        if mode == "offline":
            friend_mod.set_offline_expect(expect.model_dump())
        agent_mode = mode if mode in ("live", "offline", "test") else "offline"
        agent = friend_mod.build_friend_agent(
            mode=agent_mode,
            model_id=mid,
            provider=prov,
        )

        result = await agent.run(user_input, deps=deps)
        reply = result.output if isinstance(result.output, str) else str(result.output)
        deps.outcome.reply = reply
        deps.trace.reply = reply
        deps.trace.n_toolcalls = len(deps.trace.tool_calls)
        deps.trace.n_turns = 1
        try:
            deps.trace.messages = [
                m.model_dump(mode="json") if hasattr(m, "model_dump") else {"repr": repr(m)}
                for m in result.all_messages()
            ]
        except Exception:
            logger.exception("failed to serialize messages task={}", task_id)
            deps.trace.messages = []

        grades = grade_qa(deps.outcome, expect, deps.trace)
        hard = [g for g in grades if not g.soft]
        soft = [g for g in grades if g.soft]
        passed = all_hard_passed(grades)
        logger.debug(
            "trial done task={} passed={} tools={} soft_fail={}",
            task_id,
            passed,
            deps.trace.n_toolcalls,
            [g.check for g in soft if not g.passed],
        )
        return TrialResult(
            task_id=task_id,
            passed=passed,
            grades=hard,
            soft_notes=soft,
            trace=deps.trace,
            outcome=deps.outcome,
            model_id=live_ref if mode == "live" else f"offline:{mode}",
            prompt_version=friend_mod.PROMPT_VERSION,
            fixture_schema_version=str(fixture.get("schema_version", "1")),
            mode=mode,
        )
    finally:
        friend_mod.set_offline_expect(None)
        wiki_fs.cleanup_wiki(workspace)


async def _run_trial_livekit(
    fixture: dict[str, Any],
    *,
    expect: Expect,
    preserve: bool = False,
) -> TrialResult:
    """Drive the Go agent over LiveKit via EvalSession (no in-process agent)."""
    load_env()
    from gears.session import EvalSession

    task_id = fixture["id"]
    user_input = fixture["input"]["user"]
    logger.debug("trial start task={} mode=livekit", task_id)

    async with EvalSession.from_env() as session:
        session.set_preserve(preserve)
        await session.start(fixture=fixture)
        result = await session.run(user_input)

    grades = grade_qa(result.outcome, expect, result.trace)
    hard = [g for g in grades if not g.soft]
    soft = [g for g in grades if g.soft]
    passed = all_hard_passed(grades)
    logger.debug(
        "trial done task={} passed={} tools={} soft_fail={}",
        task_id,
        passed,
        result.trace.n_toolcalls,
        [g.check for g in soft if not g.passed],
    )
    return TrialResult(
        task_id=task_id,
        passed=passed,
        grades=hard,
        soft_notes=soft,
        trace=result.trace,
        outcome=result.outcome,
        model_id="go-adk-livekit",
        prompt_version="friend.md",
        fixture_schema_version=str(fixture.get("schema_version", "1")),
        mode="livekit",
    )


async def run_pack(
    *,
    mode: str = "offline",
    fixtures_dir: Path | None = None,
    model_id: str | None = None,
    provider: str | None = None,
    preserve: bool = False,
) -> tuple[str, list[TrialResult]]:
    run_id = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    paths = iter_fixtures(fixtures_dir)
    total = len(paths)
    results: list[TrialResult] = []

    RESULTS_DIR.mkdir(parents=True, exist_ok=True)
    (RESULTS_DIR / run_id).mkdir(parents=True, exist_ok=True)
    from gears.logging_setup import setup_logging

    # Keep stderr level from CLI; add per-run debug file.
    setup_logging(log_file=RESULTS_DIR / run_id / "run.log")

    if mode == "live":
        load_env()
        from gears.model_config import require_api_key, resolve_live_model

        cfg = resolve_live_model(provider=provider, model_id=model_id)
        require_api_key(cfg)
        logger.info(
            "pack start id={} mode=live model={} tasks={}",
            run_id,
            cfg.model_ref,
            total,
        )
    elif mode == "livekit":
        load_env()
        logger.info(
            "pack start id={} mode=livekit api={} tasks={}",
            run_id,
            __import__("os").environ.get("KODAMA_API_URL", "http://127.0.0.1:8080"),
            total,
        )
    else:
        logger.info("pack start id={} mode={} tasks={}", run_id, mode, total)

    for i, path in enumerate(paths, start=1):
        fixture = load_fixture(path)
        task_id = fixture.get("id", path.stem)
        logger.info("[{}/{}] starting {}", i, total, task_id)
        try:
            tr = await run_trial(
                fixture,
                mode=mode,
                model_id=model_id,
                provider=provider,
                preserve=preserve,
            )
        except Exception:
            logger.exception("[{}/{}] {} crashed", i, total, task_id)
            raise
        if tr.passed:
            logger.info("[{}/{}] {} PASS", i, total, task_id)
        else:
            failed = [g.check for g in tr.grades if not g.passed]
            logger.warning("[{}/{}] {} FAIL checks={}", i, total, task_id, failed)
        results.append(tr)

    n_pass = sum(1 for r in results if r.passed)
    logger.info("pack done id={} passed={}/{}", run_id, n_pass, total)
    return run_id, results


def _clip(text: str, limit: int = 240) -> str:
    text = " ".join(text.split())
    if len(text) <= limit:
        return text
    return text[: limit - 1] + "…"


def persist_results(run_id: str, results: list[TrialResult]) -> Path:
    out = RESULTS_DIR / run_id
    out.mkdir(parents=True, exist_ok=True)
    (out / "transcripts").mkdir(exist_ok=True)
    (out / "grades").mkdir(exist_ok=True)

    summary = []
    for r in results:
        failed = [g for g in r.grades if not g.passed]
        soft_failed = [g for g in r.soft_notes if not g.passed]
        tools = [t.name for t in r.trace.tool_calls] if r.trace else []
        user_input = r.trace.user_input if r.trace else ""
        reply = r.outcome.reply if r.outcome else ""
        entry: dict[str, Any] = {
            "task_id": r.task_id,
            "passed": r.passed,
            "mode": r.mode,
            "model_id": r.model_id,
            "failed_checks": [g.check for g in failed],
            "grades": f"grades/{r.task_id}.json",
            "transcript": f"transcripts/{r.task_id}.json",
        }
        if not r.passed:
            entry["transcript_md"] = f"transcripts/{r.task_id}.md"
            entry["user_input"] = user_input
            entry["reply"] = reply
            entry["tools"] = tools
            entry["failures"] = [
                {"check": g.check, "detail": g.detail} for g in failed
            ]
            entry["soft_failures"] = [
                {"check": g.check, "detail": g.detail} for g in soft_failed
            ]
        summary.append(entry)
        (out / "grades" / f"{r.task_id}.json").write_text(
            r.model_dump_json(indent=2), encoding="utf-8"
        )
        transcript = {
            "task_id": r.task_id,
            "passed": r.passed,
            "outcome": r.outcome.model_dump() if r.outcome else None,
            "trace": r.trace.model_dump() if r.trace else None,
            "grades": [g.model_dump() for g in r.grades],
            "soft_notes": [g.model_dump() for g in r.soft_notes],
        }
        (out / "transcripts" / f"{r.task_id}.json").write_text(
            json.dumps(transcript, indent=2), encoding="utf-8"
        )
        if not r.passed:
            lines = [
                f"# FAIL {r.task_id}",
                f"mode={r.mode} model={r.model_id}",
                "",
                "## Failed checks",
            ]
            for g in failed:
                lines.append(f"- {g.check}: {g.detail}")
            if soft_failed:
                lines += ["", "## Soft notes"]
                for g in soft_failed:
                    lines.append(f"- {g.check}: {g.detail}")
            lines += [
                "",
                "## Input",
                user_input,
                "",
                "## Reply",
                reply,
                "",
                "## Tools",
            ]
            if r.trace:
                for t in r.trace.tool_calls:
                    lines.append(f"- {t.name} {t.args}")
            else:
                lines.append("(none)")
            (out / "transcripts" / f"{r.task_id}.md").write_text(
                "\n".join(lines) + "\n", encoding="utf-8"
            )

    (out / "summary.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
    n_pass = sum(1 for r in results if r.passed)
    fails = [s for s in summary if not s["passed"]]
    passes = [s for s in summary if s["passed"]]
    md = [
        f"# Eval run {run_id}",
        f"passed {n_pass}/{len(results)}",
        "",
    ]
    if fails:
        md.append("## Failures")
        md.append("")
        for s in fails:
            md.append(f"### {s['task_id']}")
            md.append("")
            for f in s.get("failures") or []:
                md.append(f"- **{f['check']}**: {f['detail']}")
            for f in s.get("soft_failures") or []:
                md.append(f"- _{f['check']}_ (soft): {f['detail']}")
            md.append(f"- input: {_clip(s.get('user_input') or '')}")
            md.append(f"- reply: {_clip(s.get('reply') or '')}")
            tools = s.get("tools") or []
            md.append(f"- tools: {', '.join(tools) if tools else '(none)'}")
            md.append(
                f"- [transcript]({s['transcript_md']}) · "
                f"[grades]({s['grades']}) · "
                f"[json]({s['transcript']})"
            )
            md.append("")
    if passes:
        md.append("## Passed")
        md.append("")
        for s in passes:
            md.append(f"- {s['task_id']}")
        md.append("")
    (out / "summary.md").write_text("\n".join(md).rstrip() + "\n", encoding="utf-8")
    logger.debug("persisted results to {}", out)
    return out


def latest_run_dir() -> Path | None:
    if not RESULTS_DIR.exists():
        return None
    runs = sorted([p for p in RESULTS_DIR.iterdir() if p.is_dir()], reverse=True)
    return runs[0] if runs else None


def print_failures(run_dir: Path | None = None) -> int:
    d = run_dir or latest_run_dir()
    if d is None:
        logger.error("No results found. Run eval first.")
        return 1
    tdir = d / "transcripts"
    fails = sorted(tdir.glob("*.md"))
    if not fails:
        logger.info("No failing transcripts in {}", d)
        return 0
    for f in fails:
        logger.info("---- {} ----\n{}", f.name, f.read_text(encoding="utf-8").rstrip())
    return 0
