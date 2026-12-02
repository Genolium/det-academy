"""Exports anonymized training records from PostgreSQL for consented users.

Uses the same research-consent gate (`calibration_consents.revoked_at IS NULL`)
as the calibration pipeline so unconsented learner logs never enter training datasets.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlparse

SQL_QUERY = """
SELECT json_agg(row_to_json(t)) FROM (
    SELECT
        rl.user_id::text AS raw_user_id,
        rl.id::text AS log_id,
        rl.mode,
        rl.algorithm_version,
        rl.features_summary,
        rl.recommended_items,
        ro.question_id,
        ro.is_correct,
        ro.score,
        ro.completed_at
    FROM recommendation_logs rl
    INNER JOIN calibration_consents cc
        ON cc.user_id = rl.user_id AND cc.revoked_at IS NULL
    INNER JOIN recommendation_outcomes ro
        ON ro.recommendation_log_id = rl.id
    ORDER BY rl.created_at DESC
    LIMIT 10000
) t;
"""


def anonymize_id(raw_id: str, salt: str) -> str:
    return hashlib.sha256(f"{salt}:{raw_id}".encode("utf-8")).hexdigest()[:16]


def _psql_env_from_url(db_url: str) -> dict[str, str]:
    parsed = urlparse(db_url)
    if parsed.scheme not in ("postgres", "postgresql"):
        raise ValueError("DATABASE_URL must use postgres:// or postgresql:// scheme")
    if not parsed.hostname or not parsed.path or parsed.path == "/":
        raise ValueError("DATABASE_URL must include host and database name")

    env = dict(os.environ)
    env["PGHOST"] = parsed.hostname
    if parsed.port:
        env["PGPORT"] = str(parsed.port)
    env["PGDATABASE"] = unquote(parsed.path.lstrip("/"))
    if parsed.username is not None:
        env["PGUSER"] = unquote(parsed.username)
    if parsed.password is not None:
        env["PGPASSWORD"] = unquote(parsed.password)
    qs = parse_qs(parsed.query)
    if "sslmode" in qs and qs["sslmode"]:
        env["PGSSLMODE"] = qs["sslmode"][0]
    env["PGCLIENTENCODING"] = "UTF8"
    env["PGOPTIONS"] = "-c statement_timeout=30000"
    return env


def main() -> None:
    parser = argparse.ArgumentParser(description="Export consented recommender outcomes from PostgreSQL")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()

    salt = os.environ.get("EXPORT_ANON_SALT", "").strip()
    if len(salt) < 16:
        print("EXPORT_ANON_SALT environment variable (>= 16 chars) is required", file=sys.stderr)
        sys.exit(1)

    db_url = os.environ.get("DATABASE_URL", "").strip()
    if not db_url:
        print("DATABASE_URL is required", file=sys.stderr)
        sys.exit(1)

    try:
        psql_env = _psql_env_from_url(db_url)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)

    try:
        res = subprocess.run(
            ["psql", "-X", "-v", "ON_ERROR_STOP=1", "-tA", "-c", SQL_QUERY],
            capture_output=True,
            text=True,
            encoding="utf-8",
            env=psql_env,
            timeout=60,
            check=False,
        )
    except subprocess.TimeoutExpired:
        print("psql export timed out after 60s", file=sys.stderr)
        sys.exit(1)

    if res.returncode != 0:
        print(res.stderr.strip() or "psql query failed", file=sys.stderr)
        sys.exit(res.returncode)

    raw = res.stdout.strip()
    try:
        rows = json.loads(raw) if raw and raw != "null" else []
    except json.JSONDecodeError as exc:
        print(f"invalid JSON from psql: {exc}", file=sys.stderr)
        sys.exit(1)
    if not isinstance(rows, list):
        print("unexpected non-list JSON payload from psql", file=sys.stderr)
        sys.exit(1)

    anonymized = []
    for row in rows:
        uid = row.pop("raw_user_id", "")
        row["anon_user_id"] = anonymize_id(str(uid), salt)
        anonymized.append(row)

    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(anonymized, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"exported {len(anonymized)} consented recommendation outcome rows to {args.output}")


if __name__ == "__main__":
    main()
