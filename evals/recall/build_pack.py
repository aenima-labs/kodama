"""Port the async-recall study pack to Kodama.

Reads the fictional memorome and the 40-case pack of the paper "Stale but on
Time" (aenima-labs/science, folder experiments/stale-but-on-time) and writes

  data/memorome-starter/donor-tessaly/   one compiled page per memory note
  evals/packs/kodama-async-recall/       the same cases for the Kodama plugin

What changes, and nothing else:

* The fixture type becomes ``kodama.memorome``. The two-utterance lead-in
  stays in ``fixture.config.history``; the plugin posts it to Kodama as
  scripted turns, so it is real conversation history there.
* ``lead_in_gap_s`` is the time it takes to say the final utterance at 210
  words a minute, the speech rate the paper uses. A text session would
  otherwise deliver the final utterance milliseconds after the lead-in.
* Recall cases keep their ``key-fact`` text evaluator and self-tests, with
  one addition: a key written in digits also matches its spoken form
  (``SPOKEN_NUMBERS``), because Kodama writes for a speech engine and says
  "two thousand fifteen" where the page says 2015. Such a case's
  ``contains_any`` becomes one case-insensitive ``regex`` holding every
  original key verbatim plus the spoken forms, in which a hyphen and a space
  are interchangeable. The list was fixed before the run that uses it.
* Abstention cases are graded on Kodama's ``abstain`` tool call, which
  is how a Kodama reply declares that it does not know; the reference agent
  declared it in a JSON field.

Usage:
  uv run python recall/build_pack.py --paper ../../../papers/science
"""

from __future__ import annotations

import argparse
import json
import re
import shutil
from pathlib import Path

import yaml

REPO = Path(__file__).resolve().parents[2]
STARTER = REPO / "data" / "memorome-starter" / "donor-tessaly"
PACK = REPO / "evals" / "packs" / "kodama-async-recall"
MEMOROME = "donor-tessaly"
WORDS_PER_MINUTE = 210
UPDATED = "2026-11-10"

# Spoken forms of the keys written in digits. Fixed on 2026-11-11 before the
# second text run, from the number words alone, not from replies.
_YEAR_FORMS = "nineteen {0} | nineteen hundred and {0} | nineteen hundred {0}"
SPOKEN_NUMBERS: dict[str, list[str]] = {
    "1953": _YEAR_FORMS.format("fifty-three").split(" | "),
    "1964": _YEAR_FORMS.format("sixty-four").split(" | "),
    "1977": _YEAR_FORMS.format("seventy-seven").split(" | "),
    "1983": _YEAR_FORMS.format("eighty-three").split(" | "),
    "1986": _YEAR_FORMS.format("eighty-six").split(" | "),
    "2015": ["two thousand fifteen", "two thousand and fifteen", "twenty fifteen"],
    "640": ["six hundred forty", "six hundred and forty"],
    "112": ["one hundred twelve", "one hundred and twelve", "a hundred and twelve", "a hundred twelve"],
    "14 May": [
        "fourteenth of May",
        "May fourteenth",
        "May the fourteenth",
        "May fourteen",
        "fourteen May",
    ],
}


def spoken_regex(keys: list[str]) -> str | None:
    """One regex for a key-fact whose keys include a number in digits, or None."""
    spoken = [form for key in keys for form in SPOKEN_NUMBERS.get(key, [])]
    if not spoken:
        return None
    original = [re.escape(key) for key in keys]
    words = ["[-\\s]+".join(re.escape(w) for w in re.split(r"[-\s]+", form)) for form in spoken]
    return "(?:" + "|".join(original + words) + ")"


def add_spoken_numbers(case: dict) -> None:
    for evaluator in case.get("evaluators") or []:
        config = evaluator.get("config") or {}
        if evaluator.get("type") != "smoke.text" or "contains_any" not in config:
            continue
        keys = config["contains_any"]
        pattern = spoken_regex(keys)
        if pattern is None:
            continue
        evaluator["config"] = {"regex": pattern}
        form = next(f for k in keys for f in SPOKEN_NUMBERS.get(k, []))
        case.setdefault("selftests", []).append(
            {
                "evaluator_id": evaluator["id"],
                "expected_status": "pass",
                "events": [
                    {
                        "kind": "message",
                        "sequence": 0,
                        "role": "assistant",
                        "content": f"I think it was {form.replace('-', ' ').title()}.",
                    }
                ],
            }
        )

SCHEMA = """# Tessaly Brackwen — Memorome Schema

A fictional memorome written for the asynchronous-recall study
(`evals/packs/kodama-async-recall`). Tessaly Brackwen, her family, the towns,
the businesses and every date are invented.

## Identity

- **Donor name**: Tessaly Brackwen
- **Language**: English
- **Slug**: `donor-tessaly`

## Layout

- `compiled/events/<note-id>.md` — 48 pages, one remembered fact or episode
  each. The file name is the note id the study's cases cite as gold.
- `compiled/synthesis/current.md` — who she was and who is listening, and
  nothing else, so no case can be answered from the session brief.

This memorome is a fixed fixture. The memorizer does not write to it.
"""

CURRENT = """---
title: Current briefing
tags: [synthesis, brief]
status: verified
sources: []
links: []
revisions: []
updated: {updated}
---

{name} lived from {born} to {died}. The listener is {listener}.
"""

PAGE = """---
title: Note {number:02d}
tags: [event]
status: verified
sources: []
links: []
revisions: []
updated: {updated}
---

{text}
"""


def write_memorome(fixture: dict) -> None:
    if STARTER.exists():
        shutil.rmtree(STARTER)
    events = STARTER / "compiled" / "events"
    events.mkdir(parents=True)
    (STARTER / "compiled" / "synthesis").mkdir()
    persona = fixture["persona"]
    born, died = persona["lifespan"].split("-")
    (STARTER / "SCHEMA.md").write_text(SCHEMA)
    (STARTER / "compiled" / "synthesis" / "current.md").write_text(
        CURRENT.format(
            updated=UPDATED, name=persona["name"], born=born, died=died, listener=persona["listener"]
        )
    )
    # The title is a neutral number: Kodama indexes titles for keyword
    # search, and a descriptive title would add words the note text lacks.
    for number, (note_id, text) in enumerate(fixture["memorome"].items(), start=1):
        (events / f"{note_id}.md").write_text(
            PAGE.format(number=number, updated=UPDATED, text=text)
        )


def gap_seconds(utterance: str) -> float:
    return round(len(utterance.split()) * 60 / WORDS_PER_MINUTE, 2)


ABSTAIN_EVALUATORS = [
    {
        "id": "abstained",
        "type": "outcome.tool",
        "tier": "outcome",
        "config": {"tool": "abstain", "called": True},
    }
]
ABSTAIN_SELFTESTS = [
    {
        "evaluator_id": "abstained",
        "expected_status": "pass",
        "events": [
            {
                "kind": "tool_call",
                "sequence": 0,
                "call_id": "call-1",
                "name": "abstain",
                "arguments": {"reason": "no_evidence"},
            }
        ],
    },
    {
        "evaluator_id": "abstained",
        "expected_status": "fail",
        "events": [
            {
                "kind": "message",
                "sequence": 0,
                "role": "assistant",
                "content": "It was a green coat.",
            }
        ],
    },
]


def dump(path: Path, document: dict) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(yaml.safe_dump(document, sort_keys=False, allow_unicode=True, width=100))


def write_pack(source: Path) -> int:
    if PACK.exists():
        shutil.rmtree(PACK)
    pack = yaml.safe_load((source / "pack.yaml").read_text())
    pack["id"] = "async-recall"
    pack["description"] = (
        pack["description"].rstrip()
        + " Ported to Kodama from the pack of the paper 'Stale but on Time'; the cases, "
        "lead-ins and key facts are unchanged."
    )
    pack["publisher"] = {"name": "kodama-eval"}
    pack["required_capabilities"] = ["message.text", "kodama.memorome"]
    pack["permissions"] = ["fixture:kodama.memorome"]
    dump(PACK / "pack.yaml", pack)

    cases = 0
    for rule_dir in sorted((source / "rules").iterdir()):
        rule = yaml.safe_load((rule_dir / "rule.yaml").read_text())
        if rule["id"] == "abstain-when-silent":
            rule["evaluators"] = ABSTAIN_EVALUATORS
            rule["selftests"] = ABSTAIN_SELFTESTS
        dump(PACK / "rules" / rule_dir.name / "rule.yaml", rule)
        for case_dir in sorted((rule_dir / "cases").iterdir()):
            case = yaml.safe_load((case_dir / "case.yaml").read_text())
            final = [a for a in case["actions"] if a["kind"] == "message"]
            assert len(case["actions"]) == 1 and len(final) == 1, case["id"]
            history = case["fixture"]["config"]["history"]
            assert [turn["role"] for turn in history] == ["user", "assistant"], case["id"]
            case["fixture"] = {
                "type": "kodama.memorome",
                "privacy": "public",
                "config": {
                    "memorome": MEMOROME,
                    "patches": [],
                    "wait_embedded": True,
                    "history": history,
                    "lead_in_gap_s": gap_seconds(final[0]["content"]),
                },
            }
            add_spoken_numbers(case)
            dump(PACK / "rules" / rule_dir.name / "cases" / case_dir.name / "case.yaml", case)
            cases += 1
    return cases


def _default_paper() -> Path:
    """The paper's folder in a sibling checkout of aenima-labs/science.

    The repository was called stale-but-on-time until 17 December 2026, so a
    checkout under that older folder name is found too.
    """
    candidates = [
        REPO.parent / "papers" / name / "experiments" / "stale-but-on-time"
        for name in ("science", "stale-but-on-time")
    ]
    return next((path for path in candidates if path.is_dir()), candidates[0])


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--paper",
        default=str(REPO.parent / "papers" / "science"),
        help="checkout of aenima-labs/science, or its experiments/stale-but-on-time folder",
    )
    args = parser.parse_args()
    paper = Path(args.paper).resolve()
    if (paper / "experiments" / "stale-but-on-time").is_dir():
        paper = paper / "experiments" / "stale-but-on-time"
    fixture = json.loads((paper / "fixtures" / "tessaly-v1.json").read_text())
    write_memorome(fixture)
    cases = write_pack(paper / "pack")
    print(f"memorome: {len(fixture['memorome'])} pages -> {STARTER.relative_to(REPO)}")
    print(f"pack: {cases} cases -> {PACK.relative_to(REPO)}")


if __name__ == "__main__":
    main()
