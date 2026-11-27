package memory

import (
	"context"
	"det-academy-backend/internal/models"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type calibrationMemoryRepo struct{ s *MemoryStorage }

func calibSkill(qType string) string {
	switch strings.ToUpper(strings.TrimSpace(qType)) {
	case "SPEAK_PHOTO", "READ_THEN_SPEAK", "INTERACTIVE_SPEAKING", "SPEAKING_SAMPLE":
		return "speaking"
	case "WRITE_PHOTO", "INTERACTIVE_WRITING", "WRITING_SAMPLE":
		return "writing"
	default:
		return ""
	}
}

func calibScoreToRubric05(score float64) int {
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

func (r *calibrationMemoryRepo) GetEvaluationSkill(_ context.Context, evaluationID string) (string, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	for sessID, evals := range r.s.evaluations {
		sess := r.s.sessions[sessID]
		if sess == nil {
			continue
		}
		consent, ok := r.s.calibrationConsents[sess.UserID]
		if !ok || consent.RevokedAt != nil || consent.ConsentVersion == "" {
			continue
		}
		for _, ev := range evals {
			if ev.ID == evaluationID {
				skill := calibSkill(ev.QuestionType)
				if skill == "" {
					return "", errors.New("evaluation is not speaking or writing")
				}
				return skill, nil
			}
		}
	}
	return "", errors.New("consented evaluation not found")
}

func (r *calibrationMemoryRepo) UpsertCalibrationReview(_ context.Context, review *models.CalibrationReview) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	now := time.Now().UTC()
	existing := r.s.calibrationReviews[review.EvaluationID]
	for i := range existing {
		if existing[i].ReviewerID == review.ReviewerID {
			existing[i].RubricScore = review.RubricScore
			existing[i].Notes = review.Notes
			existing[i].IsAdjudication = review.IsAdjudication
			existing[i].UpdatedAt = now
			*review = existing[i]
			r.s.calibrationReviews[review.EvaluationID] = existing
			return nil
		}
	}
	if review.ID == "" {
		review.ID = uuid.NewString()
	}
	review.CreatedAt = now
	review.UpdatedAt = now
	r.s.calibrationReviews[review.EvaluationID] = append(existing, *review)
	return nil
}

func (r *calibrationMemoryRepo) listItems(skill, reviewerID string, limit int, requireReview bool) []models.CalibrationQueueItem {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var items []models.CalibrationQueueItem
	for sessID, evals := range r.s.evaluations {
		sess := r.s.sessions[sessID]
		if sess == nil {
			continue
		}
		consent, ok := r.s.calibrationConsents[sess.UserID]
		if !ok || consent.RevokedAt != nil || consent.ConsentVersion == "" {
			continue
		}
		for _, ev := range evals {
			if ev.Status != "COMPLETED" {
				continue
			}
			evSkill := calibSkill(ev.QuestionType)
			if evSkill == "" {
				continue
			}
			if skill != "" && skill != "all" && evSkill != skill {
				continue
			}
			reviews := r.s.calibrationReviews[ev.ID]
			if requireReview && len(reviews) == 0 {
				continue
			}
			promptText := ""
			if q := r.s.questions[ev.QuestionID]; q != nil {
				var pm map[string]interface{}
				if err := json.Unmarshal(q.ContentPayload, &pm); err == nil {
					for _, k := range []string{"prompt", "part1Prompt", "part2Prompt", "question", "topic"} {
						if v, ok := pm[k].(string); ok && strings.TrimSpace(v) != "" {
							promptText = strings.TrimSpace(v)
							break
						}
					}
				}
			}
			respText := strings.TrimSpace(ev.Transcript)
			if respText == "" {
				for _, resp := range r.s.responses[sessID] {
					if resp.ID == ev.ResponseID || resp.QuestionID == ev.QuestionID {
						var rm map[string]interface{}
						if err := json.Unmarshal(resp.UserResponse, &rm); err == nil {
							for _, k := range []string{"text", "part1", "part2", "summary", "answer"} {
								if v, ok := rm[k].(string); ok && strings.TrimSpace(v) != "" {
									if respText != "" {
										respText += "\n\n"
									}
									respText += strings.TrimSpace(v)
								}
							}
						}
						break
					}
				}
			}
			revsCopy := append([]models.CalibrationReview{}, reviews...)
			var adjScore *int
			var myScore *int
			for _, rev := range revsCopy {
				if rev.IsAdjudication {
					v := rev.RubricScore
					adjScore = &v
				}
				if rev.ReviewerID == reviewerID {
					v := rev.RubricScore
					myScore = &v
				}
			}
			audioURL := ev.AudioURL
			if audioURL != "" {
				parts := strings.Split(audioURL, "/")
				audioURL = "/api/v1/admin/calibration/audio/" + parts[len(parts)-1]
			}
			items = append(items, models.CalibrationQueueItem{
				EvaluationID:     ev.ID,
				SessionID:        ev.SessionID,
				QuestionID:       ev.QuestionID,
				QuestionType:     ev.QuestionType,
				Skill:            evSkill,
				PromptText:       promptText,
				ResponseText:     respText,
				AudioURL:         audioURL,
				ModelScore:       ev.Score,
				ModelRubricScore: calibScoreToRubric05(ev.Score),
				Provider:         ev.Provider,
				EvaluatorVersion: ev.EvaluatorVersion,
				FeedbackStatus:   ev.FeedbackStatus,
				CreatedAt:        ev.CreatedAt,
				Reviews:          revsCopy,
				ReviewCount:      len(revsCopy),
				AdjudicatedScore: adjScore,
				MyScore:          myScore,
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func (r *calibrationMemoryRepo) ListCalibrationQueue(_ context.Context, skill, reviewerID string, limit int) ([]models.CalibrationQueueItem, error) {
	return r.listItems(skill, reviewerID, limit, false), nil
}

func (r *calibrationMemoryRepo) ListEvaluatedCalibrationItems(_ context.Context, skill string) ([]models.CalibrationQueueItem, error) {
	return r.listItems(skill, "", 200, true), nil
}

func (r *calibrationMemoryRepo) GetConsentedMediaAsset(_ context.Context, assetID string) (*models.MediaAsset, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	asset, ok := r.s.mediaAssets[assetID]
	if !ok || asset == nil {
		return nil, errors.New("not found")
	}
	consent, ok := r.s.calibrationConsents[asset.UserID]
	if !ok || consent.RevokedAt != nil || consent.ConsentVersion == "" {
		return nil, errors.New("not consented")
	}
	cp := *asset
	return &cp, nil
}
