"""Write the friend role file of condition a2-tool-bringup.

The shipped friend role file (backend/internal/prompts/friend.md) tells the
model "When a remark of the listener touches something a recalled page states,
you may bring that memory up without being asked. Cite the page first." only
inside {{if .Recall}}. That is false in condition a-tool (search tool, no
recall contribution); conditions b-e render it. In a-tool there is no recalled
page, so that sentence would refer to nothing there.

a2-tool-bringup is a-tool plus one sentence worded for the search tool, at the
place where the recall conditions have the bring-up line (after the tool
rules):

  When a remark of the listener touches something the memories may hold, you
  may search for it and bring that memory up without being asked. Cite the
  page first.

The variant adds an {{else}} branch to that {{if .Recall}} holding SENTENCE and
leaves every other byte as it is. Rendered for a-tool it is the shipped text
plus that one paragraph; for the recall conditions (with or without the search
tool) it renders exactly as the shipped file does.

Kodama stores role files as catalog prompt versions, and a presence's settings
document pins one. The donor settings PUT cannot pin a version: a new presence
takes the latest. So the variant is stored on a fresh stack right after Kodama
has seeded the factory version 1 and before the runner seeds the fixture, and
only a2-tool-bringup runs on that stack:

  uv run python recall/friend_bringup.py --out friend-a2.md --sql insert.sql
  docker exec -i <postgres container> psql -U kodama -d kodama -v ON_ERROR_STOP=1 -At < insert.sql
  uv run python recall/run.py --conditions a2-tool-bringup --friend-version <printed version> ...

run.py checks that the settings document pins that version.
"""

from __future__ import annotations

import argparse
import hashlib
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
FRIEND = REPO / "backend" / "internal" / "prompts" / "friend.md"
LINE = (
    "{{/* KDL-14 */}}When a remark of the listener touches something a recalled page "
    "states, you may bring that memory up without being asked. Cite the page first.\n\n"
)
SENTENCE = (
    "When a remark of the listener touches something the memories may hold, you may "
    "search for it and bring that memory up without being asked. Cite the page first."
)


def variant(shipped: str) -> str:
    """The shipped body (as Kodama stores it, trimmed) with SENTENCE as the else of {{if .Recall}}."""
    old = LINE + "{{end}}{{end}}# Conversation Flow"
    if shipped.count(old) != 1 or shipped.count(LINE) != 2:
        raise SystemExit("friend.md no longer has the expected bring-up line; check by hand")
    new = (
        LINE
        + "{{else}}{{/* eval only: a2-tool-bringup */}}"
        + SENTENCE
        + "\n\n{{end}}{{end}}# Conversation Flow"
    )
    return shipped.replace(old, new)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True)
    parser.add_argument("--sql", help="also write the INSERT of the variant as the next friend version")
    args = parser.parse_args()
    shipped = FRIEND.read_text().strip()
    body = variant(shipped)
    Path(args.out).write_text(body)
    if args.sql:
        if "$a2$" in body:
            raise SystemExit("body contains the dollar-quote tag")
        Path(args.sql).write_text(
            "INSERT INTO prompt_versions (name, version, body, created_by)\n"
            "SELECT 'friend', COALESCE(MAX(version), 0) + 1, $a2$" + body + "$a2$, "
            "'eval:a2-tool-bringup' FROM prompt_versions WHERE name = 'friend'\n"
            "RETURNING version, md5(body);\n"
        )
    print(f"shipped md5 {hashlib.md5(shipped.encode()).hexdigest()}")
    print(f"variant md5 {hashlib.md5(body.encode()).hexdigest()}")


if __name__ == "__main__":
    main()
