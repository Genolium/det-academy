package service

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestQuadraticWeightedKappaAndDriftReport(t *testing.T) {
	// Exact agreement => QWK = 1.0
	if q := QuadraticWeightedKappa([]int{1, 2, 3, 4, 5}, []int{1, 2, 3, 4, 5}); math.Abs(q-1.0) > 1e-9 {
		t.Fatalf("expected QWK=1.0 for exact match, got %v", q)
	}
	// Systematic inverse ratings => low / negative QWK
	if q := QuadraticWeightedKappa([]int{1, 2, 4, 5}, []int{5, 4, 2, 1}); q >= 0 {
		t.Fatalf("expected negative QWK for opposite ratings, got %v", q)
	}

	store := memory.New()
	ctx := context.Background()
	consentedUser := uuid.NewString()
	unconsentedUser := uuid.NewString()
	reviewerA := uuid.NewString()
	reviewerB := uuid.NewString()

	if err := store.Users().SetCalibrationConsent(ctx, consentedUser, true, "2026-10-29"); err != nil {
		t.Fatal(err)
	}

	sessConsented := &models.TestSession{ID: uuid.NewString(), UserID: consentedUser, Status: "COMPLETED", Mode: "full", StageName: "COMPLETED"}
	sessUnconsented := &models.TestSession{ID: uuid.NewString(), UserID: unconsentedUser, Status: "COMPLETED", Mode: "full", StageName: "COMPLETED"}
	_ = store.Sessions().Create(ctx, sessConsented)
	_ = store.Sessions().Create(ctx, sessUnconsented)

	evSpeak := uuid.NewString()
	evWrite := uuid.NewString()
	evHidden := uuid.NewString()
	_ = store.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evSpeak, SessionID: sessConsented.ID, QuestionID: "q-sp-01", QuestionType: "SPEAK_PHOTO",
		Status: "COMPLETED", Score: 120, Transcript: "People are working together.", Provider: "yandex", EvaluatorVersion: "v2.1", CreatedAt: time.Now(),
	})
	_ = store.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evWrite, SessionID: sessConsented.ID, QuestionID: "q-ws-01", QuestionType: "WRITING_SAMPLE",
		Status: "COMPLETED", Score: 95, Provider: "yandex", EvaluatorVersion: "v2.1", CreatedAt: time.Now(),
	})
	_ = store.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evHidden, SessionID: sessUnconsented.ID, QuestionID: "q-ws-02", QuestionType: "WRITING_SAMPLE",
		Status: "COMPLETED", Score: 110, Provider: "rule", EvaluatorVersion: "v1.0", CreatedAt: time.Now(),
	})

	svc := NewCalibrationService(store.Calibration())
	queue, err := svc.ListQueue(ctx, "all", reviewerA, 50)
	if err != nil {
		t.Fatalf("ListQueue: %v", err)
	}
	if len(queue) != 2 {
		t.Fatalf("expected 2 consented queue items (excluding unconsented), got %d", len(queue))
	}

	// Submit two dual reviews on evSpeak (agreement) and one on evWrite
	if _, err := svc.SubmitReview(ctx, reviewerA, models.SubmitCalibrationReviewRequest{EvaluationID: evSpeak, RubricScore: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitReview(ctx, reviewerB, models.SubmitCalibrationReviewRequest{EvaluationID: evSpeak, RubricScore: 4, IsAdjudication: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitReview(ctx, reviewerA, models.SubmitCalibrationReviewRequest{EvaluationID: evWrite, RubricScore: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitReview(ctx, reviewerA, models.SubmitCalibrationReviewRequest{EvaluationID: evHidden, RubricScore: 3}); err == nil {
		t.Fatalf("expected error submitting calibration review for unconsented evaluation")
	}

	report, err := svc.GetReport(ctx)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if report.Overall.ReviewedCount != 2 {
		t.Fatalf("expected Overall.ReviewedCount=2, got %d", report.Overall.ReviewedCount)
	}
	if report.Speaking.ReviewedCount != 1 || report.Writing.ReviewedCount != 1 {
		t.Fatalf("expected Speaking=1 and Writing=1, got %d / %d", report.Speaking.ReviewedCount, report.Writing.ReviewedCount)
	}
	if report.Speaking.HumanModelQWK != 1.0 {
		t.Fatalf("expected Speaking QWK=1.0, got %v", report.Speaking.HumanModelQWK)
	}
}
