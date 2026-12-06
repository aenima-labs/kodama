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
-- active_settings_id is the deployed presence_settings row. New columns added
-- after the initial release are migrated in by migrateAddColumns in db.go.
CREATE TABLE IF NOT EXISTS presences (
    id                 TEXT    NOT NULL PRIMARY KEY,
    donor_id           TEXT    NOT NULL REFERENCES donors(id),
    display_name       TEXT    NOT NULL DEFAULT '',
    slug               TEXT    UNIQUE,
    active_settings_id TEXT,
    -- kind is 'real' (donor/listener product profiles) or 'eval' (isolated
    -- trial clones). Product list/session paths never mix the two.
    kind               TEXT    NOT NULL DEFAULT 'real',
    -- source_presence_id is set on kind=eval clones so usage can be attributed
    -- to the real presence the trial was copied from.
    source_presence_id TEXT    NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL DEFAULT (unixepoch('now'))
);

-- Versioned runtime documents (models + prompt citations). Pipeline-worker
-- reads the active row from this table even when the catalog lives in Postgres.
CREATE TABLE IF NOT EXISTS presence_settings (
    id          TEXT    NOT NULL PRIMARY KEY,
    presence_id TEXT    NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    document    TEXT    NOT NULL,
    created_by  TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    frozen_at   INTEGER
);
CREATE INDEX IF NOT EXISTS idx_presence_settings_presence
    ON presence_settings (presence_id, created_at DESC);

-- ---- Sessions (written by api.go on POST /v1/sessions) --------------------
-- maintained_at is set once memorizer ingest has folded this session's turns
-- into the compiled memorome — either via the fast, session-end NATS trigger or the
-- periodic scanner (see pipeline.go). NULL means "not yet ingested". New
-- columns added after the initial release are migrated in by migrateAddColumns
-- in db.go, since SQLite has no `ADD COLUMN IF NOT EXISTS`.
CREATE TABLE IF NOT EXISTS sessions (
    id              TEXT    NOT NULL PRIMARY KEY,
    presence_id     TEXT    NOT NULL REFERENCES presences(id),
    livekit_room    TEXT    NOT NULL DEFAULT '',
    listener_id     TEXT    NOT NULL DEFAULT '',
    role            TEXT    NOT NULL DEFAULT '',
    text_mode       INTEGER NOT NULL DEFAULT 0,
    model_settings  TEXT    NOT NULL DEFAULT '',
    settings_id     TEXT    NOT NULL DEFAULT '',
    guardrails      TEXT    NOT NULL DEFAULT '{}',
    ready_at         INTEGER,
    ended_at         INTEGER,
    maintained_at    INTEGER,
    heartbeat_at     INTEGER,
    active_seconds   INTEGER NOT NULL DEFAULT 0,
    speech_seconds   REAL    NOT NULL DEFAULT 0,
    user_turns       INTEGER NOT NULL DEFAULT 0,
    input_tokens     INTEGER NOT NULL DEFAULT 0,
    output_tokens    INTEGER NOT NULL DEFAULT 0,
    cached_tokens    INTEGER NOT NULL DEFAULT 0,
    usage_breakdown  TEXT    NOT NULL DEFAULT '[]',
    backend_version  TEXT    NOT NULL DEFAULT '',
    client_version   TEXT    NOT NULL DEFAULT '',
    -- Set when an operator deleted the session's turns, traces and transcript
    -- (kdctl sessions delete); the row stays for its counts.
    content_deleted_at INTEGER,
    created_at       INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
-- idx_sessions_maintained is created in Go (migrateAddColumns in db.go),
-- not here: on a database that predates the maintained_at column, this
-- CREATE TABLE IF NOT EXISTS is a no-op that leaves the column missing,
-- and an index statement referencing it right here would abort schema
-- application with "no such column" before the ALTER TABLE that adds it
-- ever runs. Creating the index only after the column is guaranteed to
-- exist sequences that correctly for both fresh and pre-existing databases.

-- ---- Session turns (durable TurnOutcome for GET /v1/sessions/{id}) --------
-- outcome is JSON: harness.TurnOutcome (including events and raw_reply) plus optional "error".
CREATE TABLE IF NOT EXISTS session_turns (
    turn_id     TEXT    NOT NULL,
    session_id  TEXT    NOT NULL REFERENCES sessions(id),
    user_text   TEXT    NOT NULL DEFAULT '',
    outcome     TEXT    NOT NULL,
    created_at  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    PRIMARY KEY (session_id, turn_id)
);
CREATE INDEX IF NOT EXISTS idx_session_turns_session
    ON session_turns (session_id, created_at ASC);

-- ---- Session traces (one SpanDump JSON array per turn) ---------------------
-- Envelope around telemetry.SpanDump (the former TurnOutcome.otel.spans).
-- Not the OTLP public schema: missing kind, status, events, links, flags,
-- resource, and instrumentation scope. Width is end_unix_nano - start_unix_nano.
-- TODO: persist OTLP span fields (kind, status, events, links, resource/scope).
-- TODO: map stored spans to Langfuse observation rows (type,
-- parent_observation_id, input/output, model, usage) for the platform.
CREATE TABLE IF NOT EXISTS session_traces (
    session_id TEXT    NOT NULL REFERENCES sessions(id),
    turn_id    TEXT    NOT NULL,
    trace_id   TEXT    NOT NULL DEFAULT '',
    spans      TEXT    NOT NULL,
    created_at INTEGER NOT NULL DEFAULT (unixepoch('now')),
    PRIMARY KEY (session_id, turn_id)
);
CREATE INDEX IF NOT EXISTS idx_session_traces_session
    ON session_traces (session_id, created_at ASC);

-- ---- Conversations ---------------------------------------------------------
CREATE TABLE IF NOT EXISTS conversations (
    id           TEXT    NOT NULL PRIMARY KEY,
    session_id   TEXT    NOT NULL,
    presence_id  TEXT    NOT NULL,
    listener_id  TEXT,
    mode         TEXT    NOT NULL DEFAULT '',
    role         TEXT    NOT NULL DEFAULT '',
    turn_id          TEXT    NOT NULL DEFAULT '',
    content_text     TEXT    NOT NULL DEFAULT '',
    embedding        BLOB,
    embedding_model  TEXT    NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_conversations_listener_presence
    ON conversations (listener_id, presence_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_conversations_session
    ON conversations (session_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_conversations_embed
    ON conversations (presence_id, listener_id) WHERE embedding IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_conversations_presence_mode
    ON conversations (presence_id, mode, created_at DESC, id DESC);

-- FTS5 virtual table (requires -tags sqlite_fts5 build tag).
-- external-content so FTS row data is not duplicated.
CREATE VIRTUAL TABLE IF NOT EXISTS conversations_fts USING fts5(
    content_text,
    content=conversations,
    content_rowid=rowid,
    tokenize='porter unicode61 remove_diacritics 1'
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

-- ---- Memorome pages ------------------------------------------------------------
CREATE TABLE IF NOT EXISTS memorome_pages (
    id               TEXT    NOT NULL PRIMARY KEY,
    presence_id      TEXT    NOT NULL,
    path             TEXT    NOT NULL,
    title            TEXT    NOT NULL DEFAULT '',
    content          TEXT    NOT NULL DEFAULT '',
    metadata         TEXT    NOT NULL DEFAULT '',
    -- No longer written: a page's vectors are its rows in memorome_chunks.
    -- Opening a database clears the whole-page vectors stored before them.
    embedding        BLOB,
    -- The page's complete marker: the model, dimension and chunker of its
    -- chunk vectors, set once every chunk of the current chunking has one
    -- from that model, empty otherwise. Search reads only marked pages and
    -- refuses to compare a query with vectors from another model or
    -- dimension.
    embedding_model    TEXT    NOT NULL DEFAULT '',
    embedding_dim      INTEGER NOT NULL DEFAULT 0,
    embedding_chunker  TEXT    NOT NULL DEFAULT '',
    -- Facets copied out of metadata for search filters (page_facets.go).
    status           TEXT    NOT NULL DEFAULT '',
    valid_from       INTEGER NOT NULL DEFAULT 0,
    valid_to         INTEGER NOT NULL DEFAULT 0,
    importance       INTEGER NOT NULL DEFAULT 0,
    -- Normalised metadata tags, each between newlines.
    tags             TEXT    NOT NULL DEFAULT '',
    derived_v        INTEGER NOT NULL DEFAULT 0,
    file_mtime       INTEGER NOT NULL DEFAULT (unixepoch('now')),
    indexed_at       INTEGER NOT NULL DEFAULT (unixepoch('now')),
    UNIQUE (presence_id, path)
);
CREATE INDEX IF NOT EXISTS idx_memorome_pages_presence
    ON memorome_pages (presence_id);
CREATE INDEX IF NOT EXISTS idx_memorome_pages_embed
    ON memorome_pages (presence_id) WHERE embedding IS NOT NULL;

-- One row per embedded chunk of a page (internal/memorome/chunk). The text
-- is not stored: it is context followed by the trimmed body span
-- [span_start, span_end). hash is the SHA-256 of that text, so a vector is
-- reused only for the text it was made from. n is the number of chunks of
-- the chunking the row belongs to. modality and source say where the text
-- came from (the page body: 'text' and ''; later a media file's caption or
-- transcript, docs/14-memorome.md §2). space is the vector space: search
-- reads 'text'; another modality's vectors would get their own space.
CREATE TABLE IF NOT EXISTS memorome_chunks (
    page_id          TEXT    NOT NULL,
    presence_id      TEXT    NOT NULL,
    ord              INTEGER NOT NULL,
    n                INTEGER NOT NULL,
    span_start       INTEGER NOT NULL,
    span_end         INTEGER NOT NULL,
    context          TEXT    NOT NULL DEFAULT '',
    hash             TEXT    NOT NULL,
    modality         TEXT    NOT NULL DEFAULT 'text',
    source           TEXT    NOT NULL DEFAULT '',
    space            TEXT    NOT NULL DEFAULT 'text',
    chunker          TEXT    NOT NULL,
    embedding        BLOB    NOT NULL,
    embedding_model  TEXT    NOT NULL,
    embedding_dim    INTEGER NOT NULL,
    PRIMARY KEY (page_id, ord)
);
CREATE INDEX IF NOT EXISTS idx_memorome_chunks_presence ON memorome_chunks (presence_id);
-- A page's delete takes its chunks. A change of its body or title clears
-- its complete marker, so search stops reading its vectors; the rows stay
-- until it is embedded again, which reuses those whose text is unchanged.
CREATE TRIGGER IF NOT EXISTS memorome_pages_chunks_ad AFTER DELETE ON memorome_pages BEGIN
    DELETE FROM memorome_chunks WHERE page_id = old.id;
END;
CREATE TRIGGER IF NOT EXISTS memorome_pages_chunks_au AFTER UPDATE OF content, title ON memorome_pages
WHEN old.content IS NOT new.content OR old.title IS NOT new.title
BEGIN
    UPDATE memorome_pages
        SET embedding = NULL, embedding_model = '', embedding_dim = 0, embedding_chunker = ''
        WHERE id = new.id;
END;

-- FTS5 virtual table for memorome_pages (title + content indexed together).
CREATE VIRTUAL TABLE IF NOT EXISTS memorome_pages_fts USING fts5(
    title,
    content,
    content=memorome_pages,
    content_rowid=rowid,
    tokenize='porter unicode61 remove_diacritics 1'
);
CREATE TRIGGER IF NOT EXISTS memorome_pages_ai AFTER INSERT ON memorome_pages BEGIN
    INSERT INTO memorome_pages_fts(rowid, title, content)
        VALUES (new.rowid, new.title, new.content);
END;
CREATE TRIGGER IF NOT EXISTS memorome_pages_ad AFTER DELETE ON memorome_pages BEGIN
    INSERT INTO memorome_pages_fts(memorome_pages_fts, rowid, title, content)
        VALUES ('delete', old.rowid, old.title, old.content);
END;
CREATE TRIGGER IF NOT EXISTS memorome_pages_au AFTER UPDATE ON memorome_pages BEGIN
    INSERT INTO memorome_pages_fts(memorome_pages_fts, rowid, title, content)
        VALUES ('delete', old.rowid, old.title, old.content);
    INSERT INTO memorome_pages_fts(rowid, title, content)
        VALUES (new.rowid, new.title, new.content);
END;

-- ---- Memorome derived tables (docs/14-memorome.md §6) -----------------------
-- Rebuilt from a page's metadata on every write (page_derived.go), like the
-- facet columns. Keyed by the page row id, so the delete trigger below takes
-- them with the page.

-- links: on the page. One row per link; to_path is as written.
CREATE TABLE IF NOT EXISTS memorome_links (
    page_id            TEXT    NOT NULL,
    presence_id        TEXT    NOT NULL,
    ord                INTEGER NOT NULL,
    from_path          TEXT    NOT NULL,
    to_path            TEXT    NOT NULL,
    kind               TEXT    NOT NULL DEFAULT '',
    importance         INTEGER NOT NULL DEFAULT 0, -- 0 unset, 1 low, 2 medium, 3 high
    importance_context TEXT    NOT NULL DEFAULT '',
    stated_by          TEXT    NOT NULL DEFAULT '',
    sources            TEXT    NOT NULL DEFAULT '[]',
    cues               TEXT    NOT NULL DEFAULT '[]',
    PRIMARY KEY (page_id, ord)
);
CREATE INDEX IF NOT EXISTS idx_memorome_links_from ON memorome_links (presence_id, from_path);
CREATE INDEX IF NOT EXISTS idx_memorome_links_to   ON memorome_links (presence_id, to_path);

-- One row per cue of a link, with an FTS5 index over the cue text. A cue
-- match seeds the link's target page.
CREATE TABLE IF NOT EXISTS memorome_cues (
    page_id     TEXT    NOT NULL,
    presence_id TEXT    NOT NULL,
    from_path   TEXT    NOT NULL,
    to_path     TEXT    NOT NULL,
    cue         TEXT    NOT NULL,
    importance  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_memorome_cues_page ON memorome_cues (page_id);
CREATE VIRTUAL TABLE IF NOT EXISTS memorome_cues_fts USING fts5(
    cue,
    content=memorome_cues,
    content_rowid=rowid,
    tokenize='porter unicode61 remove_diacritics 1'
);
CREATE TRIGGER IF NOT EXISTS memorome_cues_ai AFTER INSERT ON memorome_cues BEGIN
    INSERT INTO memorome_cues_fts(rowid, cue) VALUES (new.rowid, new.cue);
END;
CREATE TRIGGER IF NOT EXISTS memorome_cues_ad AFTER DELETE ON memorome_cues BEGIN
    INSERT INTO memorome_cues_fts(memorome_cues_fts, rowid, cue) VALUES ('delete', old.rowid, old.cue);
END;

-- revisions: on the page, oldest first as written.
CREATE TABLE IF NOT EXISTS memorome_revisions (
    page_id     TEXT    NOT NULL,
    presence_id TEXT    NOT NULL,
    ord         INTEGER NOT NULL,
    path        TEXT    NOT NULL,
    date        TEXT    NOT NULL DEFAULT '',
    session     TEXT    NOT NULL DEFAULT '',
    from_text   TEXT    NOT NULL DEFAULT '',
    to_text     TEXT    NOT NULL DEFAULT '',
    why         TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (page_id, ord)
);
CREATE INDEX IF NOT EXISTS idx_memorome_revisions_path ON memorome_revisions (presence_id, path);

-- One row per void page (a page in a voids/ folder).
CREATE TABLE IF NOT EXISTS memorome_voids (
    page_id     TEXT    NOT NULL PRIMARY KEY,
    presence_id TEXT    NOT NULL,
    path        TEXT    NOT NULL,
    title       TEXT    NOT NULL DEFAULT '',
    origin      TEXT    NOT NULL DEFAULT '',
    lifecycle   TEXT    NOT NULL DEFAULT 'open',
    priority    INTEGER NOT NULL DEFAULT 0, -- 0 unset, 1 low, 2 medium, 3 high
    covers      TEXT    NOT NULL DEFAULT '[]',
    filled_by   TEXT    NOT NULL DEFAULT '[]',
    cues        TEXT    NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS idx_memorome_voids_presence ON memorome_voids (presence_id, lifecycle);

CREATE TRIGGER IF NOT EXISTS memorome_pages_derived_ad AFTER DELETE ON memorome_pages BEGIN
    DELETE FROM memorome_links     WHERE page_id = old.id;
    DELETE FROM memorome_cues      WHERE page_id = old.id;
    DELETE FROM memorome_revisions WHERE page_id = old.id;
    DELETE FROM memorome_voids     WHERE page_id = old.id;
END;

-- Write counter per presence. Search keeps the embeddings of a presence in
-- memory (embed_cache.go) and reloads them when this counter moves, so the
-- cache is right for writes from any process and any code path.
CREATE TABLE IF NOT EXISTS memorome_generations (
    presence_id TEXT    NOT NULL PRIMARY KEY,
    gen         INTEGER NOT NULL DEFAULT 0
);
-- The triggers add the counter row with INSERT ... WHERE NOT EXISTS, never
-- INSERT OR IGNORE: a trigger takes the conflict policy of the statement that
-- fired it, so under the page upsert (INSERT ... ON CONFLICT DO UPDATE) an OR
-- IGNORE would abort on the existing row. The first versions of these
-- triggers (memorome_pages_gen_ai/_ad/_au) did, and are dropped here.
DROP TRIGGER IF EXISTS memorome_pages_gen_ai;
DROP TRIGGER IF EXISTS memorome_pages_gen_ad;
DROP TRIGGER IF EXISTS memorome_pages_gen_au;
CREATE TRIGGER IF NOT EXISTS memorome_pages_gen2_ai AFTER INSERT ON memorome_pages BEGIN
    INSERT INTO memorome_generations (presence_id, gen) SELECT new.presence_id, 0
        WHERE NOT EXISTS (SELECT 1 FROM memorome_generations WHERE presence_id = new.presence_id);
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id = new.presence_id;
END;
CREATE TRIGGER IF NOT EXISTS memorome_pages_gen2_ad AFTER DELETE ON memorome_pages BEGIN
    INSERT INTO memorome_generations (presence_id, gen) SELECT old.presence_id, 0
        WHERE NOT EXISTS (SELECT 1 FROM memorome_generations WHERE presence_id = old.presence_id);
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id = old.presence_id;
END;
CREATE TRIGGER IF NOT EXISTS memorome_pages_gen2_au AFTER UPDATE ON memorome_pages BEGIN
    INSERT INTO memorome_generations (presence_id, gen) SELECT new.presence_id, 0
        WHERE NOT EXISTS (SELECT 1 FROM memorome_generations WHERE presence_id = new.presence_id);
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id IN (new.presence_id, old.presence_id);
END;

-- A chunk vector written or removed in place, as a forced re-embed does,
-- moves the counter too, so search never scores a vector it has replaced.
CREATE TRIGGER IF NOT EXISTS memorome_chunks_gen_ai AFTER INSERT ON memorome_chunks BEGIN
    INSERT INTO memorome_generations (presence_id, gen) SELECT new.presence_id, 0
        WHERE NOT EXISTS (SELECT 1 FROM memorome_generations WHERE presence_id = new.presence_id);
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id = new.presence_id;
END;
CREATE TRIGGER IF NOT EXISTS memorome_chunks_gen_au AFTER UPDATE ON memorome_chunks BEGIN
    INSERT INTO memorome_generations (presence_id, gen) SELECT new.presence_id, 0
        WHERE NOT EXISTS (SELECT 1 FROM memorome_generations WHERE presence_id = new.presence_id);
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id IN (new.presence_id, old.presence_id);
END;
CREATE TRIGGER IF NOT EXISTS memorome_chunks_gen_ad AFTER DELETE ON memorome_chunks BEGIN
    UPDATE memorome_generations SET gen = gen + 1 WHERE presence_id = old.presence_id;
END;

-- Query-side analysis. unicode61 only: the search indexes above wrap this
-- tokenizer with porter, so MATCH stems each term once.
CREATE VIRTUAL TABLE IF NOT EXISTS fts_query_text USING fts5(
    text,
    tokenize='unicode61 remove_diacritics 1'
);
CREATE VIRTUAL TABLE IF NOT EXISTS fts_query_text_v USING fts5vocab(fts_query_text, 'instance');

-- ---- Memorome log (append-only) ------------------------------------------------
CREATE TABLE IF NOT EXISTS memorome_log (
    id          INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    presence_id TEXT    NOT NULL,
    session_id  TEXT,
    op          TEXT    NOT NULL DEFAULT '',
    path        TEXT    NOT NULL DEFAULT '',
    summary     TEXT,
    occurred_at INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_memorome_log_presence
    ON memorome_log (presence_id, occurred_at DESC);

-- ---- Onboarding graph state --------------------------------------------------
-- See backend/internal/onboarding (the graph engine) and kodama/onboarding/
-- (the versioned YAML definitions it loads). graph_version is pinned per
-- presence at onboarding start and never auto-advanced, so a later edit to
-- the graph definitions can never invalidate an in-flight donor journey —
-- see docs/03-architecture.md "Onboarding graph" for why this matters.
CREATE TABLE IF NOT EXISTS onboarding_state (
    presence_id   TEXT    NOT NULL PRIMARY KEY REFERENCES presences(id),
    graph_version INTEGER NOT NULL,
    section       TEXT    NOT NULL,
    updated_at    INTEGER NOT NULL DEFAULT (unixepoch('now'))
);

-- Append-only log of recorded facts (donor answers to `ask`/`say` nodes'
-- `records`, plus engine-derived facts like instrument.<id>.complete).
-- "Current value" for a key is its most recently recorded row — see
-- idx_onboarding_facts_latest, which makes that lookup a simple indexed scan
-- rather than a full-table MAX(recorded_at) aggregation.
CREATE TABLE IF NOT EXISTS onboarding_facts (
    id           INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    presence_id  TEXT    NOT NULL REFERENCES presences(id),
    session_id   TEXT    NOT NULL DEFAULT '',
    key          TEXT    NOT NULL,
    value        TEXT    NOT NULL DEFAULT '',
    source       TEXT    NOT NULL DEFAULT '', -- 'voice' | 'form' | 'engine'
    recorded_at  INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_onboarding_facts_latest
    ON onboarding_facts (presence_id, key, recorded_at DESC);

-- The explicit call stack for a presence's current section, one row per
-- stack frame (depth 0 = the linear frontier at the bottom, depth N = the
-- top / currently active node). This is what lets an on_request digression
-- ("wait, how does this work?") return to exactly where it interrupted
-- without reconstructing anything from history — contrast with social-pro's
-- OnboardingService::fixHistory(), which re-scans a JSON history blob
-- backwards to guess where a goto/end pair should return to (see the
-- worklog for the full comparison). Replaced wholesale on every engine
-- transition (see onboarding.StackStore.SetStack) rather than mutated
-- row-by-row, so a read is always a consistent snapshot.
CREATE TABLE IF NOT EXISTS onboarding_stack (
    presence_id TEXT    NOT NULL REFERENCES presences(id),
    depth       INTEGER NOT NULL,
    node_id     TEXT    NOT NULL,
    PRIMARY KEY (presence_id, depth)
);

-- One row per node visit — entered_at/exited_at give per-node and (via
-- section) per-stage time-on-task directly, and outcome + the ordered rows
-- for a presence give the full traversal path. This is what answers "where
-- is this donor," "how long did stage X take," and "how were nodes
-- traversed" as first-class rows, per the roadmap's ask for onboarding
-- metrics — no ETL reconstruction from turn logs required.
CREATE TABLE IF NOT EXISTS onboarding_node_visits (
    id          INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    presence_id TEXT    NOT NULL REFERENCES presences(id),
    session_id  TEXT    NOT NULL DEFAULT '',
    section     TEXT    NOT NULL DEFAULT '',
    node_id     TEXT    NOT NULL DEFAULT '',
    entered_at  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    exited_at   INTEGER,
    outcome     TEXT    -- 'completed' | 'skipped' | 'abandoned'; NULL while open
);
CREATE INDEX IF NOT EXISTS idx_onboarding_visits_presence
    ON onboarding_node_visits (presence_id, entered_at ASC);
-- Used by VisitStore.ExitNode to find "the currently open visit for this
-- node" without a visit-id handle (see the interface doc in
-- internal/onboarding/store.go for why that's the deliberate contract).
CREATE INDEX IF NOT EXISTS idx_onboarding_visits_open
    ON onboarding_node_visits (presence_id, node_id) WHERE exited_at IS NULL;

-- L1 questionnaire item responses. Unique on (presence_id, instrument_id,
-- item_id) — unlike onboarding_facts, this is upserted, not append-only:
-- only the current answer to a scored item feeds L1 scoring, whether it
-- came from voice mid-conversation or from the (future) mobile form UI, so
-- source is metadata about the latest answer, not a history of every
-- answer. item_id is TEXT to also cover module question ids (see
-- backend/internal/onboarding's bank: "instrument" | "module" convention on
-- form nodes) uniformly, even though today's ids are small integers.
CREATE TABLE IF NOT EXISTS questionnaire_responses (
    presence_id   TEXT    NOT NULL REFERENCES presences(id),
    instrument_id TEXT    NOT NULL,
    item_id       TEXT    NOT NULL,
    response      TEXT    NOT NULL DEFAULT '',
    source        TEXT    NOT NULL DEFAULT '', -- 'voice' | 'form'
    session_id    TEXT    NOT NULL DEFAULT '',
    recorded_at   INTEGER NOT NULL DEFAULT (unixepoch('now')),
    PRIMARY KEY (presence_id, instrument_id, item_id)
);

-- ---- Media -----------------------------------------------------------------
CREATE TABLE IF NOT EXISTS media (
    id                 TEXT    NOT NULL PRIMARY KEY,
    presence_id        TEXT    NOT NULL,
    gcs_uri            TEXT    NOT NULL DEFAULT '',
    mime_type          TEXT    NOT NULL DEFAULT '',
    original_filename  TEXT    NOT NULL DEFAULT '',
    description        TEXT    NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_media_presence
    ON media (presence_id, created_at DESC);

-- Staging batches live under {slug}/staging/{batch_id}/ until the donor
-- confirms ingest (then files move to raw/media/). Analysis JSON is the
-- background vision pass, not the interviewer turn.
CREATE TABLE IF NOT EXISTS media_staging_batches (
    id          TEXT    NOT NULL PRIMARY KEY,
    presence_id TEXT    NOT NULL,
    status      TEXT    NOT NULL DEFAULT 'analyzing',
    description TEXT    NOT NULL DEFAULT '',
    analysis    TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_media_staging_batches_presence
    ON media_staging_batches (presence_id, created_at DESC);

CREATE TABLE IF NOT EXISTS media_staging_items (
    id          TEXT    NOT NULL PRIMARY KEY,
    batch_id    TEXT    NOT NULL,
    filename    TEXT    NOT NULL DEFAULT '',
    mime_type   TEXT    NOT NULL DEFAULT '',
    rel_path    TEXT    NOT NULL DEFAULT '',
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL DEFAULT (unixepoch('now')),
    FOREIGN KEY (batch_id) REFERENCES media_staging_batches(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_media_staging_items_batch
    ON media_staging_items (batch_id);

-- ---- Device pairing (QR handoff from the donor web app) --------------------
-- The phone (static donor_token) completes a short-lived handoff; the browser
-- polls once for a device session token. Tokens are stored hashed.
CREATE TABLE IF NOT EXISTS handoffs (
    id           TEXT    NOT NULL PRIMARY KEY,
    code         TEXT    NOT NULL UNIQUE,
    status       TEXT    NOT NULL DEFAULT 'pending',
    issued_token TEXT    NOT NULL DEFAULT '',
    role         TEXT    NOT NULL DEFAULT 'donor',
    expires_at   INTEGER NOT NULL,
    consumed_at  INTEGER,
    created_at   INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS idx_handoffs_code ON handoffs (code);

CREATE TABLE IF NOT EXISTS device_tokens (
    id         TEXT    NOT NULL PRIMARY KEY,
    token_hash TEXT    NOT NULL UNIQUE,
    role       TEXT    NOT NULL,
    created_at      INTEGER NOT NULL DEFAULT (unixepoch('now')),
    last_used       INTEGER,
    client_version  TEXT    NOT NULL DEFAULT '',
    client_platform TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_device_tokens_hash ON device_tokens (token_hash);

-- Usage of a purged eval trial, kept against the presence it was copied from.
-- DELETE /v1/eval/trials removes the trial's sessions; without this row its
-- tokens vanished and the presence summary showed 0 eval tokens.
CREATE TABLE IF NOT EXISTS eval_usage (
    trial_presence_id  TEXT    NOT NULL PRIMARY KEY,
    source_presence_id TEXT    NOT NULL,
    input_tokens       INTEGER NOT NULL DEFAULT 0,
    output_tokens      INTEGER NOT NULL DEFAULT 0,
    cached_tokens      INTEGER NOT NULL DEFAULT 0,
    usage_breakdown    TEXT    NOT NULL DEFAULT '[]',
    created_at         INTEGER NOT NULL DEFAULT (unixepoch('now'))
);
CREATE INDEX IF NOT EXISTS eval_usage_source ON eval_usage(source_presence_id);
