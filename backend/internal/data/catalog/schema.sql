-- Kodama platform catalog (Postgres). Source of truth for presences,
-- operators, invites, NFC keys, device tokens minted by invites, and gears
-- eval runs. Sessions, turns, onboarding, and the memorome index stay in
-- kodama-api's SQLite (see internal/data/schema.sql).
--
-- Applied idempotently by catalog.Open. Add columns with
-- ALTER TABLE ... ADD COLUMN IF NOT EXISTS below the table they belong to.

CREATE TABLE IF NOT EXISTS operators (
    id            UUID        PRIMARY KEY,
    email         TEXT        NOT NULL UNIQUE,
    name          TEXT        NOT NULL DEFAULT '',
    picture       TEXT        NOT NULL DEFAULT '',
    role          TEXT        NOT NULL DEFAULT 'admin',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS presences (
    id                 UUID        PRIMARY KEY,
    slug               TEXT        UNIQUE,
    display_name       TEXT        NOT NULL DEFAULT '',
    kind               TEXT        NOT NULL DEFAULT 'real',
    status             TEXT        NOT NULL DEFAULT 'provisioning',
    notes              TEXT        NOT NULL DEFAULT '',
    active_settings_id UUID,
    created_by         TEXT        NOT NULL DEFAULT '',
    source_presence_id UUID,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    activated_at       TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_presences_kind ON presences (kind);
ALTER TABLE presences ADD COLUMN IF NOT EXISTS active_settings_id UUID;
ALTER TABLE presences ADD COLUMN IF NOT EXISTS created_by TEXT NOT NULL DEFAULT '';
ALTER TABLE presences ADD COLUMN IF NOT EXISTS source_presence_id UUID;
ALTER TABLE presences ADD COLUMN IF NOT EXISTS activated_at TIMESTAMPTZ;

-- Operator actions on a presence. Session, compile, and eval events are
-- read from their own tables and merged into the activity feed.
CREATE TABLE IF NOT EXISTS presence_audit (
    id          UUID        PRIMARY KEY,
    presence_id UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    actor       TEXT        NOT NULL DEFAULT '',
    action      TEXT        NOT NULL,
    payload     JSONB       NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_presence_audit_presence
    ON presence_audit (presence_id, created_at DESC);

CREATE TABLE IF NOT EXISTS invites (
    id          UUID        PRIMARY KEY,
    presence_id UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    role        TEXT        NOT NULL,
    code        TEXT        NOT NULL UNIQUE,
    status      TEXT        NOT NULL DEFAULT 'pending',
    created_by  TEXT        NOT NULL DEFAULT '',
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_invites_presence ON invites (presence_id);

CREATE TABLE IF NOT EXISTS nfc_keys (
    id           UUID        PRIMARY KEY,
    uid          TEXT        NOT NULL UNIQUE,
    public_id    TEXT        NOT NULL UNIQUE,
    presence_id  UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    label        TEXT        NOT NULL DEFAULT '',
    revoked_at   TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_nfc_keys_presence ON nfc_keys (presence_id);

-- Device tokens minted by invite consume. kodama-api also checks these when
-- authenticating family apps, so a token from the platform works there.
CREATE TABLE IF NOT EXISTS device_tokens (
    id          UUID        PRIMARY KEY,
    token_hash  TEXT        NOT NULL UNIQUE,
    role        TEXT        NOT NULL,
    presence_id UUID        REFERENCES presences(id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used       TIMESTAMPTZ,
    client_version  TEXT        NOT NULL DEFAULT '',
    client_platform TEXT        NOT NULL DEFAULT '',
    revoked_at      TIMESTAMPTZ
);
ALTER TABLE device_tokens ADD COLUMN IF NOT EXISTS client_version TEXT NOT NULL DEFAULT '';
ALTER TABLE device_tokens ADD COLUMN IF NOT EXISTS client_platform TEXT NOT NULL DEFAULT '';
ALTER TABLE device_tokens ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS eval_runs (
    id            UUID        PRIMARY KEY,
    presence_id   UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    settings_id   UUID,
    pack_id       TEXT        NOT NULL,
    pack_version  TEXT        NOT NULL DEFAULT '',
    case_ids      JSONB       NOT NULL DEFAULT '[]',
    notes         TEXT        NOT NULL DEFAULT '',
    status        TEXT        NOT NULL DEFAULT 'queued',
    requested_by  TEXT        NOT NULL DEFAULT '',
    job_execution TEXT        NOT NULL DEFAULT '',
    n_pass        INTEGER     NOT NULL DEFAULT 0,
    n_cases       INTEGER     NOT NULL DEFAULT 0,
    error         TEXT        NOT NULL DEFAULT '',
    error_stack   TEXT        NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at      TIMESTAMPTZ,
    finished_at     TIMESTAMPTZ,
    usage           JSONB       NOT NULL DEFAULT '{}',
    runner_version  TEXT        NOT NULL DEFAULT '',
    pack_digest     TEXT        NOT NULL DEFAULT '',
    judge_model     TEXT        NOT NULL DEFAULT '',
    simulator_model TEXT        NOT NULL DEFAULT '',
    provider_run_id TEXT        NOT NULL DEFAULT '',
    provider_api_version TEXT    NOT NULL DEFAULT '',
    artifact_uri    TEXT        NOT NULL DEFAULT '',
    artifact_digest TEXT        NOT NULL DEFAULT '',
    artifact        JSONB       NOT NULL DEFAULT '{}',
    run_lock        JSONB       NOT NULL DEFAULT '{}',
    callback_token_hash TEXT     NOT NULL DEFAULT '',
    callback_expires_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_eval_runs_presence ON eval_runs (presence_id, created_at DESC);
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS settings_id UUID;
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS error_stack TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS usage JSONB NOT NULL DEFAULT '{}';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS runner_version TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS pack_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS judge_model TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS simulator_model TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS provider_run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS provider_api_version TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS artifact_uri TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS artifact_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS artifact JSONB NOT NULL DEFAULT '{}';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS run_lock JSONB NOT NULL DEFAULT '{}';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS callback_token_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE eval_runs ADD COLUMN IF NOT EXISTS callback_expires_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS eval_run_cases (
    run_id        UUID    NOT NULL REFERENCES eval_runs(id) ON DELETE CASCADE,
    case_id       TEXT    NOT NULL,
    passed        BOOLEAN NOT NULL,
    failed_checks JSONB   NOT NULL DEFAULT '[]',
    error         TEXT    NOT NULL DEFAULT '',
    elapsed_sec   DOUBLE PRECISION NOT NULL DEFAULT 0,
    transcript    JSONB,
    grades        JSONB,
    session_id    TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (run_id, case_id)
);
ALTER TABLE eval_run_cases ADD COLUMN IF NOT EXISTS session_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_eval_run_cases_session
    ON eval_run_cases (session_id)
    WHERE session_id <> '';

CREATE TABLE IF NOT EXISTS eval_run_events (
    event_id      TEXT        PRIMARY KEY,
    run_id        UUID        NOT NULL REFERENCES eval_runs(id) ON DELETE CASCADE,
    sequence      INTEGER     NOT NULL,
    event_type    TEXT        NOT NULL,
    body          JSONB       NOT NULL,
    occurred_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, sequence)
);

-- Versioned system templates. Factory v1 is seeded from
-- internal/prompts/*.md on catalog.Open. Bodies are authored here;
-- a presence runs the markdown files written on deploy / rematerialize.
CREATE TABLE IF NOT EXISTS prompt_versions (
    name       TEXT        NOT NULL,
    version    INTEGER     NOT NULL,
    body       TEXT        NOT NULL,
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (name, version)
);

-- One complete runtime document for a presence (models + prompt version
-- citations). Drafts have frozen_at NULL; deploy or eval use sets frozen_at.
-- presences.active_settings_id is the single deployed row.
CREATE TABLE IF NOT EXISTS presence_settings (
    id          UUID        PRIMARY KEY,
    presence_id UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    document    JSONB       NOT NULL,
    created_by  TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    frozen_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_presence_settings_presence ON presence_settings (presence_id, created_at DESC);

-- Named listeners: the people a donor's guide may talk to. A listener
-- belongs to one presence; Kodama addresses them by name and keeps their
-- conversations in their own compiled memory.
CREATE TABLE IF NOT EXISTS listeners (
    id           UUID        PRIMARY KEY,
    presence_id  UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    display_name TEXT        NOT NULL,
    relationship TEXT        NOT NULL DEFAULT '',
    created_by   TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_listeners_presence ON listeners (presence_id);


-- WebAuthn passkeys. Each one opens one presence in one role, for the donor
-- or a named listener. credential is the go-webauthn Credential as JSON.
CREATE TABLE IF NOT EXISTS passkeys (
    id            UUID        PRIMARY KEY,
    credential_id BYTEA       NOT NULL UNIQUE,
    user_handle   BYTEA       NOT NULL,
    credential    JSONB       NOT NULL,
    presence_id   UUID        NOT NULL REFERENCES presences(id) ON DELETE CASCADE,
    role          TEXT        NOT NULL,
    listener_id   UUID        REFERENCES listeners(id) ON DELETE CASCADE,
    label         TEXT        NOT NULL DEFAULT '',
    admin         BOOLEAN     NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ,
    revoked_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_passkeys_presence ON passkeys (presence_id);

-- One pending WebAuthn ceremony (registration or login). Taken once.
CREATE TABLE IF NOT EXISTS webauthn_ceremonies (
    id          UUID        PRIMARY KEY,
    kind        TEXT        NOT NULL,
    session     JSONB       NOT NULL,
    invite_id   UUID        REFERENCES invites(id) ON DELETE CASCADE,
    user_handle BYTEA,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- invites.listener_id, device_tokens.listener_id and device_tokens.passkey_id
-- are added by addColumns (catalog.go) only when missing: an ALTER TABLE
-- takes an exclusive lock even when the column exists, and with a foreign
-- key it also locks the referenced table on every boot.
