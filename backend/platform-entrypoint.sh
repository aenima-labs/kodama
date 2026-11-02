#!/bin/bash
# kodama-platform container entrypoint: two processes, one container.
#
#   /platform        catalog API, Google OAuth, eval-job launcher. Listens on
#                    :8090, runs as root (it writes the GCS FUSE /memoromes
#                    mount) and is the only process that sees the secrets.
#   node server.js   the operator desk. Listens on $PORT (Cloud Run's only
#                    exposed port), runs as `node` with a scrubbed environment,
#                    and proxies /v1 /auth /health /ready to the Go process.
#
# If either process exits the other is stopped and the container exits, so
# Cloud Run replaces the instance instead of serving half a desk.
set -u

signalled=0

/platform &
platform_pid=$!

setpriv --reuid=node --regid=node --init-groups \
  env -i \
    PATH="$PATH" \
    HOME=/home/node \
    NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    HOSTNAME=0.0.0.0 \
    PORT="${PORT:-3000}" \
    BACKEND_URL="${BACKEND_URL:-http://127.0.0.1:8090}" \
  node /app/server.js &
desk_pid=$!

stop_children() {
  kill -TERM "$platform_pid" "$desk_pid" 2>/dev/null
}
on_signal() {
  signalled=1
  stop_children
}
trap on_signal TERM INT

wait -n
status=$?
stop_children
wait

if [ "$signalled" = 1 ]; then
  # Asked to stop (Cloud Run SIGTERM), not a crash.
  exit 0
fi
[ "$status" -eq 0 ] && status=1
exit "$status"
