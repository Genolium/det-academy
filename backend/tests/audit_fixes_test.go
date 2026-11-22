package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"det-academy-backend/internal/handlers"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"

	"github.com/google/uuid"
)

func TestAnalyticsTimeseriesActiveDayAndHourPostgres(t *testing.T) {
	store, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	studentID := uuid.NewString()
	if err := store.Users().Create(ctx, &models.User{
		ID: studentID, Email: "analytics-" + studentID[:8] + "@example.com",
		PasswordHash: "hash", Name: "Analytics Student", Role: "student", Locale: "ru",
		EmailVerified: true,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if err := store.Study().RecordActivity(ctx, studentID, today, "practice"); err != nil {
		t.Fatalf("record activity: %v", err)
	}

	to := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	from := to.Add(-7 * 24 * time.Hour)
	for _, bucket := range []string{"day", "hour"} {
		points, err := store.Analytics().AnalyticsTimeseries(ctx, "active", from, to, bucket)
		if err != nil {
			t.Fatalf("AnalyticsTimeseries(active, %s) failed: %v", bucket, err)
		}
		if bucket == "day" && len(points) == 0 {
			t.Fatalf("expected active day bucket to include today's activity")
		}
	}
}

func TestAdaptivePracticeSerializesEmptyErrorIDsAsArray(t *testing.T) {
	store := memory.New()
	theory := service.NewTheoryService(store.Theory())
	cat := service.NewCATService(store.Sessions(), store.Questions(), store.Theory(), store.Certificates(), theory, store.Study())
	study := service.NewStudyService(store, theory, cat)

	plan, err := study.AdaptivePractice(context.Background(), "student-no-errors")
	if err != nil {
		t.Fatalf("AdaptivePractice: %v", err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("marshal plan: %v", err)
	}
	if strings.Contains(string(raw), `"errorIds":null`) {
		t.Fatalf("expected errorIds to be [] not null: %s", string(raw))
	}
}

func TestDeleteOwnAccountProtectsLastAdmin(t *testing.T) {
	store := memory.New()
	auth := service.NewAuthService(store.Users(), "audit-test-secret-key-at-least-32-chars")
	ctx := context.Background()

	// memory.New() seeds two admins (...0000 and ...0001); removing the second-to-last
	// succeeds, while removing the last remaining admin must be rejected.
	if err := auth.DeleteOwnAccount(ctx, "00000000-0000-0000-0000-000000000001"); err != nil {
		t.Fatalf("expected non-last admin deletion to succeed: %v", err)
	}
	if err := auth.DeleteOwnAccount(ctx, "00000000-0000-0000-0000-000000000000"); err == nil {
		t.Fatal("expected last admin self-deletion to be rejected")
	}

	if err := store.Users().Create(ctx, &models.User{
		ID: "student-self", Email: "stu@example.com", PasswordHash: "hash",
		Name: "Student", Role: "student", Locale: "ru", EmailVerified: true,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}
	if err := auth.DeleteOwnAccount(ctx, "student-self"); err != nil {
		t.Fatalf("expected student self-deletion to succeed: %v", err)
	}
}

func TestRateLimitNormalizesDynamicIDRoutes(t *testing.T) {
	store := memory.New()
	handlers.ConfigureRateLimitStore(store.Limits())
	t.Cleanup(func() {
		handlers.ConfigureRateLimitStore(nil)
	})

	mw := handlers.RateLimitMiddleware(2, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i, id := range []string{"id-1", "id-2", "id-3"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/certificates/"+id, nil)
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusOK {
			t.Fatalf("request %d = %d, want 200", i+1, rec.Code)
		}
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("request 3 across distinct IDs = %d, want 429 (bucket normalization failed)", rec.Code)
		}
	}
}
