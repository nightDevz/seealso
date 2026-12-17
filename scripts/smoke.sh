#!/bin/sh
# Builds the app, starts it on an empty database, and runs the browser check
# in web/tests/smoke.mjs against it. Needs the development Postgres
# (docker compose up -d) and Google Chrome.
set -eu
cd "$(dirname "$0")/.."

DB=seealso_smoke
PORT=7481
psql() { docker compose exec -T postgres psql -U seealso -d seealso -q "$@"; }

DATA=$(mktemp -d)
PID=
cleanup() {
  [ -n "$PID" ] && kill "$PID" 2>/dev/null && wait "$PID" 2>/dev/null
  rm -rf "$DATA"
  psql -c "DROP DATABASE IF EXISTS $DB WITH (FORCE)" >/dev/null 2>&1 || true
}
trap cleanup EXIT

psql -c "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB"
[ "${SKIP_BUILD:-}" = 1 ] || (cd web && npm run build >/dev/null)
go build -o "$DATA/seealso" ./cmd/seealso

SEEALSO_ADDR=127.0.0.1:$PORT \
SEEALSO_PUBLIC_URL=http://127.0.0.1:$PORT \
SEEALSO_DEV_LOGIN=true \
SEEALSO_S3_ENDPOINT=http://127.0.0.1:55491 SEEALSO_S3_BUCKET=seealso-smoke \
SEEALSO_S3_ACCESS_KEY=seealso SEEALSO_S3_SECRET_KEY=seealso-dev-only \
SEEALSO_KROKI_URL=http://127.0.0.1:55493 \
SEEALSO_DATA_DIR="$DATA/data" \
SEEALSO_DATABASE_URL="postgres://seealso:seealso-dev-only@127.0.0.1:55490/$DB?sslmode=disable" \
  "$DATA/seealso" >"$DATA/server.log" 2>&1 &
PID=$!

for _ in $(seq 1 50); do
  curl -fsS "http://127.0.0.1:$PORT/api/auth/config" >/dev/null 2>&1 && break
  sleep 0.2
done

status=0
(cd web && SEEALSO_URL=http://127.0.0.1:$PORT node tests/smoke.mjs) || status=$?
if [ "$status" != 0 ]; then
  echo "--- server log ---"
  tail -40 "$DATA/server.log"
fi
exit $status
