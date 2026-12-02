package recommender

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// RemoteHTTPRanker optionally delegates scoring to the Python FastAPI ML
// microservice (ml/service.py) with a strict timeout so the caller can fall
// back to EmbeddedMLRanker or BaselineRanker without degrading UX.
type RemoteHTTPRanker struct {
	baseURL string
	client  *http.Client
}

type remoteCandidate struct {
	QuestionID string    `json:"question_id"`
	Features   []float64 `json:"features"`
}

type remoteRankRequest struct {
	Candidates []remoteCandidate `json:"candidates"`
}

type remoteRankResponse struct {
	AlgorithmVersion string             `json:"algorithm_version"`
	Scores           map[string]float64 `json:"scores"`
}

// NewRemoteHTTPRanker creates a client for RECOMMENDER_HTTP_URL.
// Returns nil when baseURL is empty.
func NewRemoteHTTPRanker(baseURL string, timeout time.Duration) *RemoteHTTPRanker {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	return &RemoteHTTPRanker{
		baseURL: trimmed,
		client: &http.Client{
			Timeout: timeout,
		},
	}
}

// Rank sends extracted feature vectors to the external Python ML service.
func (r *RemoteHTTPRanker) Rank(ctx context.Context, candidates map[string]FeatureVector) (map[string]float64, string, error) {
	if r == nil || len(candidates) == 0 {
		return nil, "", fmt.Errorf("remote ranker unavailable")
	}

	reqBody := remoteRankRequest{
		Candidates: make([]remoteCandidate, 0, len(candidates)),
	}
	for qid, fv := range candidates {
		slice := make([]float64, FeatureCount)
		copy(slice, fv[:])
		reqBody.Candidates = append(reqBody.Candidates, remoteCandidate{
			QuestionID: qid,
			Features:   slice,
		})
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, "", fmt.Errorf("marshal remote rank request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/rank", bytes.NewReader(payload))
	if err != nil {
		return nil, "", fmt.Errorf("create remote rank request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("remote rank request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("remote rank returned status %d", resp.StatusCode)
	}

	var parsed remoteRankResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&parsed); err != nil {
		return nil, "", fmt.Errorf("decode remote rank response: %w", err)
	}
	if len(parsed.Scores) == 0 {
		return nil, "", fmt.Errorf("remote rank returned empty scores")
	}
	version := parsed.AlgorithmVersion
	if version == "" {
		version = "ml-http-v1"
	}
	return parsed.Scores, version, nil
}
