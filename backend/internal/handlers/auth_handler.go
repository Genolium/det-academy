package handlers

import (
	"crypto/subtle"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/service"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type AuthHandler struct {
	authService  *service.AuthService
	secureCookie bool
	limits       *service.LimitGuard
}

// SetLimitGuard enables the IP/device quota for login and registration.
func (h *AuthHandler) SetLimitGuard(guard *service.LimitGuard) {
	h.limits = guard
}

func NewAuthHandler(authService *service.AuthService, secureCookie ...bool) *AuthHandler {
	handler := &AuthHandler{authService: authService}
	if len(secureCookie) > 0 {
		handler.secureCookie = secureCookie[0]
	}
	return handler
}

func (h *AuthHandler) setSessionCookies(w http.ResponseWriter, accessToken, refreshToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "det_token",
		Value:    accessToken,
		Path:     "/",
		Expires:  time.Now().Add(24 * time.Hour),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
	if refreshToken != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     "det_refresh",
			Value:    refreshToken,
			Path:     "/",
			Expires:  time.Now().UTC().Add(30 * 24 * time.Hour),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   h.secureCookie,
		})
	} else {
		// Never leave a stale refresh token from a prior account when issuance fails.
		http.SetCookie(w, &http.Cookie{
			Name:     "det_refresh",
			Value:    "",
			Path:     "/",
			Expires:  time.Unix(0, 0),
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   h.secureCookie,
		})
	}
	h.setCSRFCookie(w)
}

func (h *AuthHandler) setAuthCookies(w http.ResponseWriter, r *http.Request, userID, token string) {
	refresh, err := h.authService.IssueRefreshToken(r.Context(), userID)
	if err != nil {
		log.Printf("[AuthHandler] failed to issue refresh token for user %s: %v", userID, err)
	}
	h.setSessionCookies(w, token, refresh)
}

// sanitizeClientError hides raw database, network, SMTP, or internal Go errors
// from HTTP responses while preserving safe user-facing validation messages.
func sanitizeClientError(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	for _, needle := range []string{
		"pq:", "sql:", "postgres", "duplicate key", "violates ", "relation ", "column ",
		"failed to create", "failed to update", "failed to save", "failed to load",
		"failed to send", "failed to connect", "dial tcp", "connection refused",
		"context deadline", "context canceled", "eof", "smtp", "tls:", "x509:",
	} {
		if strings.Contains(lower, needle) {
			return fallback
		}
	}
	return msg
}

func (h *AuthHandler) setCSRFCookie(w http.ResponseWriter) {
	csrfToken := strings.ReplaceAll(uuid.NewString(), "-", "")
	http.SetCookie(w, &http.Cookie{
		Name:     "det_csrf",
		Value:    csrfToken,
		Path:     "/",
		Expires:  time.Now().Add(30 * 24 * time.Hour),
		MaxAge:   30 * 24 * 3600,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

// ensureCSRFCookie gives a legacy Bearer/cookie session a double-submit token
// without rotating it on every profile read.
func (h *AuthHandler) ensureCSRFCookie(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("det_csrf"); err == nil && cookie.Value != "" {
		return
	}
	h.setCSRFCookie(w)
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	var req models.RegisterRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, token, err := h.authService.Register(r.Context(), req)
	if err != nil {
		msg := sanitizeClientError(err, "registration failed")
		if msg == "registration failed" {
			log.Printf("[AuthHandler] Register error: %v", err)
		}
		RespondError(w, http.StatusBadRequest, msg)
		return
	}

	if token == "" {
		RespondJSON(w, http.StatusCreated, models.AuthResponse{
			User:                 *user,
			VerificationRequired: true,
		})
		return
	}

	h.setAuthCookies(w, r, user.ID, token)

	RespondJSON(w, http.StatusCreated, models.AuthResponse{
		Token: token,
		User:  *user,
	})
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	var req models.LoginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, token, err := h.authService.Login(r.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrEmailNotVerified) {
			RespondJSON(w, http.StatusForbidden, map[string]string{
				"error": "Email is not verified",
				"code":  "email_not_verified",
			})
			return
		}
		msg := sanitizeClientError(err, "invalid email or password")
		if msg == "invalid email or password" {
			log.Printf("[AuthHandler] Login error: %v", err)
		}
		RespondError(w, http.StatusUnauthorized, msg)
		return
	}

	h.setAuthCookies(w, r, user.ID, token)

	RespondJSON(w, http.StatusOK, models.AuthResponse{
		Token: token,
		User:  *user,
	})
}

func (h *AuthHandler) StartOAuth(w http.ResponseWriter, r *http.Request) {
	var req models.OAuthStartRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "link") &&
		requiresCookieCSRF(r) && !hasValidDoubleSubmitCSRF(r) {
		RespondErrorCode(w, http.StatusForbidden, "csrf_invalid", "request verification failed; refresh the page and try again")
		return
	}
	userID := GetUserIDFromContext(r.Context())
	response, err := h.authService.StartOAuth(r.Context(), req, userID)
	if err != nil {
		msg := sanitizeClientError(err, "failed to start OAuth sign-in")
		if msg == "failed to start OAuth sign-in" {
			log.Printf("[AuthHandler] StartOAuth error: %v", err)
		}
		RespondError(w, http.StatusBadRequest, msg)
		return
	}
	// Bind the OAuth state to this browser. The provider round-trip must come
	// back with the same state, otherwise an attacker can inject their own
	// code and log the victim into the attacker's account.
	http.SetCookie(w, &http.Cookie{
		Name:     "det_oauth_state",
		Value:    response.State,
		Path:     "/",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
	RespondJSON(w, http.StatusOK, response)
}

func (h *AuthHandler) OAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req models.OAuthLoginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	stateCookie, cookieErr := r.Cookie("det_oauth_state")
	if cookieErr != nil || stateCookie.Value == "" || req.State == "" ||
		subtle.ConstantTimeCompare([]byte(req.State), []byte(stateCookie.Value)) != 1 {
		RespondError(w, http.StatusBadRequest, "oauth state is invalid or expired")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "det_oauth_state", Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: h.secureCookie,
	})

	user, token, err := h.authService.OAuthLogin(r.Context(), req)
	if err != nil {
		log.Printf("[AuthHandler] OAuth login failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "oauth login failed"))
		return
	}

	h.setAuthCookies(w, r, user.ID, token)

	RespondJSON(w, http.StatusOK, models.AuthResponse{
		Token: token,
		User:  *user,
	})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	user, err := h.authService.GetUserByID(r.Context(), userID)
	if err != nil {
		RespondError(w, http.StatusNotFound, "user not found")
		return
	}

	h.ensureCSRFCookie(w, r)
	RespondJSON(w, http.StatusOK, user)
}

func (h *AuthHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	var req models.UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, err := h.authService.UpdateProfile(r.Context(), userID, req)
	if err != nil {
		log.Printf("[AuthHandler] update profile failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to update profile"))
		return
	}

	RespondJSON(w, http.StatusOK, user)
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("det_refresh")
	if err != nil || cookie.Value == "" {
		RespondError(w, http.StatusUnauthorized, "refresh token is missing")
		return
	}
	user, access, refreshToken, err := h.authService.RefreshSession(r.Context(), cookie.Value)
	if err != nil {
		if !errors.Is(err, service.ErrEmailNotVerified) && !errors.Is(err, service.ErrRefreshGraceReplay) {
			h.clearAuthCookies(w)
		}
		RespondError(w, http.StatusUnauthorized, "refresh token is invalid or expired")
		return
	}
	h.setSessionCookies(w, access, refreshToken)
	RespondJSON(w, http.StatusOK, models.AuthResponse{Token: access, User: *user})
}

func (h *AuthHandler) clearAuthCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "det_token",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "det_refresh",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "det_csrf",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secureCookie,
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if userID := GetUserIDFromContext(r.Context()); userID != "" {
		_ = h.authService.RevokeUserTokens(r.Context(), userID)
	}
	if cookie, err := r.Cookie("det_refresh"); err == nil && cookie.Value != "" {
		// Revoke the refresh token even when the access token has already
		// expired: the browser cookie alone must not leave a live session.
		_ = h.authService.RevokeRefreshToken(r.Context(), cookie.Value)
	}
	h.clearAuthCookies(w)

	RespondJSON(w, http.StatusOK, map[string]string{"message": "successfully logged out"})
}

func (h *AuthHandler) GetLinkedProviders(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	resp, err := h.authService.GetLinkedProviders(r.Context(), userID)
	if err != nil {
		log.Printf("[AuthHandler] get linked providers failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to load linked providers"))
		return
	}

	RespondJSON(w, http.StatusOK, resp)
}

func (h *AuthHandler) SetPassword(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	var req models.SetPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.authService.SetPassword(r.Context(), userID, req); err != nil {
		log.Printf("[AuthHandler] set password failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to update password"))
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"message": "пароль успешно сохранён"})
}

func (h *AuthHandler) LinkProvider(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	var req models.LinkProviderRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	stateCookie, cookieErr := r.Cookie("det_oauth_state")
	if cookieErr != nil || stateCookie.Value == "" || req.State == "" ||
		subtle.ConstantTimeCompare([]byte(req.State), []byte(stateCookie.Value)) != 1 {
		RespondError(w, http.StatusBadRequest, "oauth state is invalid or expired")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "det_oauth_state", Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: h.secureCookie,
	})

	if err := h.authService.LinkSocialAccount(r.Context(), userID, req); err != nil {
		log.Printf("[AuthHandler] link provider failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to link social account"))
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"message": "социальный аккаунт успешно привязан"})
}

func (h *AuthHandler) UnlinkProvider(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	provider := chi.URLParam(r, "provider")
	if provider == "" {
		RespondError(w, http.StatusBadRequest, "provider parameter is required")
		return
	}

	if err := h.authService.UnlinkSocialAccount(r.Context(), userID, provider); err != nil {
		log.Printf("[AuthHandler] unlink provider failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to unlink social account"))
		return
	}

	RespondJSON(w, http.StatusOK, map[string]string{"message": "привязка успешно удалена"})
}

func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&payload); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	user, err := h.authService.VerifyEmail(r.Context(), payload.Token)
	if err != nil {
		RespondError(w, http.StatusBadRequest, "verification link is invalid or expired")
		return
	}
	RespondJSON(w, http.StatusOK, map[string]interface{}{"status": "verified", "user": user})
}

func (h *AuthHandler) ResendVerification(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	if err := h.authService.ResendVerification(r.Context(), userID); err != nil {
		log.Printf("[AuthHandler] resend verification failed for %s: %v", userID, err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to resend verification email"))
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// ResendVerificationByEmail is the unauthenticated recovery path for a user
// who cannot log in because the account is still unverified. The response is
// always the same, so it cannot be used to discover registered addresses.
func (h *AuthHandler) ResendVerificationByEmail(w http.ResponseWriter, r *http.Request) {
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Email) == "" {
		RespondError(w, http.StatusBadRequest, "email is required")
		return
	}
	h.authService.ResendVerificationByEmail(r.Context(), req.Email)
	RespondJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// ForgotPassword always returns the same response, whether the address exists,
// so the endpoint cannot be used to enumerate accounts.
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Email) == "" {
		RespondError(w, http.StatusBadRequest, "email is required")
		return
	}
	if _, err := h.authService.RequestPasswordReset(r.Context(), req.Email); err != nil {
		// Keep the public response identical even when persistence fails, so
		// the endpoint cannot become an account-existence oracle under stress.
		log.Printf("[Auth] password reset request failed: %v", err)
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	if !CheckDailyLimit(w, r, h.limits, service.LimitScopeAuth) {
		return
	}
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Token) == "" || req.Password == "" {
		RespondError(w, http.StatusBadRequest, "token and password are required")
		return
	}
	if err := h.authService.ResetPassword(r.Context(), req.Token, req.Password); err != nil {
		if errors.Is(err, service.ErrInvalidPasswordReset) {
			RespondErrorCode(w, http.StatusBadRequest, "invalid_reset_token", "password reset link is invalid or expired")
			return
		}
		log.Printf("[AuthHandler] reset password failed: %v", err)
		RespondError(w, http.StatusBadRequest, sanitizeClientError(err, "failed to reset password"))
		return
	}
	// The reset increments the token version and revokes refresh tokens. Clear
	// whatever session this browser still holds so it cannot keep using a
	// stale access cookie.
	h.clearAuthCookies(w)
	RespondJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

func (h *AuthHandler) ListActiveSessions(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	rawRefresh := ""
	if cookie, err := r.Cookie("det_refresh"); err == nil {
		rawRefresh = cookie.Value
	}
	sessions, err := h.authService.ListActiveSessions(r.Context(), userID, rawRefresh)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to load active sessions")
		return
	}
	RespondJSON(w, http.StatusOK, map[string]interface{}{"sessions": sessions})
}

func (h *AuthHandler) RevokeActiveSession(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	sessionID := chi.URLParam(r, "id")
	if sessionID == "" {
		RespondError(w, http.StatusBadRequest, "session id is required")
		return
	}
	if err := h.authService.RevokeSessionByID(r.Context(), userID, sessionID); err != nil {
		log.Printf("[AuthHandler] revoke session %s failed for %s: %v", sessionID, userID, err)
		RespondError(w, http.StatusNotFound, sanitizeClientError(err, "session not found"))
		return
	}
	RespondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *AuthHandler) DeleteMyAccount(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	if err := h.authService.DeleteOwnAccount(r.Context(), userID); err != nil {
		RespondError(w, http.StatusInternalServerError, "failed to delete account")
		return
	}
	h.clearAuthCookies(w)
	RespondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
