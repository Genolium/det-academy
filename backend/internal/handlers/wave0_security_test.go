package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"
)

func TestOriginGuardAndWebSocketRequireExactNormalizedOrigin(t *testing.T) {
	guard := OriginGuardMiddleware([]string{"https://det-academy.ru"})
	okHandler := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, denied := range []string{
		"http://det-academy.ru",
		"https://det-academy.ru:8443",
		"https://evil.det-academy.ru",
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/goals", nil)
		req.Header.Set("Origin", denied)
		rec := httptest.NewRecorder()
		okHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("origin %q = %d, want 403", denied, rec.Code)
		}
	}

	for _, allowed := range []string{
		"https://det-academy.ru",
		"HTTPS://DET-ACADEMY.RU:443",
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/goals", nil)
		req.Header.Set("Origin", allowed)
		rec := httptest.NewRecorder()
		okHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("origin %q = %d, want 204", allowed, rec.Code)
		}
	}

	ConfigureWebSocketOrigins([]string{"https://det-academy.ru"}, true)
	t.Cleanup(func() {
		ConfigureWebSocketOrigins([]string{"https://det-academy.ru", "http://localhost:3000"}, false)
	})

	for _, denied := range []string{"http://localhost:3000", "http://det-academy.ru", "https://det-academy.ru:8443"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/arena/ws", nil)
		req.Header.Set("Origin", denied)
		if allowedWebSocketOrigin(req) {
			t.Fatalf("expected WS origin %q to be rejected in production", denied)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/arena/ws", nil)
	req.Header.Set("Origin", "https://det-academy.ru")
	if !allowedWebSocketOrigin(req) {
		t.Fatal("expected canonical https://det-academy.ru WS origin to be accepted")
	}
}

func TestLinkProviderRequiresOAuthStateCookie(t *testing.T) {
	store := memory.New()
	authSvc := service.NewAuthService(store.Users(), "wave0-test-secret-key-at-least-32-chars", store.OAuthTransactions())
	h := NewAuthHandler(authSvc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/providers/link", strings.NewReader(`{"provider":"google","code":"code","state":"link.google.abc"}`))
	req = req.WithContext(context.WithValue(req.Context(), UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	h.LinkProvider(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("LinkProvider without det_oauth_state cookie = %d, want 400", rec.Code)
	}
}

func TestExtractTokenDoesNotFallbackWhenAuthorizationHeaderIsMalformed(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	req.AddCookie(&http.Cookie{Name: "det_token", Value: "cookie-jwt"})
	if tok := extractToken(req); tok != "" {
		t.Fatalf("expected empty token when Authorization header is non-Bearer, got %q", tok)
	}
}
