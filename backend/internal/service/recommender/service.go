package recommender

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"

	"github.com/google/uuid"
)

const (
	DefaultLimit = 10
	MaxLimit     = 10
)

// Service orchestrates the hybrid exercise recommendation pipeline:
// 1) Cold-start (< ColdStartMinEvents) or explicit baseline -> BaselineRanker
// 2) Optional external Python FastAPI ML ranker (RECOMMENDER_HTTP_URL)
// 3) In-process EmbeddedMLRanker (Python-trained GBDT/LogReg artifact via go:embed)
// 4) Guaranteed automatic fallback to BaselineRanker on any ML failure.
type Service struct {
	storage  repository.Storage
	embedded *EmbeddedMLRanker
	remote   *RemoteHTTPRanker
	nowFn    func() time.Time
}

// NewService initializes the recommender with the embedded ML model artifact
// and an optional HTTP ML microservice URL.
func NewService(storage repository.Storage, remoteURL string) *Service {
	embedded, err := LoadEmbeddedArtifact()
	if err != nil {
		log.Printf("[Recommender] warning: failed to load embedded ML artifact, will use baseline fallback: %v", err)
	}
	return &Service{
		storage:  storage,
		embedded: embedded,
		remote:   NewRemoteHTTPRanker(remoteURL, 300*time.Millisecond),
		nowFn:    func() time.Time { return time.Now().UTC() },
	}
}

// Recommend returns up to 10 personalized exercises ranked for userID, along with
// the active algorithm mode/version and persisted recommendationLogId.
func (s *Service) Recommend(ctx context.Context, userID string, limit int, requestedMode string) (*models.RecommendationResponse, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, errors.New("authorization required")
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	reqMode := strings.ToLower(strings.TrimSpace(requestedMode))
	now := s.nowFn()

	questions, err := s.storage.Questions().ListAllActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active questions: %w", err)
	}

	goal, goalErr := s.storage.Study().GetGoals(ctx, userID)
	if goalErr != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	sessions, sessErr := s.storage.Sessions().GetUserSessions(ctx, userID)
	if sessErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("[Recommender] warning: load user sessions failed for %s: %v", userID, sessErr)
	}
	userErrors, errListErr := s.storage.Study().GetErrors(ctx, userID)
	if errListErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("[Recommender] warning: load user errors failed for %s: %v", userID, errListErr)
	}
	mastery, masteryErr := s.storage.Study().GetSkillMastery(ctx, userID)
	if masteryErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("[Recommender] warning: load skill mastery failed for %s: %v", userID, masteryErr)
	}
	attempts, attErr := s.storage.Study().GetPracticeAttempts(ctx, userID, "", 200)
	if attErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("[Recommender] warning: load practice attempts failed for %s: %v", userID, attErr)
	}

	userCtx := ExtractUserContext(goal, sessions, userErrors, mastery, attempts, now)

	threshold := 10
	if s.embedded != nil {
		threshold = s.embedded.ColdStartMinEvents()
	}
	isColdStart := userCtx.HistoryCount < threshold

	// Extract feature vectors for all active candidate questions.
	type candidate struct {
		question models.Question
		skill    string
		fv       FeatureVector
		score    float64
	}
	candidates := make([]candidate, 0, len(questions))
	fvByID := make(map[string]FeatureVector, len(questions))
	for _, q := range questions {
		if !q.IsActive {
			continue
		}
		fv := ExtractFeatures(userCtx, q, now)
		candidates = append(candidates, candidate{
			question: q,
			skill:    SkillForType(q.Type),
			fv:       fv,
		})
		fvByID[q.ID] = fv
	}

	// Choose scoring engine with automatic cold-start and fallback guarantees.
	mode := "ml_embedded"
	algVersion := BaselineVersion
	fallbackReason := ""

	switch {
	case reqMode == "baseline":
		mode = "baseline_requested"
		algVersion = BaselineVersion
		for i := range candidates {
			candidates[i].score = BaselineScore(candidates[i].fv)
		}
	case isColdStart:
		mode = "baseline_cold_start"
		algVersion = BaselineVersion
		fallbackReason = fmt.Sprintf("insufficient_history_%d_of_%d", userCtx.HistoryCount, threshold)
		for i := range candidates {
			candidates[i].score = BaselineScore(candidates[i].fv)
		}
	default:
		scored := false
		if s.remote != nil && reqMode != "embedded" {
			remoteScores, remoteVer, rErr := s.remote.Rank(ctx, fvByID)
			if rErr == nil {
				mode = "ml_http"
				algVersion = remoteVer
				for i := range candidates {
					if sc, ok := remoteScores[candidates[i].question.ID]; ok {
						candidates[i].score = clamp01(sc)
					} else if s.embedded != nil {
						candidates[i].score = s.embedded.Score(candidates[i].fv)
					} else {
						candidates[i].score = BaselineScore(candidates[i].fv)
					}
				}
				scored = true
			} else {
				fallbackReason = "remote_ml_unavailable"
			}
		}
		if !scored && s.embedded != nil {
			mode = "ml_embedded"
			algVersion = s.embedded.AlgorithmVersion()
			for i := range candidates {
				candidates[i].score = s.embedded.Score(candidates[i].fv)
			}
			scored = true
		}
		if !scored {
			mode = "baseline_fallback"
			algVersion = BaselineVersion
			if fallbackReason == "" {
				fallbackReason = "ml_model_unavailable"
			}
			for i := range candidates {
				candidates[i].score = BaselineScore(candidates[i].fv)
			}
		}
	}

	// Deterministic sort: highest score first, tie-break by question ID.
	sort.Slice(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].score-candidates[j].score) > 1e-9 {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].question.ID < candidates[j].question.ID
	})

	// Soft skill diversity: first pick up to 3 items per skill so Top-10 stays balanced,
	// then fill any remaining slots in pure score order.
	selected := make([]candidate, 0, limit)
	usedIdx := make([]bool, len(candidates))
	skillCount := map[string]int{}
	const maxPerSkillFirstPass = 3

	for i, c := range candidates {
		if len(selected) >= limit {
			break
		}
		if skillCount[c.skill] < maxPerSkillFirstPass {
			selected = append(selected, c)
			usedIdx[i] = true
			skillCount[c.skill]++
		}
	}
	for i, c := range candidates {
		if len(selected) >= limit {
			break
		}
		if !usedIdx[i] {
			selected = append(selected, c)
		}
	}

	logID := uuid.NewString()
	items := make([]models.RecommendedExercise, 0, len(selected))
	selectedVectors := make([]FeatureVector, 0, len(selected))

	for idx, c := range selected {
		reason, signals := ExplainCandidate(c.fv, c.skill)
		slug := DrillSlugForType(c.question.Type)
		actionURL := fmt.Sprintf(
			"/practice?drill=%s&questionId=%s&recLogId=%s",
			url.QueryEscape(slug),
			url.QueryEscape(c.question.ID),
			url.QueryEscape(logID),
		)
		items = append(items, models.RecommendedExercise{
			Rank:             idx + 1,
			QuestionID:       c.question.ID,
			QuestionType:     c.question.Type,
			Skill:            c.skill,
			DifficultyBand:   c.question.DifficultyBand,
			Title:            TitleForType(c.question.Type),
			EstimatedMinutes: EstimatedMinutesForType(c.question.Type, c.question.TimeLimitSec),
			Score:            math.Round(c.score*10000) / 10000,
			Reason:           reason,
			TopSignals:       signals,
			ActionURL:        actionURL,
		})
		selectedVectors = append(selectedVectors, c.fv)
	}

	entry := &models.RecommendationLog{
		ID:               logID,
		UserID:           userID,
		Mode:             mode,
		AlgorithmVersion: algVersion,
		FallbackReason:   fallbackReason,
		FeaturesSummary:  SummarizeFeatures(selectedVectors),
		RecommendedItems: items,
		CreatedAt:        now,
	}
	if err := s.storage.Recommendations().LogRecommendation(ctx, entry); err != nil {
		log.Printf("[Recommender] warning: failed to log recommendation %s: %v", logID, err)
	}

	return &models.RecommendationResponse{
		RecommendationLogID: logID,
		Mode:                mode,
		AlgorithmVersion:    algVersion,
		IsColdStart:         isColdStart,
		FallbackReason:      fallbackReason,
		HistoryCount:        userCtx.HistoryCount,
		ColdStartThreshold:  threshold,
		GeneratedAt:         now,
		Items:               items,
	}, nil
}

// ListHistory returns recent persisted recommendation logs for a user.
func (s *Service) ListHistory(ctx context.Context, userID string, limit int) ([]models.RecommendationLog, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, errors.New("authorization required")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	return s.storage.Recommendations().ListRecommendationLogs(ctx, userID, limit)
}

// RecordOutcome persists learner outcome feedback for a prior recommendation.
func (s *Service) RecordOutcome(ctx context.Context, userID string, req models.RecommendationOutcomeRequest) error {
	if strings.TrimSpace(userID) == "" {
		return errors.New("authorization required")
	}
	logID := strings.TrimSpace(req.RecommendationLogID)
	questionID := strings.TrimSpace(req.QuestionID)
	if logID == "" || questionID == "" {
		return errors.New("recommendationLogId and questionId are required")
	}
	if _, err := uuid.Parse(logID); err != nil {
		return errors.New("recommendationLogId must be a valid UUID")
	}
	score := clamp01(req.Score)
	return s.storage.Recommendations().RecordRecommendationOutcome(
		ctx,
		logID,
		userID,
		questionID,
		req.IsCorrect,
		score,
	)
}
