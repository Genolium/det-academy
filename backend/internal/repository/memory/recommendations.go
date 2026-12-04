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
	if entry.ExperimentGroup == "" {
		entry.ExperimentGroup = "treatment_ml"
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

func (r *recommendationMemoryRepo) RecordRecommendationClick(_ context.Context, logID, userID, questionID string, rank int) error {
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
	if rank <= 0 {
		rank = 1
	}
	if r.s.recommendationClicks[logID] == nil {
		r.s.recommendationClicks[logID] = make(map[string]int)
	}
	r.s.recommendationClicks[logID][questionID] = rank
	return nil
}

func (r *recommendationMemoryRepo) RecordRecommendationOutcome(_ context.Context, logID, userID, questionID string, isCorrect bool, score float64) error {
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
	if r.s.recommendationOutWin[logID] == nil {
		r.s.recommendationOutWin[logID] = make(map[string]bool)
	}
	r.s.recommendationOut[logID][questionID] = score
	r.s.recommendationOutWin[logID][questionID] = isCorrect
	return nil
}

func (r *recommendationMemoryRepo) GetRecommenderABSummary(_ context.Context, windowDays int) (*models.RecommenderABSummary, error) {
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if windowDays <= 0 {
		windowDays = 30
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -windowDays)

	type agg struct {
		users      map[string]bool
		imp        int
		clicks     int
		comp       int
		wins       int
		scoreSum   float64
		retUsers   int
		firstSeen  map[string]time.Time
	}
	initAgg := func(group string) *agg {
		return &agg{
			users:     make(map[string]bool),
			firstSeen: make(map[string]time.Time),
		}
	}
	groups := map[string]*agg{
		"control_baseline": initAgg("control_baseline"),
		"treatment_ml":     initAgg("treatment_ml"),
	}

	for userID, logs := range r.s.recommendationLogs {
		for _, l := range logs {
			if l.CreatedAt.Before(cutoff) {
				continue
			}
			a, ok := groups[l.ExperimentGroup]
			if !ok {
				continue
			}
			a.users[userID] = true
			if prev, exists := a.firstSeen[userID]; !exists || l.CreatedAt.Before(prev) {
				a.firstSeen[userID] = l.CreatedAt
			}
			a.imp++
			if len(r.s.recommendationClicks[l.ID]) > 0 {
				a.clicks++
			}
			if len(r.s.recommendationOut[l.ID]) > 0 {
				a.comp++
				var sum float64
				var anyWin bool
				for qid, sc := range r.s.recommendationOut[l.ID] {
					sum += sc
					if r.s.recommendationOutWin[l.ID][qid] {
						anyWin = true
					}
				}
				a.scoreSum += sum / float64(len(r.s.recommendationOut[l.ID]))
				if anyWin {
					a.wins++
				}
			}
		}
	}

	toMetrics := func(name string, a *agg) models.RecommenderABGroupMetrics {
		m := models.RecommenderABGroupMetrics{
			Group:       name,
			Users:       len(a.users),
			Impressions: a.imp,
			Clicks:      a.clicks,
			Completions: a.comp,
		}
		if a.imp > 0 {
			m.CTR = float64(a.clicks) / float64(a.imp)
			m.CompletionRate = float64(a.comp) / float64(a.imp)
		}
		if a.comp > 0 {
			m.OutcomeSuccessRate = float64(a.wins) / float64(a.comp)
			m.MeanOutcomeScore = a.scoreSum / float64(a.comp)
		}
		return m
	}

	return &models.RecommenderABSummary{
		WindowDays:  windowDays,
		Control:     toMetrics("control_baseline", groups["control_baseline"]),
		Treatment:   toMetrics("treatment_ml", groups["treatment_ml"]),
		GeneratedAt: time.Now().UTC(),
	}, nil
}
