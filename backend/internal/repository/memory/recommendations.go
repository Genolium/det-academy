package memory

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"time"

	"github.com/google/uuid"
)

type recommendationMemoryRepo struct {
	s *MemoryStorage
}

func (s *MemoryStorage) Recommendations() repository.RecommendationRepository {
	return &recommendationMemoryRepo{s: s}
}

func cloneRecommendationLog(entry models.RecommendationLog) models.RecommendationLog {
	cp := entry
	if entry.RecommendedItems != nil {
		cp.RecommendedItems = make([]models.RecommendedExercise, len(entry.RecommendedItems))
		for i, item := range entry.RecommendedItems {
			itemCopy := item
			if item.TopSignals != nil {
				itemCopy.TopSignals = append([]string(nil), item.TopSignals...)
			}
			cp.RecommendedItems[i] = itemCopy
		}
	}
	if entry.FeaturesSummary != nil {
		cp.FeaturesSummary = make(map[string]float64, len(entry.FeaturesSummary))
		for k, v := range entry.FeaturesSummary {
			cp.FeaturesSummary[k] = v
		}
	}
	return cp
}

func (r *recommendationMemoryRepo) LogRecommendation(_ context.Context, entry *models.RecommendationLog) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	cp := cloneRecommendationLog(*entry)
	r.s.recommendationLogs[entry.UserID] = append([]models.RecommendationLog{cp}, r.s.recommendationLogs[entry.UserID]...)
	return nil
}

func (r *recommendationMemoryRepo) ListRecommendationLogs(_ context.Context, userID string, limit int) ([]models.RecommendationLog, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	logs := r.s.recommendationLogs[userID]
	if len(logs) == 0 {
		return []models.RecommendationLog{}, nil
	}
	if len(logs) > limit {
		logs = logs[:limit]
	}
	out := make([]models.RecommendationLog, len(logs))
	for i, l := range logs {
		out[i] = cloneRecommendationLog(l)
	}
	return out, nil
}

func (r *recommendationMemoryRepo) RecordRecommendationOutcome(_ context.Context, logID, userID, questionID string, _ bool, score float64) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	owned := false
	for _, entry := range r.s.recommendationLogs[userID] {
		if entry.ID == logID {
			owned = true
			break
		}
	}
	if !owned {
		return nil
	}
	if r.s.recommendationOut[logID] == nil {
		r.s.recommendationOut[logID] = make(map[string]float64)
	}
	r.s.recommendationOut[logID][questionID] = score
	return nil
}
