package recommender

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type parityVector struct {
	Features      []float64 `json:"features"`
	ExpectedScore float64   `json:"expected_score"`
}

type paritySuite struct {
	AlgorithmVersion string         `json:"algorithm_version"`
	ModelType        string         `json:"model_type"`
	Tolerance        float64        `json:"tolerance"`
	Vectors          []parityVector `json:"vectors"`
}

func TestPythonGoIEEE754ParityStrict(t *testing.T) {
	ranker, err := LoadEmbeddedArtifact()
	if err != nil {
		t.Fatalf("LoadEmbeddedArtifact failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join("artifacts", "parity_vectors.json"))
	if err != nil {
		t.Fatalf("read parity_vectors.json failed: %v", err)
	}

	var suite paritySuite
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatalf("decode parity_vectors.json failed: %v", err)
	}
	if len(suite.Vectors) == 0 {
		t.Fatal("parity_vectors.json contains zero test vectors")
	}
	if suite.AlgorithmVersion != ranker.AlgorithmVersion() {
		t.Fatalf("version mismatch: parity=%q artifact=%q", suite.AlgorithmVersion, ranker.AlgorithmVersion())
	}

	tol := 1e-9
	if suite.Tolerance > 0 && suite.Tolerance < tol {
		tol = suite.Tolerance
	}

	var maxDiff float64
	for idx, vec := range suite.Vectors {
		if len(vec.Features) != FeatureCount {
			t.Fatalf("vector %d length %d != FeatureCount %d", idx, len(vec.Features), FeatureCount)
		}
		var fv FeatureVector
		copy(fv[:], vec.Features)
		got := ranker.Score(fv)
		diff := math.Abs(got - vec.ExpectedScore)
		if diff > maxDiff {
			maxDiff = diff
		}
		if diff >= tol {
			t.Fatalf("vector %d parity violation: go=%.12f python=%.12f diff=%g >= tol=%g", idx, got, vec.ExpectedScore, diff, tol)
		}
	}
	t.Logf("Verified %d Python<->Go parity vectors for %s (max abs diff = %.3e < %.1e)", len(suite.Vectors), ranker.AlgorithmVersion(), maxDiff, tol)
}
