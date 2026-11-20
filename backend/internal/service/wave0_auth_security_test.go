package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository/memory"
)

func TestRegisterVerificationRequiredReturnsNoTokenAndRejectsUnverifiedToken(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("REQUIRE_EMAIL_VERIFICATION", "true")

	store := memory.New()
	sender := &captureSender{sent: make(chan string, 1)}
	svc := NewAuthService(store.Users(), "wave0-test-secret-key-at-least-32-chars", store.OAuthTransactions())
	svc.emailSender = sender
	svc.publicAppURL = "https://det-academy.test"

	user, token, err := svc.Register(context.Background(), models.RegisterRequest{
		Email:    "verify-gate@example.com",
		Password: "StrongPassword123!",
		Name:     "Gate User",
		Locale:   "ru",
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if token != "" {
		t.Fatalf("expected empty token when verification is required, got %q", token)
	}
	if user.EmailVerified {
		t.Fatal("expected newly registered user to be unverified")
	}

	minted, err := svc.GenerateToken(user)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if _, err := svc.ValidateTokenContext(context.Background(), minted); err == nil {
		t.Fatal("expected ValidateTokenContext to reject unverified user")
	}

	link := sender.waitForLink(t)
	rawToken := link[len("https://det-academy.test/auth/verify-email?token="):]
	if _, err := svc.VerifyEmail(context.Background(), rawToken); err != nil {
		t.Fatalf("verify email: %v", err)
	}
	if _, err := svc.ValidateTokenContext(context.Background(), minted); err != nil {
		t.Fatalf("expected ValidateTokenContext to pass after verification: %v", err)
	}
}

func TestYandexAndVKFailClosedWithoutTokenExchange(t *testing.T) {
	t.Setenv("YANDEX_CLIENT_ID", "")
	t.Setenv("NEXT_PUBLIC_YANDEX_CLIENT_ID", "")
	t.Setenv("YANDEX_CLIENT_SECRET", "")
	t.Setenv("VK_CLIENT_ID", "")
	t.Setenv("NEXT_PUBLIC_VK_CLIENT_ID", "")

	svc := NewAuthService(nil, "wave0-test-secret-key-at-least-32-chars")
	if _, _, _, _, err := svc.exchangeYandexOAuth(context.Background(), "raw-token"); err == nil {
		t.Fatal("expected yandex oauth without configuration to fail closed")
	}
	if _, _, _, _, err := svc.exchangeVKID(context.Background(), "raw-token", "dev", "verif", "https://det-academy.ru/auth/callback"); err == nil {
		t.Fatal("expected vk oauth without client id to fail closed")
	}

	// Verify Yandex fails closed if token endpoint rejects instead of falling back to raw code.
	infoCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			http.Error(w, "invalid_grant", http.StatusBadRequest)
		case "/info":
			infoCalled = true
			http.Error(w, "unexpected", http.StatusOK)
		}
	}))
	defer server.Close()

	t.Setenv("YANDEX_CLIENT_ID", "ya-client")
	t.Setenv("YANDEX_CLIENT_SECRET", "ya-secret")
	t.Setenv("YANDEX_TOKEN_URL", server.URL+"/token")
	t.Setenv("YANDEX_USERINFO_URL", server.URL+"/info")

	if _, _, _, _, err := svc.exchangeYandexOAuth(context.Background(), "y0_spoofed_token"); err == nil {
		t.Fatal("expected failed yandex code exchange to fail closed")
	}
	if infoCalled {
		t.Fatal("expected yandex userinfo NOT to be called after failed token exchange")
	}
}

func TestGoogleTokenRequiresExpNonceAndDisallowsDotBypassWithTransaction(t *testing.T) {
	tokenInfoCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tokeninfo":
			tokenInfoCalled = true
			idToken := r.URL.Query().Get("id_token")
			if idToken == "missing-exp" {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"iss":            "https://accounts.google.com",
					"aud":            "google-client-id",
					"sub":            "google-user-1",
					"email":          "student@example.com",
					"email_verified": "true",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"iss":            "https://accounts.google.com",
				"aud":            "google-client-id",
				"sub":            "google-user-1",
				"email":          "student@example.com",
				"email_verified": "true",
				"exp":            strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
				"nonce":          "wrong-nonce",
			})
		case "/token":
			http.Error(w, "invalid_grant", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	t.Setenv("GOOGLE_CLIENT_ID", "google-client-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "google-client-secret")
	t.Setenv("GOOGLE_TOKENINFO_URL", server.URL+"/tokeninfo")
	t.Setenv("GOOGLE_TOKEN_URL", server.URL+"/token")

	store := memory.New()
	svc := NewAuthService(store.Users(), "wave0-test-secret-key-at-least-32-chars", store.OAuthTransactions())

	if _, _, _, _, err := svc.verifyGoogleTokenWithNonce(context.Background(), "missing-exp", ""); err == nil {
		t.Fatal("expected missing exp claim to be rejected")
	}
	if _, _, _, _, err := svc.verifyGoogleTokenWithNonce(context.Background(), "valid-shape", "expected-nonce"); err == nil {
		t.Fatal("expected mismatched nonce to be rejected")
	}

	start, err := svc.StartOAuth(context.Background(), models.OAuthStartRequest{
		Provider:    "google",
		Action:      "login",
		RedirectURI: "https://det-academy.ru/auth/callback",
	}, "")
	if err != nil {
		t.Fatalf("start oauth: %v", err)
	}
	tokenInfoCalled = false
	if _, _, err := svc.OAuthLogin(context.Background(), models.OAuthLoginRequest{
		Provider: "google",
		Code:     "attacker.id.token",
		State:    start.State,
	}); err == nil {
		t.Fatal("expected active google code transaction with dot token to require /token exchange")
	}
	if tokenInfoCalled {
		t.Fatal("expected dot-token NOT to bypass code exchange into tokeninfo")
	}
}

func TestDigestUnsubscribeFailsClosedWithoutSecret(t *testing.T) {
	t.Setenv("DIGEST_UNSUBSCRIBE_SECRET", "")
	t.Setenv("JWT_SECRET", "")
	ConfigureUnsubscribeSecret("")
	t.Cleanup(func() { ConfigureUnsubscribeSecret("") })

	if tok := DigestUnsubscribeToken("user-1"); tok != "" {
		t.Fatalf("expected empty token without secret, got %q", tok)
	}
	if _, err := ParseDigestUnsubscribeToken("dXNlci0x.deadbeef"); err == nil {
		t.Fatal("expected ParseDigestUnsubscribeToken to fail closed when secret is empty")
	}
}
