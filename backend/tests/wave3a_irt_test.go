package tests

import (
	"context"
	"testing"

	"det-academy-backend/internal/models"

	"github.com/google/uuid"
)

func TestWave3APostgresIRTParamsAndExposureCalibration(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()

	qID := "w3a-irt-" + uuid.NewString()
	initB := 0.0
	initA := 1.4
	err := storage.Questions().Create(ctx, &models.Question{
		ID:             qID,
		Type:           "READ_SELECT",
		DifficultyBand: "B1",
		ContentPayload: []byte(`{"word":"resilient"}`),
		CorrectAnswers: []byte(`{"isReal":true}`),
		TimeLimitSec:   5,
		IsActive:       true,
		IrtB:           &initB,
		IrtA:           &initA,
	})
	if err != nil {
		t.Fatalf("Create question: %v", err)
	}

	// Simulate 25 exposures where 22 high-ability candidates answer correctly,
	// driving empirical difficulty calibration downward from 0.0.
	for i := 0; i < 25; i++ {
		if err := storage.Questions().RecordItemOutcome(ctx, qID, i < 22, 0.0); err != nil {
			t.Fatalf("RecordItemOutcome(%d): %v", i, err)
		}
	}

	q, err := storage.Questions().GetByID(ctx, qID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if q.ExposureCount != 25 || q.CorrectCount != 22 {
		t.Fatalf("unexpected counts: exposure=%d correct=%d", q.ExposureCount, q.CorrectCount)
	}
	if q.IrtB == nil || *q.IrtB >= 0.0 {
		t.Fatalf("expected empirical calibration to lower irt_b below 0.0 for easy/high-pass item, got %v", q.IrtB)
	}
	if q.IrtA == nil || *q.IrtA != 1.4 {
		t.Fatalf("expected irt_a preserved at 1.4, got %v", q.IrtA)
	}
}
