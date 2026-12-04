package postgres

import (
	"context"
	"database/sql"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type RecommendationRepo struct {
	db *sql.DB
}

func (s *PostgresStorage) Recommendations() repository.RecommendationRepository {
	return s.recommendations
}

func (r *RecommendationRepo) LogRecommendation(ctx context.Context, entry *models.RecommendationLog) error {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.ExperimentGroup == "" {
		entry.ExperimentGroup = "treatment_ml"
	}
	summaryBytes, err := json.Marshal(entry.FeaturesSummary)
	if err != nil {
		summaryBytes = []byte("{}")
	}
	itemsBytes, err := marshalJSONSlice(entry.RecommendedItems, len(entry.RecommendedItems))
	if err != nil {
		return err
	}
	_, err = execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO recommendation_logs (
			id, user_id, mode, experiment_group, algorithm_version, fallback_reason, features_summary, recommended_items, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, entry.ID, entry.UserID, entry.Mode, entry.ExperimentGroup, entry.AlgorithmVersion, entry.FallbackReason, summaryBytes, itemsBytes, entry.CreatedAt)
	return err
}

func (r *RecommendationRepo) ListRecommendationLogs(ctx context.Context, userID string, limit int) ([]models.RecommendationLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, mode, COALESCE(experiment_group, 'treatment_ml'), algorithm_version, COALESCE(fallback_reason, ''),
		       COALESCE(features_summary, '{}'::jsonb), COALESCE(recommended_items, '[]'::jsonb), created_at
		FROM recommendation_logs
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.RecommendationLog, 0)
	for rows.Next() {
		var entry models.RecommendationLog
		var summaryBytes, itemsBytes []byte
		if err := rows.Scan(
			&entry.ID, &entry.UserID, &entry.Mode, &entry.ExperimentGroup, &entry.AlgorithmVersion, &entry.FallbackReason,
			&summaryBytes, &itemsBytes, &entry.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(summaryBytes, &entry.FeaturesSummary)
		_ = json.Unmarshal(itemsBytes, &entry.RecommendedItems)
		if entry.RecommendedItems == nil {
			entry.RecommendedItems = []models.RecommendedExercise{}
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (r *RecommendationRepo) RecordRecommendationClick(ctx context.Context, logID, userID, questionID string, rank int) error {
	if rank <= 0 {
		rank = 1
	}
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO recommendation_clicks (id, recommendation_log_id, user_id, question_id, rank, clicked_at)
		SELECT $1, rl.id, $2, $3, $4, $5
		FROM recommendation_logs rl
		WHERE rl.id = $6 AND rl.user_id = $2
		ON CONFLICT (recommendation_log_id, question_id) DO UPDATE SET
			rank = LEAST(recommendation_clicks.rank, EXCLUDED.rank),
			clicked_at = LEAST(recommendation_clicks.clicked_at, EXCLUDED.clicked_at)
	`, uuid.NewString(), userID, questionID, rank, time.Now().UTC(), logID)
	return err
}

func (r *RecommendationRepo) RecordRecommendationOutcome(ctx context.Context, logID, userID, questionID string, isCorrect bool, score float64) error {
	_, err := execer(ctx, r.db).ExecContext(ctx, `
		INSERT INTO recommendation_outcomes (id, recommendation_log_id, user_id, question_id, is_correct, score, completed_at)
		SELECT $1, rl.id, $2, $3, $4, $5, $6
		FROM recommendation_logs rl
		WHERE rl.id = $7 AND rl.user_id = $2
		ON CONFLICT (recommendation_log_id, question_id) DO UPDATE SET
			is_correct = EXCLUDED.is_correct,
			score = EXCLUDED.score,
			completed_at = EXCLUDED.completed_at
	`, uuid.NewString(), userID, questionID, isCorrect, score, time.Now().UTC(), logID)
	return err
}

func (r *RecommendationRepo) GetRecommenderABSummary(ctx context.Context, windowDays int) (*models.RecommenderABSummary, error) {
	if windowDays <= 0 {
		windowDays = 30
	}
	summary := &models.RecommenderABSummary{
		WindowDays:  windowDays,
		Control:     models.RecommenderABGroupMetrics{Group: "control_baseline"},
		Treatment:   models.RecommenderABGroupMetrics{Group: "treatment_ml"},
		GeneratedAt: time.Now().UTC(),
	}

	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		WITH scoped_logs AS (
			SELECT id, user_id, experiment_group, created_at
			FROM recommendation_logs
			WHERE experiment_group IN ('control_baseline', 'treatment_ml')
			  AND created_at >= NOW() - (INTERVAL '1 day' * $1)
		),
		user_first AS (
			SELECT user_id, experiment_group, MIN(created_at) AS first_seen
			FROM scoped_logs
			GROUP BY user_id, experiment_group
		),
		user_ret AS (
			SELECT uf.user_id, uf.experiment_group,
			       EXISTS (
			           SELECT 1 FROM practice_attempts pa
			           WHERE pa.user_id = uf.user_id
			             AND pa.created_at >= uf.first_seen + INTERVAL '6 days'
			       ) AS retained_d7,
			       (
			           SELECT (COALESCE(MAX(ts_after.theta), 0) - COALESCE(MIN(ts_before.theta), 0))
			           FROM test_sessions ts_before
			           JOIN test_sessions ts_after ON ts_after.user_id = ts_before.user_id
			           WHERE ts_before.user_id = uf.user_id
			             AND ts_before.created_at <= uf.first_seen
			             AND ts_after.created_at > uf.first_seen
			       ) AS theta_delta
			FROM user_first uf
		),
		clicks_by_log AS (
			SELECT rc.recommendation_log_id AS log_id
			FROM recommendation_clicks rc
			GROUP BY rc.recommendation_log_id
		),
		outcomes_by_log AS (
			SELECT
				ro.recommendation_log_id AS log_id,
				BOOL_OR(ro.is_correct) AS any_correct,
				AVG(ro.score)::float8 AS mean_score
			FROM recommendation_outcomes ro
			GROUP BY ro.recommendation_log_id
		),
		arm_counts AS (
			SELECT
				sl.experiment_group,
				COUNT(DISTINCT sl.user_id)::int AS users,
				COUNT(*)::int AS impressions,
				COUNT(cbl.log_id)::int AS clicks,
				COUNT(obl.log_id)::int AS completions,
				COALESCE(SUM(CASE WHEN obl.any_correct THEN 1 ELSE 0 END), 0)::int AS wins,
				COALESCE(AVG(obl.mean_score), 0)::float8 AS mean_score
			FROM scoped_logs sl
			LEFT JOIN clicks_by_log cbl ON cbl.log_id = sl.id
			LEFT JOIN outcomes_by_log obl ON obl.log_id = sl.id
			GROUP BY sl.experiment_group
		),
		arm_ret AS (
			SELECT
				experiment_group,
				COALESCE(AVG(CASE WHEN retained_d7 THEN 1.0 ELSE 0.0 END), 0)::float8 AS retention_d7,
				COALESCE(AVG(theta_delta), 0)::float8 AS mean_theta_delta
			FROM user_ret
			GROUP BY experiment_group
		)
		SELECT
			ac.experiment_group,
			ac.users,
			ac.impressions,
			ac.clicks,
			ac.completions,
			ac.wins,
			ac.mean_score,
			COALESCE(ar.retention_d7, 0),
			COALESCE(ar.mean_theta_delta, 0)
		FROM arm_counts ac
		LEFT JOIN arm_ret ar ON ar.experiment_group = ac.experiment_group
	`, windowDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var grp string
		var users, imp, clicks, comp, wins int
		var meanScore, retD7, thetaDelta float64
		if err := rows.Scan(&grp, &users, &imp, &clicks, &comp, &wins, &meanScore, &retD7, &thetaDelta); err != nil {
			return nil, err
		}
		m := models.RecommenderABGroupMetrics{
			Group:           grp,
			Users:           users,
			Impressions:     imp,
			Clicks:          clicks,
			Completions:     comp,
			MeanOutcomeScore: meanScore,
			RetentionD7Rate: retD7,
			MeanThetaDelta:  thetaDelta,
		}
		if imp > 0 {
			m.CTR = float64(clicks) / float64(imp)
			m.CompletionRate = float64(comp) / float64(imp)
		}
		if comp > 0 {
			m.OutcomeSuccessRate = float64(wins) / float64(comp)
		}
		if grp == "control_baseline" {
			summary.Control = m
		} else if grp == "treatment_ml" {
			summary.Treatment = m
		}
	}
	return summary, rows.Err()
}
