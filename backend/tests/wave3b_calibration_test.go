package tests

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWave3BPostgresDualCalibrationQueueAndReport(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()

	consentedUser := &models.User{
		ID: uuid.NewString(), Email: "cal-consented@test.local", PasswordHash: "x", Name: "Consented", Role: "student", EmailVerified: true,
	}
	unconsentedUser := &models.User{
		ID: uuid.NewString(), Email: "cal-hidden@test.local", PasswordHash: "x", Name: "Hidden", Role: "student", EmailVerified: true,
	}
	raterA := &models.User{
		ID: uuid.NewString(), Email: "rater-a@test.local", PasswordHash: "x", Name: "Rater A", Role: "admin", EmailVerified: true,
	}
	raterB := &models.User{
		ID: uuid.NewString(), Email: "rater-b@test.local", PasswordHash: "x", Name: "Rater B", Role: "admin", EmailVerified: true,
	}
	for _, u := range []*models.User{consentedUser, unconsentedUser, raterA, raterB} {
		if err := storage.Users().Create(ctx, u); err != nil {
			t.Fatalf("Create user %s: %v", u.Email, err)
		}
	}

	if err := storage.Users().SetCalibrationConsent(ctx, consentedUser.ID, true, "2026-10-29"); err != nil {
		t.Fatalf("SetCalibrationConsent: %v", err)
	}

	sessC := &models.TestSession{
		ID: uuid.NewString(), UserID: consentedUser.ID, CandidateName: "SecretName",
		Status: "COMPLETED", StageName: "COMPLETED", Mode: "full",
	}
	sessU := &models.TestSession{
		ID: uuid.NewString(), UserID: unconsentedUser.ID, CandidateName: "Unconsented",
		Status: "COMPLETED", StageName: "COMPLETED", Mode: "full",
	}
	_ = storage.Sessions().Create(ctx, sessC)
	_ = storage.Sessions().Create(ctx, sessU)

	evSpeak := uuid.NewString()
	evWrite := uuid.NewString()
	evHidden := uuid.NewString()
	_ = storage.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evSpeak, SessionID: sessC.ID, QuestionID: "q-sp-01", QuestionType: "SPEAK_PHOTO",
		Status: "COMPLETED", Score: 120, Transcript: "They are collaborating at a wooden table.", Provider: "yandex", EvaluatorVersion: "v2.2", CreatedAt: time.Now(),
	})
	_ = storage.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evWrite, SessionID: sessC.ID, QuestionID: "q-ws-01", QuestionType: "WRITING_SAMPLE",
		Status: "COMPLETED", Score: 95, Provider: "yandex", EvaluatorVersion: "v2.2", CreatedAt: time.Now(),
	})
	_ = storage.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID: evHidden, SessionID: sessU.ID, QuestionID: "q-ws-02", QuestionType: "WRITING_SAMPLE",
		Status: "COMPLETED", Score: 120, Provider: "rule", EvaluatorVersion: "v1.0", CreatedAt: time.Now(),
	})
	_ = storage.Sessions().RecordResponse(ctx, &models.QuestionResponse{
		ID: uuid.NewString(), SessionID: sessC.ID, QuestionID: "q-ws-01",
		UserResponse: []byte(`{"text":"Practical training connects concepts with real workplaces."}`), RawScore: 0.7,
	})

	calSvc := service.NewCalibrationService(storage.Calibration())
	speakQueue, err := calSvc.ListQueue(ctx, "speaking", raterA.ID, 50)
	if err != nil {
		t.Fatalf("ListQueue speaking: %v", err)
	}
	if len(speakQueue) != 1 || speakQueue[0].EvaluationID != evSpeak {
		t.Fatalf("expected 1 consented speaking item, got %+v", speakQueue)
	}

	writeQueue, err := calSvc.ListQueue(ctx, "writing", raterA.ID, 50)
	if err != nil {
		t.Fatalf("ListQueue writing: %v", err)
	}
	if len(writeQueue) != 1 || writeQueue[0].EvaluationID != evWrite || writeQueue[0].ResponseText == "" {
		t.Fatalf("expected 1 consented writing item with text, got %+v", writeQueue)
	}

	if _, err := calSvc.SubmitReview(ctx, raterA.ID, models.SubmitCalibrationReviewRequest{EvaluationID: evSpeak, RubricScore: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := calSvc.SubmitReview(ctx, raterB.ID, models.SubmitCalibrationReviewRequest{EvaluationID: evSpeak, RubricScore: 4, IsAdjudication: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := calSvc.SubmitReview(ctx, raterA.ID, models.SubmitCalibrationReviewRequest{EvaluationID: evWrite, RubricScore: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := calSvc.SubmitReview(ctx, raterA.ID, models.SubmitCalibrationReviewRequest{EvaluationID: evHidden, RubricScore: 4}); err == nil {
		t.Fatal("expected unconsented review to fail")
	}

	report, err := calSvc.GetReport(ctx)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if report.Speaking.ReviewedCount != 1 || report.Writing.ReviewedCount != 1 || report.Overall.ReviewedCount != 2 {
		t.Fatalf("unexpected report counts: overall=%d speaking=%d writing=%d", report.Overall.ReviewedCount, report.Speaking.ReviewedCount, report.Writing.ReviewedCount)
	}
	if report.Overall.HumanModelQWK != 1.0 {
		t.Fatalf("expected HumanModelQWK=1.0, got %v", report.Overall.HumanModelQWK)
	}
}
