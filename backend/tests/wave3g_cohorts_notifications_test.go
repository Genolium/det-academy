package tests

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWave3GPostgresCohortsIsolationAndNotificationPrefs(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	teacherA := &models.User{
		ID: uuid.NewString(), Email: "teacher-a@test.local", PasswordHash: "x", Name: "Teacher A", Role: "student", EmailVerified: true,
	}
	teacherB := &models.User{
		ID: uuid.NewString(), Email: "teacher-b@test.local", PasswordHash: "x", Name: "Teacher B", Role: "student", EmailVerified: true,
	}
	student := &models.User{
		ID: uuid.NewString(), Email: "student-cohort@test.local", PasswordHash: "x", Name: "Cohort Student", Role: "student", EmailVerified: true,
	}
	for _, u := range []*models.User{teacherA, teacherB, student} {
		if err := storage.Users().Create(ctx, u); err != nil {
			t.Fatalf("Create user %s: %v", u.Email, err)
		}
	}

	// Notification & study reminder preferences roundtrip
	defaultPrefs, err := service.GetEmailPreferences(ctx, storage.Users(), student.ID)
	if err != nil {
		t.Fatalf("GetEmailPreferences default: %v", err)
	}
	if !defaultPrefs.DigestEnabled || !defaultPrefs.ReminderEnabled || !defaultPrefs.StreakAlertEnabled || defaultPrefs.PreferredHour != 19 {
		t.Fatalf("unexpected default prefs: %+v", defaultPrefs)
	}
	updatedPrefs := &models.EmailPreferences{
		DigestEnabled:      false,
		ReminderEnabled:    true,
		StreakAlertEnabled: false,
		PreferredHour:      8,
	}
	if err := service.SaveEmailPreferences(ctx, storage.Users(), student.ID, updatedPrefs); err != nil {
		t.Fatalf("SaveEmailPreferences: %v", err)
	}
	reloadedPrefs, err := service.GetEmailPreferences(ctx, storage.Users(), student.ID)
	if err != nil {
		t.Fatalf("GetEmailPreferences reloaded: %v", err)
	}
	if reloadedPrefs.DigestEnabled || !reloadedPrefs.ReminderEnabled || reloadedPrefs.StreakAlertEnabled || reloadedPrefs.PreferredHour != 8 {
		t.Fatalf("reloaded prefs mismatch: %+v", reloadedPrefs)
	}

	// Teacher cohort workflow + strict isolation
	cohortSvc := service.NewCohortService(storage)
	cohort, err := cohortSvc.CreateCohort(ctx, teacherA.ID, models.CreateCohortRequest{
		Name:        "Fall DET Intensive",
		Description: "B2->C1 Writing and Speaking cohort",
	})
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	if cohort.JoinCode == "" {
		t.Fatalf("expected generated join code")
	}

	if _, err := cohortSvc.JoinCohort(ctx, student.ID, cohort.JoinCode); err != nil {
		t.Fatalf("JoinCohort: %v", err)
	}

	if _, err := cohortSvc.CreateAssignment(ctx, teacherA.ID, "student", cohort.ID, models.CreateCohortAssignmentRequest{
		Title:        "Write About Photo x3",
		TaskType:     "writing",
		DueDate:      "2026-12-01",
		Instructions: "Focus on complex clauses and clear imagery.",
	}); err != nil {
		t.Fatalf("CreateAssignment: %v", err)
	}

	// Teacher B must not access Teacher A's cohort workspace or create assignments in it
	if _, err := cohortSvc.GetCohortWorkspace(ctx, teacherB.ID, "student", cohort.ID); !errors.Is(err, service.ErrCohortForbidden) {
		t.Fatalf("expected ErrCohortForbidden for cross-teacher workspace read, got %v", err)
	}
	if _, err := cohortSvc.CreateAssignment(ctx, teacherB.ID, "student", cohort.ID, models.CreateCohortAssignmentRequest{
		Title: "Unauthorized Assignment",
	}); !errors.Is(err, service.ErrCohortForbidden) {
		t.Fatalf("expected ErrCohortForbidden for cross-teacher assignment, got %v", err)
	}

	// Seed a productive evaluation for the student
	score := 115
	completed := time.Now().UTC()
	sess := &models.TestSession{
		ID: uuid.NewString(), UserID: student.ID, Status: "COMPLETED", StageName: "COMPLETED", Mode: "full", OverallScore: &score, CompletedAt: &completed,
	}
	if err := storage.Sessions().Create(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if err := storage.Sessions().Update(ctx, sess); err != nil {
		t.Fatal(err)
	}
	evalID := uuid.NewString()
	if err := storage.Sessions().SaveEvaluation(ctx, &models.EvaluationResult{
		ID:           evalID,
		SessionID:    sess.ID,
		QuestionID:   "q-ws-01",
		QuestionType: "WRITING_SAMPLE",
		Status:       "COMPLETED",
		Score:        110,
		Transcript:   "Students benefit from balancing practical projects and academic theory.",
		Feedback:     "Good structure, add stronger transition phrases.",
		CreatedAt:    time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	// Teacher B cannot review or override the student's evaluation
	overrideVal := 125.0
	if _, err := cohortSvc.ReviewEvaluation(ctx, teacherB.ID, "student", evalID, models.ReviewEvaluationRequest{
		OverrideScore: &overrideVal,
		Comment:       "Spoofed override",
	}); !errors.Is(err, service.ErrCohortForbidden) {
		t.Fatalf("expected ErrCohortForbidden for cross-teacher review, got %v", err)
	}

	// Teacher A reviews & overrides successfully
	note, err := cohortSvc.ReviewEvaluation(ctx, teacherA.ID, "student", evalID, models.ReviewEvaluationRequest{
		OverrideScore: &overrideVal,
		Comment:       "Strong thesis statement; elevate lexical variety in paragraph 2.",
	})
	if err != nil {
		t.Fatalf("Teacher A ReviewEvaluation: %v", err)
	}
	if note.OverrideScore == nil || *note.OverrideScore != 125.0 {
		t.Fatalf("unexpected override score: %+v", note.OverrideScore)
	}

	ws, err := cohortSvc.GetCohortWorkspace(ctx, teacherA.ID, "student", cohort.ID)
	if err != nil {
		t.Fatalf("GetCohortWorkspace: %v", err)
	}
	if len(ws.Students) != 1 || ws.Students[0].LatestScore == nil || *ws.Students[0].LatestScore != 115 {
		t.Fatalf("unexpected workspace students: %+v", ws.Students)
	}
	if len(ws.Assignments) != 1 || len(ws.Reviews) != 1 {
		t.Fatalf("expected 1 assignment and 1 review, got assignments=%d reviews=%d", len(ws.Assignments), len(ws.Reviews))
	}
	if ws.Reviews[0].OverrideScore == nil || *ws.Reviews[0].OverrideScore != 125.0 {
		t.Fatalf("expected teacher override in workspace review, got %+v", ws.Reviews[0])
	}

	studentViews, err := cohortSvc.ListStudentCohorts(ctx, student.ID)
	if err != nil {
		t.Fatalf("ListStudentCohorts: %v", err)
	}
	if len(studentViews) != 1 || len(studentViews[0].Assignments) != 1 || len(studentViews[0].Feedback) != 1 {
		t.Fatalf("unexpected student cohort views: %+v", studentViews)
	}
}
