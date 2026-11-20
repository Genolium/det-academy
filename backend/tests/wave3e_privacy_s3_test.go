package tests

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"testing"

	"github.com/google/uuid"
)

func TestWave3EPostgresSessionsExportAndAccountDeletion(t *testing.T) {
	storage, cleanup := openScopedPostgres(t)
	defer cleanup()

	ctx := context.Background()
	auth := service.NewAuthService(storage.Users(), "wave3e-secret-key-at-least-32-chars", storage.OAuthTransactions())
	auth.SetRefreshTokenRepo(storage.RefreshTokens())

	user := &models.User{
		ID: uuid.NewString(), Email: "privacy@test.local", PasswordHash: "x", Name: "Privacy User", Role: "student", EmailVerified: true,
	}
	if err := storage.Users().Create(ctx, user); err != nil {
		t.Fatal(err)
	}

	ctxDev1 := service.WithRefreshClientMetadata(ctx, "Mozilla/5.0 Chrome/120 Mac OS X", service.MaskIPPrefix("198.51.100.42"))
	ctxDev2 := service.WithRefreshClientMetadata(ctx, "Mozilla/5.0 Firefox/119 Linux", service.MaskIPPrefix("203.0.113.9"))

	tok1, err := auth.IssueRefreshToken(ctxDev1, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = auth.IssueRefreshToken(ctxDev2, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	sessions, err := auth.ListActiveSessions(ctx, user.ID, tok1)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 active sessions, got %d", len(sessions))
	}
	var currentCount int
	var nonCurrentID string
	for _, s := range sessions {
		if s.IPPrefix != "198.51.100.0/24" && s.IPPrefix != "203.0.113.0/24" {
			t.Fatalf("expected masked /24 IP prefix, got %q", s.IPPrefix)
		}
		if s.IsCurrent {
			currentCount++
		} else {
			nonCurrentID = s.ID
		}
	}
	if currentCount != 1 || nonCurrentID == "" {
		t.Fatalf("expected 1 current and 1 other session, got current=%d other=%q", currentCount, nonCurrentID)
	}

	if err := auth.RevokeSessionByID(ctx, user.ID, nonCurrentID); err != nil {
		t.Fatalf("RevokeSessionByID: %v", err)
	}
	afterRevoke, _ := auth.ListActiveSessions(ctx, user.ID, tok1)
	if len(afterRevoke) != 1 || !afterRevoke[0].IsCurrent {
		t.Fatalf("expected only current session after revoke, got %+v", afterRevoke)
	}

	theory := service.NewTheoryService(storage.Theory(), storage.Study())
	cat := service.NewCATService(storage.Sessions(), storage.Questions(), storage.Theory(), storage.Certificates(), theory, storage.Study())
	study := service.NewStudyService(storage, theory, cat)
	exportData, err := study.ExportUserData(ctx, user.ID)
	if err != nil {
		t.Fatalf("ExportUserData: %v", err)
	}
	if exportData["exportedAt"] == "" || exportData["user"] == nil {
		t.Fatalf("incomplete export payload: %+v", exportData)
	}

	if err := auth.DeleteOwnAccount(ctx, user.ID); err != nil {
		t.Fatalf("DeleteOwnAccount: %v", err)
	}
	if _, err := storage.Users().GetByID(ctx, user.ID); err == nil {
		t.Fatal("expected deleted user to be absent from database")
	}
}
