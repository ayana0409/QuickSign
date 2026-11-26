package s3_storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"quicksign/crypto-engine/internal/core/domain"
)

// S3Config holds S3-compatible object storage connection parameters (Garage S3, MinIO, AWS S3).
type S3Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	KeyPrefix string
	AccessKey string
	SecretKey string
	UseSSL    bool
	PathStyle bool
}

// S3StorageAdapter implements ports.DocumentStoragePort against an S3-compatible object store.
type S3StorageAdapter struct {
	client    *minio.Client
	bucket    string
	keyPrefix string
}

// NewS3StorageAdapter initializes an S3-compatible client configured for pre-existing buckets (e.g. Garage S3).
// It intentionally never invokes MakeBucket because buckets are provisioned externally.
func NewS3StorageAdapter(cfg S3Config) (*S3StorageAdapter, error) {
	endpoint, inferredSSL, err := normalizeEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}

	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" {
		return nil, errors.New("S3 bucket name cannot be empty")
	}

	accessKey := strings.TrimSpace(cfg.AccessKey)
	secretKey := strings.TrimSpace(cfg.SecretKey)
	if accessKey == "" || secretKey == "" {
		return nil, errors.New("S3 access key and secret key are required")
	}

	useSSL := cfg.UseSSL || inferredSSL
	bucketLookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		// Path-style addressing is required for Garage S3 compatibility on custom endpoints.
		bucketLookup = minio.BucketLookupPath
	}

	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure:       useSSL,
		Region:       strings.TrimSpace(cfg.Region),
		BucketLookup: bucketLookup,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize S3 client: %w", err)
	}

	prefix := strings.Trim(strings.TrimSpace(cfg.KeyPrefix), "/")

	return &S3StorageAdapter{
		client:    client,
		bucket:    bucket,
		keyPrefix: prefix,
	}, nil
}

// SaveSignedDocument uploads signed PDF bytes into the configured S3 bucket and returns its object key.
func (a *S3StorageAdapter) SaveSignedDocument(ctx context.Context, userId, docCode string, content []byte) (string, error) {
	if len(content) == 0 {
		return "", errors.New("cannot upload empty document content")
	}

	objectKey, err := a.buildObjectKey(userId, docCode)
	if err != nil {
		return "", err
	}

	reader := bytes.NewReader(content)
	_, err = a.client.PutObject(ctx, a.bucket, objectKey, reader, int64(len(content)), minio.PutObjectOptions{
		ContentType: "application/pdf",
	})
	if err != nil {
		return "", fmt.Errorf("failed to upload object '%s' to S3 bucket '%s': %w", objectKey, a.bucket, err)
	}

	return objectKey, nil
}

// ReadSignedDocument retrieves signed PDF bytes from S3 by object key.
func (a *S3StorageAdapter) ReadSignedDocument(ctx context.Context, storagePath string) ([]byte, error) {
	objectKey := strings.TrimLeft(strings.TrimSpace(storagePath), "/")
	if objectKey == "" || strings.Contains(objectKey, "..") {
		return nil, domain.ErrDocumentNotFound
	}

	obj, err := a.client.GetObject(ctx, a.bucket, objectKey, minio.GetObjectOptions{})
	if err != nil {
		return nil, mapS3Error(err)
	}
	defer obj.Close()

	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, mapS3Error(err)
	}

	return data, nil
}

// DeleteSignedDocument deletes a signed PDF object from S3 by object key.
// Missing keys (NoSuchKey / 404) are treated as idempotent success so DB reconciliation can self-heal safely.
func (a *S3StorageAdapter) DeleteSignedDocument(ctx context.Context, storagePath string) error {
	objectKey := strings.TrimLeft(strings.TrimSpace(storagePath), "/")
	if objectKey == "" || strings.Contains(objectKey, "..") {
		return errors.New("invalid S3 storage path")
	}

	err := a.client.RemoveObject(ctx, a.bucket, objectKey, minio.RemoveObjectOptions{})
	if err != nil {
		errResp := minio.ToErrorResponse(err)
		if errResp.Code == "NoSuchKey" || errResp.StatusCode == 404 {
			return nil
		}
		return fmt.Errorf("failed to delete object '%s' from S3 bucket '%s': %w", objectKey, a.bucket, err)
	}

	return nil
}

func (a *S3StorageAdapter) buildObjectKey(userId, docCode string) (string, error) {
	safeUser := sanitizeKeySegment(userId)
	safeCode := sanitizeKeySegment(docCode)
	if safeUser == "" || safeCode == "" {
		return "", errors.New("invalid userId or docCode for S3 object key")
	}

	if a.keyPrefix == "" {
		return path.Join(safeUser, safeCode+".pdf"), nil
	}
	return path.Join(a.keyPrefix, safeUser, safeCode+".pdf"), nil
}

func normalizeEndpoint(raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, errors.New("S3 endpoint cannot be empty")
	}

	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Host == "" {
			return "", false, fmt.Errorf("invalid S3 endpoint URL '%s'", raw)
		}
		return parsed.Host, strings.EqualFold(parsed.Scheme, "https"), nil
	}

	return strings.TrimRight(trimmed, "/"), false, nil
}

func sanitizeKeySegment(input string) string {
	cleaned := strings.TrimSpace(input)
	cleaned = strings.ReplaceAll(cleaned, "..", "")
	cleaned = strings.ReplaceAll(cleaned, "/", "_")
	cleaned = strings.ReplaceAll(cleaned, "\\", "_")
	return cleaned
}

func mapS3Error(err error) error {
	errResp := minio.ToErrorResponse(err)
	if errResp.Code == "NoSuchKey" || errResp.Code == "NoSuchBucket" || errResp.StatusCode == 404 {
		return domain.ErrDocumentNotFound
	}
	return fmt.Errorf("S3 storage error: %w", err)
}
