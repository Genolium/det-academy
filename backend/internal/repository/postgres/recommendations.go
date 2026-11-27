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
			id, user_id, mode, algorithm_version, fallback_reason, features_summary, recommended_items, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, entry.ID, entry.UserID, entry.Mode, entry.AlgorithmVersion, entry.FallbackReason, summaryBytes, itemsBytes, entry.CreatedAt)
	return err
}

func (r *RecommendationRepo) ListRecommendationLogs(ctx context.Context, userID string, limit int) ([]models.RecommendationLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT id, user_id, mode, algorithm_version, COALESCE(fallback_reason, ''),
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
			&entry.ID, &entry.UserID, &entry.Mode, &entry.AlgorithmVersion, &entry.FallbackReason,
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
