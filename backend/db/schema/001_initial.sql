-- Kodama prototype schema — migration 001
-- Postgres 17+ with extensions: pgvector, pg_search (ParadeDB)
-- Extensions are pre-installed by the paradedb/paradedb image.

-- ============================================================
-- USERS, DONORS, PRESENCES
-- ============================================================

CREATE TABLE IF NOT EXISTS users (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS donors (
    id         UUID PRIMARY KEY,     -- caller supplies donor ID (e.g. from synthetic corpus)
    user_id    UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS presences (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    donor_id     UUID NOT NULL REFERENCES donors(id),
    display_name TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============================================================
-- MEDIA (raw uploaded / synthetic files)
-- ============================================================

CREATE TABLE IF NOT EXISTS media (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    presence_id UUID NOT NULL REFERENCES presences(id),
    gcs_uri     TEXT NOT NULL,   -- s3://bucket/key or local://synthetic/...
    mime_type   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============================================================
-- EVIDENCE STORE
-- ============================================================

CREATE TABLE IF NOT EXISTS evidence_chunks (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_id      UUID NOT NULL REFERENCES media(id),
    presence_id   UUID NOT NULL REFERENCES presences(id),
    content_text  TEXT NOT NULL,
    start_ms      BIGINT,
    end_ms        BIGINT,
    speaker_label TEXT,
    -- pg_search BM25 target
    search_body   TEXT GENERATED ALWAYS AS (content_text) STORED,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked       BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX IF NOT EXISTS evidence_chunks_presence_idx ON evidence_chunks (presence_id);
CREATE INDEX IF NOT EXISTS evidence_chunks_media_idx    ON evidence_chunks (media_id);

-- BM25 index via pg_search (ParadeDB ≥ 0.15 — USING bm25 syntax)
CREATE INDEX IF NOT EXISTS evidence_bm25 ON evidence_chunks
    USING bm25 (id, search_body)
    WITH (key_field = 'id');

-- ============================================================
-- VECTOR INDEX (pgvector)
-- ============================================================

CREATE TABLE IF NOT EXISTS embeddings (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    chunk_id    UUID NOT NULL REFERENCES evidence_chunks(id) ON DELETE CASCADE,
    presence_id UUID NOT NULL REFERENCES presences(id),
    modality    TEXT NOT NULL CHECK (modality IN ('text', 'image', 'audio')),
    model_name  TEXT NOT NULL,
    -- 768-dim for nomic-embed-text; change to 1024 for mxbai-embed-large
    embedding   VECTOR(768) NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS embeddings_hnsw_idx ON embeddings
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

CREATE INDEX IF NOT EXISTS embeddings_presence_idx ON embeddings (presence_id);

-- ============================================================
-- SESSIONS
-- ============================================================

CREATE TABLE IF NOT EXISTS sessions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    presence_id UUID NOT NULL REFERENCES presences(id),
    livekit_room TEXT,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ,
    -- Full transcript as an ordered JSON array of turn objects
    transcript  JSONB NOT NULL DEFAULT '[]'::jsonb
);

CREATE INDEX IF NOT EXISTS sessions_presence_idx ON sessions (presence_id);

-- ============================================================
-- AUDIT LOG (append-only)
-- ============================================================

CREATE TABLE IF NOT EXISTS audit_log (
    id          BIGSERIAL PRIMARY KEY,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    session_id  UUID REFERENCES sessions(id),
    event_type  TEXT NOT NULL,
    payload     JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS audit_log_session_idx ON audit_log (session_id);
