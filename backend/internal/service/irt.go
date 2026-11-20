package service

import (
	"det-academy-backend/internal/models"
	"math"
	mathRand "math/rand"
	"sort"
)

// IRTResponsePoint captures an item's 2PL IRT parameters and the candidate's
// observed score ratio in [0.0, 1.0].
type IRTResponsePoint struct {
	DifficultyB     float64
	DiscriminationA float64
	ScoreRatio      float64
}

func itemDifficultyB(q *models.Question, fallbackBand string) float64 {
	if q != nil && q.IrtB != nil {
		return *q.IrtB
	}
	if q != nil && q.DifficultyBand != "" {
		return thetaForDifficultyBand(q.DifficultyBand)
	}
	return thetaForDifficultyBand(fallbackBand)
}

func itemDiscriminationA(q *models.Question) float64 {
	if q != nil && q.IrtA != nil && *q.IrtA > 0 {
		return *q.IrtA
	}
	return DefaultDiscrimA
}

// FisherInformation2PL computes 2PL item information I(theta) = D^2 * a^2 * P * (1 - P).
func FisherInformation2PL(theta, b, a float64) float64 {
	if a <= 0 {
		a = DefaultDiscrimA
	}
	p := ProbabilityCorrect2PL(theta, b, a)
	return ScalingConstantD * ScalingConstantD * a * a * p * (1.0 - p)
}

// EstimateThetaEAP computes Bayesian Expected A Posteriori (EAP) ability
// estimate and posterior standard error SE(theta) via 71-point Gauss-style quadrature
// across [-3.5, +3.5] with a Normal(priorMean, priorSD^2) prior.
func EstimateThetaEAP(priorMean, priorSD float64, items []IRTResponsePoint) (float64, float64) {
	if priorSD <= 0 {
		priorSD = 1.25
	}
	if len(items) == 0 {
		return math.Max(-3.0, math.Min(3.0, priorMean)), priorSD
	}

	const (
		gridMin  = -3.5
		gridMax  = 3.5
		gridStep = 0.1
		nPoints  = 71
	)

	thetas := make([]float64, nPoints)
	logPost := make([]float64, nPoints)
	maxLog := math.Inf(-1)

	for k := 0; k < nPoints; k++ {
		theta := gridMin + float64(k)*gridStep
		thetas[k] = theta
		z := (theta - priorMean) / priorSD
		lp := -0.5 * z * z

		for _, it := range items {
			a := it.DiscriminationA
			if a <= 0 {
				a = DefaultDiscrimA
			}
			y := math.Max(0.0, math.Min(1.0, it.ScoreRatio))
			p := ProbabilityCorrect2PL(theta, it.DifficultyB, a)
			p = math.Max(1e-6, math.Min(1.0-1e-6, p))
			lp += y*math.Log(p) + (1.0-y)*math.Log(1.0-p)
		}

		logPost[k] = lp
		if lp > maxLog {
			maxLog = lp
		}
	}

	weights := make([]float64, nPoints)
	sumW := 0.0
	for k := 0; k < nPoints; k++ {
		w := math.Exp(logPost[k] - maxLog)
		weights[k] = w
		sumW += w
	}
	if sumW <= 0 || math.IsNaN(sumW) {
		return math.Max(-3.0, math.Min(3.0, priorMean)), priorSD
	}

	eap := 0.0
	for k := 0; k < nPoints; k++ {
		eap += thetas[k] * (weights[k] / sumW)
	}

	variance := 0.0
	for k := 0; k < nPoints; k++ {
		diff := thetas[k] - eap
		variance += diff * diff * (weights[k] / sumW)
	}
	se := math.Max(0.05, math.Sqrt(math.Max(0.0, variance)))
	return math.Max(-3.0, math.Min(3.0, eap)), se
}

// SelectMaxInformationQuestions ranks candidates by 2PL Fisher Information at
// the learner's current theta and performs randomesque sampling from the top
// informative pool to balance psychometric precision with exposure control.
func SelectMaxInformationQuestions(theta float64, candidates []models.Question, count int, rng *mathRand.Rand) []models.Question {
	if count <= 0 || len(candidates) <= count {
		out := make([]models.Question, len(candidates))
		copy(out, candidates)
		return out
	}

	type scored struct {
		q    models.Question
		info float64
		tie  float64
	}
	ranked := make([]scored, len(candidates))
	for i := range candidates {
		q := candidates[i]
		b := itemDifficultyB(&q, q.DifficultyBand)
		a := itemDiscriminationA(&q)
		tie := 0.0
		if rng != nil {
			tie = rng.Float64() * 1e-6
		}
		ranked[i] = scored{
			q:    q,
			info: FisherInformation2PL(theta, b, a),
			tie:  tie,
		}
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		return (ranked[i].info + ranked[i].tie) > (ranked[j].info + ranked[j].tie)
	})

	// Randomesque top-K pool: 2x count (min count+3) keeps exposure balanced
	// while strongly favoring maximum information near current theta.
	poolSize := count * 2
	if poolSize < count+3 {
		poolSize = count + 3
	}
	if poolSize > len(ranked) {
		poolSize = len(ranked)
	}

	pool := make([]models.Question, poolSize)
	for i := 0; i < poolSize; i++ {
		pool[i] = ranked[i].q
	}
	if rng != nil {
		rng.Shuffle(len(pool), func(i, j int) {
			pool[i], pool[j] = pool[j], pool[i]
		})
	}
	return pool[:count]
}
