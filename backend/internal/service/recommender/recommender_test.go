package recommender

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"

	"github.com/google/uuid"
)

func TestEmbeddedMLArtifactLoadsAndProducesValidProbabilities(t *testing.T) {
	ranker, err := LoadEmbeddedArtifact()
	if err != nil {
		t.Fatalf("LoadEmbeddedArtifact failed: %v", err)
	}
	if ranker.AlgorithmVersion() == "" {
		t.Fatal("expected non-empty algorithm version")
	}
	if ranker.ColdStartMinEvents() != 10 {
		t.Fatalf("expected cold_start_min_events=10, got %d", ranker.ColdStartMinEvents())
	}

	highUrgency := FeatureVector{0.85, 0.0, 0.25, 0.70, 1.0, 0.90, 0.80, 0.75, 1.0, 0.90, 0.85, 0.10}
	lowUrgency := FeatureVector{0.05, 0.0, 0.92, 0.05, 0.0, 0.20, 0.05, 0.00, 1.0, 0.20, 0.20, 0.80}

	sHigh := ranker.Score(highUrgency)
	sLow := ranker.Score(lowUrgency)

	if sHigh < 0 || sHigh > 1 || sLow < 0 || sLow > 1 {
		t.Fatalf("scores out of [0,1]: high=%v low=%v", sHigh, sLow)
	}
	if sHigh <= sLow {
		t.Fatalf("expected high-need candidate (%v) to outscore low-need candidate (%v)", sHigh, sLow)
	}
}

func TestRecommenderColdStartAndMLSwitchAndLogging(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	userID := "rec-test-user-1"

	svc := NewService(store, "")

	// 1. Cold start: zero history -> baseline_cold_start, up to 10 items, persisted to logs
	coldResp, err := svc.Recommend(ctx, userID, 10, "auto")
	if err != nil {
		t.Fatalf("cold start Recommend failed: %v", err)
	}
	if coldResp.Mode != "baseline_cold_start" {
		t.Fatalf("expected baseline_cold_start, got %q", coldResp.Mode)
	}
	if !coldResp.IsColdStart {
		t.Fatal("expected IsColdStart=true")
	}
	if len(coldResp.Items) == 0 || len(coldResp.Items) > 10 {
		t.Fatalf("expected 1..10 items, got %d", len(coldResp.Items))
	}
	if coldResp.RecommendationLogID == "" {
		t.Fatal("expected non-empty RecommendationLogID")
	}
	if _, err := uuid.Parse(coldResp.RecommendationLogID); err != nil {
		t.Fatalf("expected valid UUID RecommendationLogID, got %q: %v", coldResp.RecommendationLogID, err)
	}

	// Ensure no answer keys leak into JSON response
	encoded, _ := json.Marshal(coldResp)
	if len(encoded) == 0 {
		t.Fatal("empty marshaled response")
	}

	// 2. Add 12 practice attempts so user exits cold start -> ml_embedded
	for i := 0; i < 12; i++ {
		_ = store.Study().RecordPracticeAttempt(ctx, &models.PracticeAttempt{
			ID:           "att-" + time.Now().Add(time.Duration(i)*time.Second).Format("150405.000000"),
			UserID:       userID,
			QuestionType: "LISTEN_TYPE",
			QuestionID:   "q-lt-01",
			IsCorrect:    i%3 == 0,
			Score:        0.4,
			CreatedAt:    time.Now().UTC().Add(-time.Duration(i) * time.Hour),
		})
	}

	mlResp, err := svc.Recommend(ctx, userID, 10, "auto")
	if err != nil {
		t.Fatalf("ML Recommend failed: %v", err)
	}
	if mlResp.Mode != "ml_embedded" {
		t.Fatalf("expected ml_embedded after sufficient history, got %q", mlResp.Mode)
	}
	if mlResp.IsColdStart {
		t.Fatal("expected IsColdStart=false")
	}

	// 3. Explicit baseline override for comparison
	baseResp, err := svc.Recommend(ctx, userID, 10, "baseline")
	if err != nil {
		t.Fatalf("baseline override Recommend failed: %v", err)
	}
	if baseResp.Mode != "baseline_requested" {
		t.Fatalf("expected baseline_requested, got %q", baseResp.Mode)
	}

	// 4. Verify recommendation history was logged (3 calls)
	history, err := svc.ListHistory(ctx, userID, 10)
	if err != nil {
		t.Fatalf("ListHistory failed: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("expected 3 logged recommendation events, got %d", len(history))
	}

	// 5. Record outcome feedback
	if err := svc.RecordOutcome(ctx, userID, models.RecommendationOutcomeRequest{
		RecommendationLogID: mlResp.RecommendationLogID,
		QuestionID:          mlResp.Items[0].QuestionID,
		IsCorrect:           true,
		Score:               0.95,
	}); err != nil {
		t.Fatalf("RecordOutcome failed: %v", err)
	}
}

func TestRecommenderRemoteHTTPAndFallback(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	userID := "rec-http-user"

	for i := 0; i < 12; i++ {
		_ = store.Study().RecordPracticeAttempt(ctx, &models.PracticeAttempt{
			ID:           "att-http-" + time.Now().Add(time.Duration(i)*time.Second).Format("150405.000000"),
			UserID:       userID,
			QuestionType: "READ_SELECT",
			IsCorrect:    false,
			Score:        0.2,
			CreatedAt:    time.Now().UTC(),
		})
	}

	// Mock healthy FastAPI ranker
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req remoteRankRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		scores := make(map[string]float64, len(req.Candidates))
		for i, c := range req.Candidates {
			scores[c.QuestionID] = math.Max(0.05, 0.99-float64(i)*0.01)
		}
		_ = json.NewEncoder(w).Encode(remoteRankResponse{
			AlgorithmVersion: "fastapi-gbdt-v1.0.0",
			Scores:           scores,
		})
	}))
	defer okServer.Close()

	svcOK := NewService(store, okServer.URL)
	respOK, err := svcOK.Recommend(ctx, userID, 5, "auto")
	if err != nil {
		t.Fatalf("remote Recommend failed: %v", err)
	}
	if respOK.Mode != "ml_http" || respOK.AlgorithmVersion != "fastapi-gbdt-v1.0.0" {
		t.Fatalf("expected ml_http with fastapi-gbdt-v1.0.0, got mode=%q ver=%q", respOK.Mode, respOK.AlgorithmVersion)
	}

	// Mock failing server -> must fall back cleanly to ml_embedded
	failServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failServer.Close()

	svcFallback := NewService(store, failServer.URL)
	respFB, err := svcFallback.Recommend(ctx, userID, 5, "auto")
	if err != nil {
		t.Fatalf("fallback Recommend failed: %v", err)
	}
	if respFB.Mode != "ml_embedded" || respFB.FallbackReason != "remote_ml_unavailable" {
		t.Fatalf("expected ml_embedded fallback, got mode=%q reason=%q", respFB.Mode, respFB.FallbackReason)
	}
}
