"""Donor corpus management tasks.

uv run inv corpus.seed   # [deprecated] redirects to wiki.bootstrap
uv run inv corpus.wipe   # truncate all live tables (conversations, wiki_pages, etc.)
"""

from invoke import task

from tasks._utils import error, header, info, success


@task
def seed(c):
    """[DEPRECATED] The legacy evidence_chunks corpus seed is no longer used.

    The current retrieval stack is wiki-based. Use `wiki.bootstrap` instead:

        uv run inv wiki.bootstrap --donor=donor-elias

    This task is kept to avoid breaking existing scripts but does nothing.
    """
    info(c, "corpus.seed is a no-op — the stack is now wiki-based.")
    info(c, "To initialise the donor wiki run:")
    info(c, "  uv run inv wiki.bootstrap --donor=donor-elias")


@task
def wipe(c):
    """Truncate all live tables (conversations, wiki_pages, sessions, presences, donors, users)."""
    _check_db_available(c)
    import psycopg
    from tasks._config import load_config
    cfg = load_config()
    header(c, "Wiping corpus tables...")
    with psycopg.connect(cfg.database.url) as conn:
        with conn.cursor() as cur:
            cur.execute("""
                TRUNCATE conversations, wiki_pages, wiki_log, sessions, media,
                         presences, donors, users
                CASCADE
            """)
        conn.commit()
    success(c, "Corpus wiped.")


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def _check_db_available(c):
    from tasks._config import load_config
    try:
        import psycopg
        cfg = load_config()
        psycopg.connect(cfg.database.url).close()
    except Exception as e:
        error(f"Cannot connect to database: {e}\nRun: uv run inv dev.up")
