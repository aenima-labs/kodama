#!/bin/sh
# Litestream-managed entrypoint.
#
# On boot (hosted):
#   1. Claim the database (`kodama handoff claim`, internal/handoff): wait
#      until the instance that owned it has stopped writing, so the restore
#      below includes its last writes. Exit if a newer revision owns it.
#   2. Restore the SQLite DB from GCS if a replica exists, heartbeating the
#      claim meanwhile so this instance does not look dead.
#   3. Run Litestream in replicate mode with kodama as its child.
#   4. When Litestream exits (after its final sync), mark the database
#      released so the next instance need not wait.
#
# If LITESTREAM_GCS_BUCKET is unset (e.g. local docker-compose), run kodama
# directly without Litestream.

set -eu

if [ -z "${LITESTREAM_GCS_BUCKET:-}" ]; then
    echo "LITESTREAM_GCS_BUCKET not set — running kodama without Litestream replication"
    exec /kodama
fi

DB_PATH="${KODAMA_DATABASE__PATH:-/data/kodama.db}"

KODAMA_INSTANCE_ID="$(/kodama handoff new-id)"
export KODAMA_INSTANCE_ID
echo "Instance ${KODAMA_INSTANCE_ID} (revision ${K_REVISION:-unknown}) claiming the database..."
if ! /kodama handoff claim; then
    echo "Could not claim the database; not starting." >&2
    exit 1
fi

/kodama handoff hold &
HOLD_PID=$!

echo "Restoring database from gs://${LITESTREAM_GCS_BUCKET}/db (if replica exists)..."
# -if-replica-exists already covers the first boot. Any other failure must
# stop the container: starting on an empty database would replicate that
# empty database over the real one. A failing container fails Cloud Run's
# startup probe, so a deploy keeps the old revision serving.
if ! litestream restore -if-replica-exists -config /etc/litestream.yml "${DB_PATH}"; then
    echo "Database restore failed; refusing to start on an empty database." >&2
    kill "$HOLD_PID" 2>/dev/null || true
    exit 1
fi
kill "$HOLD_PID" 2>/dev/null || true
wait "$HOLD_PID" 2>/dev/null || true

echo "Starting Litestream replication and kodama..."
# Not exec: this shell stays PID 1 to release the database after Litestream's
# final sync. It forwards SIGTERM/SIGINT, which a shell does not do itself.
set +e
litestream replicate -config /etc/litestream.yml -exec "/kodama" &
LS_PID=$!

# Cloud Run kills the container 10 s after SIGTERM. Litestream's final sync
# and the release below must fit in that, so kodama gets 7 s to stop and is
# then killed; Litestream syncs either way. Without a release, a fenced
# instance waits for this one's heartbeat to go stale (kodama#271).
KODAMA_STOP_GRACE="${KODAMA_STOP_GRACE:-7}"
stop_kodama_later() {
    sleep "$KODAMA_STOP_GRACE"
    if pkill -KILL -P "$LS_PID" 2>/dev/null; then
        echo "kodama still running ${KODAMA_STOP_GRACE}s after SIGTERM; killed it so Litestream can sync and release" >&2
    fi
}
trap 'kill -TERM "$LS_PID" 2>/dev/null; stop_kodama_later &' TERM INT
wait "$LS_PID"
STATUS=$?
# A trapped signal interrupts `wait`; wait again for Litestream to finish.
while kill -0 "$LS_PID" 2>/dev/null; do
    wait "$LS_PID"
    STATUS=$?
done

/kodama handoff release
exit "$STATUS"
