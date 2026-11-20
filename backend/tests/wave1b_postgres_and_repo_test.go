package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/repository/postgres"

	"github.com/google/uuid"
)

func openScopedPostgres(t *testing.T) (*postgres.PostgresStorage, func()) {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	schema := newSchema(t, databaseURL)
	store, err := postgres.New(scopedURL(databaseURL, schema))
	if err != nil {
		dropSchema(t, databaseURL, schema)
		t.Fatalf("open postgres store: %v", err)
	}
	if err := store.RunMigrations("../db/migrations"); err != nil {
		store.Close()
		dropSchema(t, databaseURL, schema)
		t.Fatalf("run migrations: %v", err)
	}
	return store, func() {
		store.Close()
		dropSchema(t, databaseURL, schema)
	}
}

func TestPostgresWithSessionLockAvoidsPoolDeadlockAndRollsBack(t *testing.T) {
	store, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: userID, Email: "lock-" + userID[:8] + "@example.com",
		PasswordHash: "hash", Name: "Locker", Role: "student", Locale: "ru",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// Exceed MaxOpenConns (25) across distinct locks while running nested queries
	// inside each callback; previously each locker held 1 Conn and blocked for a 2nd.
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := store.Sessions().WithUserLock(c, fmt.Sprintf("%s-%d", userID, idx), func(txCtx context.Context) error {
				_, err := store.Users().GetByID(txCtx, userID)
				return err
			}); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent advisory xact lock failed: %v", err)
	}

	// Verify transactional rollback + certificate conflict safety inside WithSessionLock.
	sessID := uuid.NewString()
	rollbackErr := errors.New("abort mid-operation")
	err := store.Sessions().WithSessionLock(ctx, sessID, func(txCtx context.Context) error {
		if err := store.Sessions().Create(txCtx, &models.TestSession{
			ID: sessID, UserID: userID, CandidateName: "Rollback Test",
			Status: "IN_PROGRESS", CurrentStage: 1, StageName: "READ_SELECT",
			DifficultyLevel: "B1", Mode: "full", CreatedAt: time.Now().UTC(),
		}); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("expected rollbackErr, got %v", err)
	}
	if _, getErr := store.Sessions().GetByID(ctx, sessID); getErr == nil {
		t.Fatal("expected aborted transaction to roll back created test_session")
	}

	// Create session cleanly, then test double CertRepo.Create inside one tx does not abort tx (25P02).
	if err := store.Sessions().WithSessionLock(ctx, sessID, func(txCtx context.Context) error {
		if err := store.Sessions().Create(txCtx, &models.TestSession{
			ID: sessID, UserID: userID, CandidateName: "Cert Conflict Safe",
			Status: "COMPLETED", CurrentStage: 14, StageName: "COMPLETED",
			DifficultyLevel: "B1", Mode: "full", CreatedAt: time.Now().UTC(),
		}); err != nil {
			return err
		}
		cert := &models.Certificate{
			ID: "cert-1", UserID: userID, TestSessionID: sessID,
			CandidateName: "Cert Conflict Safe", OverallScore: 120,
			ReadingScore: 120, ListeningScore: 120, WritingScore: 120, SpeakingScore: 120,
			LiteracyScore: 120, ComprehensionScore: 120, ProductionScore: 120, ConversationScore: 120,
			IssuedAt: time.Now().UTC(),
		}
		if err := store.Certificates().Create(txCtx, cert); err != nil {
			return err
		}
		dup := *cert
		dup.ID = "cert-2"
		err := store.Certificates().Create(txCtx, &dup)
		if !errors.Is(err, repository.ErrCertificateExists) {
			return fmt.Errorf("expected ErrCertificateExists, got %v", err)
		}
		// Subsequent query in same tx must still succeed (not 25P02).
		_, getErr := store.Certificates().GetBySessionID(txCtx, sessID)
		return getErr
	}); err != nil {
		t.Fatalf("certificate conflict inside tx aborted transaction: %v", err)
	}
}

func TestPostgresCountUserSessionsCountsInProgressFullMocks(t *testing.T) {
	store, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: userID, Email: "quota-open-" + userID[:8] + "@example.com",
		PasswordHash: "hash", Name: "Quota Open", Role: "student", Locale: "ru",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	since := time.Now().UTC().Truncate(24 * time.Hour)
	for i := 0; i < 3; i++ {
		if err := store.Sessions().Create(ctx, &models.TestSession{
			ID: uuid.NewString(), UserID: userID, CandidateName: "Quota Open",
			Status: "IN_PROGRESS", CurrentStage: 1, StageName: "READ_SELECT",
			DifficultyLevel: "B1", Mode: "full", CreatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("create full session %d: %v", i, err)
		}
	}
	// Diagnostics must not count toward full mock quota.
	if err := store.Sessions().Create(ctx, &models.TestSession{
		ID: uuid.NewString(), UserID: userID, CandidateName: "Quota Open",
		Status: "IN_PROGRESS", CurrentStage: 1, StageName: "READ_SELECT",
		DifficultyLevel: "B1", Mode: "diagnostic", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create diagnostic session: %v", err)
	}

	count, err := store.Sessions().CountUserSessionsSince(ctx, userID, since)
	if err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 3 {
		t.Fatalf("CountUserSessionsSince = %d, want 3 full IN_PROGRESS sessions", count)
	}
}

func TestPostgresNullScansEmailExpiryAndPracticeAttempts(t *testing.T) {
	store, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.NewString()
	email := "nullscan-" + userID[:8] + "@example.com"
	if err := store.Users().Create(ctx, &models.User{
		ID: userID, Email: email, PasswordHash: "hash", Name: "Null Scan",
		Role: "student", Locale: "ru", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	exp := time.Now().UTC().Add(12 * time.Hour).Truncate(time.Second)
	if err := store.Users().SetEmailVerification(ctx, userID, "tokhash", exp); err != nil {
		t.Fatalf("set verification: %v", err)
	}
	byID, err := store.Users().GetByID(ctx, userID)
	if err != nil || byID.EmailVerificationExpires == nil {
		t.Fatalf("GetByID missing EmailVerificationExpires: %+v err=%v", byID, err)
	}
	byEmail, err := store.Users().GetByEmail(ctx, email)
	if err != nil || byEmail.EmailVerificationExpires == nil {
		t.Fatalf("GetByEmail missing EmailVerificationExpires: %+v err=%v", byEmail, err)
	}

	// NULL reviewed_at on draft vocabulary row must scan cleanly.
	if _, err := store.DB().ExecContext(ctx, `
		INSERT INTO vocabulary_entries (id, word, meaning_ru, definition_en, status, reviewed_at)
		VALUES ('voc-draft-1', 'ephemeral', 'мимолетный', 'lasting for a short time', 'draft', NULL)
	`); err != nil {
		t.Fatalf("insert draft vocab: %v", err)
	}
	allVocab, err := store.Vocabulary().ListAll(ctx)
	if err != nil || len(allVocab) == 0 {
		t.Fatalf("Vocabulary.ListAll failed on NULL reviewed_at: len=%d err=%v", len(allVocab), err)
	}

	// Nil ContextVariants must store '[]'::jsonb, not JSON null.
	errID := "err-" + uuid.NewString()
	if err := store.Study().SaveError(ctx, &models.UserErrorItem{
		ID: errID, UserID: userID, QuestionType: "FILL_BLANKS",
		Prompt: "p", UserAnswer: "a", CorrectAnswer: "b",
	}); err != nil {
		t.Fatalf("save error: %v", err)
	}
	var jsonType string
	if err := store.DB().QueryRowContext(ctx, `SELECT jsonb_typeof(context_variants) FROM user_errors WHERE id = $1`, errID).Scan(&jsonType); err != nil {
		t.Fatalf("query jsonb_typeof: %v", err)
	}
	if jsonType != "array" {
		t.Fatalf("context_variants jsonb type = %q, want 'array'", jsonType)
	}

	// GetPracticeAttempts must return AssignmentID populated by SubmitPracticeAssignment.
	asgnID := "asgn-" + uuid.NewString()[:8]
	if err := store.Study().CreatePracticeAssignment(ctx, &models.PracticeAssignment{
		AssignmentID: asgnID, UserID: userID, QuestionID: "q-rs-01", QuestionType: "READ_SELECT",
		DifficultyBand: "B1", ContentPayload: json.RawMessage(`{"word":"ambiguous"}`),
		CorrectAnswers: json.RawMessage(`{"isReal":true}`), TimeLimitSec: 5, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create assignment: %v", err)
	}
	att := &models.PracticeAttempt{
		ID: uuid.NewString(), UserID: userID, QuestionType: "READ_SELECT", QuestionID: "q-rs-01",
		UserResponse: json.RawMessage(`{"isReal":true}`), IsCorrect: true, Score: 1, TimeSpentSec: 2,
	}
	if err := store.Study().SubmitPracticeAssignment(ctx, userID, asgnID, att); err != nil {
		t.Fatalf("submit assignment: %v", err)
	}
	attempts, err := store.Study().GetPracticeAttempts(ctx, userID, "READ_SELECT", 10)
	if err != nil || len(attempts) != 1 || attempts[0].AssignmentID != asgnID {
		t.Fatalf("GetPracticeAttempts = %+v (err=%v), want assignmentId %q", attempts, err, asgnID)
	}

	// Cross-user social link hijacking must be rejected by Postgres.
	user2 := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: user2, Email: "social2-" + user2[:8] + "@example.com",
		PasswordHash: "hash", Name: "Social 2", Role: "student", Locale: "ru",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create user2: %v", err)
	}
	if err := store.Users().LinkSocialAccount(ctx, &models.SocialAccount{
		ID: uuid.NewString(), UserID: userID, Provider: "google", ProviderUserID: "g-shared-1", Email: email,
	}); err != nil {
		t.Fatalf("link social user1: %v", err)
	}
	if err := store.Users().LinkSocialAccount(ctx, &models.SocialAccount{
		ID: uuid.NewString(), UserID: user2, Provider: "google", ProviderUserID: "g-shared-1", Email: "x@example.com",
	}); err == nil {
		t.Fatal("expected Postgres LinkSocialAccount to reject hijacking another user's provider UID")
	}
}

func TestRefreshEmitsSingleRefreshCookieAndMockQuotaRefunds(t *testing.T) {
	t.Setenv("DAILY_MOCK_LIMIT", "1")
	t.Setenv("DAILY_MOCK_LIMIT_PER_IP", "2")
	t.Setenv("DAILY_MOCK_LIMIT_PER_DEVICE", "2")

	fixture := newLimitsRouter(t)
	r, _, store := setupTestRouter()

	// 1. Verify /auth/refresh emits exactly one det_refresh cookie.
	loginBody, _ := json.Marshal(models.LoginRequest{Email: "student@det-academy.com", Password: "password123"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginW := httptest.NewRecorder()
	r.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login status = %d", loginW.Code)
	}
	var refreshCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == "det_refresh" {
			refreshCookie = c
		}
	}
	if refreshCookie == nil {
		t.Fatal("missing initial det_refresh cookie")
	}

	refreshReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	refreshReq.AddCookie(refreshCookie)
	refreshW := httptest.NewRecorder()
	r.ServeHTTP(refreshW, refreshReq)
	if refreshW.Code != http.StatusOK {
		t.Fatalf("refresh status = %d (%s)", refreshW.Code, refreshW.Body.String())
	}
	refreshCookieCount := 0
	for _, c := range refreshW.Result().Cookies() {
		if c.Name == "det_refresh" {
			refreshCookieCount++
		}
	}
	if refreshCookieCount != 1 {
		t.Fatalf("expected exactly 1 det_refresh cookie on refresh, got %d", refreshCookieCount)
	}

	// 2. Verify StartSession failure refunds IP/device daily mock quota.
	regBody := []byte(`{"email":"refund-mock@example.com","password":"strongPassword123!","name":"Refund User"}`)
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody))
	regReq.RemoteAddr = "203.0.113.44:1234"
	regReq.Header.Set("X-Device-Id", "refund-device-1")
	regW := httptest.NewRecorder()
	fixture.router.ServeHTTP(regW, regReq)
	if regW.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", regW.Code, regW.Body.String())
	}
	var authResp models.AuthResponse
	_ = json.Unmarshal(regW.Body.Bytes(), &authResp)

	startMock := func(ip string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/test/sessions", bytes.NewReader([]byte(`{"mode":"full"}`)))
		req.RemoteAddr = ip
		req.Header.Set("X-Device-Id", "refund-device-1")
		req.Header.Set("Authorization", "Bearer "+authResp.Token)
		w := httptest.NewRecorder()
		fixture.router.ServeHTTP(w, req)
		return w.Code
	}
	if code := startMock("203.0.113.44:1234"); code != http.StatusCreated {
		t.Fatalf("first mock = %d, want 201", code)
	}
	// Second full mock fails per-user limit (1/day) -> IP/device counter must be refunded!
	if code := startMock("203.0.113.44:1234"); code != http.StatusTooManyRequests {
		t.Fatalf("second mock = %d, want 429", code)
	}
	// Different user with SAME device ID must still have 1 remaining device slot because the failed attempt refunded it.
	regBody2 := []byte(`{"email":"refund-mock-2@example.com","password":"strongPassword123!","name":"Refund User 2"}`)
	regReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody2))
	regReq2.RemoteAddr = "203.0.113.45:1234"
	regReq2.Header.Set("X-Device-Id", "refund-device-1")
	regW2 := httptest.NewRecorder()
	fixture.router.ServeHTTP(regW2, regReq2)
	var authResp2 models.AuthResponse
	_ = json.Unmarshal(regW2.Body.Bytes(), &authResp2)

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/test/sessions", bytes.NewReader([]byte(`{"mode":"full"}`)))
	req2.RemoteAddr = "203.0.113.44:1234"
	req2.Header.Set("X-Device-Id", "refund-device-1")
	req2.Header.Set("Authorization", "Bearer "+authResp2.Token)
	w2 := httptest.NewRecorder()
	fixture.router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusCreated {
		t.Fatalf("other user after refund got %d (%s), want 201", w2.Code, w2.Body.String())
	}

	// 3. Verify Memory AnalyticsRetention does not exceed 100% when a user is active on multiple days,
	//    and CountByRoles counts all admins beyond 50 students.
	ctx := context.Background()
	day0 := time.Now().UTC().AddDate(0, 0, -6)
	student := &models.User{
		ID: uuid.NewString(), Email: "ret-student@example.com",
		PasswordHash: "x", Name: "Ret", Role: "student", CreatedAt: day0, UpdatedAt: day0,
	}
	if err := store.Users().Create(ctx, student); err != nil {
		t.Fatal(err)
	}
	for d := 1; d <= 5; d++ {
		if err := store.Study().RecordActivity(ctx, student.ID, day0.AddDate(0, 0, d).Format("2006-01-02"), "srs"); err != nil {
			t.Fatal(err)
		}
	}
	cohorts, err := store.Analytics().AnalyticsRetention(ctx, day0.Add(-time.Hour), day0.Add(time.Hour), time.Now().UTC())
	if err != nil {
		t.Fatalf("retention: %v", err)
	}
	for _, c := range cohorts {
		if c.D1 != nil && *c.D1 > 100.0 {
			t.Fatalf("retention D1 = %.1f%% > 100%% for cohort %s", *c.D1, c.Cohort)
		}
	}

	// CountByRoles with >55 students + admins must still see admins.
	for i := 0; i < 55; i++ {
		_ = store.Users().Create(ctx, &models.User{
			ID: uuid.NewString(), Email: fmt.Sprintf("bulk-%d@example.com", i),
			PasswordHash: "x", Name: "Bulk", Role: "student", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		})
	}
	adminCount, err := store.Users().CountByRoles(ctx, []string{"admin", "superadmin"})
	if err != nil || adminCount < 1 {
		t.Fatalf("CountByRoles = %d (err=%v), want >= 1", adminCount, err)
	}
	// Suppress unused import check on memory if not referenced directly.
	_ = memory.New
}
