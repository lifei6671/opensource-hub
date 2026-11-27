package objectstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/lifei6671/opensource-hub/internal/config"
)

// Store is the external object-storage boundary. Keys are relative to an isolated prefix.
type Store interface {
	Put(context.Context, string, io.ReadSeeker, string, string) error
	Get(context.Context, string) (io.ReadCloser, error)
	List(context.Context, string, func(string) error) error
}

type R2 struct {
	client         *s3.Client
	bucket, prefix string
}

func New(c config.Storage) (*R2, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	client := s3.New(s3.Options{Region: "auto", BaseEndpoint: aws.String(c.Endpoint), Credentials: credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""), UsePathStyle: true,
		HTTPClient: &http.Client{Timeout: 60 * time.Second}, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired})
	return &R2{client: client, bucket: c.Bucket, prefix: strings.TrimSuffix(c.Prefix, "/") + "/"}, nil
}

func validKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") || strings.Contains(key, "\\") {
		return errors.New("invalid object key")
	}
	return nil
}

func (r *R2) Put(ctx context.Context, key string, body io.ReadSeeker, contentType, hash string) error {
	if err := validKey(key); err != nil {
		return err
	}
	cacheControl := "private,no-store"
	if strings.HasPrefix(contentType, "image/") {
		cacheControl = "public,max-age=31536000,immutable"
	}
	_, err := r.client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(r.bucket), Key: aws.String(r.prefix + key), Body: body, ContentType: aws.String(contentType), IfNoneMatch: aws.String("*"), Metadata: map[string]string{"sha256": hash}, CacheControl: aws.String(cacheControl)})
	if err == nil {
		return nil
	}
	var api smithy.APIError
	if !errors.As(err, &api) || (api.ErrorCode() != "PreconditionFailed" && api.ErrorCode() != "ConditionalRequestConflict") {
		return fmt.Errorf("R2 put: %w", err)
	}
	// A retry may encounter an existing object. Verify bytes, never overwrite it.
	stored, getErr := r.Get(ctx, key)
	if getErr != nil {
		return getErr
	}
	defer stored.Close()
	h := sha256.New()
	if _, getErr = io.Copy(h, stored); getErr != nil {
		return getErr
	}
	if hex.EncodeToString(h.Sum(nil)) != hash {
		return errors.New("immutable object content mismatch")
	}
	return nil
}

func (r *R2) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := validKey(key); err != nil {
		return nil, err
	}
	out, err := r.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(r.bucket), Key: aws.String(r.prefix + key)})
	if err != nil {
		return nil, fmt.Errorf("R2 get: %w", err)
	}
	return out.Body, nil
}

func (r *R2) List(ctx context.Context, prefix string, visit func(string) error) error {
	if prefix != "" {
		if err := validKey(prefix); err != nil {
			return err
		}
	}
	p := s3.NewListObjectsV2Paginator(r.client, &s3.ListObjectsV2Input{Bucket: aws.String(r.bucket), Prefix: aws.String(r.prefix + prefix)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("R2 list: %w", err)
		}
		for _, o := range page.Contents {
			if o.Key == nil || !strings.HasPrefix(*o.Key, r.prefix) {
				return errors.New("object listing escaped prefix")
			}
			if err = visit(strings.TrimPrefix(*o.Key, r.prefix)); err != nil {
				return err
			}
		}
	}
	return nil
}

func PutBytes(ctx context.Context, s Store, key string, b []byte, contentType string) error {
	hash := sha256.Sum256(b)
	return s.Put(ctx, key, bytes.NewReader(b), contentType, hex.EncodeToString(hash[:]))
}

func RequireEmpty(ctx context.Context, s Store) error {
	return s.List(ctx, "", func(string) error {
		return errors.New("replica prefix is not empty; select a fresh generation, never reset an existing chain")
	})
}
