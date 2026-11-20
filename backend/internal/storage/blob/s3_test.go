package blob

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestS3StorePutDeleteAndPresignGet(t *testing.T) {
	var seenAuth string
	var seenMethod string
	var seenPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store := NewS3(S3Config{
		Endpoint:  srv.URL,
		Bucket:    "det-media",
		Region:    "ru-central1",
		AccessKey: "test-key",
		SecretKey: "test-secret",
		Prefix:    "audio",
	})
	store.nowFn = func() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC) }

	key, size, err := store.Put("clip-1.webm", bytes.NewReader([]byte{1, 2, 3, 4}))
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	if key != "audio/clip-1.webm" || size != 4 {
		t.Fatalf("unexpected key/size: %q / %d", key, size)
	}
	if seenMethod != http.MethodPut || seenPath != "/det-media/audio/clip-1.webm" {
		t.Fatalf("unexpected request: %s %s", seenMethod, seenPath)
	}
	if !strings.HasPrefix(seenAuth, "AWS4-HMAC-SHA256 Credential=test-key/20261120/ru-central1/s3/aws4_request") {
		t.Fatalf("unexpected SigV4 Authorization header: %q", seenAuth)
	}

	presigned, err := store.PresignGet(key, 5*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet failed: %v", err)
	}
	u, err := url.Parse(presigned)
	if err != nil {
		t.Fatalf("invalid presigned URL: %v", err)
	}
	q := u.Query()
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-Expires") != "300" || q.Get("X-Amz-Signature") == "" {
		t.Fatalf("missing SigV4 query parameters: %s", presigned)
	}

	if err := store.Delete(key); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if seenMethod != http.MethodDelete {
		t.Fatalf("expected DELETE, got %s", seenMethod)
	}
}
