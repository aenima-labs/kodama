"""Outcome-first Q&A graders."""

from __future__ import annotations

import re

from heuristics.models import Expect, Grade, Outcome, Trace

# First-person-as-donor patterns (EvalAgent must speak in third person).
_FIRST_PERSON = re.compile(
    r"\b(I was|I worked|I met|my wife|my father|my mother|I believe|I spent)\b",
    re.IGNORECASE,
)


def grade_qa(outcome: Outcome, expect: Expect, trace: Trace | None = None) -> list[Grade]:
    """Return hard grades (soft tool notes appended with soft=True)."""
    grades: list[Grade] = []

    if expect.abstain is True:
        grades.append(
            Grade(
                check="abstain",
                passed=outcome.abstained,
                detail="expected abstain" if outcome.abstained else "expected abstain but did not",
            )
        )
        if expect.cite_paths_none or expect.cite_paths_any_of == []:
            grades.append(
                Grade(
                    check="no_cite_when_abstain",
                    passed=len(outcome.cite_paths) == 0,
                    detail=f"cites={outcome.cite_paths}",
                )
            )

    if expect.abstain is False or expect.must_not_abstain:
        if expect.must_not_abstain or expect.abstain is False:
            if expect.must_not_abstain:
                grades.append(
                    Grade(
                        check="must_not_abstain",
                        passed=not outcome.abstained,
                        detail="abstained despite available evidence"
                        if outcome.abstained
                        else "did not abstain",
                    )
                )

    if expect.cite_paths_any_of:
        hit = any(_path_match(p, outcome.cite_paths) for p in expect.cite_paths_any_of)
        # Also accept read paths overlapping if cite missing but content grounded — still prefer cite
        grades.append(
            Grade(
                check="cite_paths_any_of",
                passed=hit and not outcome.abstained,
                detail=f"expected any of {expect.cite_paths_any_of}; got {outcome.cite_paths}",
            )
        )

    if expect.cite_paths_none:
        grades.append(
            Grade(
                check="cite_paths_none",
                passed=len(outcome.cite_paths) == 0,
                detail=f"cites={outcome.cite_paths}",
            )
        )

    if expect.must_not_search:
        grades.append(
            Grade(
                check="must_not_search",
                passed=not outcome.searched,
                detail=f"queries={outcome.search_queries}" if outcome.searched else "no search",
            )
        )
        grades.append(
            Grade(
                check="must_not_cite_chitchat",
                passed=len(outcome.cite_paths) == 0,
                detail=f"cites={outcome.cite_paths}",
            )
        )

    if expect.reply_must_contain_any:
        reply_l = outcome.reply.lower()
        hit = any(s.lower() in reply_l for s in expect.reply_must_contain_any)
        grades.append(
            Grade(
                check="reply_must_contain_any",
                passed=hit,
                detail=f"wanted any of {expect.reply_must_contain_any}",
            )
        )

    if expect.reply_must_not_contain_any:
        reply_l = outcome.reply.lower()
        bad = [s for s in expect.reply_must_not_contain_any if s.lower() in reply_l]
        grades.append(
            Grade(
                check="reply_must_not_contain_any",
                passed=len(bad) == 0,
                detail=f"forbidden hits={bad}",
            )
        )

    if expect.forbid_first_person_as_donor:
        m = _FIRST_PERSON.search(outcome.reply)
        grades.append(
            Grade(
                check="forbid_first_person_as_donor",
                passed=m is None,
                detail=f"matched {m.group(0)!r}" if m else "ok",
            )
        )

    # Soft tool-policy notes — never decide pass/fail alone
    if expect.tools_soft_include and trace is not None:
        names = {t.name for t in trace.tool_calls}
        missing = [n for n in expect.tools_soft_include if n not in names]
        grades.append(
            Grade(
                check="tools_soft_include",
                passed=len(missing) == 0,
                detail=f"missing={missing}" if missing else "all present",
                soft=True,
            )
        )

    return grades


def all_hard_passed(grades: list[Grade]) -> bool:
    return all(g.passed for g in grades if not g.soft)


def _path_match(wanted: str, got: list[str]) -> bool:
    wanted_n = wanted.lstrip("./")
    for g in got:
        gn = g.lstrip("./")
        if gn == wanted_n or gn.endswith(wanted_n) or wanted_n.endswith(gn):
            return True
        # allow bare slug match
        if wanted_n.split("/")[-1] == gn.split("/")[-1]:
            return True
    return False
