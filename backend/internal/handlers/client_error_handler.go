package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"det-academy-backend/internal/observability"
)

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	for maxBytes > 0 && !utf8.RuneStart(value[maxBytes]) {
		maxBytes--
	}
	return value[:maxBytes]
}

type clientErrorPayload struct {
	Message   string `json:"message"`
	Stack     string `json:"stack"`
	URL       string `json:"url"`
	UserAgent string `json:"userAgent"`
}

// ClientError accepts a bounded, unauthenticated frontend error report and
// forwards it to the same Sentry hub used by the backend. It never returns
// error details to the client.
func ClientError(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var payload clientErrorPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		RespondError(w, http.StatusBadRequest, "invalid payload")
		return
	}
	payload.Message = strings.TrimSpace(payload.Message)
	if payload.Message == "" || utf8.RuneCountInString(payload.Message) > 2000 {
		RespondError(w, http.StatusBadRequest, "message is required")
		return
	}
	payload.Stack = truncateUTF8(payload.Stack, 8000)
	payload.URL = truncateUTF8(strings.TrimSpace(payload.URL), 1024)
	payload.UserAgent = truncateUTF8(strings.TrimSpace(payload.UserAgent), 512)
	observability.CaptureClientError(payload.Message, payload.Stack, payload.URL, payload.UserAgent)
	RespondJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}
