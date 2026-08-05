-- schema.sql — Kodama SQLite schema.
-- Applied automatically on OpenSQLite. All tables use IF NOT EXISTS so this
-- is safe to run on every open (idempotent).
-- Timestamps stored as INTEGER Unix seconds (unambiguous, fast comparisons).

-- ---- Users (minimal; used for the sentinel system user) --------------------
CREATE TABLE IF NOT EXISTS users (
    id           TEXT    NOT NULL PRIMARY KEY,
    display_name TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL DEFAULT (unixepoch('now'))
);

-- ---- Donors ----------------------------------------------------------------
CREATE TABLE IF NOT EXISTS donors (
    id      TEXT NOT NULL PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id)
);

-- ---- Presences -------------------------------------------------------------
-- settings is the raw JSON provider.ProfileSettings document (STT/Realtime/
-- TTS/Thinker model selection + VAD tuning) for this profile; '' means "use
-- every deployment default". New columns added after the initial release are
-- migrated in by migrateAddColumns in db.go, since SQLite has no
-- `ADD COLUMN IF NOT EXISTS`.
CREATE TABLE IF NOT EXISTS presences (
    id           TEXT    NOT NULL PRIMARY KEY,
    donor_id     TEXT    NOT NULL REFERENCES donors(id),
    display_name TEXT    NOT NULL DEFAULT '',
    slug         TEXT    UNIQUE,
    settings     TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL DEFAULT (unixepoch('now'))
);

-- ---- Sessions (written by api.go on POST /v1/sessions) --------------------
-- maintained_at is set once the wiki maintainer ("slow thinker") has folded
-- this session's turns into the wiki — either via the fast, session-end
-- NATS trigger or the periodic maintenance scanner (see pipeline.go). NULL
-- means "not yet maintained". New columns added after the initial release
-- are migrated in by migrateAddColumns in db.go, since SQLite has no
-- `ADD COLUMN IF NOT EXISTS`.
CREATE TABLE IF NOT EXISTS sessions (
    id            TEXT    NOT NULL PRIMARY KEY,
    presence_id   TEXT    NOT NULL REFERENCES presences(id),
    livekit_room  TEXT    NOT NULL DEFAULT '',
    listener_id   TEXT    NOT NULL DEFAULT '',
    maintained_at INTEGER,
    created_at    INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_sessions_maintained
    ON sessions (maintained_at);

-- ---- Conversations ---------------------------------------------------------
CREATE TABLE IF NOT EXISTS conversations (
    id           TEXT    NOT NULL PRIMARY KEY,
    session_id   TEXT    NOT NULL,
    presence_id  TEXT    NOT NULL,
    listener_id  TEXT,
    mode         TEXT    NOT NULL DEFAULT '',
    role         TEXT    NOT NULL DEFAULT '',
    content_text TEXT    NOT NULL DEFAULT '',
    embedding    BLOB,
    created_at   INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_conversations_listener_presence
    ON conversations (listener_id, presence_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_conversations_session
    ON conversations (session_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_conversations_embed
    ON conversations (presence_id, listener_id) WHERE embedding IS NOT NULL;

-- FTS5 virtual table (requires -tags sqlite_fts5 build tag).
-- external-content so FTS row data is not duplicated.
CREATE VIRTUAL TABLE IF NOT EXISTS conversations_fts USING fts5(
    content_text,
    content=conversations,
    content_rowid=rowid
);
CREATE TRIGGER IF NOT EXISTS conversations_ai AFTER INSERT ON conversations BEGIN
    INSERT INTO conversations_fts(rowid, content_text)
        VALUES (new.rowid, new.content_text);
END;
CREATE TRIGGER IF NOT EXISTS conversations_ad AFTER DELETE ON conversations BEGIN
    INSERT INTO conversations_fts(conversations_fts, rowid, content_text)
        VALUES ('delete', old.rowid, old.content_text);
END;
CREATE TRIGGER IF NOT EXISTS conversations_au AFTER UPDATE ON conversations BEGIN
    INSERT INTO conversations_fts(conversations_fts, rowid, content_text)
        VALUES ('delete', old.rowid, old.content_text);
    INSERT INTO conversations_fts(rowid, content_text)
        VALUES (new.rowid, new.content_text);
END;

-- ---- Wiki pages ------------------------------------------------------------
CREATE TABLE IF NOT EXISTS wiki_pages (
    id          TEXT    NOT NULL PRIMARY KEY,
    presence_id TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    title       TEXT    NOT NULL DEFAULT '',
    content     TEXT    NOT NULL DEFAULT '',
    embedding   BLOB,
    file_mtime  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    indexed_at  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    UNIQUE (presence_id, path)
);
CREATE INDEX IF NOT EXISTS idx_wiki_pages_presence
    ON wiki_pages (presence_id);
CREATE INDEX IF NOT EXISTS idx_wiki_pages_embed
    ON wiki_pages (presence_id) WHERE embedding IS NOT NULL;

-- FTS5 virtual table for wiki_pages (title + content indexed together).
CREATE VIRTUAL TABLE IF NOT EXISTS wiki_pages_fts USING fts5(
    title,
    content,
    content=wiki_pages,
    content_rowid=rowid
);
CREATE TRIGGER IF NOT EXISTS wiki_pages_ai AFTER INSERT ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(rowid, title, content)
        VALUES (new.rowid, new.title, new.content);
END;
CREATE TRIGGER IF NOT EXISTS wiki_pages_ad AFTER DELETE ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(wiki_pages_fts, rowid, title, content)
        VALUES ('delete', old.rowid, old.title, old.content);
END;
CREATE TRIGGER IF NOT EXISTS wiki_pages_au AFTER UPDATE ON wiki_pages BEGIN
    INSERT INTO wiki_pages_fts(wiki_pages_fts, rowid, title, content)
        VALUES ('delete', old.rowid, old.title, old.content);
    INSERT INTO wiki_pages_fts(rowid, title, content)
        VALUES (new.rowid, new.title, new.content);
END;

-- ---- Wiki log (append-only) ------------------------------------------------
CREATE TABLE IF NOT EXISTS wiki_log (
    id          INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    presence_id TEXT    NOT NULL,
    session_id  TEXT,
    op          TEXT    NOT NULL DEFAULT '',
    path        TEXT    NOT NULL DEFAULT '',
    summary     TEXT,
    occurred_at INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_wiki_log_presence
    ON wiki_log (presence_id, occurred_at DESC);

-- ---- Media -----------------------------------------------------------------
CREATE TABLE IF NOT EXISTS media (
    id          TEXT    NOT NULL PRIMARY KEY,
    presence_id TEXT    NOT NULL,
    gcs_uri     TEXT    NOT NULL DEFAULT '',
    mime_type   TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_media_presence
    ON media (presence_id, created_at DESC);
