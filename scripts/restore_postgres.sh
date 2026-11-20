#!/usr/bin/env bash
set -euo pipefail

: "${DATABASE_URL:?DATABASE_URL is required}"
DUMP_FILE="${1:?usage: restore_postgres.sh <backup.dump>}"
if [ ! -f "$DUMP_FILE" ]; then
  echo "backup file not found: $DUMP_FILE" >&2
  exit 1
fi

if [ "${CONFIRM_RESTORE:-false}" != "true" ]; then
  echo "Refusing destructive restore without CONFIRM_RESTORE=true" >&2
  exit 2
fi

if command -v pg_restore >/dev/null 2>&1 && [[ "$DATABASE_URL" != *"@postgres:"* ]]; then
  pg_restore --clean --if-exists --no-owner --no-acl --dbname="$DATABASE_URL" "$DUMP_FILE"
elif command -v docker >/dev/null 2>&1 && docker compose ps postgres 2>/dev/null | grep -q "Up\|running"; then
  db_user="$(docker compose exec -T postgres printenv POSTGRES_USER 2>/dev/null | tr -d '\r')"
  db_name="$(docker compose exec -T postgres printenv POSTGRES_DB 2>/dev/null | tr -d '\r')"
  docker compose exec -T postgres pg_restore -U "${db_user:-postgres}" -d "${db_name:-det_academy}" --clean --if-exists --no-owner --no-acl < "$DUMP_FILE"
else
  echo "neither local pg_restore nor running docker compose postgres container found" >&2
  exit 1
fi
echo "restore completed from $DUMP_FILE"
