package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"

	"github.com/google/uuid"
)

func TestWave3CPostgresScheduleAndNovelErrorTransfer(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	user := &models.User{
		ID: uuid.NewString(), Email: "w3c-learner@test.local", PasswordHash: "x", Name: "Learner", Role: "student", EmailVerified: true,
	}
	if err := storage.Users().Create(ctx, user); err != nil {
		t.Fatal(err)
	}

	theory := service.NewTheoryService(storage.Theory(), storage.Study())
	cat := service.NewCATService(storage.Sessions(), storage.Questions(), storage.Theory(), storage.Certificates(), theory, storage.Study())
	study := service.NewStudyService(storage, theory, cat)

	loc, _ := time.LoadLocation("Europe/Moscow")
	todayKey := strings.ToLower(time.Now().In(loc).Weekday().String()[:3])
	schedule := map[string]int{
		"mon": 30, "tue": 30, "wed": 30, "thu": 30, "fri": 30, "sat": 60, "sun": 0,
	}
	schedule[todayKey] = 20

	goal, err := study.UpdateGoals(ctx, user.ID, models.UpdateGoalsRequest{
		TargetScore:    125,
		TargetDate:     time.Now().AddDate(0, 2, 0).Format("2006-01-02"),
		DailyMinutes:   45,
		Timezone:       "Europe/Moscow",
		WeekdayMinutes: schedule,
	})
	if err != nil {
		t.Fatalf("UpdateGoals: %v", err)
	}
	if goal.Timezone != "Europe/Moscow" || goal.WeekdayMinutes[todayKey] != 20 {
		t.Fatalf("unexpected saved schedule: %+v", goal)
	}

	plan, err := study.GetStudyPlan(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetStudyPlan: %v", err)
	}
	if plan.TodayBudgetMinutes != 20 {
		t.Fatalf("expected TodayBudgetMinutes=20 for %s, got %d", todayKey, plan.TodayBudgetMinutes)
	}
	totalTaskMinutes := 0
	for _, task := range plan.TasksToday {
		totalTaskMinutes += task.EstimatedMinutes
	}
	if totalTaskMinutes > 20 {
		t.Fatalf("expected fitted daily tasks <= 20 minutes, got %d", totalTaskMinutes)
	}

	// Verify novel-context error transfer masks the exact answer in transfer prompt.
	savedErr, err := study.SaveError(ctx, user.ID, models.SaveErrorRequest{
		QuestionType:  "FILL_BLANKS",
		Prompt:        "Researchers must sub_________ their hypothesis.",
		UserAnswer:    "subsitute",
		CorrectAnswer: "substantiate",
		Explanation:   "Use transitive academic verb meaning support with evidence.",
		ErrorCategory: "collocation",
		ErrorRule:     "academic_verbs",
	})
	if err != nil {
		t.Fatalf("SaveError: %v", err)
	}
	if len(savedErr.ContextVariants) == 0 {
		t.Fatal("expected generated context variant on saved error")
	}
	if strings.Contains(strings.ToLower(savedErr.ContextVariants[0].Prompt), "substantiate") {
		t.Fatalf("transfer prompt leaked exact answer: %s", savedErr.ContextVariants[0].Prompt)
	}

	r1, err := study.RecallError(ctx, user.ID, savedErr.ID, "substantiate")
	if err != nil {
		t.Fatalf("RecallError step 1: %v", err)
	}
	if !r1.Success || r1.ConsecutiveSuccesses != 1 || r1.Mastered || r1.TransferPrompt == "" {
		t.Fatalf("unexpected step 1 response: %+v", r1)
	}

	r2, err := study.RecallError(ctx, user.ID, savedErr.ID, "substantiate")
	if err != nil {
		t.Fatalf("RecallError step 2: %v", err)
	}
	if !r2.Success || r2.ConsecutiveSuccesses != 2 || !r2.Mastered {
		t.Fatalf("unexpected step 2 response: %+v", r2)
	}
}
