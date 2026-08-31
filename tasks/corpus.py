"""Donor corpus management tasks.

The evidence-chunk corpus is gone. Use:

    uv run inv wiki.bootstrap --donor=donor-elias
    uv run inv dev.reset          # wipe local SQLite + NATS volumes
"""

from invoke import task

from tasks._utils import info


@task
def seed(c):
    """[DEPRECATED] No-op. The stack is wiki-based.

    Use:

        uv run inv wiki.bootstrap --donor=donor-elias
    """
    info(c, "corpus.seed is a no-op — the stack is now wiki-based.")
    info(c, "To initialise the Elias starter wiki run:")
    info(c, "  uv run inv wiki.bootstrap --donor=donor-elias")
    info(c, "eval/corpus/synthetic.json is eval-harness input only, not a donor seed.")


@task
def wipe(c):
    """[DEPRECATED] Use `uv run inv dev.reset` to wipe local SQLite + NATS volumes.

    This used to TRUNCATE Postgres tables. There is no Postgres.
    """
    info(c, "corpus.wipe is a no-op — there is no Postgres to truncate.")
    info(c, "To wipe local state (SQLite DB + NATS store) run:")
    info(c, "  uv run inv dev.reset")
