package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
)

type AnalyticsRepo struct{ db *sql.DB }

func (s *PostgresStorage) Analytics() repository.AnalyticsRepository {
	return &AnalyticsRepo{db: s.db}
}

func (r *AnalyticsRepo) AnalyticsOverview(ctx context.Context, from, to, now time.Time) (*models.AnalyticsOverview, error) {
	out := &models.AnalyticsOverview{
		From:      from.UTC(),
		To:        to.UTC(),
		Generated: now.UTC(),
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE created_at >= $1 AND created_at < $2)::int
		FROM users WHERE role = 'student'
	`, from, to).Scan(&out.TotalUsers, &out.NewUsers); err != nil {
		return nil, err
	}

	today := now.UTC().Format("2006-01-02")
	week := now.UTC().AddDate(0, 0, -6).Format("2006-01-02")
	month := now.UTC().AddDate(0, 0, -29).Format("2006-01-02")
	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(DISTINCT ua.user_id) FILTER (WHERE ua.activity_date >= $1::date)::int,
			COUNT(DISTINCT ua.user_id) FILTER (WHERE ua.activity_date >= $2::date)::int,
			COUNT(DISTINCT ua.user_id) FILTER (WHERE ua.activity_date >= $3::date)::int
		FROM user_activity ua
		JOIN users u ON u.id = ua.user_id AND u.role = 'student'
		WHERE ua.activity_date >= $3::date
	`, today, week, month).Scan(&out.Active.DAU, &out.Active.WAU, &out.Active.MAU); err != nil {
		return nil, err
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE ts.created_at >= $1 AND ts.created_at < $2)::int,
			COUNT(*) FILTER (WHERE ts.status = 'COMPLETED' AND ts.mode = 'full'
				AND ts.completed_at IS NOT NULL AND ts.completed_at >= $1 AND ts.completed_at < $2)::int
		FROM test_sessions ts
		JOIN users u ON u.id = ts.user_id AND u.role = 'student'
		WHERE (ts.created_at >= $1 AND ts.created_at < $2)
		   OR (ts.completed_at >= $1 AND ts.completed_at < $2)
	`, from, to).Scan(&out.Sessions, &out.CompletedMocks); err != nil {
		return nil, err
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE status = 'COMPLETED')::int,
			COUNT(*) FILTER (WHERE status = 'FAILED')::int,
			COUNT(*) FILTER (WHERE status = 'EMPTY')::int,
			COUNT(*) FILTER (WHERE status = 'INSUFFICIENT')::int,
			COUNT(*) FILTER (WHERE UPPER(question_type) LIKE '%SPEAK%')::int,
			COUNT(*) FILTER (WHERE UPPER(question_type) LIKE '%WRIT%')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'empty_rec')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'too_long')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'auth')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'too_large')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'corrupt')::int,
			COUNT(*) FILTER (WHERE err_bucket = 'other')::int
		FROM (
			SELECT
				e.status,
				e.question_type,
				CASE
					WHEN e.status <> 'FAILED' THEN ''
					WHEN COALESCE(e.last_error, '') ILIKE '%empty recognition%' THEN 'empty_rec'
					WHEN COALESCE(e.last_error, '') ILIKE '%less than 30s%' THEN 'too_long'
					WHEN COALESCE(e.last_error, '') ILIKE '%less than 1 mb%' THEN 'too_large'
					WHEN COALESCE(e.last_error, '') ILIKE '%unauthorized%' OR COALESCE(e.last_error, '') ILIKE '%permissiondenied%' THEN 'auth'
					WHEN COALESCE(e.last_error, '') ILIKE '%ffmpeg%' OR COALESCE(e.last_error, '') ILIKE '%ebml%' OR COALESCE(e.last_error, '') ILIKE '%invalid data%' THEN 'corrupt'
					ELSE 'other'
				END AS err_bucket
			FROM evaluations e
			JOIN test_sessions ts ON ts.id = e.session_id
			JOIN users u ON u.id = ts.user_id AND u.role = 'student'
			WHERE e.created_at >= $1 AND e.created_at < $2
		) scoped
	`, from, to).Scan(
		&out.Evaluations,
		&out.CompletedEvaluations,
		&out.FailedEvaluations,
		&out.EmptyEvaluations,
		&out.InsufficientEvaluations,
		&out.SpeakingCount,
		&out.WritingCount,
		&out.ErrorBreakdown.EmptyRecognition,
		&out.ErrorBreakdown.AudioTooLong,
		&out.ErrorBreakdown.SpeechkitAuth,
		&out.ErrorBreakdown.AudioTooLarge,
		&out.ErrorBreakdown.CorruptAudio,
		&out.ErrorBreakdown.OtherFailed,
	); err != nil {
		return nil, err
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM ai_usage_events
		WHERE kind = 'tts' AND created_at >= $1 AND created_at < $2
	`, from, to).Scan(&out.TTSCalls); err != nil {
		return nil, err
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(x.xp), 0)::int
		FROM xp_events x
		JOIN users u ON u.id = x.user_id AND u.role = 'student'
		WHERE x.created_at >= $1 AND x.created_at < $2
	`, from, to).Scan(&out.XPAwarded); err != nil {
		return nil, err
	}

	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE se.event_type IN ('ANSWER_REJECTED_DEADLINE', 'AUDIO_REJECTED_DEADLINE'))::int,
			COUNT(*) FILTER (WHERE se.event_type = 'STAGE_TIMEOUT')::int,
			COUNT(*) FILTER (WHERE se.event_type = 'SECURITY_REJECTED')::int
		FROM session_events se
		JOIN test_sessions ts ON ts.id = se.session_id
		JOIN users u ON u.id = ts.user_id AND u.role = 'student'
		WHERE se.event_type IN ('ANSWER_REJECTED_DEADLINE', 'AUDIO_REJECTED_DEADLINE', 'STAGE_TIMEOUT', 'SECURITY_REJECTED')
		  AND se.created_at >= $1 AND se.created_at < $2
	`, from, to).Scan(
		&out.ErrorBreakdown.DeadlineRejections,
		&out.ErrorBreakdown.StageTimeouts,
		&out.ErrorBreakdown.SecurityRejections,
	); err != nil {
		return nil, err
	}
	out.ErrorCount = out.FailedEvaluations + out.ErrorBreakdown.DeadlineRejections +
		out.ErrorBreakdown.StageTimeouts + out.ErrorBreakdown.SecurityRejections

	return out, nil
}

func (r *AnalyticsRepo) AnalyticsTimeseries(ctx context.Context, metric string, from, to time.Time, bucket string) ([]models.AnalyticsPoint, error) {
	bucketExpr := "date_trunc('day', %s AT TIME ZONE 'UTC')"
	format := "YYYY-MM-DD"
	if bucket == "hour" {
		bucketExpr = "date_trunc('hour', %s AT TIME ZONE 'UTC')"
		format = `YYYY-MM-DD"T"HH24:00:00"Z"`
	}

	var query string
	switch metric {
	case "signups":
		query = `SELECT to_char(` + fmt.Sprintf(bucketExpr, "created_at") + `, $3), COUNT(*)::int
			FROM users WHERE role = 'student' AND created_at >= $1 AND created_at < $2 GROUP BY 1 ORDER BY 1`
	case "active":
		if bucket == "day" {
			query = `SELECT to_char(ua.activity_date, $3), COUNT(DISTINCT ua.user_id)::int
				FROM user_activity ua
				JOIN users u ON u.id = ua.user_id AND u.role = 'student'
				WHERE ua.activity_date >= ($1::timestamptz AT TIME ZONE 'UTC')::date
				  AND ua.activity_date <= (($2::timestamptz - INTERVAL '1 microsecond') AT TIME ZONE 'UTC')::date
				GROUP BY 1 ORDER BY 1`
		} else {
			query = `SELECT to_char(bucket, $3), COUNT(DISTINCT activity.user_id)::int FROM (
				SELECT ` + fmt.Sprintf(bucketExpr, "created_at") + ` AS bucket, user_id FROM learning_events
					WHERE created_at >= $1 AND created_at < $2
				UNION ALL
				SELECT ` + fmt.Sprintf(bucketExpr, "created_at") + ` AS bucket, user_id FROM test_sessions
					WHERE created_at >= $1 AND created_at < $2
			) activity
			JOIN users u ON u.id = activity.user_id AND u.role = 'student'
			GROUP BY 1 ORDER BY 1`
		}
	case "mocks":
		query = `SELECT to_char(` + fmt.Sprintf(bucketExpr, "ts.completed_at") + `, $3), COUNT(*)::int
			FROM test_sessions ts
			JOIN users u ON u.id = ts.user_id AND u.role = 'student'
			WHERE ts.status = 'COMPLETED' AND ts.mode = 'full'
			  AND ts.completed_at IS NOT NULL AND ts.completed_at >= $1 AND ts.completed_at < $2
			GROUP BY 1 ORDER BY 1`
	case "evaluations":
		query = `SELECT to_char(` + fmt.Sprintf(bucketExpr, "e.created_at") + `, $3), COUNT(*)::int
			FROM evaluations e
			JOIN test_sessions ts ON ts.id = e.session_id
			JOIN users u ON u.id = ts.user_id AND u.role = 'student'
			WHERE e.created_at >= $1 AND e.created_at < $2 GROUP BY 1 ORDER BY 1`
	case "tts":
		query = `SELECT to_char(` + fmt.Sprintf(bucketExpr, "created_at") + `, $3), COUNT(*)::int
			FROM ai_usage_events WHERE kind = 'tts' AND created_at >= $1 AND created_at < $2
			GROUP BY 1 ORDER BY 1`
	default:
		return nil, nil
	}

	rows, err := r.db.QueryContext(ctx, query, from, to, format)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []models.AnalyticsPoint{}
	for rows.Next() {
		var point models.AnalyticsPoint
		if err := rows.Scan(&point.T, &point.Value); err != nil {
			return nil, err
		}
		out = append(out, point)
	}
	return out, rows.Err()
}

func (r *AnalyticsRepo) AnalyticsFeatures(ctx context.Context, from, to time.Time, limit int) ([]models.AnalyticsFeature, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT source, key, count, users FROM (
			SELECT 'learning_events' AS source, le.event_type AS key,
			       COUNT(*)::int AS count, COUNT(DISTINCT le.user_id)::int AS users
			FROM learning_events le
			JOIN users u ON u.id = le.user_id AND u.role = 'student'
			WHERE le.created_at >= $1 AND le.created_at < $2
			GROUP BY le.event_type
			UNION ALL
			SELECT 'practice_attempts', pa.question_type, COUNT(*)::int, COUNT(DISTINCT pa.user_id)::int
			FROM practice_attempts pa
			JOIN users u ON u.id = pa.user_id AND u.role = 'student'
			WHERE pa.created_at >= $1 AND pa.created_at < $2
			GROUP BY pa.question_type
			UNION ALL
			SELECT 'evaluations', e.question_type, COUNT(*)::int, COUNT(DISTINCT s.user_id)::int
			FROM evaluations e
			JOIN test_sessions s ON s.id = e.session_id
			JOIN users u ON u.id = s.user_id AND u.role = 'student'
			WHERE e.created_at >= $1 AND e.created_at < $2
			GROUP BY e.question_type
		) features
		ORDER BY count DESC, source ASC, key ASC
		LIMIT $3
	`, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []models.AnalyticsFeature{}
	for rows.Next() {
		var row models.AnalyticsFeature
		if err := rows.Scan(&row.Source, &row.Key, &row.Count, &row.Users); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *AnalyticsRepo) AnalyticsRetention(ctx context.Context, from, to, now time.Time) ([]models.RetentionCohort, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH cohort_users AS (
			SELECT id, created_at
			FROM users
			WHERE role = 'student' AND created_at >= $1 AND created_at < $2
		),
		max_activity AS (
			SELECT ua.user_id, MAX(ua.activity_date) AS max_date
			FROM user_activity ua
			JOIN cohort_users cu ON cu.id = ua.user_id
			GROUP BY ua.user_id
		)
		SELECT to_char(u.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS cohort,
		       COUNT(*)::int AS size,
		       COUNT(*) FILTER (WHERE ma.max_date >= (u.created_at AT TIME ZONE 'UTC')::date + 1)::int AS d1,
		       COUNT(*) FILTER (WHERE ma.max_date >= (u.created_at AT TIME ZONE 'UTC')::date + 7)::int AS d7,
		       COUNT(*) FILTER (WHERE ma.max_date >= (u.created_at AT TIME ZONE 'UTC')::date + 30)::int AS d30
		FROM cohort_users u
		LEFT JOIN max_activity ma ON ma.user_id = u.id
		GROUP BY 1 ORDER BY 1
	`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	today := now.UTC().Format("2006-01-02")
	out := []models.RetentionCohort{}
	for rows.Next() {
		var row models.RetentionCohort
		if err := rows.Scan(&row.Cohort, &row.Size, &row.D1Users, &row.D7Users, &row.D30Users); err != nil {
			return nil, err
		}
		cohortDate, _ := time.Parse("2006-01-02", row.Cohort)
		row.D1 = rateOrNil(row.D1Users, row.Size, cohortDate.AddDate(0, 0, 1).Format("2006-01-02") <= today)
		row.D7 = rateOrNil(row.D7Users, row.Size, cohortDate.AddDate(0, 0, 7).Format("2006-01-02") <= today)
		row.D30 = rateOrNil(row.D30Users, row.Size, cohortDate.AddDate(0, 0, 30).Format("2006-01-02") <= today)
		out = append(out, row)
	}
	return out, rows.Err()
}

func rateOrNil(hit, total int, eligible bool) *float64 {
	if !eligible || total == 0 {
		return nil
	}
	value := float64(hit) / float64(total) * 100
	return &value
}
