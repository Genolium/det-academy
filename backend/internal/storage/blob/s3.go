package blob

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// PresignableStore extends Store for object-storage adapters that serve objects
// through short-lived pre-signed URLs instead of local filesystem paths.
type PresignableStore interface {
	Store
	PresignGet(objectKey string, ttl time.Duration) (string, error)
}

type S3Config struct {
	Endpoint  string
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	Prefix    string
}

// S3Store implements Store against S3-compatible APIs (Yandex Object Storage,
// AWS S3, MinIO) using AWS Signature Version 4 with zero external dependencies.
type S3Store struct {
	cfg    S3Config
	client *http.Client
	nowFn  func() time.Time
}

func NewS3(cfg S3Config) *S3Store {
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://storage.yandexcloud.net"
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if cfg.Region == "" {
		cfg.Region = "ru-central1"
	}
	cfg.Prefix = strings.Trim(cfg.Prefix, "/")
	return &S3Store{
		cfg:    cfg,
		client: &http.Client{Timeout: 30 * time.Second},
		nowFn:  func() time.Time { return time.Now().UTC() },
	}
}

func (s *S3Store) Root() string {
	return "s3://" + s.cfg.Bucket
}

func (s *S3Store) objectKey(name string) string {
	clean := path.Base(strings.TrimSpace(name))
	if s.cfg.Prefix != "" {
		return s.cfg.Prefix + "/" + clean
	}
	return clean
}

const maxS3PutBytes = 50 << 20 // 50 MiB defensive upload cap

func (s *S3Store) Put(name string, r io.Reader) (string, int64, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxS3PutBytes+1))
	if err != nil {
		return "", 0, err
	}
	if len(data) == 0 {
		return "", 0, os.ErrInvalid
	}
	if int64(len(data)) > maxS3PutBytes {
		return "", 0, fmt.Errorf("s3 put: object exceeds %d byte limit", maxS3PutBytes)
	}

	key := s.objectKey(name)
	targetURL := fmt.Sprintf("%s/%s/%s", s.cfg.Endpoint, s.cfg.Bucket, key)
	req, err := http.NewRequest(http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return "", 0, err
	}
	req.ContentLength = int64(len(data))

	payloadSum := sha256Hex(data)
	s.signHeaderAuth(req, payloadSum)

	resp, err := s.client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", 0, fmt.Errorf("s3 put failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return key, int64(len(data)), nil
}

func (s *S3Store) normalizeObjectKey(objectKey string) (string, error) {
	trimmed := strings.TrimSpace(objectKey)
	if trimmed == "" {
		return "", fmt.Errorf("s3: empty object key")
	}
	trimmed = strings.TrimPrefix(trimmed, s.Root()+"/")
	trimmed = strings.TrimLeft(trimmed, "/")
	cleanKey := path.Clean(trimmed)
	if cleanKey == "." || cleanKey == ".." || strings.HasPrefix(cleanKey, "../") || strings.Contains(cleanKey, "/../") {
		return "", fmt.Errorf("s3: invalid object key")
	}
	if s.cfg.Prefix != "" && cleanKey != s.cfg.Prefix && !strings.HasPrefix(cleanKey, s.cfg.Prefix+"/") {
		cleanKey = s.cfg.Prefix + "/" + path.Base(cleanKey)
	}
	return cleanKey, nil
}

func (s *S3Store) Delete(objectKey string) error {
	cleanKey, err := s.normalizeObjectKey(objectKey)
	if err != nil {
		return err
	}
	targetURL := fmt.Sprintf("%s/%s/%s", s.cfg.Endpoint, s.cfg.Bucket, cleanKey)
	req, err := http.NewRequest(http.MethodDelete, targetURL, nil)
	if err != nil {
		return err
	}
	s.signHeaderAuth(req, sha256Hex(nil))

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("s3 delete failed (%d)", resp.StatusCode)
	}
	return nil
}

// MaterializeLocal downloads an S3 object to a bounded temporary file so local
// consumers (speech-to-text, ffmpeg/ffprobe) can read it from disk and remove it
// via cleanup() once finished.
func (s *S3Store) MaterializeLocal(ctx context.Context, objectKey string) (string, func(), error) {
	noop := func() {}
	cleanKey, err := s.normalizeObjectKey(objectKey)
	if err != nil {
		return "", noop, err
	}
	targetURL := fmt.Sprintf("%s/%s/%s", s.cfg.Endpoint, s.cfg.Bucket, cleanKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", noop, err
	}
	s.signHeaderAuth(req, sha256Hex(nil))

	resp, err := s.client.Do(req)
	if err != nil {
		return "", noop, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", noop, fmt.Errorf("s3 get failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	ext := strings.ToLower(path.Ext(cleanKey))
	switch ext {
	case ".webm", ".ogg", ".wav", ".m4a", ".mp3", ".mp4":
	default:
		ext = ".bin"
	}

	tmp, err := os.CreateTemp("", "det-s3-*"+ext)
	if err != nil {
		return "", noop, err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	written, err := io.Copy(tmp, io.LimitReader(resp.Body, maxS3PutBytes+1))
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", noop, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", noop, err
	}
	if written == 0 {
		cleanup()
		return "", noop, os.ErrInvalid
	}
	if written > maxS3PutBytes {
		cleanup()
		return "", noop, fmt.Errorf("s3 get: object exceeds %d byte limit", maxS3PutBytes)
	}
	return tmpPath, cleanup, nil
}

// PresignGet issues a time-limited SigV4 query-string URL for GET download.
func (s *S3Store) PresignGet(objectKey string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	cleanKey, err := s.normalizeObjectKey(objectKey)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(fmt.Sprintf("%s/%s/%s", s.cfg.Endpoint, s.cfg.Bucket, cleanKey))
	if err != nil {
		return "", err
	}

	now := s.nowFn()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.cfg.Region)

	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", s.cfg.AccessKey+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", fmt.Sprintf("%d", int(ttl.Seconds())))
	q.Set("X-Amz-SignedHeaders", "host")
	canonicalQuery := encodeSortedQuery(q)

	canonicalHeaders := "host:" + u.Host + "\n"
	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		canonicalURI(u.EscapedPath()),
		canonicalQuery,
		canonicalHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	sigKey := deriveSigV4Key(s.cfg.SecretKey, dateStamp, s.cfg.Region, "s3")
	signature := hex.EncodeToString(hmacSHA256(sigKey, stringToSign))
	return u.String() + "?" + canonicalQuery + "&X-Amz-Signature=" + signature, nil
}

func (s *S3Store) signHeaderAuth(req *http.Request, payloadHash string) {
	now := s.nowFn()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.cfg.Region)

	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf(
		"host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.URL.Host, payloadHash, amzDate,
	)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL.EscapedPath()),
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	sigKey := deriveSigV4Key(s.cfg.SecretKey, dateStamp, s.cfg.Region, "s3")
	signature := hex.EncodeToString(hmacSHA256(sigKey, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.cfg.AccessKey, scope, signedHeaders, signature,
	))
}

func canonicalURI(escapedPath string) string {
	if escapedPath == "" {
		return "/"
	}
	return escapedPath
}

func encodeSortedQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		// AWS SigV4 requires spaces to be percent-encoded as %20, not +.
		ek := strings.ReplaceAll(url.QueryEscape(k), "+", "%20")
		ev := strings.ReplaceAll(url.QueryEscape(q.Get(k)), "+", "%20")
		parts = append(parts, ek+"="+ev)
	}
	return strings.Join(parts, "&")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func deriveSigV4Key(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}
