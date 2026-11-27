package recommender

// BaselineVersion identifies the deterministic cold-start & fallback ranker.
const BaselineVersion = "baseline-v1.0.0"

// BaselineScore computes the deterministic heuristic score in [0, 1].
// It matches ml/features.py:baseline_score identically so offline Python
// evaluation and online Go inference are 100% consistent.
func BaselineScore(fv FeatureVector) float64 {
	raw := 0.28*fv[4] +
		0.24*fv[0] +
		0.14*fv[1] +
		0.12*(1.0-fv[2]) +
		0.10*fv[3] +
		0.08*fv[5] +
		0.06*fv[6] +
		0.05*fv[7] +
		0.04*fv[8] +
		0.04*fv[10] -
		0.10*fv[11]
	return clamp01(raw)
}
