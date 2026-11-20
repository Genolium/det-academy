package handlers

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"
)

func TestUnsubscribeHandlerRequiresPostToDisableDigest(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-unsubscribe-secret-1234567890")
	store := memory.New()
	ctx := context.Background()
	user := &models.User{ID: "unsub-user", Email: "unsub@example.com", Name: "Unsub"}
	if err := store.Users().Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	handler := NewEmailHandler(store.Users())
	token := service.DigestUnsubscribeToken(user.ID)
	if token == "" {
		t.Fatal("expected non-empty unsubscribe token")
	}

	getRec := httptest.NewRecorder()
	handler.Unsubscribe(getRec, httptest.NewRequest("GET", "/api/v1/email/unsubscribe?token="+token, nil))
	if getRec.Code != 200 {
		t.Fatalf("GET status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if !strings.Contains(getRec.Body.String(), `method="POST"`) {
		t.Fatalf("expected confirmation form on GET, got: %s", getRec.Body.String())
	}
	enabled, err := store.Users().GetEmailDigestEnabled(ctx, user.ID)
	if err != nil || !enabled {
		t.Fatalf("GET must not mutate digest state: enabled=%v err=%v", enabled, err)
	}

	form := url.Values{"token": {token}}.Encode()
	postReq := httptest.NewRequest("POST", "/api/v1/email/unsubscribe", strings.NewReader(form))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	handler.Unsubscribe(postRec, postReq)
	if postRec.Code != 200 {
		t.Fatalf("POST status = %d, body = %s", postRec.Code, postRec.Body.String())
	}
	enabled, err = store.Users().GetEmailDigestEnabled(ctx, user.ID)
	if err != nil || enabled {
		t.Fatalf("expected POST to disable digest: enabled = %v, err = %v", enabled, err)
	}
}

func TestUnsubscribeHandlerRejectsTamperedToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-unsubscribe-secret-1234567890")
	handler := NewEmailHandler(memory.New().Users())
	recorder := httptest.NewRecorder()
	handler.Unsubscribe(recorder, httptest.NewRequest("GET", "/api/v1/email/unsubscribe?token=bad", nil))
	if recorder.Code != 400 {
		t.Fatalf("status = %d", recorder.Code)
	}
}
