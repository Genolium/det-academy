package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"det-academy-backend/internal/repository/memory"
	"det-academy-backend/internal/service"
)

func runCSRFRequest(t *testing.T, method, path string, cookies map[string]string, csrfHeader, bearer string) int {
	t.Helper()
	called := false
	handler := CSRFMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(method, path, nil)
	for name, value := range cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	if csrfHeader != "" {
		req.Header.Set("X-CSRF-Token", csrfHeader)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if called {
		t.Logf("%s %s reached the handler", method, path)
	}
	return w.Code
}

func TestCSRFRejectsCookieMutationWithoutToken(t *testing.T) {
	code := runCSRFRequest(t, http.MethodPost, "/api/v1/auth/password", map[string]string{"det_token": "jwt"}, "", "")
	if code != http.StatusForbidden {
		t.Fatalf("cookie mutation without CSRF = %d, want 403", code)
	}
}

func TestCSRFAcceptsMatchingDoubleSubmitToken(t *testing.T) {
	code := runCSRFRequest(t, http.MethodPost, "/api/v1/auth/password", map[string]string{
		"det_token": "jwt",
		"det_csrf":  "token-123",
	}, "token-123", "")
	if code != http.StatusNoContent {
		t.Fatalf("matching CSRF = %d, want 204", code)
	}
}

func TestCSRFRejectsMismatchedToken(t *testing.T) {
	code := runCSRFRequest(t, http.MethodPost, "/api/v1/user/goals", map[string]string{
		"det_token": "jwt",
		"det_csrf":  "token-123",
	}, "token-456", "")
	if code != http.StatusForbidden {
		t.Fatalf("mismatched CSRF = %d, want 403", code)
	}
}

func TestCSRFSkipsBearerClients(t *testing.T) {
	code := runCSRFRequest(t, http.MethodPost, "/api/v1/user/goals", nil, "", "api-token")
	if code != http.StatusNoContent {
		t.Fatalf("Bearer client = %d, want 204", code)
	}
}

func TestCSRFSkipsSafeMethods(t *testing.T) {
	code := runCSRFRequest(t, http.MethodGet, "/api/v1/user/goals", map[string]string{"det_token": "jwt"}, "", "")
	if code != http.StatusNoContent {
		t.Fatalf("GET with cookie = %d, want 204", code)
	}
}

func TestCSRFExemptsLoginRefreshAndOAuthStart(t *testing.T) {
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/register", "/api/v1/auth/refresh", "/api/v1/auth/oauth", "/api/v1/auth/oauth/start", "/api/v1/auth/verify-email", "/api/v1/auth/forgot-password", "/api/v1/auth/reset-password"} {
		code := runCSRFRequest(t, http.MethodPost, path, map[string]string{"det_token": "stale", "det_refresh": "refresh"}, "", "")
		if code != http.StatusNoContent {
			t.Fatalf("%s = %d, want 204", path, code)
		}
	}
}

func TestCSRFProtectsCookieLogout(t *testing.T) {
	without := runCSRFRequest(t, http.MethodPost, "/api/v1/auth/logout", map[string]string{"det_token": "jwt"}, "", "")
	if without != http.StatusForbidden {
		t.Fatalf("/api/v1/auth/logout without CSRF = %d, want 403", without)
	}
	with := runCSRFRequest(t, http.MethodPost, "/api/v1/auth/logout", map[string]string{"det_token": "jwt", "det_csrf": "csrf-ok"}, "csrf-ok", "")
	if with != http.StatusNoContent {
		t.Fatalf("/api/v1/auth/logout with CSRF = %d, want 204", with)
	}
}

func TestStartOAuthAllowsLoginWithStaleCookiesAndEnforcesCSRFOnLink(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "google-client-id")
	store := memory.New()
	authSvc := service.NewAuthService(store.Users(), "csrf-test-secret-key-at-least-32-chars", store.OAuthTransactions())
	h := NewAuthHandler(authSvc)
	wrapped := CSRFMiddleware()(http.HandlerFunc(h.StartOAuth))

	// Anonymous login start must succeed even when a stale det_refresh or det_token cookie is present without det_csrf.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/start", strings.NewReader(`{"provider":"google","action":"login","redirectUri":"https://det-academy.ru/auth/callback"}`))
	loginReq.AddCookie(&http.Cookie{Name: "det_refresh", Value: "stale-expired-refresh"})
	loginReq.AddCookie(&http.Cookie{Name: "det_token", Value: "stale-expired-jwt"})
	loginRec := httptest.NewRecorder()
	wrapped.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("OAuth login start with stale cookies = %d (%s), want 200", loginRec.Code, loginRec.Body.String())
	}

	// Linking an OAuth provider to an existing cookie session still requires double-submit CSRF.
	linkWithoutCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/start", strings.NewReader(`{"provider":"google","action":"link","redirectUri":"https://det-academy.ru/auth/callback"}`))
	linkWithoutCSRF = linkWithoutCSRF.WithContext(context.WithValue(linkWithoutCSRF.Context(), UserIDKey, "user-1"))
	linkWithoutCSRF.AddCookie(&http.Cookie{Name: "det_token", Value: "jwt"})
	linkWithoutCSRFRec := httptest.NewRecorder()
	wrapped.ServeHTTP(linkWithoutCSRFRec, linkWithoutCSRF)
	if linkWithoutCSRFRec.Code != http.StatusForbidden || !strings.Contains(linkWithoutCSRFRec.Body.String(), "csrf_invalid") {
		t.Fatalf("OAuth link start without CSRF = %d (%s), want 403 csrf_invalid", linkWithoutCSRFRec.Code, linkWithoutCSRFRec.Body.String())
	}

	linkWithCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/start", strings.NewReader(`{"provider":"google","action":"link","redirectUri":"https://det-academy.ru/auth/callback"}`))
	linkWithCSRF = linkWithCSRF.WithContext(context.WithValue(linkWithCSRF.Context(), UserIDKey, "user-1"))
	linkWithCSRF.AddCookie(&http.Cookie{Name: "det_token", Value: "jwt"})
	linkWithCSRF.AddCookie(&http.Cookie{Name: "det_csrf", Value: "csrf-ok"})
	linkWithCSRF.Header.Set("X-CSRF-Token", "csrf-ok")
	linkWithCSRFRec := httptest.NewRecorder()
	wrapped.ServeHTTP(linkWithCSRFRec, linkWithCSRF)
	if linkWithCSRFRec.Code != http.StatusOK {
		t.Fatalf("OAuth link start with CSRF = %d (%s), want 200", linkWithCSRFRec.Code, linkWithCSRFRec.Body.String())
	}
}

func TestRefreshClearsCookiesWhenRefreshTokenInvalid(t *testing.T) {
	store := memory.New()
	authSvc := service.NewAuthService(store.Users(), "csrf-test-secret-key-at-least-32-chars", store.OAuthTransactions())
	h := NewAuthHandler(authSvc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: "det_refresh", Value: "invalid-or-expired-refresh"})
	rec := httptest.NewRecorder()
	h.Refresh(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("Refresh with invalid token = %d, want 401", rec.Code)
	}

	cleared := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		cleared[c.Name] = c
	}
	for _, name := range []string{"det_token", "det_refresh", "det_csrf"} {
		cookie, ok := cleared[name]
		if !ok {
			t.Fatalf("expected failed refresh to clear cookie %s", name)
		}
		if cookie.Value != "" || cookie.Expires.After(time.Unix(1, 0)) {
			t.Fatalf("expected cleared cookie %s, got value=%q expires=%v", name, cookie.Value, cookie.Expires)
		}
	}
}
