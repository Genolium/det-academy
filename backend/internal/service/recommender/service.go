package recommender

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"math"
	"net/url"
	"os"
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
	storage   repository.Storage
	embedded  *EmbeddedMLRanker
	remote    *RemoteHTTPRanker
	abEnabled bool
	abSalt    string
	nowFn     func() time.Time
}

// NewService initializes the recommender with the embedded ML model artifact,
// an optional HTTP ML microservice URL, and 50/50 deterministic A/B assignment.
func NewService(storage repository.Storage, remoteURL string) *Service {
	embedded, err := LoadEmbeddedArtifact()
	if err != nil {
		log.Printf("[Recommender] warning: failed to load embedded ML artifact, will use baseline fallback: %v", err)
	}
	abRaw := strings.ToLower(strings.TrimSpace(os.Getenv("RECOMMENDER_AB_ENABLED")))
	abEnabled := abRaw == "" || abRaw == "1" || abRaw == "true" || abRaw == "yes"
	abSalt := strings.TrimSpace(os.Getenv("RECOMMENDER_AB_SALT"))
	if abSalt == "" {
		abSalt = "det-ab-v1"
	}
	return &Service{
		storage:   storage,
		embedded:  embedded,
		remote:    NewRemoteHTTPRanker(remoteURL, 300*time.Millisecond),
		abEnabled: abEnabled,
		abSalt:    abSalt,
		nowFn:     func() time.Time { return time.Now().UTC() },
	}
}

// AssignExperimentGroup deterministically assigns a user to control_baseline or
// treatment_ml (50/50 split) using SHA-256(salt + ":" + userID).
func AssignExperimentGroup(userID, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + userID))
	if sum[0]%2 == 0 {
		return "control_baseline"
	}
	return "treatment_ml"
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

	// Choose scoring engine with automatic cold-start, deterministic A/B split, and fallback guarantees.
	mode := "ml_embedded"
	experimentGroup := "treatment_ml"
	algVersion := BaselineVersion
	fallbackReason := ""

	switch {
	case reqMode == "baseline":
		mode = "baseline_requested"
		experimentGroup = "manual"
		algVersion = BaselineVersion
		for i := range candidates {
			candidates[i].score = BaselineScore(candidates[i].fv)
		}
	case isColdStart:
		mode = "baseline_cold_start"
		experimentGroup = "cold_start"
		algVersion = BaselineVersion
		fallbackReason = fmt.Sprintf("insufficient_history_%d_of_%d", userCtx.HistoryCount, threshold)
		for i := range candidates {
			candidates[i].score = BaselineScore(candidates[i].fv)
		}
	default:
		if s.abEnabled && reqMode != "embedded" {
			experimentGroup = AssignExperimentGroup(userID, s.abSalt)
		} else {
			experimentGroup = "treatment_ml"
		}

		if experimentGroup == "control_baseline" {
			mode = "baseline_ab"
			algVersion = BaselineVersion
			for i := range candidates {
				candidates[i].score = BaselineScore(candidates[i].fv)
			}
			break
		}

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
		ExperimentGroup:  experimentGroup,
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
		ExperimentGroup:     experimentGroup,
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

// RecordClick logs when a learner opens a recommended exercise card.
func (s *Service) RecordClick(ctx context.Context, userID string, req models.RecommendationClickRequest) error {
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
	rank := req.Rank
	if rank <= 0 {
		rank = 1
	}
	return s.storage.Recommendations().RecordRecommendationClick(ctx, logID, userID, questionID, rank)
}

func twoProportionPValue(k1, n1, k2, n2 int) float64 {
	if n1 <= 0 || n2 <= 0 {
		return 1.0
	}
	p1 := float64(k1) / float64(n1)
	p2 := float64(k2) / float64(n2)
	pooled := float64(k1+k2) / float64(n1+n2)
	se := math.Sqrt(pooled * (1.0 - pooled) * (1.0/float64(n1) + 1.0/float64(n2)))
	if se <= 1e-12 {
		return 1.0
	}
	z := math.Abs(p2-p1) / se
	return math.Erfc(z / math.Sqrt2)
}

func requiredSampleSizePerArm(baselineRate, mde float64) int {
	if baselineRate <= 0.02 || baselineRate >= 0.98 {
		baselineRate = 0.20
	}
	if mde <= 0 {
		mde = 0.05
	}
	// Two-sided alpha=0.05 (z=1.95996), 80% power (z=0.84162)
	const zSum = 1.95996 + 0.84162
	n := 2.0 * (zSum * zSum) * baselineRate * (1.0 - baselineRate) / (mde * mde)
	return int(math.Ceil(n))
}

// GetABSummary computes live A/B experiment metrics (CTR, completion, two-proportion p-value, MDE).
func (s *Service) GetABSummary(ctx context.Context, windowDays int) (*models.RecommenderABSummary, error) {
	if windowDays <= 0 || windowDays > 365 {
		windowDays = 30
	}
	summary, err := s.storage.Recommendations().GetRecommenderABSummary(ctx, windowDays)
	if err != nil {
		return nil, err
	}
	summary.ABEnabled = s.abEnabled
	summary.SaltVersion = s.abSalt
	summary.CTRLift = math.Round((summary.Treatment.CTR-summary.Control.CTR)*10000) / 10000
	summary.CTRPValue = math.Round(twoProportionPValue(summary.Control.Clicks, summary.Control.Impressions, summary.Treatment.Clicks, summary.Treatment.Impressions)*10000) / 10000
	summary.CompletionLift = math.Round((summary.Treatment.CompletionRate-summary.Control.CompletionRate)*10000) / 10000
	summary.CompletionPValue = math.Round(twoProportionPValue(summary.Control.Completions, summary.Control.Impressions, summary.Treatment.Completions, summary.Treatment.Impressions)*10000) / 10000
	summary.RecommendedMDE = 0.05
	totalImp := summary.Control.Impressions + summary.Treatment.Impressions
	pooledCTR := 0.20
	if totalImp > 0 {
		pooledCTR = float64(summary.Control.Clicks+summary.Treatment.Clicks) / float64(totalImp)
	}
	summary.RequiredSamplePerArm = requiredSampleSizePerArm(pooledCTR, summary.RecommendedMDE)
	return summary, nil
}
