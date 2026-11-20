package observability

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

var sensitiveHeaders = map[string]struct{}{
	"authorization": {},
	"cookie":        {},
	"set-cookie":    {},
	"x-csrf-token":  {},
	"x-device-id":   {},
}

var sensitiveQueryParams = map[string]struct{}{
	"token":         {},
	"code":          {},
	"state":         {},
	"access_token":  {},
	"id_token":      {},
	"refresh_token": {},
	"password":      {},
	"email":         {},
}

func scrubQuery(rawQuery string) string {
	if strings.TrimSpace(rawQuery) == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "[redacted]"
	}
	for k := range values {
		if _, sensitive := sensitiveQueryParams[strings.ToLower(strings.TrimSpace(k))]; sensitive {
			values.Set(k, "[redacted]")
		}
	}
	return values.Encode()
}

func scrubURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "[redacted]"
	}
	parsed.RawQuery = scrubQuery(parsed.RawQuery)
	parsed.Fragment = ""
	parsed.User = nil
	return parsed.String()
}

func scrubEvent(event *sentry.Event) *sentry.Event {
	if event == nil {
		return nil
	}
	if event.Request != nil {
		event.Request.Cookies = ""
		event.Request.URL = scrubURL(event.Request.URL)
		event.Request.QueryString = scrubQuery(event.Request.QueryString)
		for k := range event.Request.Headers {
			if _, sensitive := sensitiveHeaders[strings.ToLower(strings.TrimSpace(k))]; sensitive {
				event.Request.Headers[k] = "[redacted]"
			}
		}
	}
	return event
}

// Init enables Sentry only when a DSN is configured. An empty DSN is a no-op,
// which keeps local development and tests independent from the provider.
func Init(dsn, environment, release string) error {
	if dsn == "" {
		return nil
	}
	if environment == "" {
		environment = "development"
	}
	return sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		Environment:      environment,
		Release:          release,
		TracesSampleRate: 0,
		SendDefaultPII:   false,
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			return scrubEvent(event)
		},
	})
}

// Middleware attaches the request to the Sentry scope and captures panics.
// It ignores http.ErrAbortHandler and re-panics so the outer chi Recoverer
// still handles the HTTP response.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub := sentry.CurrentHub().Clone()
		hub.Scope().SetRequest(r)
		ctx := sentry.SetHubOnContext(r.Context(), hub)
		defer func() {
			if recovered := recover(); recovered != nil {
				if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(recovered)
				}
				hub.CaptureException(fmt.Errorf("panic: %v", recovered))
				panic(recovered)
			}
		}()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func Flush(timeout time.Duration) {
	sentry.Flush(timeout)
}

func CaptureClientError(message, stack, rawURL, userAgent string) {
	hub := sentry.CurrentHub().Clone()
	hub.WithScope(func(scope *sentry.Scope) {
		scope.SetTag("source", "frontend")
		scope.SetExtra("stack", stack)
		scope.SetExtra("url", scrubURL(rawURL))
		scope.SetExtra("user_agent", userAgent)
		hub.CaptureMessage(message)
	})
}
