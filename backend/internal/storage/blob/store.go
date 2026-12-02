package blob

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Store is the audio object-storage adapter. Production can point
// MEDIA_OBJECT_ROOT at a mounted bucket; local/CI use the disk adapter.
type Store interface {
	Put(name string, r io.Reader) (absPath string, size int64, err error)
	Delete(absPath string) error
	Root() string
}

// Localizer extends Store for remote adapters (such as S3) that must download
// an object to a temporary local file before local consumers (STT, ffmpeg) read it.
type Localizer interface {
	Store
	MaterializeLocal(ctx context.Context, storedPath string) (localPath string, cleanup func(), err error)
}

type DiskStore struct {
	root string
}

func NewDisk(root string) *DiskStore {
	if root == "" {
		root = "data/media/audio"
	}
	_ = os.MkdirAll(root, 0755)
	return &DiskStore{root: root}
}

// NewFromEnv returns the disk adapter. MEDIA_S3_BUCKET documents the
// production object-storage target; without credentials the same Store
// interface still writes through a local or mounted directory.
func NewFromEnv(fallback string) Store {
	bucket := os.Getenv("MEDIA_S3_BUCKET")
	accessKey := os.Getenv("MEDIA_S3_ACCESS_KEY")
	if accessKey == "" {
		accessKey = os.Getenv("AWS_ACCESS_KEY_ID")
	}
	secretKey := os.Getenv("MEDIA_S3_SECRET_KEY")
	if secretKey == "" {
		secretKey = os.Getenv("AWS_SECRET_ACCESS_KEY")
	}
	if bucket != "" && accessKey != "" && secretKey != "" {
		return NewS3(S3Config{
			Endpoint:  os.Getenv("MEDIA_S3_ENDPOINT"),
			Bucket:    bucket,
			Region:    os.Getenv("MEDIA_S3_REGION"),
			AccessKey: accessKey,
			SecretKey: secretKey,
			Prefix:    os.Getenv("MEDIA_S3_PREFIX"),
		})
	}
	if root := os.Getenv("MEDIA_OBJECT_ROOT"); root != "" {
		fallback = root
	}
	return NewDisk(fallback)
}

func (s *DiskStore) Root() string {
	return s.root
}

func (s *DiskStore) Put(name string, r io.Reader) (string, int64, error) {
	if err := os.MkdirAll(s.root, 0755); err != nil {
		return "", 0, err
	}
	target := filepath.Join(s.root, filepath.Base(name))
	tmp, err := os.CreateTemp(s.root, "upload-*")
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	written, err := io.Copy(tmp, r)
	if err != nil {
		cleanup()
		return "", 0, err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	if written == 0 {
		_ = os.Remove(tmpPath)
		return "", 0, os.ErrInvalid
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	return target, written, nil
}

func (s *DiskStore) Delete(absPath string) error {
	trimmed := strings.TrimSpace(absPath)
	if trimmed == "" {
		return errors.New("blob: empty path")
	}
	rootAbs, err := filepath.Abs(s.root)
	if err != nil {
		return err
	}
	targetPath := trimmed
	if !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(rootAbs, filepath.Clean(trimmed))
	}
	targetAbs, err := filepath.Abs(targetPath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return errors.New("blob: path escapes root")
	}
	return os.Remove(targetAbs)
}
