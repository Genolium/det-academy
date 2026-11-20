package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"

	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
)

const unsubscribeTokenPrefix = "digest-v1"

var (
	unsubscribeSecretMu   sync.RWMutex
	unsubscribeSecretConf string
)

// ConfigureUnsubscribeSecret sets the HMAC key for digest unsubscribe tokens.
func ConfigureUnsubscribeSecret(secret string) {
	unsubscribeSecretMu.Lock()
	unsubscribeSecretConf = strings.TrimSpace(secret)
	unsubscribeSecretMu.Unlock()
}

func unsubscribeSecret() string {
	unsubscribeSecretMu.RLock()
	configured := unsubscribeSecretConf
	unsubscribeSecretMu.RUnlock()
	if configured != "" {
		return configured
	}
	if value := strings.TrimSpace(os.Getenv("DIGEST_UNSUBSCRIBE_SECRET")); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv("JWT_SECRET"))
}

func digestSignature(secret, userID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(unsubscribeTokenPrefix + ":" + userID))
	return hex.EncodeToString(mac.Sum(nil))
}

// DigestUnsubscribeToken returns a stateless, signed token. Returns "" if no
// signing secret is configured (fail closed).
func DigestUnsubscribeToken(userID string) string {
	secret := unsubscribeSecret()
	if userID == "" || secret == "" {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(userID)) + "." + digestSignature(secret, userID)
}

func ParseDigestUnsubscribeToken(token string) (string, error) {
	secret := unsubscribeSecret()
	if secret == "" {
		return "", errors.New("unsubscribe signing secret is not configured")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 {
		return "", errors.New("invalid unsubscribe token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(raw) == 0 || len(raw) > 128 {
		return "", errors.New("invalid unsubscribe token")
	}
	userID := string(raw)
	expected := digestSignature(secret, userID)
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return "", errors.New("invalid unsubscribe token")
	}
	return userID, nil
}

func EmailDigestEnabled(ctx context.Context, users repository.UserRepository, userID string) (bool, error) {
	if users == nil || userID == "" {
		return false, errors.New("user repository is required")
	}
	return users.GetEmailDigestEnabled(ctx, userID)
}

func SetEmailDigestEnabled(ctx context.Context, users repository.UserRepository, userID string, enabled bool) error {
	if users == nil || userID == "" {
		return errors.New("user repository is required")
	}
	return users.SetEmailDigestEnabled(ctx, userID, enabled)
}

func GetEmailPreferences(ctx context.Context, users repository.UserRepository, userID string) (*models.EmailPreferences, error) {
	if users == nil || userID == "" {
		return nil, errors.New("user repository is required")
	}
	return users.GetEmailPreferences(ctx, userID)
}

func SaveEmailPreferences(ctx context.Context, users repository.UserRepository, userID string, prefs *models.EmailPreferences) error {
	if users == nil || userID == "" {
		return errors.New("user repository is required")
	}
	if prefs == nil {
		return errors.New("preferences are required")
	}
	if prefs.PreferredHour < 0 || prefs.PreferredHour > 23 {
		prefs.PreferredHour = 19
	}
	return users.SaveEmailPreferences(ctx, userID, prefs)
}

// UnsubscribeEmailDigest verifies the token and disables the weekly digest.
func UnsubscribeEmailDigest(ctx context.Context, users repository.UserRepository, token string) error {
	userID, err := ParseDigestUnsubscribeToken(token)
	if err != nil {
		return err
	}
	return SetEmailDigestEnabled(ctx, users, userID, false)
}
