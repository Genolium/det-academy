package recommender

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

//go:embed artifacts/model_v1.json
var embeddedModelV1 []byte

// TreeNode represents either a split node or a leaf in an exported GBDT tree.
type TreeNode struct {
	Feature   int       `json:"feature,omitempty"`
	Threshold float64   `json:"threshold,omitempty"`
	Left      *TreeNode `json:"left,omitempty"`
	Right     *TreeNode `json:"right,omitempty"`
	Leaf      *float64  `json:"leaf,omitempty"`
}

// MLArtifact mirrors the JSON schema exported by ml/train_and_eval.py.
type MLArtifact struct {
	ModelType          string     `json:"model_type"` // gbdt_binary | logreg_binary
	AlgorithmVersion   string     `json:"algorithm_version"`
	ColdStartMinEvents int        `json:"cold_start_min_events"`
	FeatureNames       []string   `json:"feature_names"`
	BaseScore          float64    `json:"base_score"`
	LearningRate       float64    `json:"learning_rate"`
	Trees              []TreeNode `json:"trees,omitempty"`
	Weights            []float64  `json:"weights,omitempty"`
	Bias               float64    `json:"bias,omitempty"`
}

// EmbeddedMLRanker executes the Python-trained ML artifact directly in Go
// with sub-millisecond latency and zero external process overhead.
type EmbeddedMLRanker struct {
	artifact MLArtifact
}

// LoadEmbeddedArtifact parses the go:embed model_v1.json artifact.
func LoadEmbeddedArtifact() (*EmbeddedMLRanker, error) {
	return LoadArtifactFromBytes(embeddedModelV1)
}

// LoadArtifactFromBytes validates and loads an exported ML artifact JSON payload.
func LoadArtifactFromBytes(data []byte) (*EmbeddedMLRanker, error) {
	var art MLArtifact
	if err := json.Unmarshal(data, &art); err != nil {
		return nil, fmt.Errorf("parse ML artifact: %w", err)
	}
	if len(art.FeatureNames) != FeatureCount {
		return nil, fmt.Errorf("ML artifact expects %d features, got %d", FeatureCount, len(art.FeatureNames))
	}
	for i, name := range art.FeatureNames {
		if name != FeatureNames[i] {
			return nil, fmt.Errorf("ML artifact feature mismatch at index %d: got %q, want %q", i, name, FeatureNames[i])
		}
	}
	if art.ColdStartMinEvents <= 0 {
		art.ColdStartMinEvents = 10
	}
	if art.AlgorithmVersion == "" {
		art.AlgorithmVersion = "ml-embedded-v1"
	}
	switch art.ModelType {
	case "gbdt_binary":
		if len(art.Trees) == 0 {
			return nil, fmt.Errorf("gbdt_binary artifact has no trees")
		}
	case "logreg_binary":
		if len(art.Weights) != FeatureCount {
			return nil, fmt.Errorf("logreg_binary artifact weights length %d != %d", len(art.Weights), FeatureCount)
		}
	default:
		return nil, fmt.Errorf("unsupported ML artifact model_type %q", art.ModelType)
	}
	return &EmbeddedMLRanker{artifact: art}, nil
}

func (r *EmbeddedMLRanker) AlgorithmVersion() string {
	return r.artifact.AlgorithmVersion
}

func (r *EmbeddedMLRanker) ColdStartMinEvents() int {
	return r.artifact.ColdStartMinEvents
}

func sigmoid(x float64) float64 {
	if x >= 35 {
		return 1.0
	}
	if x <= -35 {
		return 0.0
	}
	return 1.0 / (1.0 + math.Exp(-x))
}

func evalTree(node *TreeNode, fv FeatureVector) float64 {
	cur := node
	for cur != nil {
		if cur.Leaf != nil {
			return *cur.Leaf
		}
		if cur.Feature < 0 || cur.Feature >= FeatureCount {
			return 0.0
		}
		if fv[cur.Feature] <= cur.Threshold {
			cur = cur.Left
		} else {
			cur = cur.Right
		}
	}
	return 0.0
}

// Score returns the predicted learning-gain probability in [0, 1].
// Matches ml/features.py:predict_artifact to floating-point precision.
func (r *EmbeddedMLRanker) Score(fv FeatureVector) float64 {
	switch r.artifact.ModelType {
	case "gbdt_binary":
		margin := r.artifact.BaseScore
		for i := range r.artifact.Trees {
			margin += r.artifact.LearningRate * evalTree(&r.artifact.Trees[i], fv)
		}
		return clamp01(sigmoid(margin))
	case "logreg_binary":
		margin := r.artifact.Bias
		for i := 0; i < FeatureCount; i++ {
			margin += r.artifact.Weights[i] * fv[i]
		}
		return clamp01(sigmoid(margin))
	default:
		return BaselineScore(fv)
	}
}
