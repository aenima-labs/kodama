-- Kodama schema migration 002 — LLM Wiki pattern
-- Drops the chunk-RAG schema; introduces conversations, wiki_pages, wiki_log.

-- ============================================================
-- DROP legacy chunk-RAG tables (memory moved to markdown wiki)
-- ============================================================

DROP TABLE IF EXISTS embeddings;
DROP TABLE IF EXISTS evidence_chunks;

-- ============================================================
-- PRESENCE SLUG
-- ============================================================

-- Slug allows Flutter/API to refer to a presence by human-readable name.
-- The API resolves slug -> UUID; agent-worker only ever sees UUIDs.
ALTER TABLE presences ADD COLUMN IF NOT EXISTS slug TEXT UNIQUE;

-- ============================================================
-- SESSIONS: add listener identity column
-- ============================================================

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS listener_id TEXT;

-- ============================================================
-- CONVERSATIONS
-- Every turn of every session (donation OR interaction mode).
-- Embedded asynchronously via the KODAMA_EMBEDDINGS JetStream queue.
-- ============================================================

CREATE TABLE IF NOT EXISTS conversations (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    presence_id   UUID NOT NULL REFERENCES presences(id),
    listener_id   TEXT,                          -- NULL in donation mode
    mode          TEXT NOT NULL CHECK (mode IN ('donation','interaction')),
    role          TEXT NOT NULL CHECK (role IN ('listener','donor','agent','system')),
    content_text  TEXT NOT NULL,
    search_body   TEXT GENERATED ALWAYS AS (content_text) STORED,
    audio_uri     TEXT,                          -- raw audio reference (future)
    embedding     VECTOR(768),                   -- nullable: populated asynchronously
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- For listener recall: find past turns by this listener for this presence
CREATE INDEX IF NOT EXISTS conversations_listener_idx
    ON conversations (listener_id, presence_id, created_at DESC)
    WHERE listener_id IS NOT NULL;

-- For session reconstruction (maintainer reads full session)
CREATE INDEX IF NOT EXISTS conversations_session_idx
    ON conversations (session_id, created_at);

-- BM25 full-text search (ParadeDB pg_search)
CREATE INDEX IF NOT EXISTS conversations_bm25
    ON conversations USING bm25 (id, search_body) WITH (key_field = 'id');

-- Vector ANN search — partial index; NULL embeddings are excluded automatically
CREATE INDEX IF NOT EXISTS conversations_hnsw_idx
    ON conversations USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- ============================================================
-- WIKI_PAGES
-- Derived BM25 + vector index over the markdown wiki on disk.
-- Rebuildable from disk at any time by the wiki indexer.
-- ============================================================

CREATE TABLE IF NOT EXISTS wiki_pages (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    presence_id  UUID NOT NULL REFERENCES presences(id),
    path         TEXT NOT NULL,              -- relative path, e.g. "wiki/entities/aino-karvonen.md"
    title        TEXT,
    content      TEXT NOT NULL,
    search_body  TEXT GENERATED ALWAYS AS (content) STORED,
    embedding    VECTOR(768),               -- nullable: populated asynchronously
    file_mtime   TIMESTAMPTZ NOT NULL,
    indexed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (presence_id, path)
);

CREATE INDEX IF NOT EXISTS wiki_pages_bm25
    ON wiki_pages USING bm25 (id, search_body) WITH (key_field = 'id');

CREATE INDEX IF NOT EXISTS wiki_pages_hnsw_idx
    ON wiki_pages USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- ============================================================
-- WIKI_LOG
-- Append-only changelog of wiki maintenance operations.
-- Mirrored to wiki/log.md by the maintainer agent.
-- ============================================================

CREATE TABLE IF NOT EXISTS wiki_log (
    id           BIGSERIAL PRIMARY KEY,
    presence_id  UUID NOT NULL REFERENCES presences(id),
    session_id   UUID REFERENCES sessions(id) ON DELETE SET NULL,
    op           TEXT NOT NULL CHECK (op IN ('create','update','append','delete','reindex')),
    path         TEXT NOT NULL,
    summary      TEXT,
    occurred_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS wiki_log_presence_idx
    ON wiki_log (presence_id, occurred_at DESC);
