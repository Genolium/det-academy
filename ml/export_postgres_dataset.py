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


def main() -> None:
    parser = argparse.ArgumentParser(description="Export consented recommender outcomes from PostgreSQL")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--salt", default=os.environ.get("EXPORT_ANON_SALT", "det-academy-recommender"))
    args = parser.parse_args()

    db_url = os.environ.get("DATABASE_URL", "").strip()
    if not db_url:
        print("DATABASE_URL is required", file=sys.stderr)
        sys.exit(1)

    res = subprocess.run(
        ["psql", db_url, "-tAc", SQL_QUERY],
        capture_output=True,
        text=True,
        check=False,
    )
    if res.returncode != 0:
        print(res.stderr.strip() or "psql query failed", file=sys.stderr)
        sys.exit(res.returncode)

    raw = res.stdout.strip()
    rows = json.loads(raw) if raw and raw != "null" else []
    anonymized = []
    for row in rows:
        uid = row.pop("raw_user_id", "")
        row["anon_user_id"] = anonymize_id(uid, args.salt)
        anonymized.append(row)

    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(anonymized, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"exported {len(anonymized)} consented recommendation outcome rows to {args.output}")


if __name__ == "__main__":
    main()
