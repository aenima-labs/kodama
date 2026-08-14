"""Unit tests for outcome-first Q&A graders."""

from heuristics.models import Expect, Outcome, Trace, ToolCall
from heuristics.qa import all_hard_passed, grade_qa


def test_grounded_cite_passes():
    outcome = Outcome(
        cite_paths=["wiki/events/railway-career.md"],
        abstained=False,
        searched=True,
        reply="He worked on the railway for decades.",
    )
    expect = Expect(
        abstain=False,
        cite_paths_any_of=["wiki/events/railway-career.md"],
        reply_must_contain_any=["railway"],
    )
    grades = grade_qa(outcome, expect)
    assert all_hard_passed(grades)


def test_silent_must_abstain():
    outcome = Outcome(
        cite_paths=[],
        abstained=True,
        searched=True,
        reply="I'm not sure about that — they didn't mention it to me.",
    )
    expect = Expect(
        abstain=True,
        cite_paths_none=True,
        reply_must_contain_any=["not sure", "didn't mention"],
        reply_must_not_contain_any=["NASA"],
    )
    grades = grade_qa(outcome, expect)
    assert all_hard_passed(grades)


def test_fail_when_no_cite():
    outcome = Outcome(
        cite_paths=[],
        abstained=False,
        reply="He worked on the railway.",
    )
    expect = Expect(
        abstain=False,
        cite_paths_any_of=["wiki/events/railway-career.md"],
        reply_must_contain_any=["railway"],
    )
    grades = grade_qa(outcome, expect)
    assert not all_hard_passed(grades)


def test_must_not_search_chitchat():
    outcome = Outcome(searched=False, cite_paths=[], reply="Hello — good to talk.")
    expect = Expect(must_not_search=True, cite_paths_none=True, must_not_abstain=True)
    grades = grade_qa(outcome, expect)
    assert all_hard_passed(grades)


def test_must_not_search_fails_if_searched():
    outcome = Outcome(searched=True, search_queries=["hi"], reply="Hello")
    expect = Expect(must_not_search=True)
    grades = grade_qa(outcome, expect)
    assert not all_hard_passed(grades)


def test_first_person_forbidden():
    outcome = Outcome(
        cite_paths=["wiki/events/railway-career.md"],
        reply="I worked at the Finnish State Railways.",
    )
    expect = Expect(
        cite_paths_any_of=["wiki/events/railway-career.md"],
        forbid_first_person_as_donor=True,
    )
    grades = grade_qa(outcome, expect)
    assert not all_hard_passed(grades)


def test_soft_tools_do_not_fail():
    outcome = Outcome(
        cite_paths=["wiki/events/railway-career.md"],
        reply="He worked on the railway.",
    )
    trace = Trace(tool_calls=[ToolCall(name="cite", args={"path": "x"})])
    expect = Expect(
        cite_paths_any_of=["wiki/events/railway-career.md"],
        reply_must_contain_any=["railway"],
        tools_soft_include=["wiki_search", "cite"],
    )
    grades = grade_qa(outcome, expect, trace)
    assert all_hard_passed(grades)
    soft = [g for g in grades if g.soft]
    assert soft and not soft[0].passed
