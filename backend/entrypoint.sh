#!/bin/sh
# Litestream-managed entrypoint.
#
# On boot:
#   1. Restore the SQLite DB from GCS if a replica exists.
#   2. Start Litestream in replicate mode, which exec's kodama as a child
#      process and continuously replicates WAL frames to GCS.
#
# If LITESTREAM_GCS_BUCKET is unset (e.g. local docker-compose), run kodama
# directly without Litestream.

set -eu

if [ -z "${LITESTREAM_GCS_BUCKET:-}" ]; then
    echo "LITESTREAM_GCS_BUCKET not set — running kodama without Litestream replication"
    exec /kodama
fi

DB_PATH="${KODAMA_DATABASE__PATH:-/data/kodama.db}"

echo "Restoring database from gs://${LITESTREAM_GCS_BUCKET}/db (if replica exists)..."
# -if-replica-exists already covers the first boot. Any other failure must
# stop the container: starting on an empty database would replicate that
# empty database over the real one. A failing container fails Cloud Run's
# startup probe, so a deploy keeps the old revision serving.
if ! litestream restore -if-replica-exists -config /etc/litestream.yml "${DB_PATH}"; then
    echo "Database restore failed; refusing to start on an empty database." >&2
    exit 1
fi

echo "Starting Litestream replication and kodama..."
exec litestream replicate -config /etc/litestream.yml -exec "/kodama"
