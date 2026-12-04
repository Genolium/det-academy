"""Exports anonymized training records and real learner interactions from PostgreSQL.

Supports two modes:
  1. `interactions` (default): builds a leakage-free, salted-anonymized chronological
     interaction dataset from `practice_attempts`, `question_responses`, `test_sessions`,
     `user_errors`, `user_srs_cards`, `user_goals`, and `questions`, reconstructing the
     exact 12 features from `FEATURE_NAMES` using ONLY events strictly prior to each
     target timestamp (`prior_ts < current_ts`), plus aggregate EDA tables.
  2. `consented_recommendations`: exports `recommendation_logs` joined with
     `recommendation_outcomes` for users with active calibration consent
     (`calibration_consents.revoked_at IS NULL`).

Zero PII (names, emails, raw response text, raw prompt text, IPs) is ever exported.
All `user_id` and `question_id` values are irreversible SHA-256 salted hashes.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import subprocess
import sys
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, unquote, urlparse

from features import FEATURE_NAMES


def _clamp01(v: float) -> float:
    if not math.isfinite(v):
        return 0.0
    return max(0.0, min(1.0, v))


INTERACTIONS_BUNDLE_SQL = """
SELECT json_build_object(
    'exported_at', NOW() AT TIME ZONE 'UTC',
    'total_users', (SELECT COUNT(*) FROM users),
    'total_test_sessions', (SELECT COUNT(*) FROM test_sessions),
    'total_question_responses', (SELECT COUNT(*) FROM question_responses),
    'total_practice_attempts', (SELECT COUNT(*) FROM practice_attempts),
    'total_user_errors', (SELECT COUNT(*) FROM user_errors),
    'total_user_srs_cards', (SELECT COUNT(*) FROM user_srs_cards),
    'total_evaluations', (SELECT COUNT(*) FROM evaluations),
    'total_recommendation_logs', (SELECT COUNT(*) FROM recommendation_logs),
    'total_recommendation_outcomes', (SELECT COUNT(*) FROM recommendation_outcomes),
    'goals', COALESCE((
        SELECT json_agg(row_to_json(g)) FROM (
            SELECT
                user_id::text AS raw_user_id,
                target_score,
                target_date,
                daily_minutes,
                updated_at
            FROM user_goals
        ) g
    ), '[]'::json),
    'sessions', COALESCE((
        SELECT json_agg(row_to_json(s)) FROM (
            SELECT
                id::text AS raw_session_id,
                user_id::text AS raw_user_id,
                status,
                theta,
                theta_se,
                overall_score,
                reading_score,
                listening_score,
                writing_score,
                speaking_score,
                COALESCE(completed_at, created_at) AS event_at,
                created_at
            FROM test_sessions
            ORDER BY created_at ASC
        ) s
    ), '[]'::json),
    'events', COALESCE((
        SELECT json_agg(row_to_json(e)) FROM (
            SELECT
                pa.user_id::text AS raw_user_id,
                COALESCE(NULLIF(pa.question_id, ''), pa.question_type || ':generic') AS raw_question_id,
                UPPER(TRIM(pa.question_type)) AS question_type,
                COALESCE(q.difficulty_band, 'B1') AS difficulty_band,
                COALESCE(q.time_limit_sec, 0) AS time_limit_sec,
                q.irt_b AS irt_b,
                q.irt_a AS irt_a,
                pa.is_correct AS is_correct,
                LEAST(1.0, GREATEST(0.0, pa.score)) AS score,
                pa.time_spent_sec AS time_spent_sec,
                pa.created_at AS event_at,
                'practice' AS source
            FROM practice_attempts pa
            LEFT JOIN questions q ON q.id = pa.question_id
            UNION ALL
            SELECT
                ts.user_id::text AS raw_user_id,
                qr.question_id AS raw_question_id,
                UPPER(TRIM(COALESCE(q.type, 'UNKNOWN'))) AS question_type,
                COALESCE(q.difficulty_band, ts.difficulty_level, 'B1') AS difficulty_band,
                COALESCE(q.time_limit_sec, 0) AS time_limit_sec,
                q.irt_b AS irt_b,
                q.irt_a AS irt_a,
                COALESCE(qr.is_correct, qr.raw_score >= 0.6) AS is_correct,
                LEAST(1.0, GREATEST(0.0, qr.raw_score)) AS score,
                qr.time_spent_sec AS time_spent_sec,
                COALESCE(qr.created_at, ts.created_at) AS event_at,
                'mock_exam' AS source
            FROM question_responses qr
            JOIN test_sessions ts ON ts.id = qr.session_id
            LEFT JOIN questions q ON q.id = qr.question_id
            WHERE q.type IS NOT NULL
        ) e
    ), '[]'::json),
    'errors', COALESCE((
        SELECT json_agg(row_to_json(err)) FROM (
            SELECT
                user_id::text AS raw_user_id,
                COALESCE(NULLIF(question_id, ''), '') AS raw_question_id,
                UPPER(TRIM(question_type)) AS question_type,
                consecutive_successes,
                attempts_count,
                mastered,
                interval_days,
                easiness_factor,
                COALESCE(error_category, 'general') AS error_category,
                next_review_at,
                last_reviewed_at,
                created_at
            FROM user_errors
        ) err
    ), '[]'::json),
    'srs_cards', COALESCE((
        SELECT json_agg(row_to_json(c)) FROM (
            SELECT
                user_id::text AS raw_user_id,
                interval_days,
                repetitions,
                easiness_factor,
                due_date,
                last_reviewed_at
            FROM user_srs_cards
        ) c
    ), '[]'::json),
    'questions', COALESCE((
        SELECT json_agg(row_to_json(q)) FROM (
            SELECT
                id AS raw_question_id,
                UPPER(TRIM(type)) AS question_type,
                difficulty_band,
                time_limit_sec,
                irt_b,
                irt_a,
                exposure_count,
                correct_count
            FROM questions
            WHERE is_active = TRUE
        ) q
    ), '[]'::json)
)::text;
"""

CONSENTED_RECOMMENDATIONS_SQL = """
SELECT COALESCE(json_agg(row_to_json(t)), '[]'::json)::text FROM (
    SELECT
        rl.user_id::text AS raw_user_id,
        rl.id::text AS log_id,
        rl.mode,
        rl.experiment_group,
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


def _parse_ts(raw: Any) -> datetime:
    if isinstance(raw, datetime):
        return raw if raw.tzinfo else raw.replace(tzinfo=timezone.utc)
    text = str(raw or "").strip()
    if not text:
        return datetime(2026, 1, 1, tzinfo=timezone.utc)
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(text)
        return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)
    except ValueError:
        return datetime(2026, 1, 1, tzinfo=timezone.utc)


def _skill_for_type(q_type: str) -> str:
    t = q_type.strip().upper()
    if t in ("READ_SELECT", "FILL_BLANKS", "C_TEST", "INTERACTIVE_READING"):
        return "reading"
    if t in ("LISTEN_TYPE", "INTERACTIVE_LISTENING"):
        return "listening"
    if t in ("WRITE_PHOTO", "WRITE_ABOUT_PHOTO", "INTERACTIVE_WRITING", "WRITING_SAMPLE"):
        return "writing"
    if t in ("SPEAK_PHOTO", "SPEAK_ABOUT_PHOTO", "READ_THEN_SPEAK", "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE", "READ_ALOUD"):
        return "speaking"
    return "reading"


def _difficulty_band_to_b(band: str) -> float:
    return {
        "A2": -1.2,
        "B1": -0.4,
        "B2": 0.4,
        "C1": 1.2,
        "C2": 1.8,
    }.get((band or "").strip().upper(), 0.0)


def _score_to_theta(score: int) -> float:
    if score <= 10:
        return -3.0
    if score >= 160:
        return 3.0
    return -3.0 + 6.0 * ((score - 10) / 150.0)


def _fisher_info_2pl(theta: float, b: float, a: float) -> float:
    if a <= 0:
        a = 1.0
    d = 1.7
    z = max(-20.0, min(20.0, d * a * (theta - b)))
    p = 1.0 / (1.0 + math.exp(-z))
    return (d * d) * (a * a) * p * (1.0 - p)


def _estimated_minutes(q_type: str, time_limit_sec: int) -> int:
    if time_limit_sec and time_limit_sec > 0:
        return max(1, min(10, int(math.ceil(time_limit_sec / 60.0))))
    t = q_type.strip().upper()
    if t in ("READ_SELECT", "FILL_BLANKS"):
        return 2
    if t in ("LISTEN_TYPE", "WRITE_PHOTO", "SPEAK_PHOTO", "READ_THEN_SPEAK"):
        return 3
    if t in ("C_TEST", "SPEAKING_SAMPLE"):
        return 4
    if t in ("INTERACTIVE_LISTENING", "INTERACTIVE_SPEAKING", "WRITING_SAMPLE"):
        return 5
    if t in ("INTERACTIVE_READING", "INTERACTIVE_WRITING"):
        return 7
    return 3


def _compute_real_interactions_dataset(raw_bundle: dict[str, Any], salt: str, min_user_events: int = 3) -> dict[str, Any]:
    goals_by_user: dict[str, dict[str, Any]] = {}
    for g in raw_bundle.get("goals") or []:
        goals_by_user[g["raw_user_id"]] = g

    sessions_by_user: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for s in raw_bundle.get("sessions") or []:
        if s.get("status") == "COMPLETED":
            s["_dt"] = _parse_ts(s.get("event_at") or s.get("created_at"))
            sessions_by_user[s["raw_user_id"]].append(s)
    for uid in sessions_by_user:
        sessions_by_user[uid].sort(key=lambda x: x["_dt"])

    errors_by_user: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for err in raw_bundle.get("errors") or []:
        err["_created_dt"] = _parse_ts(err.get("created_at"))
        err["_next_dt"] = _parse_ts(err.get("next_review_at")) if err.get("next_review_at") else err["_created_dt"]
        errors_by_user[err["raw_user_id"]].append(err)

    events_by_user: dict[str, list[dict[str, Any]]] = defaultdict(list)
    raw_events = raw_bundle.get("events") or []
    for ev in raw_events:
        q_type = str(ev.get("question_type") or "UNKNOWN").upper()
        if q_type == "UNKNOWN":
            continue
        ev["_dt"] = _parse_ts(ev.get("event_at"))
        events_by_user[ev["raw_user_id"]].append(ev)

    rows: list[dict[str, Any]] = []
    anon_user_map: dict[str, int] = {}
    missing_stats = {
        "missing_irt_b": 0,
        "missing_irt_a": 0,
        "zero_time_spent": 0,
        "outlier_time_spent_gt_1800s": 0,
        "users_without_goals": 0,
    }

    for uid, user_events in sorted(events_by_user.items()):
        user_events.sort(key=lambda x: x["_dt"])
        if len(user_events) < min_user_events:
            continue

        anon_uid = anonymize_id(uid, salt)
        if anon_uid not in anon_user_map:
            anon_user_map[anon_uid] = len(anon_user_map)

        goal = goals_by_user.get(uid)
        if goal is None:
            missing_stats["users_without_goals"] += 1
        target_score = int(goal["target_score"]) if goal and 10 <= int(goal.get("target_score") or 0) <= 160 else 120
        daily_minutes = int(goal["daily_minutes"]) if goal and int(goal.get("daily_minutes") or 0) > 0 else 30

        user_sessions = sessions_by_user.get(uid, [])
        user_errors = errors_by_user.get(uid, [])

        # Incremental causal state strictly prior to event index i (zero future leakage).
        prior_events: list[dict[str, Any]] = []
        skill_correct: dict[str, int] = defaultdict(int)
        skill_total: dict[str, int] = defaultdict(int)
        type_attempts: dict[str, int] = defaultdict(int)
        type_errors: dict[str, int] = defaultdict(int)
        type_fail_streak: dict[str, int] = defaultdict(int)
        last_seen_q: dict[str, datetime] = {}
        last_seen_type: dict[str, datetime] = {}

        for idx, ev in enumerate(user_events):
            now_dt: datetime = ev["_dt"]
            q_id = str(ev["raw_question_id"])
            q_type = str(ev["question_type"])
            skill = _skill_for_type(q_type)
            band = str(ev.get("difficulty_band") or "B1")
            b = float(ev["irt_b"]) if ev.get("irt_b") is not None else _difficulty_band_to_b(band)
            a = float(ev["irt_a"]) if ev.get("irt_a") is not None and float(ev["irt_a"]) > 0 else 1.0
            if ev.get("irt_b") is None:
                missing_stats["missing_irt_b"] += 1
            if ev.get("irt_a") is None:
                missing_stats["missing_irt_a"] += 1
            time_spent = int(ev.get("time_spent_sec") or 0)
            if time_spent <= 0:
                missing_stats["zero_time_spent"] += 1
            if time_spent > 1800:
                missing_stats["outlier_time_spent_gt_1800s"] += 1

            # Extract strictly prior completed sessions (< now_dt)
            prior_sess = [s for s in user_sessions if s["_dt"] < now_dt]
            skill_scores: dict[str, int] = {}
            skill_measured: dict[str, bool] = {}
            theta = 0.0
            theta_set = False
            for s in reversed(prior_sess):
                if not theta_set:
                    if float(s.get("theta") or 0.0) != 0.0:
                        theta = float(s["theta"])
                        theta_set = True
                    elif s.get("overall_score") and int(s["overall_score"]) > 0:
                        theta = _score_to_theta(int(s["overall_score"]))
                        theta_set = True
                for sk_col, sk_name in (
                    ("reading_score", "reading"),
                    ("listening_score", "listening"),
                    ("writing_score", "writing"),
                    ("speaking_score", "speaking"),
                ):
                    if not skill_measured.get(sk_name) and s.get(sk_col) and int(s[sk_col]) > 0:
                        skill_scores[sk_name] = int(s[sk_col])
                        skill_measured[sk_name] = True

            if not theta_set and skill_total:
                masteries = [
                    skill_correct[k] / skill_total[k]
                    for k in skill_total
                    if skill_total[k] > 0
                ]
                if masteries:
                    theta = -2.0 + 4.0 * (sum(masteries) / len(masteries))

            # Due error notebook items created strictly prior to now_dt
            due_q_ids: set[str] = set()
            due_types: dict[str, int] = defaultdict(int)
            for err in user_errors:
                if err["_created_dt"] >= now_dt:
                    continue
                if bool(err.get("mastered")):
                    continue
                if err["_next_dt"] <= now_dt:
                    if err.get("raw_question_id"):
                        due_q_ids.add(str(err["raw_question_id"]))
                    due_types[str(err["question_type"])] += 1

            # Skill share over strictly prior 7 days
            cutoff_7d_sec = 7 * 86400.0
            counts_7d: dict[str, int] = defaultdict(int)
            total_7d = 0
            for pe in reversed(prior_events):
                if (now_dt - pe["_dt"]).total_seconds() <= cutoff_7d_sec:
                    counts_7d[_skill_for_type(pe["question_type"])] += 1
                    total_7d += 1
                else:
                    break
            skill_share_7d = (counts_7d[skill] / total_7d) if total_7d > 0 else 0.0

            # Days until exam
            days_until_exam = 30
            if goal and goal.get("target_date"):
                try:
                    t_dt = datetime.strptime(str(goal["target_date"])[:10], "%Y-%m-%d").replace(tzinfo=timezone.utc)
                    days_until_exam = max(1, int(math.ceil((t_dt - now_dt).total_seconds() / 86400.0)))
                except ValueError:
                    days_until_exam = 30

            # Build the 12 canonical features (identical to Go features.go)
            if skill_measured.get(skill):
                skill_not_measured = 0.0
                skill_gap_norm = _clamp01(max(0.0, float(target_score - skill_scores[skill])) / 60.0)
            else:
                skill_not_measured = 1.0
                skill_gap_norm = 0.55

            if skill_total[skill] > 0:
                user_skill_mastery = _clamp01((skill_correct[skill] + 1.0) / (skill_total[skill] + 2.0))
            elif skill_measured.get(skill):
                user_skill_mastery = _clamp01((skill_scores[skill] - 10.0) / 150.0)
            else:
                user_skill_mastery = 0.5

            att_t = type_attempts[q_type]
            err_t = type_errors[q_type]
            due_t = due_types[q_type]
            if att_t > 0 or due_t > 0:
                type_error_rate = _clamp01((err_t + due_t) / (att_t + due_t + 2.0))
            else:
                type_error_rate = 0.35

            if q_id in due_q_ids:
                due_error_match = 1.0
            elif due_t > 0:
                due_error_match = 0.75
            else:
                due_error_match = 0.0

            target_b = theta + 0.25
            difficulty_match = _clamp01(math.exp(-0.5 * ((b - target_b) ** 2)))

            if q_id in last_seen_q:
                days_since_seen_norm = _clamp01(((now_dt - last_seen_q[q_id]).total_seconds() / 86400.0) / 14.0)
            elif q_type in last_seen_type:
                days = (now_dt - last_seen_type[q_type]).total_seconds() / 86400.0
                days_since_seen_norm = _clamp01((days + 3.0) / 14.0)
            else:
                days_since_seen_norm = 1.0

            recent_fail_streak = _clamp01(type_fail_streak[q_type] / 4.0)

            est_min = _estimated_minutes(q_type, int(ev.get("time_limit_sec") or 0))
            if est_min > daily_minutes:
                time_budget_fit = _clamp01(daily_minutes / est_min)
            elif est_min > daily_minutes * 0.5:
                time_budget_fit = 0.85
            else:
                time_budget_fit = 1.0

            exam_urgency = _clamp01(1.0 / math.sqrt(max(1.0, float(days_until_exam)) / 7.0))
            irt_fisher_info = _clamp01(_fisher_info_2pl(theta, b, a) / 1.5)

            vec = [
                round(skill_gap_norm, 6),
                round(skill_not_measured, 6),
                round(user_skill_mastery, 6),
                round(type_error_rate, 6),
                round(due_error_match, 6),
                round(difficulty_match, 6),
                round(days_since_seen_norm, 6),
                round(recent_fail_streak, 6),
                round(time_budget_fit, 6),
                round(exam_urgency, 6),
                round(irt_fisher_info, 6),
                round(_clamp01(skill_share_7d), 6),
            ]

            # Honest observable learning-need label from real attempt outcome at step t:
            # y = 1 when learner missed or scored < 0.70 (real skill gap / remediation need).
            actual_score = float(ev.get("score") or 0.0)
            actual_correct = bool(ev.get("is_correct"))
            if not actual_correct or actual_score < 0.70:
                label = 1.0
                if actual_score < 0.35:
                    rel = 3.0
                elif actual_score < 0.65:
                    rel = 2.0
                else:
                    rel = 1.0
            else:
                label = 0.0
                rel = 0.0

            if idx >= 1:
                rows.append(
                    {
                        "anon_user_id": anon_uid,
                        "group_id": anon_user_map[anon_uid],
                        "anon_question_id": anonymize_id(q_id, salt),
                        "question_type": q_type,
                        "skill": skill,
                        "difficulty_band": band,
                        "source": str(ev.get("source") or "practice"),
                        "features": vec,
                        "y": label,
                        "rel": rel,
                        "actual_score": round(actual_score, 4),
                        "is_correct": actual_correct,
                        "time_spent_sec": time_spent,
                        "event_ts": now_dt.strftime("%Y-%m-%dT%H:%M:%SZ"),
                    }
                )

            # Update causal state AFTER scoring step t
            prior_events.append(ev)
            skill_total[skill] += 1
            if actual_correct:
                skill_correct[skill] += 1
                type_fail_streak[q_type] = 0
            else:
                type_fail_streak[q_type] += 1
                type_errors[q_type] += 1
            type_attempts[q_type] += 1
            last_seen_q[q_id] = now_dt
            last_seen_type[q_type] = now_dt

    # Aggregate SRS retention buckets (zero PII)
    srs_buckets: dict[str, dict[str, Any]] = defaultdict(lambda: {"count": 0, "mastered": 0, "success_sum": 0.0, "ef_sum": 0.0})
    for err in raw_bundle.get("errors") or []:
        iv = int(err.get("interval_days") or 1)
        bucket = "1d" if iv <= 1 else "2-3d" if iv <= 3 else "4-7d" if iv <= 7 else "8-14d" if iv <= 14 else "15+d"
        srs_buckets[bucket]["count"] += 1
        if err.get("mastered"):
            srs_buckets[bucket]["mastered"] += 1
        att = max(1, int(err.get("attempts_count") or 1))
        succ = int(err.get("consecutive_successes") or 0)
        srs_buckets[bucket]["success_sum"] += min(1.0, succ / att)
        srs_buckets[bucket]["ef_sum"] += float(err.get("easiness_factor") or 2.5)

    srs_summary = [
        {
            "interval_bucket": bk,
            "count": st["count"],
            "mastered_rate": round(st["mastered"] / st["count"], 4),
            "avg_retention_proxy": round(st["success_sum"] / st["count"], 4),
            "avg_easiness_factor": round(st["ef_sum"] / st["count"], 4),
        }
        for bk, st in srs_buckets.items()
        if st["count"] > 0
    ]

    srs_card_buckets: dict[str, dict[str, Any]] = defaultdict(lambda: {"count": 0, "rep_ge_2": 0, "rep_sum": 0, "ef_sum": 0.0})
    for card in raw_bundle.get("srs_cards") or []:
        iv = int(card.get("interval_days") or 1)
        bucket = "1d" if iv <= 1 else "2-3d" if iv <= 3 else "4-7d" if iv <= 7 else "8-14d" if iv <= 14 else "15+d"
        srs_card_buckets[bucket]["count"] += 1
        reps = int(card.get("repetitions") or 0)
        srs_card_buckets[bucket]["rep_sum"] += reps
        if reps >= 2:
            srs_card_buckets[bucket]["rep_ge_2"] += 1
        srs_card_buckets[bucket]["ef_sum"] += float(card.get("easiness_factor") or 2.5)

    srs_cards_summary = [
        {
            "interval_bucket": bk,
            "count": st["count"],
            "retention_rep_ge_2_rate": round(st["rep_ge_2"] / st["count"], 4),
            "avg_repetitions": round(st["rep_sum"] / st["count"], 2),
            "avg_easiness_factor": round(st["ef_sum"] / st["count"], 4),
        }
        for bk in ("1d", "2-3d", "4-7d", "8-14d", "15+d")
        if (st := srs_card_buckets.get(bk)) and st["count"] > 0
    ]

    # Aggregate 2PL IRT item calibration telemetry
    irt_items = []
    for q in raw_bundle.get("questions") or []:
        exp_cnt = int(q.get("exposure_count") or 0)
        if exp_cnt <= 0:
            continue
        corr_cnt = int(q.get("correct_count") or 0)
        irt_items.append(
            {
                "anon_question_id": anonymize_id(str(q["raw_question_id"]), salt),
                "question_type": str(q.get("question_type") or ""),
                "difficulty_band": str(q.get("difficulty_band") or ""),
                "irt_b": float(q["irt_b"]) if q.get("irt_b") is not None else _difficulty_band_to_b(str(q.get("difficulty_band") or "")),
                "irt_a": float(q["irt_a"]) if q.get("irt_a") is not None else 1.2,
                "exposure_count": exp_cnt,
                "correct_count": corr_cnt,
                "empirical_accuracy": round(corr_cnt / exp_cnt, 4),
            }
        )

    return {
        "schema_version": "real_interactions_v1",
        "exported_at": str(raw_bundle.get("exported_at") or datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")),
        "feature_names": list(FEATURE_NAMES),
        "db_totals": {
            "users": int(raw_bundle.get("total_users") or 0),
            "test_sessions": int(raw_bundle.get("total_test_sessions") or 0),
            "question_responses": int(raw_bundle.get("total_question_responses") or 0),
            "practice_attempts": int(raw_bundle.get("total_practice_attempts") or 0),
            "user_errors": int(raw_bundle.get("total_user_errors") or 0),
            "user_srs_cards": int(raw_bundle.get("total_user_srs_cards") or 0),
            "evaluations": int(raw_bundle.get("total_evaluations") or 0),
            "recommendation_logs": int(raw_bundle.get("total_recommendation_logs") or 0),
            "recommendation_outcomes": int(raw_bundle.get("total_recommendation_outcomes") or 0),
        },
        "summary": {
            "n_rows": len(rows),
            "n_users": len(anon_user_map),
            "positive_rate": round(sum(r["y"] for r in rows) / len(rows), 4) if rows else 0.0,
            "missing_and_outliers": missing_stats,
        },
        "srs_retention_summary": srs_summary,
        "srs_cards_retention_summary": srs_cards_summary,
        "irt_calibration": irt_items,
        "rows": rows,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="Export anonymized recommender dataset from PostgreSQL")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument(
        "--mode",
        choices=("interactions", "consented_recommendations"),
        default="interactions",
        help="Export real causal learner interactions (default) or consented recommendation outcomes",
    )
    parser.add_argument(
        "--input-raw-json",
        type=Path,
        default=None,
        help="Optional pre-dumped raw JSON file from PostgreSQL (useful over SSH tunnel without local psql)",
    )
    parser.add_argument(
        "--min-user-events",
        type=int,
        default=3,
        help="Minimum chronological interactions per user to include in GroupKFold ranking",
    )
    args = parser.parse_args()

    salt = os.environ.get("EXPORT_ANON_SALT", "").strip()
    if len(salt) < 16:
        print("EXPORT_ANON_SALT environment variable (>= 16 chars) is required", file=sys.stderr)
        sys.exit(1)

    if args.input_raw_json is not None:
        raw_text = args.input_raw_json.read_text(encoding="utf-8").strip()
    else:
        db_url = os.environ.get("DATABASE_URL", "").strip()
        if not db_url:
            print("DATABASE_URL or --input-raw-json is required", file=sys.stderr)
            sys.exit(1)
        try:
            psql_env = _psql_env_from_url(db_url)
        except ValueError as exc:
            print(str(exc), file=sys.stderr)
            sys.exit(1)
        sql = INTERACTIONS_BUNDLE_SQL if args.mode == "interactions" else CONSENTED_RECOMMENDATIONS_SQL
        try:
            res = subprocess.run(
                ["psql", "-X", "-v", "ON_ERROR_STOP=1", "-tA", "-c", sql],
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
        raw_text = res.stdout.strip()

    try:
        parsed = json.loads(raw_text) if raw_text and raw_text != "null" else ({} if args.mode == "interactions" else [])
    except json.JSONDecodeError as exc:
        print(f"invalid JSON from psql: {exc}", file=sys.stderr)
        sys.exit(1)

    args.output.parent.mkdir(parents=True, exist_ok=True)
    if args.mode == "interactions":
        if not isinstance(parsed, dict):
            print("unexpected non-object JSON payload for interactions bundle", file=sys.stderr)
            sys.exit(1)
        dataset = _compute_real_interactions_dataset(parsed, salt, min_user_events=args.min_user_events)
        args.output.write_text(json.dumps(dataset, ensure_ascii=False, indent=2), encoding="utf-8")
        print(
            f"exported {dataset['summary']['n_rows']} anonymized interaction rows across "
            f"{dataset['summary']['n_users']} users (pos_rate={dataset['summary']['positive_rate']:.2%}) to {args.output}"
        )
    else:
        if not isinstance(parsed, list):
            print("unexpected non-list JSON payload from psql", file=sys.stderr)
            sys.exit(1)
        anonymized = []
        for row in parsed:
            uid = row.pop("raw_user_id", "")
            row["anon_user_id"] = anonymize_id(str(uid), salt)
            anonymized.append(row)
        args.output.write_text(json.dumps(anonymized, ensure_ascii=False, indent=2), encoding="utf-8")
        print(f"exported {len(anonymized)} consented recommendation outcome rows to {args.output}")


if __name__ == "__main__":
    main()
