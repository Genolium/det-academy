package service

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"errors"
	"math"
	"sort"
	"strings"
)

type CalibrationService struct {
	repo repository.CalibrationRepository
}

func NewCalibrationService(repo repository.CalibrationRepository) *CalibrationService {
	return &CalibrationService{repo: repo}
}

func (s *CalibrationService) ListQueue(ctx context.Context, skill, reviewerID string, limit int) ([]models.CalibrationQueueItem, error) {
	if s.repo == nil {
		return nil, errors.New("calibration repository unavailable")
	}
	skill = strings.ToLower(strings.TrimSpace(skill))
	if skill != "" && skill != "speaking" && skill != "writing" && skill != "all" {
		return nil, errors.New("skill must be 'speaking', 'writing', or 'all'")
	}
	return s.repo.ListCalibrationQueue(ctx, skill, reviewerID, limit)
}

func (s *CalibrationService) SubmitReview(ctx context.Context, reviewerID string, req models.SubmitCalibrationReviewRequest) (*models.CalibrationReview, error) {
	if s.repo == nil {
		return nil, errors.New("calibration repository unavailable")
	}
	if req.EvaluationID == "" {
		return nil, errors.New("evaluationId is required")
	}
	if req.RubricScore < 0 || req.RubricScore > 5 {
		return nil, errors.New("rubricScore must be between 0 and 5")
	}
	skill, err := s.repo.GetEvaluationSkill(ctx, req.EvaluationID)
	if err != nil {
		return nil, errors.New("consented speaking or writing evaluation not found")
	}
	review := &models.CalibrationReview{
		EvaluationID:   req.EvaluationID,
		ReviewerID:     reviewerID,
		Skill:          skill,
		RubricScore:    req.RubricScore,
		Notes:          strings.TrimSpace(req.Notes),
		IsAdjudication: req.IsAdjudication,
	}
	if err := s.repo.UpsertCalibrationReview(ctx, review); err != nil {
		return nil, err
	}
	return review, nil
}

func (s *CalibrationService) GetConsentedMediaAsset(ctx context.Context, assetID string) (*models.MediaAsset, error) {
	if s.repo == nil {
		return nil, errors.New("calibration repository unavailable")
	}
	return s.repo.GetConsentedMediaAsset(ctx, assetID)
}

func (s *CalibrationService) GetReport(ctx context.Context) (*models.CalibrationReportResponse, error) {
	if s.repo == nil {
		return nil, errors.New("calibration repository unavailable")
	}
	items, err := s.repo.ListEvaluatedCalibrationItems(ctx, "all")
	if err != nil {
		return nil, err
	}
	var speakingItems, writingItems []models.CalibrationQueueItem
	for _, it := range items {
		switch it.Skill {
		case "speaking":
			speakingItems = append(speakingItems, it)
		case "writing":
			writingItems = append(writingItems, it)
		}
	}
	return &models.CalibrationReportResponse{
		Overall:           ComputeCalibrationSkillMetrics("overall", items),
		Speaking:          ComputeCalibrationSkillMetrics("speaking", speakingItems),
		Writing:           ComputeCalibrationSkillMetrics("writing", writingItems),
		ConsentPolicyNote: "Only evaluations whose owner has an active non-revoked calibration consent are included; candidate PII is masked during review.",
	}, nil
}

// QuadraticWeightedKappa matches scikit/calibration_report.py QWK on 0..5 ratings.
func QuadraticWeightedKappa(human, model []int) float64 {
	if len(human) == 0 || len(human) != len(model) {
		return 0
	}
	labelSet := map[int]struct{}{}
	for i := range human {
		labelSet[human[i]] = struct{}{}
		labelSet[model[i]] = struct{}{}
	}
	labels := make([]int, 0, len(labelSet))
	for k := range labelSet {
		labels = append(labels, k)
	}
	sort.Ints(labels)
	n := len(labels)
	if n <= 1 {
		// Perfect agreement on a single constant class when len(human) > 0
		return 1.0
	}
	idx := make(map[int]int, n)
	for i, lbl := range labels {
		idx[lbl] = i
	}
	observed := make([][]float64, n)
	row := make([]float64, n)
	col := make([]float64, n)
	for i := 0; i < n; i++ {
		observed[i] = make([]float64, n)
	}
	for k := range human {
		r := idx[human[k]]
		c := idx[model[k]]
		observed[r][c]++
		row[r]++
		col[c]++
	}
	total := float64(len(human))
	weightedObs := 0.0
	weightedExp := 0.0
	denom := float64((n - 1) * (n - 1))
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			w := float64((i-j)*(i-j)) / denom
			weightedObs += w * observed[i][j]
			weightedExp += w * (row[i] * col[j] / total)
		}
	}
	if weightedExp == 0 {
		return 0
	}
	return 1.0 - (weightedObs / weightedExp)
}

func PearsonCorrelation(xs, ys []float64) float64 {
	if len(xs) != len(ys) || len(xs) < 2 {
		return 0
	}
	var sumX, sumY float64
	for i := range xs {
		sumX += xs[i]
		sumY += ys[i]
	}
	meanX := sumX / float64(len(xs))
	meanY := sumY / float64(len(ys))
	var cov, varX, varY float64
	for i := range xs {
		dx := xs[i] - meanX
		dy := ys[i] - meanY
		cov += dx * dy
		varX += dx * dx
		varY += dy * dy
	}
	if varX <= 0 || varY <= 0 {
		return 0
	}
	return cov / math.Sqrt(varX*varY)
}

func effectiveHumanScore(item models.CalibrationQueueItem) (int, bool) {
	if item.AdjudicatedScore != nil {
		return *item.AdjudicatedScore, true
	}
	if len(item.Reviews) == 0 {
		return 0, false
	}
	scores := make([]int, len(item.Reviews))
	for i, rev := range item.Reviews {
		scores[i] = rev.RubricScore
	}
	sort.Ints(scores)
	mid := len(scores) / 2
	if len(scores)%2 == 1 {
		return scores[mid], true
	}
	return int(math.Round(float64(scores[mid-1]+scores[mid]) / 2.0)), true
}

func ComputeCalibrationSkillMetrics(skill string, items []models.CalibrationQueueItem) models.CalibrationSkillMetrics {
	metrics := models.CalibrationSkillMetrics{
		Skill:       skill,
		DriftSlices: []models.CalibrationDriftSlice{},
	}
	if len(items) == 0 {
		return metrics
	}
	humanInts := make([]int, 0, len(items))
	modelInts := make([]int, 0, len(items))
	humanFloats := make([]float64, 0, len(items))
	modelFloats := make([]float64, 0, len(items))

	type sliceKey struct {
		version  string
		provider string
	}
	type sliceAccum struct {
		h []int
		m []int
	}
	slices := map[sliceKey]*sliceAccum{}

	var hhLeft, hhRight []int
	adjudicated := 0
	for _, it := range items {
		h, ok := effectiveHumanScore(it)
		if !ok {
			continue
		}
		if it.AdjudicatedScore != nil {
			adjudicated++
		}
		humanInts = append(humanInts, h)
		modelInts = append(modelInts, it.ModelRubricScore)
		humanFloats = append(humanFloats, float64(h))
		modelFloats = append(modelFloats, float64(it.ModelRubricScore))

		k := sliceKey{version: it.EvaluatorVersion, provider: it.Provider}
		if k.version == "" {
			k.version = "unknown"
		}
		if k.provider == "" {
			k.provider = "rule"
		}
		acc := slices[k]
		if acc == nil {
			acc = &sliceAccum{}
			slices[k] = acc
		}
		acc.h = append(acc.h, h)
		acc.m = append(acc.m, it.ModelRubricScore)

		if len(it.Reviews) >= 2 {
			hhLeft = append(hhLeft, it.Reviews[0].RubricScore)
			hhRight = append(hhRight, it.Reviews[1].RubricScore)
		}
	}

	if len(humanInts) == 0 {
		return metrics
	}
	metrics.ReviewedCount = len(humanInts)
	metrics.AdjudicatedCount = adjudicated
	metrics.HumanModelQWK = round3(QuadraticWeightedKappa(humanInts, modelInts))
	metrics.PearsonR = round3(PearsonCorrelation(humanFloats, modelFloats))
	if len(hhLeft) >= 2 {
		metrics.HumanHumanQWK = round3(QuadraticWeightedKappa(hhLeft, hhRight))
	}

	var absErr, bias float64
	for i := range humanInts {
		diff := float64(modelInts[i] - humanInts[i])
		absErr += math.Abs(diff)
		bias += diff
	}
	n := float64(len(humanInts))
	metrics.MAE = round3(absErr / n)
	metrics.MeanBias = round3(bias / n)
	metrics.DriftAlert = metrics.ReviewedCount >= 10 && (metrics.HumanModelQWK < 0.70 || math.Abs(metrics.MeanBias) >= 0.45)

	for k, acc := range slices {
		var sAbs, sBias float64
		for i := range acc.h {
			d := float64(acc.m[i] - acc.h[i])
			sAbs += math.Abs(d)
			sBias += d
		}
		cnt := float64(len(acc.h))
		metrics.DriftSlices = append(metrics.DriftSlices, models.CalibrationDriftSlice{
			EvaluatorVersion: k.version,
			Provider:         k.provider,
			Count:            len(acc.h),
			HumanModelQWK:    round3(QuadraticWeightedKappa(acc.h, acc.m)),
			MAE:              round3(sAbs / cnt),
			MeanBias:         round3(sBias / cnt),
		})
	}
	sort.Slice(metrics.DriftSlices, func(i, j int) bool {
		if metrics.DriftSlices[i].Count != metrics.DriftSlices[j].Count {
			return metrics.DriftSlices[i].Count > metrics.DriftSlices[j].Count
		}
		return metrics.DriftSlices[i].EvaluatorVersion < metrics.DriftSlices[j].EvaluatorVersion
	})
	return metrics
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
