package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
)

type Storage struct {
	Objects objectstore.Store
	BaseURL string
	Prefix  string
}

func New(c config.Storage, baseURL string) (*Storage, error) {
	objects, err := objectstore.New(c)
	if err != nil {
		return nil, err
	}
	s := &Storage{Objects: objects, BaseURL: baseURL, Prefix: strings.TrimSuffix(c.Prefix, "/") + "/"}
	if _, err = s.URL("probe.png"); err != nil {
		return nil, err
	}
	return s, nil
}

// PutEncoded accepts only bytes already decoded and re-encoded by the media pipeline.
// P1 owns image validation, dimensions, upload limits and database references.
func (s Storage) PutEncoded(ctx context.Context, kind, format string, data []byte) (string, error) {
	if kind != "icons" && kind != "screenshots" && kind != "covers" {
		return "", fmt.Errorf("invalid media kind")
	}
	contentType := map[string]string{"png": "image/png", "jpg": "image/jpeg", "webp": "image/webp"}[format]
	if contentType == "" {
		return "", fmt.Errorf("invalid encoded format")
	}
	h := sha256.Sum256(data)
	key := kind + "/" + hex.EncodeToString(h[:]) + "." + format
	return s.Prefix + key, objectstore.PutBytes(ctx, s.Objects, key, data, contentType)
}

func (s Storage) URL(key string) (string, error) {
	u, err := url.Parse(s.BaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("invalid media base URL")
	}
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") || strings.ContainsAny(key, "?\\#") {
		return "", fmt.Errorf("invalid media object key")
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/" + key
	return u.String(), nil
}
