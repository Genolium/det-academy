package postgres

import (
	"context"
	"database/sql"
	"det-academy-backend/internal/models"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type CalibrationRepo struct{ db *sql.DB }

func calibrationSkillForType(qType string) string {
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "SPEAK_PHOTO", "READ_THEN_SPEAK", "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE":
		return "speaking"
	case "WRITE_PHOTO", "INTERACTIVE_WRITING", "WRITING_SAMPLE":
		return "writing"
	default:
		return ""
	}
}

func scoreToRubric05(score float64) int {
	// Production evaluations store normalized scores in [0, 1], while DET-scaled
	// scores and fixtures use [10, 160]. Convert normalized scores before bucketing.
	if score > 0 && score <= 1.0 {
		score *= 160
	}
	switch {
	case score <= 30:
		return 0
	case score <= 55:
		return 1
	case score <= 80:
		return 2
	case score <= 105:
		return 3
	case score <= 130:
		return 4
	default:
		return 5
	}
}

func extractCalibPrompt(payloadBytes []byte) string {
	var m map[string]interface{}
	if err := json.Unmarshal(payloadBytes, &m); err != nil {
		return ""
	}
	for _, key := range []string{"prompt", "part1Prompt", "part2Prompt", "question", "topic", "scenario"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractCalibResponse(transcript string, userResp []byte) string {
	if strings.TrimSpace(transcript) != "" {
		return strings.TrimSpace(transcript)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(userResp, &m); err == nil {
		var parts []string
		for _, key := range []string{"text", "part1", "part2", "summary", "transcript", "answer"} {
			if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
				parts = append(parts, strings.TrimSpace(v))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}
	return ""
}

func (r *CalibrationRepo) GetEvaluationSkill(ctx context.Context, evaluationID string) (string, error) {
	var qType string
	err := execer(ctx, r.db).QueryRowContext(ctx, `
		SELECT e.question_type
		FROM evaluations e
		INNER JOIN test_sessions ts ON ts.id = e.session_id
		INNER JOIN calibration_consents cc ON cc.user_id = ts.user_id AND cc.revoked_at IS NULL
		WHERE e.id = $1
	`, evaluationID).Scan(&qType)
	if err != nil {
		return "", err
	}
	skill := calibrationSkillForType(qType)
	if skill == "" {
		return "", fmt.Errorf("evaluation %s is not a productive speaking or writing item", evaluationID)
	}
	return skill, nil
}

func (r *CalibrationRepo) UpsertCalibrationReview(ctx context.Context, review *models.CalibrationReview) error {
	if review.ID == "" {
		review.ID = uuid.NewString()
	}
	query := `
		INSERT INTO calibration_reviews (id, evaluation_id, reviewer_id, skill, rubric_score, notes, is_adjudication)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (evaluation_id, reviewer_id) DO UPDATE SET
			rubric_score = EXCLUDED.rubric_score,
			notes = EXCLUDED.notes,
			is_adjudication = EXCLUDED.is_adjudication,
			updated_at = CURRENT_TIMESTAMP
		RETURNING id, created_at, updated_at
	`
	return execer(ctx, r.db).QueryRowContext(ctx, query,
		review.ID, review.EvaluationID, review.ReviewerID, review.Skill,
		review.RubricScore, review.Notes, review.IsAdjudication,
	).Scan(&review.ID, &review.CreatedAt, &review.UpdatedAt)
}

func (r *CalibrationRepo) listCalibrationItems(ctx context.Context, skill, reviewerID string, limit int, requireReview bool) ([]models.CalibrationQueueItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	skillFilter := ""
	args := []interface{}{limit}
	if skill == "speaking" {
		skillFilter = "AND e.question_type IN ('SPEAK_PHOTO','READ_THEN_SPEAK','INTERACTIVE_SPEAKING','SPEAKING_SAMPLE')"
	} else if skill == "writing" {
		skillFilter = "AND e.question_type IN ('WRITE_PHOTO','INTERACTIVE_WRITING','WRITING_SAMPLE')"
	} else {
		skillFilter = "AND e.question_type IN ('SPEAK_PHOTO','READ_THEN_SPEAK','INTERACTIVE_SPEAKING','SPEAKING_SAMPLE','WRITE_PHOTO','INTERACTIVE_WRITING','WRITING_SAMPLE')"
	}
	reviewJoin := "LEFT JOIN"
	if requireReview {
		reviewJoin = "INNER JOIN"
	}

	query := fmt.Sprintf(`
		SELECT e.id, e.session_id, e.question_id, e.question_type, e.score,
		       COALESCE(e.provider, ''), COALESCE(e.evaluator_version, ''), COALESCE(e.feedback_status, ''),
		       COALESCE(e.audio_url, ''), COALESCE(e.transcript, ''),
		       COALESCE(q.content_payload, '{}'::jsonb),
		       COALESCE(qr.user_response, '{}'::jsonb),
		       e.created_at
		FROM evaluations e
		INNER JOIN test_sessions ts ON ts.id = e.session_id
		INNER JOIN calibration_consents cc ON cc.user_id = ts.user_id AND cc.revoked_at IS NULL
		LEFT JOIN questions q ON q.id = e.question_id
		LEFT JOIN question_responses qr ON (qr.id = e.response_id OR (e.response_id IS NULL AND qr.session_id = e.session_id AND qr.question_id = e.question_id))
		WHERE e.status = 'COMPLETED'
		  %s
		  AND (%s = false OR EXISTS (SELECT 1 FROM calibration_reviews cr WHERE cr.evaluation_id = e.id))
		ORDER BY e.created_at DESC
		LIMIT $1
	`, skillFilter, fmt.Sprintf("%t", requireReview))
	_ = reviewJoin

	rows, err := execer(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []models.CalibrationQueueItem
	evalIDs := make([]string, 0)
	indexByID := map[string]int{}
	for rows.Next() {
		var item models.CalibrationQueueItem
		var audioURL, transcript string
		var payloadBytes, respBytes []byte
		if err := rows.Scan(
			&item.EvaluationID, &item.SessionID, &item.QuestionID, &item.QuestionType,
			&item.ModelScore, &item.Provider, &item.EvaluatorVersion, &item.FeedbackStatus,
			&audioURL, &transcript, &payloadBytes, &respBytes, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		item.Skill = calibrationSkillForType(item.QuestionType)
		item.ModelRubricScore = scoreToRubric05(item.ModelScore)
		item.PromptText = extractCalibPrompt(payloadBytes)
		item.ResponseText = extractCalibResponse(transcript, respBytes)
		if audioURL != "" {
			// Rewrite student audio URL to consented admin calibration stream path.
			parts := strings.Split(audioURL, "/")
			item.AudioURL = "/api/v1/admin/calibration/audio/" + parts[len(parts)-1]
		}
		item.Reviews = []models.CalibrationReview{}
		if _, exists := indexByID[item.EvaluationID]; !exists {
			indexByID[item.EvaluationID] = len(items)
			items = append(items, item)
			evalIDs = append(evalIDs, item.EvaluationID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(evalIDs) == 0 {
		return items, nil
	}

	// Load associated reviews only for the selected evaluations instead of scanning the full table.
	revRows, err := execer(ctx, r.db).QueryContext(ctx, `
		SELECT cr.id, cr.evaluation_id, cr.reviewer_id, cr.skill, cr.rubric_score, cr.notes, cr.is_adjudication, cr.created_at, cr.updated_at
		FROM calibration_reviews cr
		WHERE cr.evaluation_id = ANY($1)
		ORDER BY cr.created_at ASC
	`, pq.Array(evalIDs))
	if err != nil {
		return nil, err
	}
	defer revRows.Close()

	for revRows.Next() {
		var rev models.CalibrationReview
		if err := revRows.Scan(&rev.ID, &rev.EvaluationID, &rev.ReviewerID, &rev.Skill, &rev.RubricScore, &rev.Notes, &rev.IsAdjudication, &rev.CreatedAt, &rev.UpdatedAt); err != nil {
			return nil, err
		}
		idx, ok := indexByID[rev.EvaluationID]
		if !ok {
			continue
		}
		items[idx].Reviews = append(items[idx].Reviews, rev)
		items[idx].ReviewCount = len(items[idx].Reviews)
		if rev.ReviewerID == reviewerID {
			sc := rev.RubricScore
			items[idx].MyScore = &sc
		}
		if rev.IsAdjudication {
			sc := rev.RubricScore
			items[idx].AdjudicatedScore = &sc
		}
	}
	return items, revRows.Err()
}

func (r *CalibrationRepo) ListCalibrationQueue(ctx context.Context, skill, reviewerID string, limit int) ([]models.CalibrationQueueItem, error) {
	return r.listCalibrationItems(ctx, skill, reviewerID, limit, false)
}

func (r *CalibrationRepo) ListEvaluatedCalibrationItems(ctx context.Context, skill string) ([]models.CalibrationQueueItem, error) {
	return r.listCalibrationItems(ctx, skill, "", 200, true)
}

func (r *CalibrationRepo) GetConsentedMediaAsset(ctx context.Context, assetID string) (*models.MediaAsset, error) {
	query := `
		SELECT m.id, m.user_id, COALESCE(m.session_id::text, ''), COALESCE(m.question_id, ''), m.file_type, m.file_path, m.url, m.file_size, m.duration_sec, m.created_at
		FROM media_assets m
		INNER JOIN calibration_consents cc ON cc.user_id = m.user_id AND cc.revoked_at IS NULL
		WHERE m.id = $1
	`
	var asset models.MediaAsset
	err := execer(ctx, r.db).QueryRowContext(ctx, query, assetID).Scan(
		&asset.ID, &asset.UserID, &asset.SessionID, &asset.QuestionID,
		&asset.FileType, &asset.FilePath, &asset.URL, &asset.FileSize, &asset.DurationSec, &asset.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &asset, nil
}
