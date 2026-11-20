package tests

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWave3FPostgresShortlistReachTargetSafetyAndUnverified(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	user := &models.User{
		ID: uuid.NewString(), Email: "shortlist@test.local", PasswordHash: "x", Name: "Shortlist Learner", Role: "student", EmailVerified: true,
	}
	if err := storage.Users().Create(ctx, user); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	overall1 := 115
	overall2 := 120
	for i, score := range []int{overall1, overall2} {
		sc := score
		completed := now.Add(time.Duration(i) * time.Minute)
		sess := &models.TestSession{
			ID: uuid.NewString(), UserID: user.ID, Status: "COMPLETED",
			StageName: "COMPLETED", Mode: "full", OverallScore: &sc, CompletedAt: &completed,
		}
		if err := storage.Sessions().Create(ctx, sess); err != nil {
			t.Fatal(err)
		}
		if err := storage.Sessions().Update(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}

	theory := service.NewTheoryService(storage.Theory(), storage.Study())
	cat := service.NewCATService(storage.Sessions(), storage.Questions(), storage.Theory(), storage.Certificates(), theory, storage.Study())
	study := service.NewStudyService(storage, theory, cat)

	entries := []models.SaveShortlistRequest{
		{InstitutionID: "stanford", InstitutionName: "Stanford", Country: "US", MinScore: 135, RequirementSource: "https://stanford.edu", RequirementCheckedAt: "2026-10-21"},
		{InstitutionID: "nyu", InstitutionName: "NYU", Country: "US", MinScore: 120, RequirementSource: "https://nyu.edu", RequirementCheckedAt: "2026-10-21"},
		{InstitutionID: "arizona", InstitutionName: "ASU", Country: "US", MinScore: 95, RequirementSource: "https://asu.edu", RequirementCheckedAt: "2026-10-21"},
		{InstitutionID: "unknown-u", InstitutionName: "Unknown U", Country: "DE", MinScore: 0, RequirementSource: "", RequirementCheckedAt: ""},
	}
	for _, req := range entries {
		if _, err := study.SaveShortlistItem(ctx, user.ID, req); err != nil {
			t.Fatalf("SaveShortlistItem(%s): %v", req.InstitutionID, err)
		}
	}

	list, err := study.GetShortlist(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetShortlist: %v", err)
	}
	if list.EstimatedRange == nil {
		t.Fatal("expected non-nil EstimatedRange from two completed sessions")
	}
	tierByID := map[string]string{}
	for _, it := range list.Items {
		tierByID[it.InstitutionID] = it.Tier
	}
	if tierByID["stanford"] != "reach" {
		t.Fatalf("expected stanford=reach (135 > estHigh), got %q", tierByID["stanford"])
	}
	if tierByID["nyu"] != "target" && tierByID["nyu"] != "safety" {
		t.Fatalf("expected nyu=target/safety, got %q", tierByID["nyu"])
	}
	if tierByID["arizona"] != "safety" {
		t.Fatalf("expected arizona=safety (95 <= estLow), got %q", tierByID["arizona"])
	}
	if tierByID["unknown-u"] != "unverified" {
		t.Fatalf("expected unknown-u=unverified, got %q", tierByID["unknown-u"])
	}

	if err := study.RemoveShortlistItem(ctx, user.ID, "unknown-u"); err != nil {
		t.Fatal(err)
	}
	after, _ := study.GetShortlist(ctx, user.ID)
	if len(after.Items) != 3 {
		t.Fatalf("expected 3 items after removal, got %d", len(after.Items))
	}
}
