-- Kodama schema migration 003 — per-profile model settings
--
-- Adds the persisted model-settings document to presences, mirroring the
-- SQLite dev/local path (see internal/data/schema.sql + migrateAddColumns in
-- internal/data/db.go). The backend owns this document — see
-- provider.ProfileSettings — so every client (donor, listener) sees the same
-- resolved STT/Realtime-reasoning/TTS/Thinker settings for a given profile
-- instead of storing them locally per device.

ALTER TABLE presences ADD COLUMN IF NOT EXISTS settings TEXT NOT NULL DEFAULT '';
