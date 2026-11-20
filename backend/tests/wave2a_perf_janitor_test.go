package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"det-academy-backend/internal/handlers"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"

	"github.com/google/uuid"
)

func TestWave2AConcurrentMigrationsJanitorAndPostgresLeaderboard(t *testing.T) {
	store, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()

	// Concurrent RunMigrations calls must synchronize safely via advisory lock.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.RunMigrations("../db/migrations"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RunMigrations error: %v", err)
	}

	// Create two users with completed mock scores and verify single-query leaderboard.
	uHigh := &models.User{ID: uuid.NewString(), Email: "high-" + uuid.NewString()[:8] + "@example.com", PasswordHash: "x", Name: "High", Role: "student"}
	uLow := &models.User{ID: uuid.NewString(), Email: "low-" + uuid.NewString()[:8] + "@example.com", PasswordHash: "x", Name: "Low", Role: "student"}
	if err := store.Users().Create(ctx, uHigh); err != nil {
		t.Fatalf("create uHigh: %v", err)
	}
	if err := store.Users().Create(ctx, uLow); err != nil {
		t.Fatalf("create uLow: %v", err)
	}
	highScore, lowScore := 145, 95
	now := time.Now().UTC()
	sessHigh := &models.TestSession{
		ID: uuid.NewString(), UserID: uHigh.ID, CandidateName: "High",
		Status: "IN_PROGRESS", DifficultyLevel: "B1", Mode: "full", CreatedAt: now,
	}
	sessLow := &models.TestSession{
		ID: uuid.NewString(), UserID: uLow.ID, CandidateName: "Low",
		Status: "IN_PROGRESS", DifficultyLevel: "B1", Mode: "full", CreatedAt: now,
	}
	if err := store.Sessions().Create(ctx, sessHigh); err != nil {
		t.Fatalf("create sessHigh: %v", err)
	}
	if err := store.Sessions().Create(ctx, sessLow); err != nil {
		t.Fatalf("create sessLow: %v", err)
	}
	sessHigh.Status = "COMPLETED"
	sessHigh.OverallScore = &highScore
	sessHigh.CompletedAt = &now
	sessLow.Status = "COMPLETED"
	sessLow.OverallScore = &lowScore
	sessLow.CompletedAt = &now
	if err := store.Sessions().Update(ctx, sessHigh); err != nil {
		t.Fatalf("update sessHigh: %v", err)
	}
	if err := store.Sessions().Update(ctx, sessLow); err != nil {
		t.Fatalf("update sessLow: %v", err)
	}

	hub := handlers.NewArenaHub()
	handler := handlers.NewArenaHandler(hub, store.Users(), store.Sessions())
	rec := httptest.NewRecorder()
	handler.GetLeaderboard(rec, httptest.NewRequest(http.MethodGet, "/api/v1/arena/leaderboard", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GetLeaderboard status = %d: %s", rec.Code, rec.Body.String())
	}
	var lbPayload struct {
		Leaderboard []struct {
			UserID    string `json:"userId"`
			BestScore int    `json:"bestScore"`
		} `json:"leaderboard"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &lbPayload); err != nil {
		t.Fatalf("decode leaderboard: %v", err)
	}
	if len(lbPayload.Leaderboard) < 2 || lbPayload.Leaderboard[0].UserID != uHigh.ID || lbPayload.Leaderboard[0].BestScore != 145 {
		t.Fatalf("expected uHigh (145) first in Postgres leaderboard, got %+v", lbPayload.Leaderboard)
	}

	// Seed expired token & stale unconsumed assignment and verify Janitor prunes them.
	expiredTok := &models.RefreshToken{
		ID: uuid.NewString(), UserID: uHigh.ID, TokenHash: "expired-hash-" + uuid.NewString(),
		ExpiresAt: now.Add(-10 * 24 * time.Hour),
	}
	if err := store.RefreshTokens().Create(ctx, expiredTok); err != nil {
		t.Fatalf("create expired refresh token: %v", err)
	}
	qs, err := store.Questions().ListAllActive(ctx)
	if err != nil || len(qs) == 0 {
		t.Fatalf("list active questions: err=%v len=%d", err, len(qs))
	}
	expiredAsgnID := uuid.NewString()
	_, err = store.DB().ExecContext(ctx, `
		INSERT INTO practice_assignments (id, user_id, question_id, question_type, difficulty_band, content_payload, correct_answers, time_limit_sec, created_at)
		VALUES ($1, $2, $3, $4, 'B1', '{}'::jsonb, '{}'::jsonb, 15, NOW() - INTERVAL '72 hours')
	`, expiredAsgnID, uHigh.ID, qs[0].ID, qs[0].Type)
	if err != nil {
		t.Fatalf("insert stale assignment: %v", err)
	}

	removed, err := store.CleanupExpiredData(ctx)
	if err != nil {
		t.Fatalf("CleanupExpiredData: %v", err)
	}
	if removed < 2 {
		t.Fatalf("expected at least 2 expired rows pruned, got %d", removed)
	}
}

func TestWave2AMemoryCleanupExpiredData(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	now := time.Now().UTC()

	_ = store.RefreshTokens().Create(ctx, &models.RefreshToken{
		ID: uuid.NewString(), UserID: uuid.NewString(), TokenHash: "mem-exp-tok",
		ExpiresAt: now.Add(-8 * 24 * time.Hour),
	})
	_ = store.Study().CreatePracticeAssignment(ctx, &models.PracticeAssignment{
		AssignmentID: uuid.NewString(), UserID: uuid.NewString(), QuestionID: "q1",
		QuestionType: "READ_SELECT", DifficultyBand: "B1",
		CreatedAt: now.Add(-72 * time.Hour),
	})

	removed, err := store.CleanupExpiredData(ctx)
	if err != nil {
		t.Fatalf("memory CleanupExpiredData: %v", err)
	}
	if removed != 2 {
		t.Fatalf("expected 2 expired items removed in memory store, got %d", removed)
	}
}
