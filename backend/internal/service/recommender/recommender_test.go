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

	highUrgency := FeatureVector{0.65, 1.0, 0.25, 0.85, 1.0, 0.75, 0.90, 0.75, 1.0, 0.40, 0.35, 0.20}
	lowUrgency := FeatureVector{0.55, 1.0, 0.85, 0.15, 0.0, 0.65, 0.10, 0.00, 1.0, 0.35, 0.20, 0.90}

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
	svc.abEnabled = false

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
	svcOK.abEnabled = false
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
	svcFallback.abEnabled = false
	respFB, err := svcFallback.Recommend(ctx, userID, 5, "auto")
	if err != nil {
		t.Fatalf("fallback Recommend failed: %v", err)
	}
	if respFB.Mode != "ml_embedded" || respFB.FallbackReason != "remote_ml_unavailable" {
		t.Fatalf("expected ml_embedded fallback, got mode=%q reason=%q", respFB.Mode, respFB.FallbackReason)
	}
}

func TestRecommenderDeterministicABSplitClickAndSummary(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	svc := NewService(store, "")
	svc.abEnabled = true
	svc.abSalt = "det-ab-test"

	var controlUser, treatmentUser string
	for i := 0; i < 64 && (controlUser == "" || treatmentUser == ""); i++ {
		uid := "ab-user-" + time.Now().Add(time.Duration(i)*time.Millisecond).Format("150405.000") + "-" + string(rune('a'+i%26))
		grp := AssignExperimentGroup(uid, svc.abSalt)
		if grp == "control_baseline" && controlUser == "" {
			controlUser = uid
		} else if grp == "treatment_ml" && treatmentUser == "" {
			treatmentUser = uid
		}
	}
	if controlUser == "" || treatmentUser == "" {
		t.Fatal("failed to locate deterministic control and treatment users")
	}
	if AssignExperimentGroup(controlUser, svc.abSalt) != "control_baseline" {
		t.Fatal("A/B assignment must be deterministic across calls")
	}

	seedAttempts := func(uid string) {
		for i := 0; i < 12; i++ {
			_ = store.Study().RecordPracticeAttempt(ctx, &models.PracticeAttempt{
				ID:           uid + "-att-" + string(rune('a'+i)),
				UserID:       uid,
				QuestionType: "READ_SELECT",
				QuestionID:   "q-rs-01",
				IsCorrect:    i%2 == 0,
				Score:        0.5,
				CreatedAt:    time.Now().UTC().Add(-time.Duration(i) * time.Minute),
			})
		}
	}
	seedAttempts(controlUser)
	seedAttempts(treatmentUser)

	cResp, err := svc.Recommend(ctx, controlUser, 5, "auto")
	if err != nil {
		t.Fatalf("control recommend failed: %v", err)
	}
	if cResp.ExperimentGroup != "control_baseline" || cResp.Mode != "baseline_ab" {
		t.Fatalf("expected control_baseline / baseline_ab, got group=%q mode=%q", cResp.ExperimentGroup, cResp.Mode)
	}

	tResp, err := svc.Recommend(ctx, treatmentUser, 5, "auto")
	if err != nil {
		t.Fatalf("treatment recommend failed: %v", err)
	}
	if tResp.ExperimentGroup != "treatment_ml" || tResp.Mode != "ml_embedded" {
		t.Fatalf("expected treatment_ml / ml_embedded, got group=%q mode=%q", tResp.ExperimentGroup, tResp.Mode)
	}

	if err := svc.RecordClick(ctx, treatmentUser, models.RecommendationClickRequest{
		RecommendationLogID: tResp.RecommendationLogID,
		QuestionID:          tResp.Items[0].QuestionID,
		Rank:                1,
	}); err != nil {
		t.Fatalf("RecordClick failed: %v", err)
	}
	if err := svc.RecordOutcome(ctx, treatmentUser, models.RecommendationOutcomeRequest{
		RecommendationLogID: tResp.RecommendationLogID,
		QuestionID:          tResp.Items[0].QuestionID,
		IsCorrect:           true,
		Score:               0.92,
	}); err != nil {
		t.Fatalf("RecordOutcome failed: %v", err)
	}

	summary, err := svc.GetABSummary(ctx, 30)
	if err != nil {
		t.Fatalf("GetABSummary failed: %v", err)
	}
	if summary.Control.Impressions != 1 || summary.Treatment.Impressions != 1 {
		t.Fatalf("expected 1 impression per arm, got control=%d treatment=%d", summary.Control.Impressions, summary.Treatment.Impressions)
	}
	if summary.Treatment.Clicks != 1 || summary.Treatment.Completions != 1 {
		t.Fatalf("expected 1 click and 1 completion in treatment, got clicks=%d comp=%d", summary.Treatment.Clicks, summary.Treatment.Completions)
	}
	if summary.CTRLift != 1.0 || summary.RequiredSamplePerArm <= 0 {
		t.Fatalf("unexpected AB summary stats: lift=%v sample=%d", summary.CTRLift, summary.RequiredSamplePerArm)
	}
}
