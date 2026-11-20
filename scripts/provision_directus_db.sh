#!/usr/bin/env bash
# Create a dedicated non-superuser Postgres role for Directus.
# Reads DIRECTUS_DB_PASSWORD from .env; never prints it.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
if [ ! -f .env ]; then
  echo "provision_directus_db: .env is missing" >&2
  exit 1
fi
set -a
# shellcheck disable=SC1091
. ./.env
set +a

: "${DIRECTUS_DB_PASSWORD:?DIRECTUS_DB_PASSWORD is required}"
db_user="${POSTGRES_USER:-postgres}"
db_name="${POSTGRES_DB:-det_academy}"

docker compose exec -T postgres psql -U "$db_user" -d "$db_name" -v ON_ERROR_STOP=1 -v pw="$DIRECTUS_DB_PASSWORD" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', 'directus', :'pw')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'directus')
\gexec

ALTER ROLE directus WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD :'pw';
SELECT format('GRANT CONNECT, TEMP ON DATABASE %I TO directus', current_database()) \gexec
CREATE SCHEMA IF NOT EXISTS directus AUTHORIZATION directus;
REVOKE CREATE ON SCHEMA public FROM directus;
GRANT USAGE ON SCHEMA public TO directus;
ALTER ROLE directus SET search_path TO directus, public;
DO $$
DECLARE
  tbl record;
  seq record;
BEGIN
  FOR tbl IN
    SELECT schemaname, tablename
    FROM pg_tables
    WHERE schemaname = 'public'
      AND (
        tablename LIKE 'directus\_%' ESCAPE '\'
        OR tablename IN ('theory_lessons', 'institutions', 'ad_banners', 'vocabulary_publication')
      )
  LOOP
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE %I.%I TO directus', tbl.schemaname, tbl.tablename);
  END LOOP;

  FOR seq IN
    SELECT sequence_schema, sequence_name
    FROM information_schema.sequences
    WHERE sequence_schema = 'public'
      AND (
        sequence_name LIKE 'directus\_%' ESCAPE '\'
        OR sequence_name LIKE 'theory\_lessons\_%' ESCAPE '\'
        OR sequence_name LIKE 'institutions\_%' ESCAPE '\'
        OR sequence_name LIKE 'ad\_banners\_%' ESCAPE '\'
        OR sequence_name LIKE 'vocabulary\_publication\_%' ESCAPE '\'
      )
  LOOP
    EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I.%I TO directus', seq.sequence_schema, seq.sequence_name);
  END LOOP;
END
$$;
SQL

echo "directus role is ready (non-superuser)"
