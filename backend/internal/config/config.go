package config

import (
	"log"
	"net"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Env                     string
	Port                    string
	DatabaseURL             string
	JWTSecret               string
	AllowedOrigin           string
	AllowedOrigins          []string
	TrustedProxyCIDRs       []string
	DigestUnsubscribeSecret string
}

func (c *Config) IsProduction() bool {
	return c != nil && strings.EqualFold(strings.TrimSpace(c.Env), "production")
}

func IsProductionEnv() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	if env == "" {
		env = strings.ToLower(strings.TrimSpace(os.Getenv("NODE_ENV")))
	}
	return env == "production" || env == "prod"
}

// NormalizeOrigin canonicalizes an HTTP(S) origin into lowercase scheme://host[:port],
// stripping default ports and rejecting wildcards, userinfo, paths, queries, and fragments.
func NormalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "*" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return "", false
	}
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), true
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]", true
	}
	return scheme + "://" + host, true
}

func isLocalOriginHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0" || h == "frontend"
}

// ParseAllowedOrigins returns canonical explicit origins. In production only
// HTTPS non-localhost origins are accepted.
func ParseAllowedOrigins(raw string, isProduction bool) []string {
	var defaults []string
	if isProduction {
		defaults = []string{
			"https://det-academy.ru",
			"https://www.det-academy.ru",
		}
	} else {
		defaults = []string{
			"http://localhost:3000",
			"http://127.0.0.1:3000",
			"http://frontend:3000",
			"http://localhost:13000",
			"http://127.0.0.1:13000",
			"http://localhost:18080",
			"http://127.0.0.1:18080",
			"https://det-academy.ru",
			"https://www.det-academy.ru",
		}
	}

	seen := make(map[string]struct{}, len(defaults)+4)
	origins := make([]string, 0, len(defaults)+4)
	addOrigin := func(candidate string) {
		normalized, ok := NormalizeOrigin(candidate)
		if !ok {
			return
		}
		if isProduction {
			u, err := url.Parse(normalized)
			if err != nil || u.Scheme != "https" || isLocalOriginHost(u.Hostname()) {
				return
			}
		}
		if _, exists := seen[normalized]; exists {
			return
		}
		seen[normalized] = struct{}{}
		origins = append(origins, normalized)
	}

	for _, candidate := range defaults {
		addOrigin(candidate)
	}
	if raw != "" && strings.TrimSpace(raw) != "*" {
		for _, candidate := range strings.Split(raw, ",") {
			addOrigin(candidate)
		}
	}
	return origins
}

// ParseTrustedProxyCIDRs returns CIDR strings trusted to append X-Forwarded-For.
func ParseTrustedProxyCIDRs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{"127.0.0.1/32", "::1/128", "172.16.0.0/12", "10.0.0.0/8"}
	}
	var cidrs []string
	for _, entry := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(entry)
		if trimmed != "" {
			cidrs = append(cidrs, trimmed)
		}
	}
	return cidrs
}

func Load() *Config {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	if env == "" {
		env = strings.ToLower(strings.TrimSpace(os.Getenv("NODE_ENV")))
	}
	if env == "" {
		env = "development"
	}
	switch env {
	case "production", "prod":
		env = "production"
	case "development", "dev", "local":
		env = "development"
	case "test":
		env = "test"
	default:
		log.Fatalf("[Config FATAL] unknown ENV %q; use development, test or production", env)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = os.Getenv("DB_URL")
	}
	if dbURL == "" {
		if env == "production" {
			log.Fatal("[Config FATAL] DATABASE_URL is mandatory in production mode")
		}
		dbURL = "postgres://postgres:postgres@localhost:5432/det_academy?sslmode=disable"
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		if env == "production" {
			log.Fatal("[Config FATAL] JWT_SECRET environment variable is mandatory in production mode")
		}
		jwtSecret = "det-academy-super-secure-jwt-secret-key-2026"
	}
	if env == "production" && len(strings.TrimSpace(jwtSecret)) < 32 {
		log.Fatal("[Config FATAL] JWT_SECRET must be at least 32 characters in production mode")
	}

	allowedOrigin := os.Getenv("ALLOWED_ORIGIN")
	if allowedOrigin == "" {
		allowedOrigin = "https://det-academy.ru,http://localhost:3000"
	}
	allowedOrigins := ParseAllowedOrigins(allowedOrigin, env == "production")
	trustedProxyCIDRs := ParseTrustedProxyCIDRs(os.Getenv("TRUSTED_PROXY_CIDRS"))

	unsubscribeSecret := strings.TrimSpace(os.Getenv("DIGEST_UNSUBSCRIBE_SECRET"))
	if unsubscribeSecret == "" {
		unsubscribeSecret = jwtSecret
	}

	return &Config{
		Env:                     env,
		Port:                    port,
		DatabaseURL:             dbURL,
		JWTSecret:               jwtSecret,
		AllowedOrigin:           allowedOrigin,
		AllowedOrigins:          allowedOrigins,
		TrustedProxyCIDRs:       trustedProxyCIDRs,
		DigestUnsubscribeSecret: unsubscribeSecret,
	}
}
