package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var (
	ErrInvalidFile   = errors.New("avatar file is not allowed")
	ErrForeignObject = errors.New("avatar object does not belong to the authenticated user")
)
var objectNamePattern = regexp.MustCompile(`^[a-f0-9]{32}\.[a-z0-9]+$`)

type Config struct {
	Endpoint          string
	AccessKey         string
	SecretKey         string
	Secure            bool
	Bucket            string
	PublicURL         string
	PresignTTL        time.Duration
	MaxBytes          int64
	AllowedExtensions []string
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Endpoint) == "" || strings.TrimSpace(c.AccessKey) == "" || len(c.SecretKey) < 8 {
		return errors.New("MinIO endpoint and credentials are required")
	}
	if c.Bucket == "" || strings.ContainsAny(c.Bucket, "/\\\r\n") {
		return errors.New("MinIO bucket is invalid")
	}
	parsed, err := url.Parse(c.PublicURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("MinIO public URL is invalid")
	}
	if c.PresignTTL < time.Minute || c.PresignTTL > time.Hour {
		return errors.New("MinIO presign TTL must be between one minute and one hour")
	}
	if c.MaxBytes < 1 || c.MaxBytes > 20*1024*1024 {
		return errors.New("avatar maximum size must be between 1 byte and 20 MiB")
	}
	if len(c.AllowedExtensions) == 0 {
		return errors.New("avatar extensions must not be empty")
	}
	return nil
}

type Presigner interface {
	PresignPut(context.Context, string, string, time.Duration) (string, error)
	Ping(context.Context) error
}

type readPresigner interface {
	PresignGet(context.Context, string, string, time.Duration) (string, error)
}
type Target struct {
	UploadURL   string `json:"uploadUrl"`
	DownloadURL string `json:"downloadUrl"`
	ObjectKey   string `json:"objectKey"`
}

type Service struct {
	config    Config
	presigner Presigner
	allowed   map[string]struct{}
	public    *url.URL
}

func NewService(config Config, presigner Presigner) (*Service, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if presigner == nil {
		return nil, errors.New("object presigner is required")
	}
	allowed := map[string]struct{}{}
	for _, extension := range config.AllowedExtensions {
		extension = strings.ToLower(strings.TrimSpace(extension))
		if !strings.HasPrefix(extension, ".") || strings.ContainsAny(extension, "/\\") {
			return nil, ErrInvalidFile
		}
		allowed[extension] = struct{}{}
	}
	public, _ := url.Parse(strings.TrimRight(config.PublicURL, "/"))
	return &Service{config, presigner, allowed, public}, nil
}

func (s *Service) PresignAvatar(ctx context.Context, userID int64, fileName string, size int64) (Target, error) {
	if userID <= 0 || size <= 0 || size > s.config.MaxBytes {
		return Target{}, ErrInvalidFile
	}
	if fileName == "" || path.Base(fileName) != fileName || strings.ContainsAny(fileName, "/\\\x00") || fileName == "." || fileName == ".." {
		return Target{}, ErrInvalidFile
	}
	extension := strings.ToLower(path.Ext(fileName))
	if _, ok := s.allowed[extension]; !ok {
		return Target{}, ErrInvalidFile
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return Target{}, fmt.Errorf("generate avatar object key: %w", err)
	}
	key := "avatar/" + strconv.FormatInt(userID, 10) + "/" + hex.EncodeToString(random) + extension
	upload, err := s.presigner.PresignPut(ctx, s.config.Bucket, key, s.config.PresignTTL)
	if err != nil {
		return Target{}, fmt.Errorf("presign avatar upload: %w", err)
	}
	download := strings.TrimRight(s.public.String(), "/") + "/" + s.config.Bucket + "/" + key
	return Target{UploadURL: upload, DownloadURL: download, ObjectKey: key}, nil
}

func (s *Service) ValidateAvatarURI(userID int64, raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != s.public.Scheme || parsed.Host != s.public.Host || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", ErrForeignObject
	}
	prefix := strings.TrimRight(s.public.Path, "/") + "/" + s.config.Bucket + "/avatar/" + strconv.FormatInt(userID, 10) + "/"
	if !strings.HasPrefix(parsed.EscapedPath(), prefix) || strings.Contains(parsed.EscapedPath(), "..") {
		return "", ErrForeignObject
	}
	name := strings.TrimPrefix(parsed.EscapedPath(), prefix)
	if !objectNamePattern.MatchString(name) || strings.Contains(name, "/") {
		return "", ErrForeignObject
	}
	if _, ok := s.allowed[strings.ToLower(path.Ext(name))]; !ok {
		return "", ErrForeignObject
	}
	return parsed.String(), nil
}

// PreviewURL grants short-lived access to this user's own private avatar only.
// The persistent URI remains unchanged; neither bucket ACL nor object ownership
// is relaxed to support browser previews.
func (s *Service) PreviewURL(ctx context.Context, userID int64, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	validated, err := s.ValidateAvatarURI(userID, raw)
	if err != nil {
		return "", err
	}
	presigner, ok := s.presigner.(readPresigner)
	if !ok {
		return "", errors.New("avatar read presigner unavailable")
	}
	parsed, _ := url.Parse(validated)
	prefix := strings.TrimRight(s.public.Path, "/") + "/" + s.config.Bucket + "/"
	return presigner.PresignGet(ctx, s.config.Bucket, strings.TrimPrefix(parsed.Path, prefix), s.config.PresignTTL)
}

type MinIO struct{ client *minio.Client }

func NewMinIO(config Config) (*MinIO, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	client, err := minio.New(config.Endpoint, &minio.Options{Creds: credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""), Secure: config.Secure})
	if err != nil {
		return nil, fmt.Errorf("initialize MinIO client: %w", err)
	}
	return &MinIO{client}, nil
}
func (m *MinIO) PresignPut(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	value, err := m.client.PresignedPutObject(ctx, bucket, key, expiry)
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
func (m *MinIO) PresignGet(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	value, err := m.client.PresignedGetObject(ctx, bucket, key, expiry, nil)
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
func (m *MinIO) Ping(ctx context.Context) error { _, err := m.client.ListBuckets(ctx); return err }
func (m *MinIO) EnsureBucket(ctx context.Context, bucket string) error {
	exists, err := m.client.BucketExists(ctx, bucket)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return m.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
}
